package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"strconv"
	"time"
)

var (
	ErrVerifyTooFrequent = errors.New("验证码发送过于频繁，请1分钟后重试")
	ErrVerifyExpired     = errors.New("验证码已失效，请重新登录")
	ErrVerifyCode        = errors.New("验证码错误")
	ErrVerifyTooMany     = errors.New("验证码错误次数过多，请重新登录")
)

const (
	verifyPrefix      = "auth:verify:"
	verifyUserPrefix  = verifyPrefix + "user:"
	verifyCoolPrefix  = verifyPrefix + "cooldown:"
	VerifyTTL         = 10 * time.Minute
	verifyCooldown    = time.Minute
	verifyMaxAttempts = 5
)

// LoginChallenge 为密码已校验通过、等待邮箱验证码确认的登录
type LoginChallenge struct {
	UserID  uint
	Version uint
	IP      string
}

// StartChallenge 生成验证凭据和6位验证码。同一用户每分钟只能发起一次，新发起的会使该用户之前的凭据失效
func (s *Session) StartChallenge(ctx context.Context, ch LoginChallenge) (ticket, code string, err error) {
	uid := strconv.FormatUint(uint64(ch.UserID), 10)
	ok, err := s.rdb.SetNX(ctx, verifyCoolPrefix+uid, 1, verifyCooldown).Result()
	if err != nil {
		return "", "", err
	}
	if !ok {
		return "", "", ErrVerifyTooFrequent
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", "", err
	}
	ticket = hex.EncodeToString(buf)
	n, err := rand.Int(rand.Reader, big.NewInt(1000000))
	if err != nil {
		return "", "", err
	}
	code = fmt.Sprintf("%06d", n.Int64())

	key := verifyPrefix + digest(ticket)
	pipe := s.rdb.TxPipeline()
	pipe.HSet(ctx, key, "uid", ch.UserID, "ver", ch.Version, "ip", ch.IP, "code", digest(ticket+code))
	pipe.Expire(ctx, key, VerifyTTL)
	pipe.Set(ctx, verifyUserPrefix+uid, digest(ticket), VerifyTTL)
	if _, err := pipe.Exec(ctx); err != nil {
		return "", "", err
	}
	return ticket, code, nil
}

// CancelChallenge 撤销未能送达的验证码，并允许立即重新发起
func (s *Session) CancelChallenge(ctx context.Context, userID uint, ticket string) error {
	uid := strconv.FormatUint(uint64(userID), 10)
	return s.rdb.Del(ctx, verifyPrefix+digest(ticket), verifyUserPrefix+uid, verifyCoolPrefix+uid).Err()
}

// verifyScript 返回 {状态, uid, ver}：0 凭据无效，1 验证码错误，2 通过，3 错误次数达到上限
var verifyScript = `
local ch = redis.call('HMGET', KEYS[1], 'uid', 'ver', 'ip', 'code')
if not ch[1] then return {0} end
if ch[3] ~= ARGV[2] or redis.call('GET', ARGV[4] .. ch[1]) ~= ARGV[5] then
  redis.call('DEL', KEYS[1])
  return {0}
end
if ch[4] ~= ARGV[1] then
  if redis.call('HINCRBY', KEYS[1], 'fails', 1) >= tonumber(ARGV[3]) then
    redis.call('DEL', KEYS[1], ARGV[4] .. ch[1])
    return {3, ch[1], ch[2]}
  end
  return {1, ch[1], ch[2]}
end
redis.call('DEL', KEYS[1], ARGV[4] .. ch[1])
return {2, ch[1], ch[2]}`

// VerifyChallenge 校验验证码，通过后凭据立即作废。凭据须由发起时的IP使用且是该用户最新的凭据，
// 最多尝试5次。验证码错误时返回的 LoginChallenge 仍带有用户ID，便于记录日志
func (s *Session) VerifyChallenge(ctx context.Context, ticket, code, ip string) (LoginChallenge, error) {
	ticketDigest := digest(ticket)
	res, err := s.rdb.Eval(ctx, verifyScript, []string{verifyPrefix + ticketDigest},
		digest(ticket+code), ip, verifyMaxAttempts, verifyUserPrefix, ticketDigest).Slice()
	if err != nil {
		return LoginChallenge{}, err
	}
	status, _ := res[0].(int64)
	if status == 0 || len(res) < 3 {
		return LoginChallenge{}, ErrVerifyExpired
	}
	uid, _ := strconv.ParseUint(fmt.Sprint(res[1]), 10, 64)
	ver, _ := strconv.ParseUint(fmt.Sprint(res[2]), 10, 64)
	ch := LoginChallenge{UserID: uint(uid), Version: uint(ver), IP: ip}
	switch status {
	case 1:
		return ch, ErrVerifyCode
	case 3:
		return ch, ErrVerifyTooMany
	}
	return ch, nil
}

func digest(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}
