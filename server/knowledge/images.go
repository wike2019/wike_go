package knowledge

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"syscall"
	"time"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

const (
	minImageSide  = 64   // 宽或高小于此值的图片视为图标、徽章，不识别
	minImageBytes = 1024 // 小于此大小的图片不识别
	remoteTimeout = 15 * time.Second
)

var imageMimeExt = map[string]string{
	"image/png":  ".png",
	"image/jpeg": ".jpg",
	"image/gif":  ".gif",
	"image/webp": ".webp",
	"image/bmp":  ".bmp",
}

// imageData 为读取并校验过的图片
type imageData struct {
	Data   []byte
	Mime   string
	Width  int
	Height int
	Hash   string
}

var errImageTooSmall = errors.New("图片过小，视为图标，不做识别")

// checkImage 按文件头判断格式，拒绝 SVG 等非位图，读取尺寸
func checkImage(data []byte) (imageData, error) {
	mime := http.DetectContentType(data)
	if _, ok := imageMimeExt[mime]; !ok {
		if bytes.Contains(data[:min(len(data), 512)], []byte("<svg")) {
			return imageData{}, errors.New("不支持 SVG 图片")
		}
		return imageData{}, errors.New("不是支持的图片格式（支持 png、jpg、gif、webp、bmp）")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return imageData{}, errors.New("图片已损坏，无法读取")
	}
	img := imageData{Data: data, Mime: mime, Width: cfg.Width, Height: cfg.Height, Hash: sha256Hex(data)}
	if cfg.Width < minImageSide || cfg.Height < minImageSide || len(data) < minImageBytes {
		return img, errImageTooSmall
	}
	return img, nil
}

var windowsAbsPath = regexp.MustCompile(`^[A-Za-z]:[\\/]`)

// imageSource 为一处图片引用的来源类型
type imageSource int

const (
	sourceRelative imageSource = iota
	sourceDataURI
	sourceRemote
	sourceLocalAbs
)

func classifyImage(dest string) imageSource {
	lower := strings.ToLower(dest)
	switch {
	case strings.HasPrefix(lower, "data:"):
		return sourceDataURI
	case strings.HasPrefix(lower, "http://"), strings.HasPrefix(lower, "https://"), strings.HasPrefix(lower, "//"):
		return sourceRemote
	case strings.HasPrefix(lower, "file:"), strings.HasPrefix(dest, "/"), strings.HasPrefix(dest, "\\"), windowsAbsPath.MatchString(dest):
		return sourceLocalAbs
	}
	return sourceRelative
}

// decodeDataURI 解析 data:image/png;base64,... 形式的内联图片
func decodeDataURI(dest string, max int64) ([]byte, error) {
	comma := strings.IndexByte(dest, ',')
	if comma < 0 || !strings.Contains(strings.ToLower(dest[:comma]), ";base64") {
		return nil, errors.New("内联图片需为 base64 编码")
	}
	payload := strings.Map(func(r rune) rune {
		if r == ' ' || r == '\n' || r == '\r' || r == '\t' {
			return -1
		}
		return r
	}, dest[comma+1:])
	if int64(base64.StdEncoding.DecodedLen(len(payload))) > max+3 {
		return nil, fmt.Errorf("图片超过%dMB", max>>20)
	}
	data, err := base64.StdEncoding.DecodeString(payload)
	if err != nil {
		data, err = base64.RawStdEncoding.DecodeString(strings.TrimRight(payload, "="))
	}
	if err != nil {
		return nil, errors.New("内联图片的 base64 内容无效")
	}
	return data, nil
}

// resolveZipImage 在 zip 中查找相对于 md 所在目录的图片；找不到时若全包只有一个同名文件则使用它
func resolveZipImage(files map[string][]byte, docPath, dest string) ([]byte, string, error) {
	p := dest
	if i := strings.IndexAny(p, "?#"); i >= 0 {
		p = p[:i]
	}
	if unescaped, err := url.PathUnescape(p); err == nil {
		p = unescaped
	}
	p = strings.ReplaceAll(p, "\\", "/")
	full := path.Clean(path.Join(path.Dir(docPath), p))
	if full == ".." || strings.HasPrefix(full, "../") {
		return nil, "", errors.New("图片路径跳出了压缩包根目录")
	}
	if data, ok := files[full]; ok {
		return data, full, nil
	}
	for name, data := range files {
		if strings.EqualFold(name, full) {
			return data, name, nil
		}
	}
	base := path.Base(full)
	var match string
	count := 0
	for name := range files {
		if strings.EqualFold(path.Base(name), base) && imageExts[strings.ToLower(path.Ext(name))] {
			match = name
			count++
		}
	}
	if count == 1 {
		return files[match], match, nil
	}
	return nil, "", fmt.Errorf("压缩包中找不到图片 %s", full)
}

