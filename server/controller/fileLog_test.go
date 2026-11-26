package controller

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/spf13/viper"
	"github.com/wike2019/wike_core/kernel"
)

func newFileLogRouter(t *testing.T) (*gin.Engine, string, string) {
	t.Helper()
	r, _ := newAuthRouter(t)
	dir := t.TempDir()
	cfg := viper.New()
	cfg.Set("log_dir", dir)
	kernel.BuildController(r, NewFileLogController(cfg), kernel.God())
	return r, dir, login(t, r, "admin", testAdminPassword)
}

func getWithToken[T any](t *testing.T, r *gin.Engine, url, token string) T {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, url, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var v T
	if err := json.Unmarshal(w.Body.Bytes(), &v); err != nil {
		t.Fatalf("GET %s status = %d, invalid json %q", url, w.Code, w.Body.String())
	}
	return v
}

func writeLogFile(t *testing.T, dir, date, name, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, date), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, date, name), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFileLogDatesAndFiles(t *testing.T) {
	r, dir, token := newFileLogRouter(t)
	if got := getWithToken[[]string](t, r, "/api/v1/file-logs/dates", token); len(got) != 0 {
		t.Fatalf("empty dates = %v", got)
	}

	writeLogFile(t, dir, "2026-09-26", "info.log", "a\n")
	writeLogFile(t, dir, "2026-09-27", "info.log", "hello\n")
	writeLogFile(t, dir, "2026-09-27", "error.log", "")
	writeLogFile(t, dir, "2026-09-27", "notes.txt", "x")
	writeLogFile(t, dir, "junk", "info.log", "")

	if got := getWithToken[[]string](t, r, "/api/v1/file-logs/dates", token); !reflect.DeepEqual(got, []string{"2026-09-27", "2026-09-26"}) {
		t.Fatalf("dates = %v", got)
	}
	files := getWithToken[[]LogFile](t, r, "/api/v1/file-logs/files?date=2026-09-27", token)
	if len(files) != 2 || files[0].Name != "error.log" || files[1].Name != "info.log" || files[1].Size != 6 || files[1].ModTime.IsZero() {
		t.Fatalf("files = %+v", files)
	}
	if got := getWithToken[[]LogFile](t, r, "/api/v1/file-logs/files?date=2026-01-01", token); len(got) != 0 {
		t.Fatalf("missing date files = %v", got)
	}

	for _, url := range []string{
		"/api/v1/file-logs/files?date=junk",
		"/api/v1/file-logs/files?date=..",
		"/api/v1/file-logs/content?date=2026-09-27&file=notes.txt",
		"/api/v1/file-logs/content?date=2026-09-27&file=../2026-09-26/info.log",
		"/api/v1/file-logs/content?date=../2026-09-27&file=info.log",
	} {
		expectAuthCode(t, r, http.MethodGet, url, token, "", 400, "")
	}
	expectAuthCode(t, r, http.MethodGet, "/api/v1/file-logs/content?date=2026-09-27&file=warn.log", token, "", 404, "")

	if status, _ := authCall(t, r, http.MethodGet, "/api/v1/file-logs/dates", "", ""); status != http.StatusUnauthorized {
		t.Fatalf("anonymous status = %d, want 401", status)
	}
}

func TestFileLogContentPagesBackward(t *testing.T) {
	r, dir, token := newFileLogRouter(t)
	var sb strings.Builder
	for i := 1; i <= 1200; i++ {
		fmt.Fprintf(&sb, "line-%04d %s\n", i, strings.Repeat("x", 100))
	}
	writeLogFile(t, dir, "2026-09-27", "info.log", sb.String())

	var got []string
	url := "/api/v1/file-logs/content?date=2026-09-27&file=info.log"
	for _, want := range []int{500, 500, 200} {
		page := getWithToken[LogContent](t, r, url, token)
		if len(page.Lines) != want || page.Size != int64(sb.Len()) {
			t.Fatalf("lines = %d, size = %d, want %d lines", len(page.Lines), page.Size, want)
		}
		got = append(page.Lines, got...)
		url = fmt.Sprintf("/api/v1/file-logs/content?date=2026-09-27&file=info.log&end=%d", page.Start)
	}
	if want := strings.Split(strings.TrimSuffix(sb.String(), "\n"), "\n"); !reflect.DeepEqual(got, want) {
		t.Fatalf("pages do not join into the whole file: got %d lines, first %q", len(got), got[0])
	}

	if page := getWithToken[LogContent](t, r, url, token); page.Start != 0 || len(page.Lines) != 0 {
		t.Fatalf("end=0 page = %+v", page)
	}
	lineLen := int64(len(got[0]) + 1)
	page := getWithToken[LogContent](t, r, "/api/v1/file-logs/content?date=2026-09-27&file=info.log&lines=10", token)
	if len(page.Lines) != 10 || !strings.HasPrefix(page.Lines[9], "line-1200") || page.Start != page.Size-10*lineLen {
		t.Fatalf("lines=10 page = start %d, %d lines", page.Start, len(page.Lines))
	}
}

func TestReadLastLines(t *testing.T) {
	cases := []struct {
		name      string
		content   string
		n         int
		want      []string
		wantStart int64
	}{
		{"no trailing newline", "a\nb\nc", 2, []string{"b", "c"}, 2},
		{"trailing newline", "a\nb\nc\n", 2, []string{"b", "c"}, 2},
		{"fewer lines than n", "a\nb\n", 5, []string{"a", "b"}, 0},
		{"empty", "", 5, []string{}, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := readLastLines(bytes.NewReader([]byte(tc.content)), int64(len(tc.content)), tc.n)
			if err != nil || !reflect.DeepEqual(res.Lines, tc.want) || res.Start != tc.wantStart {
				t.Fatalf("got %+v, %v", res, err)
			}
		})
	}

	// 未读到开头时第一段不完整的行要留给下一次读取
	res := splitLastLines([]byte("tial\nb\nc\n"), 100, 109, 5)
	if !reflect.DeepEqual(res.Lines, []string{"b", "c"}) || res.Start != 105 {
		t.Fatalf("partial head = %+v", res)
	}
}
