package auth

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
	"github.com/wike2019/wike_core/func/jwt"
)

const (
	onlinePrefix   = "auth:online:"
	onlineIndexKey = "auth:online"
	maxUserAgent   = 512
)

// OnlineSession 为在线会话，IP 和 UserAgent 取会话首次访问时的值
type OnlineSession struct {
	SessionID    string
	UserID       uint
	Version      uint
	IP           string
	UserAgent    string
	LoginAt      time.Time
	LastAccessAt time.Time
}

// touchScript 仅在会话仍是该用户当前会话时刷新访问时间，并让会话信息与会话同时过期
var touchScript = redis.NewScript(`
if redis.call('GET', KEYS[1]) ~= ARGV[1] then return 0 end
local ttl = redis.call('PTTL', KEYS[1])
if redis.call('EXISTS', KEYS[2]) == 0 then
  redis.call('HSET', KEYS[2], 'uid', ARGV[3], 'ver', ARGV[4], 'ip', ARGV[5], 'ua', ARGV[6], 'login', ARGV[2])
end
redis.call('HSET', KEYS[2], 'last', ARGV[2])
if ttl > 0 then redis.call('PEXPIRE', KEYS[2], ttl) end
redis.call('ZADD', KEYS[3], ARGV[2], ARGV[1])
return 1`)

// kickScript 删除会话信息；会话仍是该用户当前会话时一并删除登录状态，返回 1
var kickScript = redis.NewScript(`
local uid = redis.call('HGET', KEYS[1], 'uid')
redis.call('DEL', KEYS[1])
redis.call('ZREM', KEYS[2], ARGV[1])
if not uid then return 0 end
local session = ARGV[2] .. uid
if redis.call('GET', session) ~= ARGV[1] then return 0 end
redis.call('DEL', session)
return 1`)

// Touch 记录已通过校验的 token 的一次访问，供在线用户列表使用
func (s *Session) Touch(ctx context.Context, token, ip, userAgent string) error {
	c, err := jwt.Parse[claims](token, s.secret)
	if err != nil {
		return nil
	}
	if len(userAgent) > maxUserAgent {
		userAgent = userAgent[:maxUserAgent]
	}
	now := time.Now().UnixMilli()
	return touchScript.Run(ctx, s.rdb, []string{key(c.UserID), onlinePrefix + c.SessionID, onlineIndexKey},
		c.SessionID, now, c.UserID, c.Version, ip, userAgent).Err()
}

// SessionID 返回 token 携带的会话ID，token 非法时返回空字符串
func (s *Session) SessionID(token string) string {
	c, err := jwt.Parse[claims](token, s.secret)
	if err != nil {
		return ""
	}
	return c.SessionID
}

// OnlineSessions 返回全部在线会话，按最后访问时间倒序；顺带清理已退出、被顶替或已过期的会话
func (s *Session) OnlineSessions(ctx context.Context) ([]OnlineSession, error) {
	expired := strconv.FormatInt(time.Now().Add(-s.ttl).UnixMilli(), 10)
	if err := s.rdb.ZRemRangeByScore(ctx, onlineIndexKey, "-inf", "("+expired).Err(); err != nil {
		return nil, err
	}
	ids, err := s.rdb.ZRevRange(ctx, onlineIndexKey, 0, -1).Result()
	if err != nil || len(ids) == 0 {
		return nil, err
	}

	pipe := s.rdb.Pipeline()
	infos := make([]*redis.MapStringStringCmd, len(ids))
	for i, id := range ids {
		infos[i] = pipe.HGetAll(ctx, onlinePrefix+id)
	}
	if _, err := pipe.Exec(ctx); err != nil {
		return nil, err
	}
	sessions := make([]OnlineSession, 0, len(ids))
	currents := make([]*redis.StringCmd, 0, len(ids))
	var stale []string
	for i, cmd := range infos {
		info := cmd.Val()
		uid, _ := strconv.ParseUint(info["uid"], 10, 64)
		if uid == 0 {
			stale = append(stale, ids[i])
			continue
		}
		ver, _ := strconv.ParseUint(info["ver"], 10, 64)
		sessions = append(sessions, OnlineSession{
			SessionID:    ids[i],
			UserID:       uint(uid),
			Version:      uint(ver),
			IP:           info["ip"],
			UserAgent:    info["ua"],
			LoginAt:      parseMilli(info["login"]),
			LastAccessAt: parseMilli(info["last"]),
		})
		currents = append(currents, pipe.Get(ctx, key(uint(uid))))
	}
	if len(currents) > 0 {
		if _, err := pipe.Exec(ctx); err != nil && !errors.Is(err, redis.Nil) {
			return nil, err
		}
	}
	online := sessions[:0]
	for i, sess := range sessions {
		if currents[i].Val() == sess.SessionID {
			online = append(online, sess)
		} else {
			stale = append(stale, sess.SessionID)
		}
	}
	if len(stale) > 0 {
		members := make([]any, len(stale))
		for i, id := range stale {
			members[i] = id
			pipe.Del(ctx, onlinePrefix+id)
		}
		pipe.ZRem(ctx, onlineIndexKey, members...)
		if _, err := pipe.Exec(ctx); err != nil {
			return nil, err
		}
	}
	sort.SliceStable(online, func(i, j int) bool { return online[i].LastAccessAt.After(online[j].LastAccessAt) })
	return online, nil
}

// Kick 强制指定会话下线，会话已不在线时返回 false
func (s *Session) Kick(ctx context.Context, sessionID string) (bool, error) {
	n, err := kickScript.Run(ctx, s.rdb, []string{onlinePrefix + sessionID, onlineIndexKey}, sessionID, keyPrefix).Int()
	return n == 1, err
}

func parseMilli(v string) time.Time {
	ms, _ := strconv.ParseInt(v, 10, 64)
	return time.UnixMilli(ms)
}
