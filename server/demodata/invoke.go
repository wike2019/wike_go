package demodata

import (
	"fmt"

	"github.com/spf13/viper"
	"github.com/wike2019/wike_core/kernel"
)

// Invoke 供 kernel.GCore.Invokes 注册：配置项 demo 为 true 时写入一次演示数据，否则什么都不做。
// 它在 HTTP 服务构造（也就是所有控制器完成迁移）之后、服务启动之前执行
func Invoke(core *kernel.CoreDb, cfg *viper.Viper) error {
	if !cfg.GetBool("demo") {
		return nil
	}
	if err := Seed(core.DB); err != nil {
		return fmt.Errorf("failed to seed demo data: %w", err)
	}
	return nil
}
