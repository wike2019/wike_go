package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	metrics "github.com/wike2019/wike_core/func/os"
	"github.com/wike2019/wike_core/kernel"
)

func TestServerState(t *testing.T) {
	r, _ := newAuthRouter(t)
	kernel.BuildController(r, NewServerController(), kernel.God())
	admin := login(t, r, "admin", testAdminPassword)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/server/state", nil)
	req.Header.Set("Authorization", "Bearer "+admin)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	var s metrics.Server
	if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &s) != nil {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	if s.Os.NumCPU <= 0 || s.Os.GoVersion == "" || s.Os.NumGoroutine <= 0 {
		t.Fatalf("os = %+v", s.Os)
	}
	if len(s.Cpu.Cpus) == 0 || s.Ram.TotalMB <= 0 || s.Disk == nil || s.Disk.TotalMB <= 0 || s.Disk.MountPoint == "" {
		t.Fatalf("server = %+v, disk = %+v", s, s.Disk)
	}

	if status, _ := authCall(t, r, http.MethodGet, "/api/v1/server/state", "", ""); status != http.StatusUnauthorized {
		t.Fatalf("anonymous status = %d, want 401", status)
	}
}
