package knowledge

import (
	"bytes"
	"fmt"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/extension"
	east "github.com/yuin/goldmark/extension/ast"
	"github.com/yuin/goldmark/text"
	"golang.org/x/net/html"

	"github.com/wike2019/server/model"
)

var markdown = goldmark.New(goldmark.WithExtensions(extension.GFM))

// imageRef 为正文中的一处图片引用，Line 从 1 开始
type imageRef struct {
	Dest string
	Alt  string
	Line int
}

const (
	blockHeading = "heading"
	blockCode    = "code"
	blockTable   = "table"
	blockOther   = "other"
)

// mdBlock 为正文的一个顶层块，Text 中的图片为 imageToken 占位
type mdBlock struct {
	Kind      string
	Level     int
	Title     string
	Text      string
	LineStart int
	LineEnd   int
}

type parsedMarkdown struct {
	H1     string
	Blocks []mdBlock
	Images []imageRef
}

func imageToken(i int) string {
	return "\x00IMG" + strconv.Itoa(i) + "\x00"
}

// parseMarkdown 解析正文（已去掉 front matter），代码块和行内代码中的图片语法不会被当作图片
func parseMarkdown(body string) parsedMarkdown {
	src := []byte(body)
	doc := markdown.Parser().Parse(text.NewReader(src))
	lines := newLineIndex(src)
	p := &mdRenderer{src: src, lines: lines}
	var out parsedMarkdown
	var starts []int
	for n := doc.FirstChild(); n != nil; n = n.NextSibling() {
		if _, ok := n.(*ast.LinkReferenceDefinition); ok {
			continue
		}
		p.curLine = lines.lineOf(blockStart(n, src))
		block := mdBlock{Kind: blockOther, LineStart: p.curLine}
		switch v := n.(type) {
		case *ast.Heading:
			block.Kind, block.Level = blockHeading, v.Level
			block.Title = strings.TrimSpace(p.plain(v))
			block.Text = strings.Repeat("#", v.Level) + " " + strings.TrimSpace(p.inline(v))
			if v.Level == 1 && out.H1 == "" {
				out.H1 = block.Title
			}
		case *ast.FencedCodeBlock, *ast.CodeBlock:
			block.Kind = blockCode
			block.Text = p.block(n)
		case *east.Table:
			block.Kind = blockTable
			block.Text = p.block(n)
		default:
			block.Text = p.block(n)
		}
		block.Text = strings.TrimRight(block.Text, "\n ")
		if strings.TrimSpace(strings.ReplaceAll(block.Text, "\x00", "")) == "" && !strings.Contains(block.Text, "\x00IMG") {
			continue
		}
		out.Blocks = append(out.Blocks, block)
		starts = append(starts, block.LineStart)
	}
	// 块的结束行取下一个块开始前的最后一个非空行
	for i := range out.Blocks {
		end := lines.count()
		if i+1 < len(out.Blocks) {
			end = starts[i+1] - 1
		}
		for end > out.Blocks[i].LineStart && lines.blank(end) {
			end--
		}
		out.Blocks[i].LineEnd = max(end, out.Blocks[i].LineStart)
	}
	out.Images = p.images
	return out
}

// blockStart 返回块在正文中的起始偏移
func blockStart(n ast.Node, src []byte) int {
	if pos := n.Pos(); pos >= 0 {
		return pos
	}
	if n.Type() == ast.TypeBlock && n.Lines().Len() > 0 {
		return n.Lines().At(0).Start
	}
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		if pos := blockStart(c, src); pos >= 0 {
			return pos
		}
	}
	if t, ok := n.(*ast.Text); ok {
		return t.Segment.Start
	}
	return -1
}

type lineIndex struct {
	starts []int
	src    []byte
}

func newLineIndex(src []byte) lineIndex {
	starts := []int{0}
	for i, b := range src {
		if b == '\n' && i+1 < len(src) {
			starts = append(starts, i+1)
		}
	}
	return lineIndex{starts: starts, src: src}
}

func (l lineIndex) count() int { return len(l.starts) }

func (l lineIndex) lineOf(offset int) int {
	if offset < 0 {
		return 1
	}
	return sort.Search(len(l.starts), func(i int) bool { return l.starts[i] > offset })
}

func (l lineIndex) blank(line int) bool {
	if line < 1 || line > len(l.starts) {
		return true
	}
	start := l.starts[line-1]
	end := len(l.src)
	if line < len(l.starts) {
		end = l.starts[line]
	}
	return len(bytes.TrimSpace(l.src[start:end])) == 0
}

