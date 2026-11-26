package kernel

import "github.com/spf13/viper"

// ComponentEnabled 读取第三方组件的开关 {key}.enabled，如 mysql.enabled、monitor.tdengine.enabled；
// 未写该项时视为启用，兼容没有开关的旧配置
func ComponentEnabled(cfg *viper.Viper, key string) bool {
	k := key + ".enabled"
	return !cfg.IsSet(k) || cfg.GetBool(k)
}
