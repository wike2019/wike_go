#!/usr/bin/env bash
# 打包脚本：编译前端 → 嵌入 Go 程序 → 交叉编译 → 拷贝配置、数据库、数据和日志，产物目录可直接运行。
# 用法见 ./deploy/build.sh -h
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
WEB_DIR="$ROOT/web"
SERVER_DIR="$ROOT/server"
EMBED_DIR="$SERVER_DIR/static/dist"
APP_NAME="wike-server"
ARCH="${ARCH:-amd64}"

TARGETS="all"
OUT_DIR="$ROOT/release"
SKIP_WEB=0
ARCHIVE=1
COPY_LOGS=1
COPY_KNOWLEDGE=1

usage() {
	cat <<EOF
用法：deploy/build.sh [选项]

  -t, --target <平台>   linux、windows、darwin 或 all（默认 all = linux + windows），可用逗号分隔多个
  -o, --out <目录>      输出目录（默认 仓库根目录/release）
      --skip-web        跳过前端构建，直接使用现有的 web/dist
      --no-archive      不生成 .tar.gz / .zip 压缩包
      --no-logs         不拷贝现有日志，只创建空的 logs 目录
      --no-knowledge    不拷贝 data/knowledge（知识库原始文件）
  -h, --help            显示帮助

环境变量：ARCH（默认 amd64）、VERSION（默认取 git 版本或构建时间）

示例：
  deploy/build.sh                       # 打包 linux 和 windows
  deploy/build.sh -t linux              # 只打包 linux（CentOS 可用）
  deploy/build.sh -t windows --skip-web # 复用已构建的前端，只打包 windows
EOF
}

info() { printf '\033[32m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[33m[警告]\033[0m %s\n' "$*" >&2; }
die() {
	printf '\033[31m[错误]\033[0m %s\n' "$*" >&2
	exit 1
}

while [ $# -gt 0 ]; do
	case "$1" in
	-t | --target)
		[ $# -ge 2 ] || die "$1 需要参数"
		TARGETS="$2"
		shift 2
		;;
	-o | --out)
		[ $# -ge 2 ] || die "$1 需要参数"
		OUT_DIR="$2"
		shift 2
		;;
	--skip-web) SKIP_WEB=1 && shift ;;
	--no-archive) ARCHIVE=0 && shift ;;
	--no-logs) COPY_LOGS=0 && shift ;;
	--no-knowledge) COPY_KNOWLEDGE=0 && shift ;;
	-h | --help) usage && exit 0 ;;
	*) usage >&2 && die "未知参数：$1" ;;
	esac
done

PLATFORMS=""
for t in $(echo "$TARGETS" | tr ',' ' '); do
	case "$t" in
	all) PLATFORMS="$PLATFORMS linux windows" ;;
	linux | windows | darwin) PLATFORMS="$PLATFORMS $t" ;;
	*) die "不支持的平台：${t}（可选 linux、windows、darwin、all）" ;;
	esac
done
[ -n "$PLATFORMS" ] || die "没有指定打包平台"

command -v go >/dev/null 2>&1 || die "未找到 go，请先安装 Go（版本见 go.work）"
if [ "$SKIP_WEB" = 0 ]; then
	command -v node >/dev/null 2>&1 || die "未找到 node，请先安装 Node.js"
	command -v npm >/dev/null 2>&1 || die "未找到 npm，请先安装 Node.js"
fi

mkdir -p "$OUT_DIR"
OUT_DIR="$(cd "$OUT_DIR" && pwd)"
# 产物目录自带忽略规则，含真实配置和数据库，不能进入版本库
[ -f "$OUT_DIR/.gitignore" ] || echo '*' >"$OUT_DIR/.gitignore"

BUILD_TIME="$(date '+%Y-%m-%dT%H:%M:%S%z')"
if [ -z "${VERSION:-}" ]; then
	VERSION="$(git -C "$ROOT" describe --tags --always --dirty 2>/dev/null || true)"
	[ -n "$VERSION" ] || VERSION="$(date '+%Y%m%d%H%M%S')"
fi

# ---------- 1. 前端 ----------
if [ "$SKIP_WEB" = 0 ]; then
	info "构建前端（web）"
	if [ ! -d "$WEB_DIR/node_modules" ]; then
		info "未找到 node_modules，执行 npm ci"
		(cd "$WEB_DIR" && npm ci) || die "npm ci 失败"
	fi
	(cd "$WEB_DIR" && npm run build) || die "前端构建失败（npm run build），请查看上面的错误信息"
fi
[ -f "$WEB_DIR/dist/index.html" ] || die "web/dist/index.html 不存在，请去掉 --skip-web 重新构建前端"

