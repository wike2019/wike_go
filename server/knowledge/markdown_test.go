package knowledge

import (
	"archive/zip"
	"bytes"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wike2019/server/model"
)

func TestParseMarkdownImages(t *testing.T) {
	body := strings.Join([]string{
		"# 安装指南",
		"",
		"普通图片 ![架构图](img/arch.png \"标题\") 和引用式 ![流程][flow]。",
		"",
		"[![徽章](badge.png)](https://example.com)",
		"",
		"<img src=\"html.png\" alt=\"HTML 图\">",
		"",
		"```",
		"![代码里的](code.png)",
		"```",
		"",
		"行内代码 `![不是图片](x.png)` 不算。",
		"",
		"[flow]: img/flow.png",
	}, "\n")
	p := parseMarkdown(body)
	if p.H1 != "安装指南" {
		t.Fatalf("H1 = %q", p.H1)
	}
	var dests []string
	for _, img := range p.Images {
		dests = append(dests, img.Dest)
	}
	want := []string{"img/arch.png", "img/flow.png", "badge.png", "html.png"}
	if strings.Join(dests, ",") != strings.Join(want, ",") {
		t.Fatalf("images = %v, want %v", dests, want)
	}
	if p.Images[0].Alt != "架构图" || p.Images[0].Line != 3 || p.Images[3].Alt != "HTML 图" {
		t.Fatalf("image detail = %+v", p.Images)
	}
}

func TestChunkBlocksByHeading(t *testing.T) {
	body := "# 产品手册\n\n简介段落。\n\n## 安装\n\n第一步安装。\n\n### 依赖\n\n需要 Go。\n\n## 使用\n\n" +
		strings.Repeat("这是一句很长的使用说明。", 60) + "\n\n| 参数 | 说明 |\n| --- | --- |\n| a | b |\n"
	p := parseMarkdown(body)
	chunks := chunkBlocks(p.Blocks, model.KbChunkOptions{MaxChars: 300, Overlap: 50, SplitLevel: 2})
	if len(chunks) < 4 {
		t.Fatalf("chunks = %d: %+v", len(chunks), chunks)
	}
	if chunks[0].TitlePath != "产品手册" || !strings.Contains(chunks[0].Content, "简介段落") {
		t.Fatalf("first chunk = %+v", chunks[0])
	}
	if chunks[1].TitlePath != "产品手册 > 安装" || !strings.Contains(chunks[1].Content, "需要 Go") {
		t.Fatalf("三级标题应并入二级章节: %+v", chunks[1])
	}
	last := chunks[len(chunks)-1]
	if last.TitlePath != "产品手册 > 使用" || !strings.Contains(last.Content, "| a | b |") {
		t.Fatalf("last chunk = %+v", last)
	}
	for _, c := range chunks {
		if c.CharCount > 300+50+10 {
			t.Fatalf("chunk too long: %d", c.CharCount)
		}
		if c.LineStart <= 0 || c.LineEnd < c.LineStart {
			t.Fatalf("bad lines: %+v", c)
		}
	}
	if !strings.HasPrefix(chunks[2].Content, "## 使用\n\n这是") {
		t.Fatalf("标题不应单独成片: %+v", chunks[2])
	}
	// 同一章节的后续切片带上重叠
	if chunks[3].TitlePath != "产品手册 > 使用" {
		t.Fatalf("overlap chunk = %+v", chunks[3])
	}
	tail := tailRunes(strings.TrimPrefix(chunks[2].Content, "## 使用\n\n"), 50)
	if tail == "" || !strings.HasPrefix(chunks[3].Content, tail) {
		t.Fatalf("chunk 3 should start with overlap %q: %q", tail, chunks[3].Content[:60])
	}
}

