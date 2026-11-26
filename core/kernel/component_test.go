package kernel

import (
	"strings"
	"testing"

	"github.com/spf13/viper"
)

func TestComponentEnabled(t *testing.T) {
	v := viper.New()
	v.SetConfigType("yaml")
	err := v.ReadConfig(strings.NewReader(`
mysql:
  enabled: false
  host: db
milvus:
  address: m
monitor:
  tdengine:
    enabled: true
  postgres:
    enabled: false
`))
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]bool{
		"mysql":            false,
		"milvus":           true, // 未写 enabled 视为启用
		"elasticsearch":    true,
		"monitor.tdengine": true,
		"monitor.postgres": false,
	}
	for key, want := range cases {
		if got := ComponentEnabled(v, key); got != want {
			t.Errorf("ComponentEnabled(%q) = %v, want %v", key, got, want)
		}
	}
	if db := InitBizDb(v); db.DB != nil {
		t.Fatal("mysql.enabled: false 时不应连接 MySQL")
	}
}