type mdRenderer struct {
	src     []byte
	lines   lineIndex
	curLine int
	images  []imageRef
}

func (p *mdRenderer) addImage(dest, alt string, line int) string {
	p.images = append(p.images, imageRef{Dest: strings.TrimSpace(dest), Alt: strings.TrimSpace(alt), Line: line})
	return imageToken(len(p.images) - 1)
}

// block 把块渲染为保留基本结构的纯文本（标题、列表、表格、代码块），交给模型阅读
func (p *mdRenderer) block(n ast.Node) string {
	switch v := n.(type) {
	case *ast.Heading:
		return strings.Repeat("#", v.Level) + " " + strings.TrimSpace(p.inline(v)) + "\n"
	case *ast.Paragraph, *ast.TextBlock:
		return p.inline(n) + "\n"
	case *ast.FencedCodeBlock:
		return "```" + string(v.Language(p.src)) + "\n" + p.rawLines(n) + "```\n"
	case *ast.CodeBlock:
		return "```\n" + p.rawLines(n) + "```\n"
	case *ast.ThematicBreak:
		return "---\n"
	case *ast.HTMLBlock:
		raw := p.rawLines(n)
		if v.HasClosure() {
			raw += string(v.ClosureLine.Value(p.src))
		}
		return p.html(raw, p.lines.lineOf(blockStart(n, p.src))) + "\n"
	case *ast.Blockquote:
		inner := strings.TrimRight(p.children(n), "\n")
		return "> " + strings.ReplaceAll(inner, "\n", "\n> ") + "\n"
	case *ast.List:
		var b strings.Builder
		idx := v.Start
		for item := n.FirstChild(); item != nil; item = item.NextSibling() {
			marker := "- "
			if v.IsOrdered() {
				marker = strconv.Itoa(idx) + ". "
				idx++
			}
			inner := strings.TrimRight(p.children(item), "\n")
			b.WriteString(marker + strings.ReplaceAll(inner, "\n", "\n"+strings.Repeat(" ", len(marker))) + "\n")
		}
		return b.String()
	case *east.Table:
		var b strings.Builder
		for row := n.FirstChild(); row != nil; row = row.NextSibling() {
			cells := []string{}
			for cell := row.FirstChild(); cell != nil; cell = cell.NextSibling() {
				cells = append(cells, strings.ReplaceAll(strings.TrimSpace(p.inline(cell)), "\n", " "))
			}
			b.WriteString("| " + strings.Join(cells, " | ") + " |\n")
			if _, ok := row.(*east.TableHeader); ok {
				b.WriteString("|" + strings.Repeat(" --- |", len(cells)) + "\n")
			}
		}
		return b.String()
	}
	if n.Type() == ast.TypeInline {
		return p.inline(n)
	}
	return p.children(n)
}

func (p *mdRenderer) children(n ast.Node) string {
	var b strings.Builder
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		if c.Type() == ast.TypeBlock {
			if line := p.lines.lineOf(blockStart(c, p.src)); line > 0 {
				p.curLine = line
			}
			b.WriteString(p.block(c))
		} else {
			b.WriteString(p.inlineNode(c))
		}
	}
	return b.String()
}

func (p *mdRenderer) rawLines(n ast.Node) string {
	var b strings.Builder
	lines := n.Lines()
	for i := 0; i < lines.Len(); i++ {
		seg := lines.At(i)
		b.Write(seg.Value(p.src))
	}
	return b.String()
}

func (p *mdRenderer) inline(n ast.Node) string {
	var b strings.Builder
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		b.WriteString(p.inlineNode(c))
	}
	return b.String()
}

func (p *mdRenderer) inlineNode(n ast.Node) string {
	switch v := n.(type) {
	case *ast.Text:
		s := string(v.Segment.Value(p.src))
		if v.SoftLineBreak() || v.HardLineBreak() {
			s += "\n"
		}
		return s
	case *ast.String:
		return string(v.Value)
	case *ast.CodeSpan:
		return "`" + p.plain(v) + "`"
	case *ast.AutoLink:
		return string(v.URL(p.src))
	case *ast.Link:
		label := p.inline(v)
		dest := string(v.Destination)
		if (strings.HasPrefix(dest, "http://") || strings.HasPrefix(dest, "https://")) && strings.TrimSpace(label) != dest {
			return label + "（" + dest + "）"
		}
		return label
	case *ast.Image:
		return p.addImage(string(v.Destination), p.plain(v), p.lineOfInline(v))
	case *ast.RawHTML:
		var b strings.Builder
		for i := 0; i < v.Segments.Len(); i++ {
			seg := v.Segments.At(i)
			b.Write(seg.Value(p.src))
		}
		return p.html(b.String(), p.lineOfInline(v))
	case *east.TaskCheckBox:
		if v.IsChecked {
			return "[x] "
		}
		return "[ ] "
	}
	return p.inline(n)
}

