package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/spf13/viper"
	"github.com/wike2019/wike_core/func/jwt"
)

var (
	ErrInvalidToken = errors.New("登录已失效，请重新登录")
	ErrKicked       = errors.New("账号已在其他地方登录，请重新登录")
)

const (
	issuer               = "wike_admin"
	keyPrefix            = "auth:session:"
	loginFailPrefix      = "auth:login:fail:"
	loginFailTotalPrefix = "auth:login:failtotal:"
	loginBanPrefix       = "auth:login:ban:"
	defaultTTL           = 24 * time.Hour
	loginFailLimit       = 3
	loginFailTotalLimit  = 5
	loginBanTTL          = time.Hour
)

type claims struct {
	UserID    uint   `json:"uid"`
	SessionID string `json:"sid"`
	Version   uint   `json:"ver"`
}

// Session 实现单点登录：Redis 中每个用户只保存最近一次登录的会话ID，
// 重新登录会覆盖它，旧 token 携带的会话ID对不上即视为被踢下线
type Session struct {
	rdb    *redis.Client
	secret string
	ttl    time.Duration
}

func NewSession(rdb *redis.Client, cfg *viper.Viper) *Session {
	secret := cfg.GetString("jwt_secret")
	if secret == "" {
		buf := make([]byte, 32)
		_, _ = rand.Read(buf)
		secret = hex.EncodeToString(buf)
		log.Println("jwt_secret 未配置，已使用随机密钥，服务重启后所有登录都会失效")
	}
	ttl := time.Duration(cfg.GetInt("token_expire_hours")) * time.Hour
	if ttl <= 0 {
		ttl = defaultTTL
	}
	return &Session{rdb: rdb, secret: secret, ttl: ttl}
}

// Issue 为用户签发新 token，同时使该用户之前签发的 token 全部失效
func (s *Session) Issue(ctx context.Context, userID, version uint) (string, error) {
	c := claims{UserID: userID, SessionID: uuid.NewString(), Version: version}
	token, err := jwt.Create(c, s.ttl, s.secret, issuer)
	if err != nil {
		return "", err
	}
	if err := s.rdb.Set(ctx, key(userID), c.SessionID, s.ttl).Err(); err != nil {
		return "", err
	}
	return token, nil
}

// Verify 校验 token 并返回用户ID；token 非法、过期或已退出返回 ErrInvalidToken，被新登录顶替返回 ErrKicked
func (s *Session) Verify(ctx context.Context, token string) (uint, uint, error) {
	c, err := jwt.Parse[claims](token, s.secret)
	if err != nil || c.UserID == 0 || c.SessionID == "" {
		return 0, 0, ErrInvalidToken
	}
	current, err := s.rdb.Get(ctx, key(c.UserID)).Result()
	if errors.Is(err, redis.Nil) {
		return 0, 0, ErrInvalidToken
	}
	if err != nil {
		return 0, 0, err
	}
	if current != c.SessionID {
		return 0, 0, ErrKicked
	}
	return c.UserID, c.Version, nil
}

// LoginBanned 返回该 IP 因登录失败被封禁时的剩余秒数；未封禁时为 0。
func (s *Session) LoginBanned(ctx context.Context, ip string) (int, error) {
	ttl, err := s.rdb.TTL(ctx, hashedKey(loginBanPrefix, ip)).Result()
	if err != nil {
		return 0, err
	}
	if ttl <= 0 {
		return 0, nil
	}
	sec := int(ttl.Round(time.Second) / time.Second)
	if sec < 1 {
		sec = 1
	}
	return sec, nil
}

// RecordLoginFailure 按 IP 记录失败：连续失败满 3 次，或 1 小时内累计失败满 5 次（登录成功不清零），
// 均封禁 1 小时。已封禁时返回剩余秒数。
func (s *Session) RecordLoginFailure(ctx context.Context, ip string) (int, error) {
	banSec := int(loginBanTTL / time.Second)
	result, err := s.rdb.Eval(ctx, `
if redis.call('EXISTS', KEYS[2]) == 1 then
  local ttl = redis.call('TTL', KEYS[2])
  if ttl > 0 then return ttl end
  return tonumber(ARGV[2])
end
local n = redis.call('INCR', KEYS[1])
if n == 1 then redis.call('EXPIRE', KEYS[1], ARGV[2]) end
local total = redis.call('INCR', KEYS[3])
if total == 1 then redis.call('EXPIRE', KEYS[3], ARGV[2]) end
if n >= tonumber(ARGV[1]) or total >= tonumber(ARGV[3]) then
  redis.call('SETEX', KEYS[2], ARGV[2], 1)
  redis.call('DEL', KEYS[1], KEYS[3])
  return tonumber(ARGV[2])
end
return 0`, []string{hashedKey(loginFailPrefix, ip), hashedKey(loginBanPrefix, ip), hashedKey(loginFailTotalPrefix, ip)},
		loginFailLimit, banSec, loginFailTotalLimit).Int()
	return result, err
}

// ClearLoginFailures 登录成功后清除该 IP 的连续失败计数；累计失败计数保留，防止用可登录账号反复清零。
func (s *Session) ClearLoginFailures(ctx context.Context, ip string) error {
	return s.rdb.Del(ctx, hashedKey(loginFailPrefix, ip)).Err()
}

func hashedKey(prefix, value string) string {
	digest := sha256.Sum256([]byte(value))
	return prefix + hex.EncodeToString(digest[:])
}

// Revoke 使用户当前的登录失效
func (s *Session) Revoke(ctx context.Context, userID uint) error {
	return s.rdb.Del(ctx, key(userID)).Err()
}

func key(userID uint) string {
	return keyPrefix + strconv.FormatUint(uint64(userID), 10)
}