# ---------- 2. 嵌入前端 ----------
clean_embed() {
	find "$EMBED_DIR" -mindepth 1 ! -name .gitkeep -exec rm -rf {} + 2>/dev/null || true
}
mkdir -p "$EMBED_DIR"
touch "$EMBED_DIR/.gitkeep"
# 编译完恢复为只有占位文件，避免开发环境 go run 时提供过期的前端页面
trap clean_embed EXIT
clean_embed
cp -R "$WEB_DIR/dist/." "$EMBED_DIR/"
info "已将 web/dist 拷贝到 server/static/dist 供 go:embed 嵌入"

# ---------- 3. 编译与组装 ----------
copy_db() {
	local src="$SERVER_DIR/db/core.db" dst="$1/db/core.db"
	mkdir -p "$1/db"
	if [ ! -f "$src" ]; then
		warn "未找到 server/db/core.db，程序首次启动时会新建数据库（需要设置 WIKE_ADMIN_PASSWORD）"
		return
	fi
	# 开发服务可能正在写库，用 SQLite 在线备份得到一致的副本
	if command -v sqlite3 >/dev/null 2>&1 && sqlite3 "$src" ".backup '$dst'" 2>/dev/null; then
		local check
		check="$(sqlite3 "$dst" 'PRAGMA quick_check;' 2>/dev/null || true)"
		[ "$check" = "ok" ] || warn "数据库副本校验结果：${check:-失败}"
		return
	fi
	warn "sqlite3 不可用或备份失败，改为直接复制数据库文件"
	cp "$src" "$dst"
	for ext in -wal -shm; do
		[ -f "$src$ext" ] && cp "$src$ext" "$dst$ext"
	done
	return 0
}