// remoteClient 下载网络图片：不走代理，拒绝连接内网、回环等地址，防止借上传探测内网
var remoteClient = &http.Client{
	Timeout: remoteTimeout,
	Transport: &http.Transport{
		Proxy: nil,
		DialContext: (&net.Dialer{
			Timeout: 5 * time.Second,
			Control: func(network, address string, _ syscall.RawConn) error {
				host, _, err := net.SplitHostPort(address)
				if err != nil {
					return err
				}
				ip := net.ParseIP(host)
				if ip == nil || !publicIP(ip) {
					return fmt.Errorf("不允许访问内网地址 %s", host)
				}
				return nil
			},
		}).DialContext,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
		MaxIdleConnsPerHost:   2,
	},
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 {
			return errors.New("重定向次数过多")
		}
		if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
			return errors.New("只允许 http 和 https")
		}
		return nil
	},
}

func publicIP(ip net.IP) bool {
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() || ip.IsInterfaceLocalMulticast() {
		return false
	}
	// 100.64.0.0/10 为运营商级 NAT，云厂商的元数据服务也常在其中
	if v4 := ip.To4(); v4 != nil && v4[0] == 100 && v4[1]&0xC0 == 64 {
		return false
	}
	return true
}

// fetchRemoteImage 下载网络图片，最多读取 max 字节
func fetchRemoteImage(ctx context.Context, dest string, max int64) ([]byte, error) {
	if strings.HasPrefix(dest, "//") {
		dest = "https:" + dest
	}
	u, err := url.Parse(dest)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, errors.New("图片地址无效")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, errors.New("图片地址无效")
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (compatible; wike-kb/1.0)")
	req.Header.Set("Accept", "image/*")
	resp, err := remoteClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("下载图片失败：%v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("下载图片失败：HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > max {
		return nil, fmt.Errorf("图片超过%dMB", max>>20)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, fmt.Errorf("下载图片失败：%v", err)
	}
	if int64(len(data)) > max {
		return nil, fmt.Errorf("图片超过%dMB", max>>20)
	}
	return data, nil
}

// visionPrompt 为识别图片的提示词，带上文档标题、章节和图片前后的文字帮助模型理解
func visionPrompt(docTitle, titlePath, alt, context string) string {
	var b strings.Builder
	b.WriteString("你在为知识库整理文档中的图片，整理结果会用于检索和问答。请用简体中文描述这张图片。\n")
	b.WriteString("输出格式：第一行是不超过30个字的概括；空一行后写详细描述，包括图中的全部文字、表格数据、流程步骤、界面元素或数据趋势。\n")
	b.WriteString("如果图片只是 Logo、图标、分隔线等装饰，没有信息量，只输出：无意义图片\n")
	b.WriteString("不要编造图中没有的内容。\n")
	if docTitle != "" {
		fmt.Fprintf(&b, "\n文档标题：%s", oneLine(docTitle))
	}
	if titlePath != "" {
		fmt.Fprintf(&b, "\n所在章节：%s", oneLine(titlePath))
	}
	if alt != "" {
		fmt.Fprintf(&b, "\n图片说明：%s", oneLine(alt))
	}
	if context = strings.TrimSpace(context); context != "" {
		fmt.Fprintf(&b, "\n图片附近的文字：%s", truncate(oneLine(context), 300))
	}
	return b.String()
}

const decorativeImage = "无意义图片"

// parseVisionReply 拆出概括和详细描述；decorative 为模型判断图片没有信息量
func parseVisionReply(reply string) (summary, description string, decorative bool) {
	reply = strings.TrimSpace(reply)
	if strings.HasPrefix(reply, decorativeImage) && runeLen(reply) < 20 {
		return "", "", true
	}
	first, rest, _ := strings.Cut(reply, "\n")
	first = strings.Trim(strings.TrimSpace(first), "#*：: ")
	first = strings.TrimPrefix(first, "概括")
	first = strings.Trim(first, "：: ")
	rest = strings.TrimSpace(rest)
	if rest == "" {
		rest = reply
	}
	return truncate(oneLine(first), 60), rest, false
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
