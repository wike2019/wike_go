package geoip

import (
	"testing"

	"github.com/spf13/viper"
)

func TestLookup(t *testing.T) {
	l, err := Open("../data/ip2region_v4.xdb")
	if err != nil {
		t.Fatal(err)
	}
	for ip, want := range map[string]string{
		"49.77.52.47":     "江苏省 南京市",
		"117.183.172.245": "广西 柳州市",
		"8.8.8.8":         "United States California",
		"127.0.0.1":       LocalNetwork,
		"192.168.3.2":     LocalNetwork,
		"::1":             LocalNetwork,
		"::ffff:10.0.0.1": LocalNetwork,
		"2001:db8::1":     "",
		"bad":             "",
		"":                "",
	} {
		if got := l.Lookup(ip); got != want {
			t.Errorf("Lookup(%q) = %q, want %q", ip, got, want)
		}
	}
}

func TestFormatRegion(t *testing.T) {
	for region, want := range map[string]string{
		"中国|江苏省|南京市|电信|CN":               "江苏省 南京市",
		"中国|上海|上海市|电信|CN":                "上海 上海市",
		"中国|0|0|0|CN":                    "中国",
		"Ukraine|Kyiv City|Kiev|0|UA":    "Ukraine Kyiv City Kiev",
		"Singapore|Singapore|0|0|SG":     "Singapore",
		"Reserved|Reserved|Reserved|0|0": LocalNetwork,
		"0|0|0|0|0":                      "",
		"":                               "",
	} {
		if got := formatRegion(region); got != want {
			t.Errorf("formatRegion(%q) = %q, want %q", region, got, want)
		}
	}
}

func TestMissingDatabaseStillDetectsLocalNetwork(t *testing.T) {
	cfg := viper.New()
	cfg.Set("ip2region_path", "not-exist.xdb")
	l := NewLocator(cfg)
	if got := l.Lookup("49.77.52.47"); got != "" {
		t.Fatalf("Lookup without database = %q", got)
	}
	if got := l.Lookup("10.1.2.3"); got != LocalNetwork {
		t.Fatalf("Lookup local = %q", got)
	}
}
