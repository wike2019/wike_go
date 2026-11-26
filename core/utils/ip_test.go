package utils

import (
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func newIPContext(remoteAddr string, headers map[string]string) *gin.Context {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = remoteAddr
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	c.Request = req
	return c
}

func TestGetClientIP(t *testing.T) {
	tests := []struct {
		name       string
		remoteAddr string
		headers    map[string]string
		want       string
	}{
		{"remote addr", "10.0.0.1:1234", nil, "10.0.0.1"},
		{"localhost without headers", "127.0.0.1:1234", nil, "127.0.0.1"},
		{"localhost with forwarded header", "127.0.0.1:1234", map[string]string{"X-Forwarded-For": "8.8.8.8"}, "8.8.8.8"},
		{"localhost with real ip header", "127.0.0.1:1234", map[string]string{"X-Real-IP": "1.1.1.1"}, "1.1.1.1"},
		{"forwarded contains localhost falls back to real ip", "127.0.0.1:1234", map[string]string{"X-Forwarded-For": "127.0.0.1", "X-Real-IP": "2.2.2.2"}, "2.2.2.2"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newIPContext(tt.remoteAddr, tt.headers)
			if got := GetClientIP(c); got != tt.want {
				t.Fatalf("GetClientIP() = %q, want %q", got, tt.want)
			}
		})
	}
}
