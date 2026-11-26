package knowledge

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/unicode/norm"
)

var mdExts = map[string]bool{".md": true, ".markdown": true}

var imageExts = map[string]bool{".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".svg": true, ".bmp": true}

// archive 为解压后的 zip：Docs 为 md 文件路径（已排序），Files 包含 md 和图片的内容
type archive struct {
	Docs     []string
	Files    map[string][]byte
	Warnings []string
}

// extractZip 解压 zip，限制条目数、单个文件和总大小，拒绝跳出根目录的路径，只保留 md 和图片
func extractZip(f *os.File, size int64, c Config) (*archive, error) {
	zr, err := zip.NewReader(f, size)
	if err != nil {
		return nil, errors.New("文件不是有效的 zip 压缩包")
	}
	if len(zr.File) > c.MaxZipEntries {
		return nil, fmt.Errorf("压缩包内的文件数超过%d个", c.MaxZipEntries)
	}
	a := &archive{Files: map[string][]byte{}}
	var total int64
	skipped := 0
	for _, zf := range zr.File {
		name := zipEntryName(zf)
		if zf.FileInfo().IsDir() || zf.Mode()&os.ModeSymlink != 0 || ignoredZipEntry(name) {
			continue
		}
		clean, ok := cleanZipPath(name)
		if !ok {
			return nil, fmt.Errorf("压缩包内的路径不合法：%s", name)
		}
		ext := strings.ToLower(path.Ext(clean))
		limit := c.MaxImageBytes
		switch {
		case mdExts[ext]:
			limit = c.MaxMDBytes
		case imageExts[ext]:
		default:
			skipped++
			continue
		}
		if _, dup := a.Files[clean]; dup {
			return nil, fmt.Errorf("压缩包内有重复的路径：%s", clean)
		}
		rc, err := zf.Open()
		if err != nil {
			return nil, fmt.Errorf("读取压缩包内的 %s 失败：%v", clean, err)
		}
		data, err := io.ReadAll(io.LimitReader(rc, limit+1))
		rc.Close()
		if err != nil {
			return nil, fmt.Errorf("读取压缩包内的 %s 失败：%v", clean, err)
		}
		if int64(len(data)) > limit {
			if mdExts[ext] {
				return nil, fmt.Errorf("%s 超过%dMB", clean, limit>>20)
			}
			a.Warnings = append(a.Warnings, fmt.Sprintf("图片 %s 超过%dMB，已忽略", clean, limit>>20))
			continue
		}
		total += int64(len(data))
		if total > c.MaxUnzipBytes {
			return nil, fmt.Errorf("压缩包解压后超过%dMB", c.MaxUnzipBytes>>20)
		}
		a.Files[clean] = data
		if mdExts[ext] {
			a.Docs = append(a.Docs, clean)
		}
	}
	if skipped > 0 {
		a.Warnings = append(a.Warnings, fmt.Sprintf("压缩包内有%d个非 md、非图片的文件，已忽略", skipped))
	}
	if len(a.Docs) == 0 {
		return nil, errors.New("压缩包内没有 md 文件")
	}
	sort.Strings(a.Docs)
	return a, nil
}

// zipEntryName 处理 Windows 下以 GBK 编码文件名打包的 zip
func zipEntryName(zf *zip.File) string {
	name := zf.Name
	if zf.NonUTF8 || !utf8.ValidString(name) {
		if decoded, err := simplifiedchinese.GBK.NewDecoder().String(name); err == nil {
			name = decoded
		}
	}
	return strings.ReplaceAll(name, "\\", "/")
}

func ignoredZipEntry(name string) bool {
	base := path.Base(name)
	return strings.HasPrefix(name, "__MACOSX/") || strings.Contains(name, "/__MACOSX/") ||
		base == ".DS_Store" || strings.HasPrefix(base, "._") || base == "Thumbs.db"
}

// cleanZipPath 规范化为相对路径，拒绝绝对路径和 ..
func cleanZipPath(name string) (string, bool) {
	name = norm.NFC.String(strings.TrimSpace(name))
	if name == "" || strings.HasPrefix(name, "/") || (len(name) > 1 && name[1] == ':') {
		return "", false
	}
	clean := path.Clean(name)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return "", false
	}
	return clean, true
}

// docKey 为文档在知识库内的唯一标识：规范化的相对路径，不区分大小写
func docKey(p string) string {
	p = norm.NFC.String(strings.TrimSpace(strings.ReplaceAll(p, "\\", "/")))
	parts := strings.Split(p, "/")
	out := parts[:0]
	for _, part := range parts {
		if part = strings.TrimSpace(part); part != "" && part != "." {
			out = append(out, part)
		}
	}
	return strings.ToLower(strings.Join(out, "/"))
}

// normalizeText 校验 UTF-8，去掉 BOM，统一换行为 LF
func normalizeText(data []byte) (string, error) {
	data = bytes.TrimPrefix(data, []byte("\xEF\xBB\xBF"))
	if !utf8.Valid(data) {
		return "", errors.New("文件不是 UTF-8 编码，请转换编码后重新上传")
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return "", errors.New("文件包含二进制内容，不是文本文件")
	}
	s := strings.ReplaceAll(string(data), "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n"), nil
}
