package os

import (
	"runtime"
	"testing"
)

func TestInitOS(t *testing.T) {
	o := InitOS()
	if o.GOOS != runtime.GOOS || o.NumCPU != runtime.NumCPU() || o.GoVersion != runtime.Version() || o.Compiler != runtime.Compiler {
		t.Fatalf("InitOS = %+v", o)
	}
	if o.NumGoroutine <= 0 {
		t.Fatalf("NumGoroutine = %d", o.NumGoroutine)
	}
}

func TestInitCPU(t *testing.T) {
	c, err := InitCPU()
	if err != nil {
		t.Skipf("cpu metrics unavailable: %v", err)
	}
	if c.Cores <= 0 || len(c.Cpus) == 0 {
		t.Fatalf("InitCPU = %+v", c)
	}
}

func TestInitRAM(t *testing.T) {
	r, err := InitRAM()
	if err != nil {
		t.Skipf("memory metrics unavailable: %v", err)
	}
	if r.TotalMB <= 0 || r.UsedPercent < 0 || r.UsedPercent > 100 {
		t.Fatalf("InitRAM = %+v", r)
	}
}

func TestInitDisk(t *testing.T) {
	d, err := InitDisk(t.TempDir())
	if err != nil {
		t.Fatalf("InitDisk error: %v", err)
	}
	if d.TotalMB <= 0 || d.TotalMB < d.UsedMB || d.TotalGB*1024 > d.TotalMB {
		t.Fatalf("InitDisk = %+v", d)
	}

	if _, err := InitDisk("/path/does/not/exist"); err == nil {
		t.Fatal("expected error for missing path")
	}
}
