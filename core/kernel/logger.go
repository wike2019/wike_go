package kernel

import (
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/spf13/viper"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

const (
	// LogDateLayout 为日志按天分目录时的目录名格式
	LogDateLayout = "2006-01-02"
	DebugLogFile  = "debug.log"
	InfoLogFile   = "info.log"
	WarnLogFile   = "warn.log"
	// ErrorLogFile 记录 error 及以上级别（dpanic、panic、fatal）
	ErrorLogFile = "error.log"
	// AllLogFile 记录当天所有已启用级别的日志
	AllLogFile = "all.log"
)

// LogDir 返回日志根目录，每天的日志写在其下以日期命名的子目录中
func LogDir(cfg *viper.Viper) string {
	if dir := cfg.GetString("log_dir"); dir != "" {
		return dir
	}
	return "./logs"
}

// NewLogger 把日志写入 log_dir/2006-01-02/ 目录：debug.log、info.log、warn.log 只记录对应级别，
// error.log 记录 error 及以上级别，all.log 记录当天所有级别；debug 级别只在 mode 为 debug 时启用。
// 超过 log_max_age 天（默认 7 天）的日期目录会被删除
func NewLogger(cfg *viper.Viper) *zap.Logger {
	maxAge := cfg.GetInt("log_max_age")
	if maxAge <= 0 {
		maxAge = 7
	}
	dir := LogDir(cfg)
	minLevel := zapcore.InfoLevel
	if cfg.GetString("mode") == "debug" {
		minLevel = zapcore.DebugLevel
	}

	encCfg := zap.NewProductionEncoderConfig()
	encCfg.EncodeTime = zapcore.TimeEncoderOfLayout("2006-01-02 15:04:05.000")
	fileEncoder := zapcore.NewJSONEncoder(encCfg)

	levelFiles := []struct {
		name    string
		enabled func(zapcore.Level) bool
	}{
		{DebugLogFile, func(l zapcore.Level) bool { return l == zapcore.DebugLevel }},
		{InfoLogFile, func(l zapcore.Level) bool { return l == zapcore.InfoLevel }},
		{WarnLogFile, func(l zapcore.Level) bool { return l == zapcore.WarnLevel }},
		{ErrorLogFile, func(l zapcore.Level) bool { return l >= zapcore.ErrorLevel }},
	}
	cores := []zapcore.Core{
		zapcore.NewCore(fileEncoder, newDailyWriter(dir, AllLogFile, maxAge), minLevel),
	}
	for _, f := range levelFiles {
		enabler := zap.LevelEnablerFunc(func(l zapcore.Level) bool { return l >= minLevel && f.enabled(l) })
		cores = append(cores, zapcore.NewCore(fileEncoder, newDailyWriter(dir, f.name, maxAge), enabler))
	}

	consoleEncoder := zapcore.NewConsoleEncoder(zap.NewDevelopmentEncoderConfig())
	cores = append(cores, zapcore.NewCore(consoleEncoder, zapcore.AddSync(os.Stdout), minLevel))

	return zap.New(zapcore.NewTee(cores...), zap.AddCaller(), zap.AddStacktrace(zapcore.ErrorLevel))
}

// dailyWriter 按当天日期写入 dir/2006-01-02/name，跨天时切换文件并清理过期目录
type dailyWriter struct {
	mu     sync.Mutex
	dir    string
	name   string
	maxAge int
	now    func() time.Time
	date   string
	file   *os.File
}

func newDailyWriter(dir, name string, maxAge int) *dailyWriter {
	return &dailyWriter{dir: dir, name: name, maxAge: maxAge, now: time.Now}
}

func (w *dailyWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	now := w.now()
	if date := now.Format(LogDateLayout); w.file == nil || date != w.date {
		if err := w.open(date); err != nil {
			return 0, err
		}
		w.removeExpired(now)
	}
	return w.file.Write(p)
}

func (w *dailyWriter) Sync() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.file == nil {
		return nil
	}
	return w.file.Sync()
}

func (w *dailyWriter) open(date string) error {
	if w.file != nil {
		_ = w.file.Close()
		w.file = nil
	}
	dayDir := filepath.Join(w.dir, date)
	if err := os.MkdirAll(dayDir, 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(filepath.Join(dayDir, w.name), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return err
	}
	w.file, w.date = f, date
	return nil
}

// removeExpired 只保留包括今天在内最近 maxAge 天的日期目录，名称不是日期的目录不处理
func (w *dailyWriter) removeExpired(now time.Time) {
	entries, err := os.ReadDir(w.dir)
	if err != nil {
		return
	}
	today, _ := time.ParseInLocation(LogDateLayout, now.Format(LogDateLayout), now.Location())
	cutoff := today.AddDate(0, 0, 1-w.maxAge)
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		day, err := time.ParseInLocation(LogDateLayout, e.Name(), now.Location())
		if err == nil && day.Before(cutoff) {
			_ = os.RemoveAll(filepath.Join(w.dir, e.Name()))
		}
	}
}
