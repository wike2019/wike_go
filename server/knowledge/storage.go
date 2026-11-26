package knowledge

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Storage 把文件存在本地目录，key 为相对路径，如 images/ab/abcdef….png
type Storage struct {
	root string
}

func NewStorage(root string) *Storage {
	return &Storage{root: root}
}

// Put 写入内容并返回 key；kind 为子目录，ext 含点号
func (s *Storage) Put(kind string, data []byte, ext string) (string, error) {
	name := randomName() + ext
	key := filepath.ToSlash(filepath.Join(kind, name[:2], name))
	path, err := s.path(key)
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	return key, nil
}

// PutReader 把 r 的内容写入文件，最多写 max 字节，超出时返回 ErrTooLarge
func (s *Storage) PutReader(kind string, r io.Reader, ext string, max int64) (string, int64, error) {
	name := randomName() + ext
	key := filepath.ToSlash(filepath.Join(kind, name[:2], name))
	path, err := s.path(key)
	if err != nil {
		return "", 0, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", 0, err
	}
	f, err := os.Create(path + ".tmp")
	if err != nil {
		return "", 0, err
	}
	n, err := io.Copy(f, io.LimitReader(r, max+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > max {
		err = ErrTooLarge
	}
	if err != nil {
		_ = os.Remove(path + ".tmp")
		return "", 0, err
	}
	if err := os.Rename(path+".tmp", path); err != nil {
		_ = os.Remove(path + ".tmp")
		return "", 0, err
	}
	return key, n, nil
}

var ErrTooLarge = errors.New("文件超过大小上限")

func (s *Storage) Get(key string) ([]byte, error) {
	path, err := s.path(key)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

func (s *Storage) Open(key string) (*os.File, error) {
	path, err := s.path(key)
	if err != nil {
		return nil, err
	}
	return os.Open(path)
}

// Delete 删除文件，文件不存在时不报错
func (s *Storage) Delete(key string) error {
	if key == "" {
		return nil
	}
	path, err := s.path(key)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func (s *Storage) path(key string) (string, error) {
	clean := filepath.Clean(filepath.FromSlash(key))
	if key == "" || filepath.IsAbs(clean) || clean == "." || strings.HasPrefix(clean, "..") {
		return "", fmt.Errorf("文件路径无效：%s", key)
	}
	return filepath.Join(s.root, clean), nil
}

func randomName() string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// Signer 为图片地址签名：签名绑定图片、用户和过期时间，图片接口据此免登录访问并校验该用户能否查看
type Signer struct {
	secret []byte
	ttl    time.Duration
	now    func() time.Time
}

func NewSigner(secret string, ttl time.Duration) *Signer {
	return &Signer{secret: []byte(secret), ttl: ttl, now: time.Now}
}

// ImagePath 为图片的稳定地址，存储和交给模型时使用，展示前需经 SignURL 签名
func ImagePath(id uint) string {
	return "/api/v1/kb/images/" + strconv.FormatUint(uint64(id), 10)
}

func (s *Signer) SignURL(imageID, userID uint) string {
	exp := s.now().Add(s.ttl).Unix()
	return fmt.Sprintf("%s?uid=%d&exp=%d&sig=%s", ImagePath(imageID), userID, exp, s.sign(imageID, userID, exp))
}

// Verify 校验签名和有效期
func (s *Signer) Verify(imageID, userID uint, exp int64, sig string) bool {
	if exp < s.now().Unix() {
		return false
	}
	return hmac.Equal([]byte(sig), []byte(s.sign(imageID, userID, exp)))
}

func (s *Signer) sign(imageID, userID uint, exp int64) string {
	mac := hmac.New(sha256.New, s.secret)
	fmt.Fprintf(mac, "kb-image:%d:%d:%d", imageID, userID, exp)
	return hex.EncodeToString(mac.Sum(nil))[:32]
}

func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