copy_data() {
	local pkg="$1"
	mkdir -p "$pkg/data"
	[ -d "$SERVER_DIR/data" ] || return 0
	local item name
	for item in "$SERVER_DIR/data"/* "$SERVER_DIR/data"/.[!.]*; do
		[ -e "$item" ] || continue
		name="$(basename "$item")"
		[ "$name" = ".DS_Store" ] && continue
		if [ "$name" = "knowledge" ] && [ "$COPY_KNOWLEDGE" = 0 ]; then
			mkdir -p "$pkg/data/knowledge"
			continue
		fi
		cp -R "$item" "$pkg/data/"
	done
}

copy_logs() {
	local pkg="$1"
	mkdir -p "$pkg/logs"
	if [ "$COPY_LOGS" = 1 ] && [ -d "$SERVER_DIR/logs" ]; then
		cp -R "$SERVER_DIR/logs/." "$pkg/logs/"
	fi
}

write_linux_scripts() {
	local pkg="$1"
	cat >"$pkg/start.sh" <<EOF
#!/usr/bin/env bash
# 前台运行：./start.sh      后台运行：./start.sh -d（输出写入 console.log，用 ./stop.sh 停止）
set -euo pipefail
cd "\$(dirname "\$0")"
chmod +x ./$APP_NAME 2>/dev/null || true
if [ "\${1:-}" = "-d" ] || [ "\${1:-}" = "--daemon" ]; then
	if [ -f wike.pid ] && kill -0 "\$(cat wike.pid)" 2>/dev/null; then
		echo "服务已在运行，PID \$(cat wike.pid)"
		exit 1
	fi
	nohup ./$APP_NAME >>console.log 2>&1 &
	echo \$! >wike.pid
	sleep 2
	if kill -0 "\$(cat wike.pid)" 2>/dev/null; then
		echo "已在后台启动，PID \$(cat wike.pid)，输出见 console.log，日志见 logs/"
	else
		echo "启动失败，请查看 console.log"
		rm -f wike.pid
		exit 1
	fi
else
	exec ./$APP_NAME
fi
EOF
	cat >"$pkg/stop.sh" <<'EOF'
#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
if [ ! -f wike.pid ] || ! kill -0 "$(cat wike.pid)" 2>/dev/null; then
	echo "服务未在运行"
	rm -f wike.pid
	exit 0
fi
pid="$(cat wike.pid)"
kill "$pid"
for _ in $(seq 1 20); do
	kill -0 "$pid" 2>/dev/null || { rm -f wike.pid; echo "已停止"; exit 0; }
	sleep 1
done
echo "20 秒内未退出，强制结束"
kill -9 "$pid" 2>/dev/null || true
rm -f wike.pid
EOF
	chmod +x "$pkg/start.sh" "$pkg/stop.sh"
	cat >"$pkg/wike.service.example" <<EOF
# systemd 服务示例：把 /opt/wike 改为实际目录后
#   cp wike.service.example /etc/systemd/system/wike.service
#   systemctl daemon-reload && systemctl enable --now wike
[Unit]
Description=Wike Admin
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
WorkingDirectory=/opt/wike
ExecStart=/opt/wike/$APP_NAME
Restart=on-failure
RestartSec=5
KillSignal=SIGTERM
TimeoutStopSec=20
LimitNOFILE=65535

[Install]
WantedBy=multi-user.target
EOF
}

write_windows_scripts() {
	local pkg="$1"
	# .bat 需要 CRLF 换行
	printf '%s\r\n' \
		'@echo off' \
		'chcp 65001 >nul' \
		'cd /d "%~dp0"' \
		"$APP_NAME.exe" \
		'echo.' \
		'echo 服务已退出，按任意键关闭窗口' \
		'pause >nul' >"$pkg/start.bat"
}

write_readme() {
	local pkg="$1" goos="$2" start
	case "$goos" in
	windows) start="双击 start.bat，或在命令行进入本目录执行 $APP_NAME.exe" ;;
	*) start="./start.sh 前台运行；./start.sh -d 后台运行，./stop.sh 停止" ;;
	esac
	cat >"$pkg/README.txt" <<EOF
Wike Admin ${VERSION}（构建时间 ${BUILD_TIME}，$goos/${ARCH}）

启动：$start
访问：http://服务器地址:端口/ （端口见 config.yaml 的 port）

目录说明：
  config.yaml  配置文件，含数据库、Redis 等真实连接信息和密钥，请妥善保管
  db/core.db   SQLite 核心数据库（用户、菜单、权限等），升级前请先备份
  data/        ip2region 离线库、知识库文件
  logs/        运行日志，按天分目录

程序会以自身所在目录为工作目录，从其他目录启动也能找到上述文件。
config.yaml 中的 Redis、MySQL、TDengine、Milvus、Elasticsearch 等地址须能从本机访问。
EOF
	[ "$goos" = windows ] && sed -i.bak 's/$/\r/' "$pkg/README.txt" && rm -f "$pkg/README.txt.bak"
	return 0
}

SUMMARY=""
for goos in $PLATFORMS; do
	name="wike-$goos-$ARCH"
	pkg="$OUT_DIR/$name"
	bin="$APP_NAME"
	[ "$goos" = windows ] && bin="$APP_NAME.exe"

	info "编译 $goos/$ARCH"
	rm -rf "$pkg"
	mkdir -p "$pkg"
	(cd "$SERVER_DIR" && CGO_ENABLED=0 GOOS="$goos" GOARCH="$ARCH" go build -trimpath \
		-ldflags "-s -w -X main.buildVersion=$VERSION -X main.buildTime=$BUILD_TIME" \
		-o "$pkg/$bin" .) || die "$goos/$ARCH 编译失败，请查看上面的错误信息"

	info "组装 $name"
	[ -f "$SERVER_DIR/config.yaml" ] || die "未找到 server/config.yaml"
	cp "$SERVER_DIR/config.yaml" "$pkg/config.yaml"
	copy_db "$pkg"
	copy_data "$pkg"
	copy_logs "$pkg"
	if [ "$goos" = windows ]; then
		write_windows_scripts "$pkg"
	else
		write_linux_scripts "$pkg"
	fi
	write_readme "$pkg" "$goos"
	find "$pkg" -name .DS_Store -delete

	archive=""
	if [ "$ARCHIVE" = 1 ]; then
		if [ "$goos" = windows ]; then
			if command -v zip >/dev/null 2>&1; then
				archive="$OUT_DIR/$name.zip"
				rm -f "$archive"
				(cd "$OUT_DIR" && zip -qr -X "$archive" "$name")
			else
				warn "未找到 zip，跳过 windows 压缩包"
			fi
		else
			archive="$OUT_DIR/$name.tar.gz"
			COPYFILE_DISABLE=1 tar -czf "$archive" -C "$OUT_DIR" "$name"
		fi
	fi

	SUMMARY="$SUMMARY
[$goos/$ARCH]
  目录：${pkg}（$(du -sh "$pkg" | awk '{print $1}')）
  程序：${bin}（$(du -h "$pkg/$bin" | awk '{print $1}')）"
	[ -d "$pkg/data/knowledge" ] && SUMMARY="$SUMMARY
  知识库：data/knowledge（$(du -sh "$pkg/data/knowledge" | awk '{print $1}')）"
	[ -n "$archive" ] && SUMMARY="$SUMMARY
  压缩包：${archive}（$(du -h "$archive" | awk '{print $1}')）"
done

echo
info "打包完成，版本 $VERSION"
echo "$SUMMARY"
echo
warn "产物中的 config.yaml 和 db/core.db 含真实凭据和业务数据，请勿公开分发"