func TestFrontMatterAndMetadata(t *testing.T) {
	text := "---\ntitle: 退款政策\ndescription: 说明退款规则\ntags: [财务, 退款, 财务]\ncategory: 制度\nversion: v2\ndate: 2026-01-05\nowner_dept: 财务部\nbad key: x\n---\n# 标题\n正文"
	raw, body, _ := splitFrontMatter(text)
	if body != "# 标题\n正文" {
		t.Fatalf("body = %q", body)
	}
	meta, warnings, err := parseFrontMatter(raw)
	if err != nil {
		t.Fatal(err)
	}
	errs := NormalizeMetadata(&meta)
	if len(errs) != 0 {
		t.Fatalf("errs = %v", errs)
	}
	if meta.Title != "退款政策" || meta.Summary != "说明退款规则" || meta.AppliesTo != "v2" || meta.EffectiveDate != "2026-01-05" ||
		meta.Category != "制度" || strings.Join(meta.Tags, ",") != "财务,退款" || meta.Custom["owner_dept"] != "财务部" {
		t.Fatalf("meta = %+v", meta)
	}
	if len(warnings) != 1 || !strings.Contains(warnings[0], "bad key") {
		t.Fatalf("warnings = %v", warnings)
	}

	bad := model.KbMetadata{SourceURL: "javascript:alert(1)", EffectiveDate: "2026/01/01", Title: "a\nb"}
	errs = NormalizeMetadata(&bad)
	if errs["sourceUrl"] == "" || errs["effectiveDate"] == "" || bad.Title != "a b" {
		t.Fatalf("bad meta errs = %v, %+v", errs, bad)
	}
	if metaHash(model.KbMetadata{Title: "x"}) != metaHash(model.KbMetadata{Title: "x", Tags: []string{}}) {
		t.Fatal("metaHash should ignore nil vs empty tags")
	}
}

func TestDocKeyAndText(t *testing.T) {
	if docKey(" Docs\\Guide/ 安装.MD ") != "docs/guide/安装.md" {
		t.Fatalf("docKey = %q", docKey(" Docs\\Guide/ 安装.MD "))
	}
	if _, ok := cleanZipPath("../etc/passwd"); ok {
		t.Fatal("path traversal accepted")
	}
	if _, ok := cleanZipPath("/abs.md"); ok {
		t.Fatal("absolute path accepted")
	}
	if s, err := normalizeText([]byte("\xEF\xBB\xBFa\r\nb")); err != nil || s != "a\nb" {
		t.Fatalf("normalizeText = %q, %v", s, err)
	}
	if _, err := normalizeText([]byte{0xff, 0xfe}); err == nil {
		t.Fatal("invalid utf-8 accepted")
	}
}

