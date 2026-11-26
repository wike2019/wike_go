package mailer

import (
	"bytes"
	"regexp"
	"strings"

	"github.com/microcosm-cc/bluemonday"
	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	gmhtml "github.com/yuin/goldmark/renderer/html"
	"golang.org/x/net/html"
	"golang.org/x/net/html/atom"
)

// 邮件客户端大多忽略 <style>，Markdown 渲染结果的样式全部写在行内
const markdownBodyStyle = `font-family:-apple-system,BlinkMacSystemFont,"Segoe UI","PingFang SC","Microsoft YaHei",Arial,sans-serif;` +
	`font-size:14px;line-height:1.7;color:#1f2329;word-wrap:break-word`

var markdownStyles = map[atom.Atom]string{
	atom.H1:         "font-size:24px;line-height:1.4;font-weight:600;margin:20px 0 12px",
	atom.H2:         "font-size:20px;line-height:1.4;font-weight:600;margin:18px 0 10px",
	atom.H3:         "font-size:17px;line-height:1.4;font-weight:600;margin:16px 0 8px",
	atom.H4:         "font-size:15px;line-height:1.4;font-weight:600;margin:14px 0 8px",
	atom.H5:         "font-size:14px;line-height:1.4;font-weight:600;margin:12px 0 8px",
	atom.H6:         "font-size:13px;line-height:1.4;font-weight:600;margin:12px 0 8px;color:#57606a",
	atom.P:          "margin:0 0 12px",
	atom.A:          "color:#1677ff;text-decoration:underline",
	atom.Blockquote: "margin:0 0 12px;padding:4px 12px;border-left:4px solid #d0d7de;color:#57606a",
	atom.Code:       `font-family:Menlo,Consolas,"Courier New",monospace;font-size:13px;background-color:#f3f4f6;padding:2px 4px;border-radius:3px`,
	atom.Pre:        "background-color:#f6f8fa;padding:12px;border-radius:6px;overflow:auto;margin:0 0 12px;line-height:1.5",
	atom.Table:      "border-collapse:collapse;margin:0 0 12px",
	atom.Th:         "border:1px solid #d0d7de;padding:6px 12px;background-color:#f6f8fa;text-align:left;font-weight:600",
	atom.Td:         "border:1px solid #d0d7de;padding:6px 12px",
	atom.Img:        "max-width:100%;height:auto",
	atom.Hr:         "border:none;border-top:1px solid #e5e6eb;margin:16px 0",
	atom.Ul:         "margin:0 0 12px;padding-left:24px",
	atom.Ol:         "margin:0 0 12px;padding-left:24px",
	atom.Li:         "margin:4px 0",
}

// 不开启 WithUnsafe，Markdown 中的原始 HTML 会被省略，与前端 markdown-it 的 html:false 一致
var markdownRenderer = goldmark.New(
	goldmark.WithExtensions(extension.GFM),
	goldmark.WithRendererOptions(gmhtml.WithHardWraps()),
)

var sanitizer = newSanitizer()

func newSanitizer() *bluemonday.Policy {
	p := bluemonday.UGCPolicy()
	p.AllowURLSchemes("http", "https", "mailto")
	p.AllowDataURIImages()
	p.AddTargetBlankToFullyQualifiedLinks(true)
	p.AllowElements("center", "font", "span", "div", "u", "s", "small", "big", "caption")
	p.AllowAttrs("color", "face", "size").OnElements("font")
	p.AllowAttrs("align").Matching(regexp.MustCompile(`(?i)^(left|right|center|justify)$`)).Globally()
	p.AllowAttrs("valign").Matching(regexp.MustCompile(`(?i)^(top|middle|bottom|baseline)$`)).OnElements("td", "th", "tr", "tbody", "thead", "tfoot")
	p.AllowAttrs("width", "height").Matching(regexp.MustCompile(`^\d{1,4}%?$`)).OnElements("table", "td", "th", "img", "col")
	p.AllowAttrs("bgcolor").Matching(regexp.MustCompile(`^#?[0-9a-zA-Z]{1,20}$`)).OnElements("table", "tr", "td", "th", "body", "div")
	p.AllowAttrs("border", "cellpadding", "cellspacing").Matching(regexp.MustCompile(`^\d{1,2}$`)).OnElements("table")
	p.AllowStyles(
		"color", "background-color", "font-size", "font-family", "font-weight", "font-style", "font-variant",
		"text-align", "text-decoration", "text-indent", "text-transform", "line-height", "letter-spacing", "word-spacing",
		"white-space", "word-wrap", "word-break", "vertical-align", "list-style-type", "list-style-position",
		"margin", "margin-top", "margin-right", "margin-bottom", "margin-left",
		"padding", "padding-top", "padding-right", "padding-bottom", "padding-left",
		"border", "border-top", "border-right", "border-bottom", "border-left", "border-color", "border-style", "border-width",
		"border-collapse", "border-spacing", "border-radius",
		"width", "height", "max-width", "min-width", "max-height", "min-height", "display", "overflow", "table-layout", "opacity",
	).Globally()
	return p
}

// SanitizeHTML 去掉脚本、事件属性、javascript: 等危险链接和不在白名单内的样式，保留邮件常用的行内样式和表格属性
func SanitizeHTML(src string) string {
	return sanitizer.Sanitize(src)
}

// RenderMarkdown 把 Markdown 渲染为带行内样式的 HTML 片段，结果已清理，可直接作为邮件正文
func RenderMarkdown(src string) string {
	var buf bytes.Buffer
	if err := markdownRenderer.Convert([]byte(src), &buf); err != nil {
		return "<p>" + html.EscapeString(src) + "</p>"
	}
	body := inlineStyles(SanitizeHTML(buf.String()))
	return `<div style="` + html.EscapeString(markdownBodyStyle) + `">` + body + `</div>`
}

