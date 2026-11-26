package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestConfig(t *testing.T) {
	dir := t.TempDir()
	content := []byte("port: \"9999\"\nmode: debug\nLimitRate: 10\n")
	if err := os.WriteFile(filepath.Join(dir, "config.yaml"), content, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)

	cfg := Config()
	if got := cfg.GetString("port"); got != "9999" {
		t.Errorf("port = %q", got)
	}
	if got := cfg.GetString("mode"); got != "debug" {
		t.Errorf("mode = %q", got)
	}
	if got := cfg.GetString("log_dir"); got != "./logs" {
		t.Errorf("log_dir default = %q", got)
	}
	if got := cfg.GetInt("LimitRate"); got != 10 {
		t.Errorf("LimitRate = %d", got)
	}
	if got := cfg.GetInt("Timeout"); got != 3000 {
		t.Errorf("Timeout default = %d", got)
	}
	if got := cfg.GetInt("LimitBucket"); got != 1024 {
		t.Errorf("LimitBucket default = %d", got)
	}
	if got := cfg.GetInt("LRULimit"); got != 4096*5 {
		t.Errorf("LRULimit default = %d", got)
	}
}
