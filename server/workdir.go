package main

import (
	"fmt"
	"os"
	"path/filepath"
)

// 由 deploy/build.sh 通过 -ldflags -X 注入
var (
	buildVersion = "dev"
	buildTime    = ""
)

func init() {
	if len(os.Args) > 1 && (os.Args[1] == "-v" || os.Args[1] == "--version" || os.Args[1] == "version") {
		fmt.Println(buildVersion, buildTime)
		os.Exit(0)
	}
	chdirToExecutable()
}

// chdirToExecutable 让打包后的程序始终以自身所在目录为工作目录，config.yaml、db、data、logs 都按相对路径查找，
// 从其他目录启动或在 Windows 下双击运行时也能找到。程序旁没有 config.yaml 时（如 go run 生成的临时程序）
// 保持原工作目录；设置 WIKE_KEEP_WORKDIR=1 可关闭
func chdirToExecutable() {
	if os.Getenv("WIKE_KEEP_WORKDIR") == "1" {
		return
	}
	exe, err := os.Executable()
	if err != nil {
		return
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	dir := filepath.Dir(exe)
	if _, err := os.Stat(filepath.Join(dir, "config.yaml")); err != nil {
		return
	}
	if err := os.Chdir(dir); err != nil {
		fmt.Fprintf(os.Stderr, "切换工作目录到 %s 失败：%v\n", dir, err)
	}
}
