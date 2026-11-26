package kernel

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

// SPA 让服务直接提供前端单页应用，fsys 的根目录须包含 index.html；fsys 为 nil 时不生效。
// 前端请求不经过 gin 的全局中间件（鉴权、访问日志等），/api 下的请求仍全部交给 gin
func (this *GCore) SPA(fsys fs.FS) *GCore {
	this.spa = fsys
	return this
}

// SPAHandler 处理 /api 之外的 GET、HEAD 请求：存在的文件直接返回，assets 下带哈希的文件长期缓存；
// 没有扩展名的未知路径返回 index.html，index.html 每次都向服务端确认。其余请求交给 api
func SPAHandler(api http.Handler, fsys fs.FS) http.Handler {
	if fsys == nil {
		return api
	}
	index, err := fs.ReadFile(fsys, "index.html")
	if err != nil {
		return api
	}
	sum := sha256.Sum256(index)
	indexETag := `"` + hex.EncodeToString(sum[:8]) + `"`

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if p == "/api" || strings.HasPrefix(p, "/api/") || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
			api.ServeHTTP(w, r)
			return
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		name := strings.TrimPrefix(path.Clean("/"+p), "/")
		if name != "" && name != "index.html" {
			if info, err := fs.Stat(fsys, name); err == nil && !info.IsDir() {
				if strings.HasPrefix(name, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					w.Header().Set("Cache-Control", "no-cache")
				}
				http.ServeFileFS(w, r, fsys, name)
				return
			}
			// 旧版本的资源文件不能用 index.html 顶替，否则浏览器会按 JS/CSS 解析 HTML
			if path.Ext(name) != "" {
				http.NotFound(w, r)
				return
			}
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-cache")
		w.Header().Set("ETag", indexETag)
		http.ServeContent(w, r, "index.html", time.Time{}, bytes.NewReader(index))
	})
}
