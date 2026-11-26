package controller

import (
	"bytes"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
	"github.com/wike2019/wike_core/func/ctl"
	"github.com/wike2019/wike_core/kernel"
)

const (
	defaultLogLines = 500
	maxLogLines     = 2000
	// maxLogReadBytes 限制单次读取的字节数，避免超长行一次读入过多内容
	maxLogReadBytes = 4 << 20
	logReadChunk    = 64 << 10
)

var logFileNamePattern = regexp.MustCompile(`^[\w.-]+\.log$`)

type LogFile struct {
	Name    string    `json:"name"`
	Size    int64     `json:"size"`
	ModTime time.Time `json:"modTime"`
}

type logContentQuery struct {
	Date  string `form:"date"`
	File  string `form:"file"`
	End   *int64 `form:"end"`
	Lines int    `form:"lines"`
}

// LogContent 为文件 [Start, End) 区间内的完整行，Start 大于 0 时可用 Start 作为下一次的 end 继续向前读取
type LogContent struct {
	Lines []string `json:"lines"`
	Start int64    `json:"start"`
	End   int64    `json:"end"`
	Size  int64    `json:"size"`
}

type FileLogController struct {
	ctl.Controller
	dir string
}

func NewFileLogController(cfg *viper.Viper) *FileLogController {
	return &FileLogController{dir: kernel.LogDir(cfg)}
}

func (m *FileLogController) Path() string {
	return "/api/v1/file-logs"
}

func (m *FileLogController) GroupName() string {
	return "文件日志"
}

func (m *FileLogController) Build(r *kernel.Router, _ *kernel.GCore) {
	r.GET("/dates", "查询有日志的日期", m.dates)
	r.GET("/files", "查询某天的日志文件", m.files)
	r.GET("/content", "分段读取日志内容", m.content)
}

// dates 按日期倒序返回日志根目录下以日期命名的子目录
func (m *FileLogController) dates(c *gin.Context) {
	r := m.SetContext(c)
	entries, err := os.ReadDir(m.dir)
	if errors.Is(err, fs.ErrNotExist) {
		r.OK([]string{})
		return
	}
	ctl.Error(err, 500)
	dates := []string{}
	for _, e := range entries {
		if e.IsDir() && isLogDate(e.Name()) {
			dates = append(dates, e.Name())
		}
	}
	sort.Sort(sort.Reverse(sort.StringSlice(dates)))
	r.OK(dates)
}

func (m *FileLogController) files(c *gin.Context) {
	r := m.SetContext(c)
	date := c.Query("date")
	if !isLogDate(date) {
		r.Failed(ctl.ParamError, "日期格式应为 "+kernel.LogDateLayout)
		return
	}
	root, ok := m.openRoot(r)
	if !ok {
		return
	}
	defer root.Close()

	entries, err := fs.ReadDir(root.FS(), date)
	if errors.Is(err, fs.ErrNotExist) {
		r.OK([]LogFile{})
		return
	}
	ctl.Error(err, 500)
	files := []LogFile{}
	for _, e := range entries {
		if !e.Type().IsRegular() || !logFileNamePattern.MatchString(e.Name()) {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, LogFile{Name: e.Name(), Size: info.Size(), ModTime: info.ModTime()})
	}
	r.OK(files)
}

// content 从 end（默认文件末尾）向前读取最多 lines 行完整日志
func (m *FileLogController) content(c *gin.Context) {
	r := m.SetContext(c)
	var q logContentQuery
	if err := c.ShouldBindQuery(&q); err != nil {
		r.Failed(ctl.ParamError, "查询参数格式错误")
		return
	}
	if !isLogDate(q.Date) || !logFileNamePattern.MatchString(q.File) {
		r.Failed(ctl.ParamError, "日期或文件名不合法")
		return
	}
	if q.Lines <= 0 {
		q.Lines = defaultLogLines
	}
	q.Lines = min(q.Lines, maxLogLines)

	root, ok := m.openRoot(r)
	if !ok {
		return
	}
	defer root.Close()
	f, err := root.Open(path.Join(q.Date, q.File))
	if errors.Is(err, fs.ErrNotExist) {
		r.Failed(ctl.NotFound, "日志文件不存在")
		return
	}
	ctl.Error(err, 500)
	defer f.Close()
	info, err := f.Stat()
	ctl.Error(err, 500)
	if !info.Mode().IsRegular() {
		r.Failed(ctl.NotFound, "日志文件不存在")
		return
	}

	end := info.Size()
	if q.End != nil && *q.End >= 0 && *q.End < end {
		end = *q.End
	}
	result, err := readLastLines(f, end, q.Lines)
	ctl.Error(err, 500)
	result.Size = info.Size()
	r.OK(result)
}

func isLogDate(s string) bool {
	t, err := time.Parse(kernel.LogDateLayout, s)
	return err == nil && t.Format(kernel.LogDateLayout) == s
}

func (m *FileLogController) openRoot(r *ctl.Controller) (*os.Root, bool) {
	root, err := os.OpenRoot(m.dir)
	if errors.Is(err, fs.ErrNotExist) {
		r.Failed(ctl.NotFound, "日志目录不存在")
		return nil, false
	}
	ctl.Error(err, 500)
	return root, true
}

// readLastLines 从 end 向前按块读取，直到凑够 n 行、读到文件开头或达到 maxLogReadBytes；
// 未读到文件开头时丢弃第一段不完整的行，保证返回的 Start 总是一行的起点
func readLastLines(f io.ReaderAt, end int64, n int) (LogContent, error) {
	start := end
	var chunks [][]byte
	var read int64
	newlines := 0
	for start > 0 && read < maxLogReadBytes {
		size := min(int64(logReadChunk), start)
		chunk := make([]byte, size)
		if _, err := f.ReadAt(chunk, start-size); err != nil && !errors.Is(err, io.EOF) {
			return LogContent{}, err
		}
		if start == end && chunk[size-1] == '\n' {
			newlines-- // 末尾的换行符只是最后一行的结束，不分隔新行
		}
		start -= size
		read += size
		chunks = append(chunks, chunk)
		if newlines += bytes.Count(chunk, []byte("\n")); newlines >= n {
			break
		}
	}
	for i, j := 0, len(chunks)-1; i < j; i, j = i+1, j-1 {
		chunks[i], chunks[j] = chunks[j], chunks[i]
	}
	return splitLastLines(bytes.Join(chunks, nil), start, end, n), nil
}

// splitLastLines 取 buf（文件 [start, end) 的内容）中的最后 n 行
func splitLastLines(buf []byte, start, end int64, n int) LogContent {
	body := bytes.TrimSuffix(buf, []byte("\n"))
	from, pos, found := 0, len(body), 0
	for found < n {
		idx := bytes.LastIndexByte(body[:pos], '\n')
		if idx < 0 {
			break
		}
		pos, found = idx, found+1
	}
	switch {
	case found == n:
		from = pos + 1
	case start > 0 && found > 0:
		// 不足 n 行且没读到文件开头：第一段可能是不完整的行，留给下一次读取
		from = bytes.IndexByte(body, '\n') + 1
	}
	lines := []string{}
	if from < len(body) {
		lines = strings.Split(strings.ToValidUTF8(string(body[from:]), "\uFFFD"), "\n")
	}
	return LogContent{Lines: lines, Start: start + int64(from), End: end}
}