func (p *mdRenderer) lineOfInline(n ast.Node) int {
	if pos := n.Pos(); pos >= 0 {
		return p.lines.lineOf(pos)
	}
	for c := n.FirstChild(); c != nil; c = c.NextSibling() {
		if t, ok := c.(*ast.Text); ok {
			return p.lines.lineOf(t.Segment.Start)
		}
	}
	return p.curLine
}

// plain 只取节点中的文字，用于标题和图片的 alt
func (p *mdRenderer) plain(n ast.Node) string {
	var b strings.Builder
	_ = ast.Walk(n, func(c ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch v := c.(type) {
		case *ast.Text:
			b.Write(v.Segment.Value(p.src))
			if v.SoftLineBreak() {
				b.WriteByte(' ')
			}
		case *ast.String:
			b.Write(v.Value)
		}
		return ast.WalkContinue, nil
	})
	return b.String()
}

// html 提取 HTML 中的 <img> 为图片引用，其余标签去掉只留文字；<br> 和块级标签换行
func (p *mdRenderer) html(raw string, line int) string {
	var b strings.Builder
	z := html.NewTokenizer(strings.NewReader(raw))
	for {
		switch z.Next() {
		case html.ErrorToken:
			return b.String()
		case html.TextToken:
			b.Write(z.Text())
		case html.StartTagToken, html.SelfClosingTagToken:
			name, hasAttr := z.TagName()
			tag := string(name)
			if tag == "img" {
				var src, alt string
				for hasAttr {
					var k, v []byte
					k, v, hasAttr = z.TagAttr()
					switch string(k) {
					case "src":
						src = string(v)
					case "alt":
						alt = string(v)
					}
				}
				if src != "" {
					b.WriteString(p.addImage(src, alt, line))
				}
				continue
			}
			if tag == "br" || tag == "p" || tag == "div" || tag == "li" || tag == "tr" {
				b.WriteByte('\n')
			}
		}
	}
}

// chunkOptions 为切片参数，零值由 normalize 填默认值
func normalizeChunkOptions(o model.KbChunkOptions) model.KbChunkOptions {
	if o.MaxChars < 200 || o.MaxChars > 4000 {
		o.MaxChars = 800
	}
	if o.Overlap < 0 || o.Overlap >= o.MaxChars/2 {
		o.Overlap = min(100, o.MaxChars/4)
	}
	if o.SplitLevel < 1 || o.SplitLevel > 6 {
		o.SplitLevel = 3
	}
	return o
}

type section struct {
	path   []string
	blocks []mdBlock
}

// splitSections 按 SplitLevel 及以上的标题把块分成章节，path 为从一级标题开始的标题路径
func splitSections(blocks []mdBlock, level int) []section {
	var out []section
	var stack []string
	cur := section{}
	for _, b := range blocks {
		if b.Kind == blockHeading && b.Level <= level {
			if len(cur.blocks) > 0 {
				out = append(out, cur)
			}
			for len(stack) >= b.Level {
				stack = stack[:len(stack)-1]
			}
			for len(stack) < b.Level-1 {
				stack = append(stack, "")
			}
			stack = append(stack, b.Title)
			cur = section{path: compactPath(stack)}
		}
		cur.blocks = append(cur.blocks, b)
	}
	if len(cur.blocks) > 0 {
		out = append(out, cur)
	}
	return out
}

