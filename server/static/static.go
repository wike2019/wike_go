// Package static 嵌入前端构建产物，由 deploy/build.sh 在编译前把 web/dist 拷贝到 dist 目录
package static

import (
	"embed"
	"io/fs"
)

// dist 中常驻占位文件 .gitkeep，未构建前端时也能编译
//
//go:embed all:dist
var files embed.FS

// FS 返回嵌入的前端文件；dist 中没有 index.html（开发环境未执行打包脚本）时返回 nil，服务不提供前端页面
func FS() fs.FS {
	sub, err := fs.Sub(files, "dist")
	if err != nil {
		return nil
	}
	if _, err := fs.Stat(sub, "index.html"); err != nil {
		return nil
	}
	return sub
}
