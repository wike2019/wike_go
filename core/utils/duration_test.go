package utils

import (
	"testing"
	"time"
)

func TestParseDuration(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    time.Duration
		wantErr bool
	}{
		{"standard", "5h20m", 5*time.Hour + 20*time.Minute, false},
		{"trim space", "  30s  ", 30 * time.Second, false},
		{"days only", "1d", 24 * time.Hour, false},
		{"days with rest", "1d5h20m", 29*time.Hour + 20*time.Minute, false},
		{"multi days", "3d1s", 72*time.Hour + time.Second, false},
		{"plain integer nanoseconds", "1000", 1000, false},
		{"invalid", "abc", 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := ParseDuration(tt.input)
			if (err != nil) != tt.wantErr {
				t.Fatalf("ParseDuration(%q) err = %v, wantErr %v", tt.input, err, tt.wantErr)
			}
			if !tt.wantErr && got != tt.want {
				t.Fatalf("ParseDuration(%q) = %v, want %v", tt.input, got, tt.want)
			}
		})
	}
}
