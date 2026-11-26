package geoip

import (
	"log"
	"net/netip"
	"strings"

	"github.com/lionsoul2014/ip2region/binding/golang/xdb"
	"github.com/spf13/viper"
)

const (
	defaultDBPath = "data/ip2region_v4.xdb"
	LocalNetwork  = "内网IP"
)

// Locator 基于 ip2region 离线库把 IP 解析为「省份 城市」，数据库整体加载到内存，可并发使用
type Locator struct {
	searcher *xdb.Searcher
}

// NewLocator 读取 ip2region_path 指定的 IPv4 库，未配置时使用 data/ip2region_v4.xdb；
// 加载失败只记日志，此后仅能识别内网地址
func NewLocator(cfg *viper.Viper) *Locator {
	path := cfg.GetString("ip2region_path")
	if path == "" {
		path = defaultDBPath
	}
	l, err := Open(path)
	if err != nil {
		log.Printf("IP 归属地库 %s 加载失败，登录地点将无法显示: %s", path, err)
		return &Locator{}
	}
	return l
}

func Open(path string) (*Locator, error) {
	buf, err := xdb.LoadContentFromFile(path)
	if err != nil {
		return nil, err
	}
	searcher, err := xdb.NewWithBuffer(xdb.IPv4, buf)
	if err != nil {
		return nil, err
	}
	return &Locator{searcher: searcher}, nil
}

// Lookup 返回 IP 所在地区，国内地址如「江苏省 南京市」，国外地址带国家名；无法识别时返回空字符串
func (l *Locator) Lookup(ip string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil {
		return ""
	}
	addr = addr.Unmap()
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsUnspecified() {
		return LocalNetwork
	}
	if l.searcher == nil || !addr.Is4() {
		return ""
	}
	region, err := l.searcher.Search(addr.String())
	if err != nil {
		return ""
	}
	return formatRegion(region)
}

// formatRegion 转换 ip2region 的「国家|省份|城市|运营商|国家代码」格式，0 表示该级未知
func formatRegion(region string) string {
	fields := strings.Split(region, "|")
	if len(fields) < 3 {
		return ""
	}
	if fields[0] == "Reserved" {
		return LocalNetwork
	}
	parts := make([]string, 0, 3)
	for i, f := range fields[:3] {
		if f == "" || f == "0" || (i == 0 && f == "中国") || (len(parts) > 0 && parts[len(parts)-1] == f) {
			continue
		}
		parts = append(parts, f)
	}
	if len(parts) == 0 && fields[0] != "0" {
		return fields[0]
	}
	return strings.Join(parts, " ")
}