// inlineStyles 为片段中的元素补上默认样式；pre 中的 code 去掉底色，避免与代码块叠加
func inlineStyles(fragment string) string {
	ctx := &html.Node{Type: html.ElementNode, Data: "div", DataAtom: atom.Div}
	nodes, err := html.ParseFragment(strings.NewReader(fragment), ctx)
	if err != nil {
		return fragment
	}
	var walk func(n *html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			style, ok := markdownStyles[n.DataAtom]
			if n.DataAtom == atom.Code && n.Parent != nil && n.Parent.DataAtom == atom.Pre {
				style, ok = `font-family:Menlo,Consolas,"Courier New",monospace;font-size:13px`, true
			}
			if ok {
				setStyle(n, style)
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	var buf bytes.Buffer
	for _, n := range nodes {
		walk(n)
		_ = html.Render(&buf, n)
	}
	return buf.String()
}

func setStyle(n *html.Node, style string) {
	for i, a := range n.Attr {
		if a.Key == "style" {
			n.Attr[i].Val = style + ";" + a.Val
			return
		}
	}
	n.Attr = append(n.Attr, html.Attribute{Key: "style", Val: style})
}

// Document 把正文片段包装为完整的 HTML 文档
func Document(body string) string {
	return `<!DOCTYPE html><html><head><meta charset="utf-8"><meta name="viewport" content="width=device-width, initial-scale=1"></head>` +
		`<body style="margin:0;padding:16px;background-color:#ffffff">` + body + `</body></html>`
}

var blockElements = map[atom.Atom]bool{
	atom.P: true, atom.Div: true, atom.H1: true, atom.H2: true, atom.H3: true, atom.H4: true, atom.H5: true, atom.H6: true,
	atom.Ul: true, atom.Ol: true, atom.Li: true, atom.Table: true, atom.Tr: true, atom.Blockquote: true, atom.Pre: true,
	atom.Hr: true, atom.Section: true, atom.Article: true, atom.Header: true, atom.Footer: true, atom.Center: true,
}

var blankLines = regexp.MustCompile(`\n{3,}`)

// HTMLToText 把 HTML 转为纯文本备选内容：块级元素换行，列表项加「- 」，链接在文字后附上地址
func HTMLToText(src string) string {
	doc, err := html.Parse(strings.NewReader(src))
	if err != nil {
		return ""
	}
	var b strings.Builder
	newline := func() {
		if s := b.String(); s != "" && !strings.HasSuffix(s, "\n") {
			b.WriteByte('\n')
		}
	}
	space := func() {
		if s := b.String(); s != "" && !strings.HasSuffix(s, "\n") && !strings.HasSuffix(s, " ") && !strings.HasSuffix(s, "\t") {
			b.WriteByte(' ')
		}
	}
	var walk func(n *html.Node, pre bool)
	walk = func(n *html.Node, pre bool) {
		switch n.Type {
		case html.TextNode:
			if pre {
				b.WriteString(n.Data)
				return
			}
			if n.Data == "" {
				return
			}
			if unicodeSpace(n.Data[0]) {
				space()
			}
			b.WriteString(strings.Join(strings.Fields(n.Data), " "))
			if unicodeSpace(n.Data[len(n.Data)-1]) {
				space()
			}
			return
		case html.ElementNode:
			switch n.DataAtom {
			case atom.Script, atom.Style, atom.Head, atom.Title:
				return
			case atom.Br:
				b.WriteByte('\n')
				return
			case atom.Hr:
				newline()
				b.WriteString("----------\n")
				return
			case atom.Img:
				if alt := attr(n, "alt"); alt != "" {
					b.WriteString("[" + alt + "]")
				}
				return
			case atom.Td, atom.Th:
				if n.PrevSibling != nil {
					b.WriteString("\t")
				}
			}
			if blockElements[n.DataAtom] {
				newline()
			}
			if n.DataAtom == atom.Li {
				b.WriteString("- ")
			}
			start := b.Len()
			for c := n.FirstChild; c != nil; c = c.NextSibling {
				walk(c, pre || n.DataAtom == atom.Pre)
			}
			if n.DataAtom == atom.A {
				href := attr(n, "href")
				if (strings.HasPrefix(href, "http://") || strings.HasPrefix(href, "https://")) && strings.TrimSpace(b.String()[start:]) != href {
					b.WriteString(" (" + href + ")")
				}
			}
			if blockElements[n.DataAtom] {
				newline()
				switch {
				case n.DataAtom == atom.P, isHeading(n.DataAtom), n.DataAtom == atom.Table, n.DataAtom == atom.Pre, n.DataAtom == atom.Blockquote,
					(n.DataAtom == atom.Ul || n.DataAtom == atom.Ol) && (n.Parent == nil || n.Parent.DataAtom != atom.Li):
					b.WriteByte('\n')
				}
			}
			return
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c, pre)
		}
	}
	walk(doc, false)
	lines := strings.Split(b.String(), "\n")
	for i, l := range lines {
		lines[i] = strings.TrimRight(l, " \t")
	}
	return strings.TrimSpace(blankLines.ReplaceAllString(strings.Join(lines, "\n"), "\n\n"))
}

func isHeading(a atom.Atom) bool {
	switch a {
	case atom.H1, atom.H2, atom.H3, atom.H4, atom.H5, atom.H6:
		return true
	}
	return false
}

func unicodeSpace(c byte) bool {
	return c == ' ' || c == '\n' || c == '\t' || c == '\r' || c == '\f'
}

func attr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}