func compactPath(stack []string) []string {
	out := make([]string, 0, len(stack))
	for _, s := range stack {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

// chunkBlocks 按章节切片：章节内按块累加到 MaxChars，超长段落按句子拆分，代码块和表格不拆；
// 同一章节的后续切片带上前一切片末尾 Overlap 个字符
func chunkBlocks(blocks []mdBlock, o model.KbChunkOptions) []model.KbDraftChunk {
	o = normalizeChunkOptions(o)
	var out []model.KbDraftChunk
	for _, sec := range splitSections(blocks, o.SplitLevel) {
		if len(sec.blocks) == 1 && sec.blocks[0].Kind == blockHeading {
			continue
		}
		titlePath := strings.Join(sec.path, " > ")
		var pieces []mdBlock
		for _, b := range sec.blocks {
			if runeLen(b.Text) <= o.MaxChars || b.Kind == blockCode || b.Kind == blockTable {
				pieces = append(pieces, b)
				continue
			}
			for _, part := range splitSentences(b.Text, o.MaxChars) {
				nb := b
				nb.Text = part
				pieces = append(pieces, nb)
			}
		}
		var cur []mdBlock
		prevTail := ""
		flush := func() {
			if len(cur) == 0 {
				return
			}
			texts := make([]string, 0, len(cur))
			for _, b := range cur {
				texts = append(texts, b.Text)
			}
			body := strings.Join(texts, "\n\n")
			content := body
			if prevTail != "" {
				content = prevTail + "\n\n" + body
			}
			out = append(out, model.KbDraftChunk{
				ChunkType: model.KbChunkText,
				TitlePath: titlePath,
				Content:   content,
				LineStart: cur[0].LineStart,
				LineEnd:   cur[len(cur)-1].LineEnd,
				CharCount: runeLen(content),
				Oversize:  runeLen(content) > o.MaxChars+o.Overlap,
			})
			prevTail = tailRunes(body, o.Overlap)
			cur = nil
		}
		size := 0
		for _, b := range pieces {
			n := runeLen(b.Text)
			// 只有标题时不单独成片，标题总和后面的内容放在一起
			if len(cur) > 0 && size+n+2 > o.MaxChars && slices.ContainsFunc(cur, func(b mdBlock) bool { return b.Kind != blockHeading }) {
				flush()
				size = 0
			}
			cur = append(cur, b)
			size += n + 2
		}
		flush()
	}
	for i := range out {
		out[i].Seq = i
	}
	return out
}

// splitSentences 在句末标点或换行处把文字拆成不超过 max 个字符的片段，单句过长时硬切
func splitSentences(s string, max int) []string {
	var sentences []string
	start := 0
	runes := []rune(s)
	for i, r := range runes {
		if strings.ContainsRune("。！？；!?;\n", r) || (r == '.' && (i+1 == len(runes) || runes[i+1] == ' ')) {
			sentences = append(sentences, string(runes[start:i+1]))
			start = i + 1
		}
	}
	if start < len(runes) {
		sentences = append(sentences, string(runes[start:]))
	}
	var out []string
	var b strings.Builder
	n := 0
	for _, sent := range sentences {
		rs := []rune(sent)
		for len(rs) > max {
			if n > 0 {
				out = append(out, strings.TrimSpace(b.String()))
				b.Reset()
				n = 0
			}
			out = append(out, string(rs[:max]))
			rs = rs[max:]
		}
		if n+len(rs) > max && n > 0 {
			out = append(out, strings.TrimSpace(b.String()))
			b.Reset()
			n = 0
		}
		b.WriteString(string(rs))
		n += len(rs)
	}
	if strings.TrimSpace(b.String()) != "" {
		out = append(out, strings.TrimSpace(b.String()))
	}
	return out
}

// tailRunes 取末尾约 n 个字符，尽量从句子开头截起
func tailRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	r := []rune(s)
	if len(r) <= n {
		return ""
	}
	tail := r[len(r)-n:]
	for i, c := range tail {
		if i < len(tail)/2 && strings.ContainsRune("。！？；!?;\n", c) {
			return strings.TrimSpace(string(tail[i+1:]))
		}
	}
	return strings.TrimSpace(string(tail))
}

func runeLen(s string) int { return utf8.RuneCountInString(s) }

// replaceImageTokens 把占位替换为图片的文字说明
func replaceImageTokens(s string, labels []string) string {
	if !strings.Contains(s, "\x00IMG") {
		return s
	}
	var b strings.Builder
	for {
		i := strings.Index(s, "\x00IMG")
		if i < 0 {
			b.WriteString(s)
			return b.String()
		}
		b.WriteString(s[:i])
		rest := s[i+4:]
		j := strings.IndexByte(rest, 0)
		if j < 0 {
			b.WriteString(rest)
			return b.String()
		}
		if idx, err := strconv.Atoi(rest[:j]); err == nil && idx >= 0 && idx < len(labels) {
			b.WriteString(labels[idx])
		}
		s = rest[j+1:]
	}
}

// imageLabel 为插入正文的图片占位文字
func imageLabel(alt, summary string, missing bool) string {
	switch {
	case missing && alt != "":
		return fmt.Sprintf("[图片缺失：%s]", alt)
	case missing:
		return "[图片缺失]"
	case summary != "":
		return fmt.Sprintf("[图片：%s]", summary)
	case alt != "":
		return fmt.Sprintf("[图片：%s]", alt)
	}
	return "[图片]"
}
