package kernel

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"go.uber.org/zap/zapcore"
)

func readLog(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read log file: %v", err)
	}
	return string(data)
}

func TestNewLoggerWritesDailyFiles(t *testing.T) {
	dir := t.TempDir()
	logger := NewLogger(newTestViper(t, map[string]interface{}{"log_dir": dir}))

	if logger.Core().Enabled(zapcore.DebugLevel) {
		t.Fatal("debug level should be disabled outside debug mode")
	}
	logger.Info("hello file", zapcore.Field{Key: "k", Type: zapcore.StringType, String: "v"})
	logger.Warn("careful")
	logger.Error("boom")
	logger.Debug("hidden")
	_ = logger.Sync()

	dayDir := filepath.Join(dir, time.Now().Format(LogDateLayout))
	all := readLog(t, filepath.Join(dayDir, AllLogFile))
	for _, msg := range []string{`"msg":"hello file"`, `"k":"v"`, `"msg":"careful"`, `"msg":"boom"`} {
		if !strings.Contains(all, msg) {
			t.Fatalf("all log missing %s, content = %s", msg, all)
		}
	}
	if strings.Contains(all, "hidden") {
		t.Fatal("debug log should not be written to file outside debug mode")
	}
	if !strings.Contains(all, `"ts":"`+time.Now().Format("2006-01-02 ")) {
		t.Fatalf("ts should be readable, got %s", all)
	}

	for file, want := range map[string]string{InfoLogFile: "hello file", WarnLogFile: "careful", ErrorLogFile: "boom"} {
		content := readLog(t, filepath.Join(dayDir, file))
		for _, msg := range []string{"hello file", "careful", "boom"} {
			if strings.Contains(content, msg) != (msg == want) {
				t.Fatalf("%s content = %s", file, content)
			}
		}
	}
	if _, err := os.Stat(filepath.Join(dayDir, DebugLogFile)); !os.IsNotExist(err) {
		t.Fatalf("debug log file should not be created, stat err = %v", err)
	}
}

func TestNewLoggerDebugModeAndDefaults(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	logger := NewLogger(newTestViper(t, map[string]interface{}{"mode": "debug"}))

	if !logger.Core().Enabled(zapcore.DebugLevel) {
		t.Fatal("debug level should be enabled in debug mode")
	}
	logger.Info("default path")
	logger.Debug("debug detail")
	_ = logger.Sync()

	dayDir := filepath.Join(dir, "logs", time.Now().Format(LogDateLayout))
	if _, err := os.Stat(filepath.Join(dayDir, InfoLogFile)); err != nil {
		t.Fatalf("default log file not created: %v", err)
	}
	debugLog := readLog(t, filepath.Join(dayDir, DebugLogFile))
	if !strings.Contains(debugLog, "debug detail") || strings.Contains(debugLog, "default path") {
		t.Fatalf("debug log content = %s", debugLog)
	}
	if all := readLog(t, filepath.Join(dayDir, AllLogFile)); !strings.Contains(all, "debug detail") || !strings.Contains(all, "default path") {
		t.Fatalf("all log content = %s", all)
	}
}

func TestDailyWriterRotatesAndRemovesExpired(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"2026-09-01", "2026-09-04", "keep-me"} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Date(2026, 9, 10, 23, 59, 0, 0, time.Local)
	w := newDailyWriter(dir, InfoLogFile, 7)
	w.now = func() time.Time { return now }

	if _, err := w.Write([]byte("day1\n")); err != nil {
		t.Fatal(err)
	}
	now = now.Add(2 * time.Minute)
	if _, err := w.Write([]byte("day2\n")); err != nil {
		t.Fatal(err)
	}
	_ = w.Sync()

	if got := readLog(t, filepath.Join(dir, "2026-09-10", InfoLogFile)); got != "day1\n" {
		t.Fatalf("2026-09-10 content = %q", got)
	}
	if got := readLog(t, filepath.Join(dir, "2026-09-11", InfoLogFile)); got != "day2\n" {
		t.Fatalf("2026-09-11 content = %q", got)
	}
	// 2026-09-11 保留 7 天即 09-05 ~ 09-11
	for name, want := range map[string]bool{"2026-09-01": false, "2026-09-04": false, "2026-09-10": true, "keep-me": true} {
		_, err := os.Stat(filepath.Join(dir, name))
		if exists := err == nil; exists != want {
			t.Errorf("%s exists = %v, want %v", name, exists, want)
		}
	}
}