func TestExtractZipLimits(t *testing.T) {
	dir := t.TempDir()
	build := func(files map[string]string) *os.File {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for name, content := range files {
			w, _ := zw.Create(name)
			w.Write([]byte(content))
		}
		zw.Close()
		path := filepath.Join(dir, "x.zip")
		os.WriteFile(path, buf.Bytes(), 0o644)
		f, _ := os.Open(path)
		t.Cleanup(func() { f.Close() })
		return f
	}
	cfg := Config{}
	cfg.fillDefaults()
	f := build(map[string]string{"a.md": "# A", "img/x.png": "png", "__MACOSX/._a.md": "junk", "notes.txt": "t"})
	st, _ := f.Stat()
	a, err := extractZip(f, st.Size(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Docs) != 1 || a.Docs[0] != "a.md" || len(a.Files) != 2 || len(a.Warnings) != 1 {
		t.Fatalf("archive = %+v", a)
	}
	f = build(map[string]string{"../evil.md": "x"})
	st, _ = f.Stat()
	if _, err := extractZip(f, st.Size(), cfg); err == nil {
		t.Fatal("zip slip accepted")
	}
	cfg.MaxUnzipBytes = 10
	f = build(map[string]string{"a.md": strings.Repeat("x", 100)})
	st, _ = f.Stat()
	if _, err := extractZip(f, st.Size(), cfg); err == nil {
		t.Fatal("unzip limit not enforced")
	}
}

func TestResolveZipImage(t *testing.T) {
	files := map[string][]byte{"docs/a.md": nil, "docs/img/图 1.png": []byte("1"), "assets/only.png": []byte("2")}
	if data, _, err := resolveZipImage(files, "docs/a.md", "img/%E5%9B%BE%201.png"); err != nil || string(data) != "1" {
		t.Fatalf("url-encoded path: %v", err)
	}
	if data, _, err := resolveZipImage(files, "docs/a.md", "../missing/only.png"); err != nil || string(data) != "2" {
		t.Fatalf("unique basename fallback: %v", err)
	}
	if _, _, err := resolveZipImage(files, "docs/a.md", "../../x.png"); err == nil {
		t.Fatal("escape accepted")
	}
	if classifyImage("C:\\pic.png") != sourceLocalAbs || classifyImage("/Users/a.png") != sourceLocalAbs ||
		classifyImage("https://x/a.png") != sourceRemote || classifyImage("data:image/png;base64,AA") != sourceDataURI {
		t.Fatal("classifyImage")
	}
}

func TestPublicIP(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "10.0.0.1", "192.168.3.2", "169.254.169.254", "100.100.100.200", "::1", "fd00::1"} {
		if publicIP(net.ParseIP(ip)) {
			t.Fatalf("%s should be blocked", ip)
		}
	}
	if !publicIP(net.ParseIP("8.8.8.8")) {
		t.Fatal("public ip blocked")
	}
}

func TestSigner(t *testing.T) {
	s := NewSigner("secret", time.Hour)
	url := s.SignURL(7, 3)
	var exp int64
	var sig string
	for _, part := range strings.Split(strings.SplitN(url, "?", 2)[1], "&") {
		k, v, _ := strings.Cut(part, "=")
		switch k {
		case "exp":
			exp = parseInt(v)
		case "sig":
			sig = v
		}
	}
	if !s.Verify(7, 3, exp, sig) || s.Verify(7, 4, exp, sig) || s.Verify(8, 3, exp, sig) {
		t.Fatal("signature check")
	}
	s.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	if s.Verify(7, 3, exp, sig) {
		t.Fatal("expired signature accepted")
	}
}

func parseInt(s string) int64 {
	var n int64
	for _, c := range s {
		n = n*10 + int64(c-'0')
	}
	return n
}

func TestFilterExpressions(t *testing.T) {
	f := Filters{Tags: []string{"财务", `a"b`}, Category: "制度", DateFrom: "2026-01-01", Custom: map[string]string{"dept": "x"}, DocIDs: []uint{3}}
	if err := f.normalize(); err != nil {
		t.Fatal(err)
	}
	expr := f.milvusExpr(9)
	for _, want := range []string{`kb_id == 9`, `array_contains_any(tags, ["财务","a\"b"])`, `category == "制度"`,
		`effective_date >= 20260101`, `custom["dept"] == "x"`, `doc_id in [3]`} {
		if !strings.Contains(expr, want) {
			t.Fatalf("expr %q missing %q", expr, want)
		}
	}
	if len(f.esFilter(9)) != 6 {
		t.Fatalf("es filter = %v", f.esFilter(9))
	}
	bad := Filters{Custom: map[string]string{"a b": "x"}}
	if bad.normalize() == nil {
		t.Fatal("bad custom key accepted")
	}
}

func TestParseVisionReply(t *testing.T) {
	summary, desc, decor := parseVisionReply("概括：系统架构图\n\n图中包含网关、服务和数据库三层。")
	if decor || summary != "系统架构图" || !strings.Contains(desc, "三层") {
		t.Fatalf("got %q %q %v", summary, desc, decor)
	}
	if _, _, decor := parseVisionReply("无意义图片"); !decor {
		t.Fatal("decorative not detected")
	}
}
