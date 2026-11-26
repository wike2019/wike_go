package monitor

import (
	"math"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/shirou/gopsutil/v3/cpu"
	"github.com/shirou/gopsutil/v3/disk"
	"github.com/shirou/gopsutil/v3/host"
	"github.com/shirou/gopsutil/v3/load"
	"github.com/shirou/gopsutil/v3/mem"
	gnet "github.com/shirou/gopsutil/v3/net"
	"github.com/shirou/gopsutil/v3/process"
)

const (
	maxDisks  = 20
	maxIfaces = 16
)

// 虚拟文件系统和容器层不反映真实磁盘容量
var ignoredFsTypes = map[string]bool{
	"tmpfs": true, "devtmpfs": true, "overlay": true, "squashfs": true, "autofs": true, "devfs": true,
	"nullfs": true, "proc": true, "sysfs": true, "cgroup": true, "cgroup2": true, "iso9660": true,
}

var ignoredIfacePrefixes = []string{"lo", "veth", "utun", "awdl", "llw", "gif", "stf", "anpi", "docker", "br-", "virbr", "cni", "flannel", "cali"}

type counters struct {
	at       time.Time
	cpuTotal cpu.TimesStat
	cpuCores []cpu.TimesStat
	disk     map[string]disk.IOCountersStat
	net      map[string]gnet.IOCountersStat
	procCPU  float64
	numGC    uint32
	pauseNs  uint64
}

// collector 采集主机和本进程的指标，速率类指标依赖上一次的累计值，首次采集时为空
type collector struct {
	proc    *process.Process
	numCPU  int
	prev    *counters
	logWarn func(subsystem string, err error)
}

func newCollector(logWarn func(string, error)) *collector {
	c := &collector{numCPU: runtime.NumCPU(), logWarn: logWarn}
	if p, err := process.NewProcess(int32(os.Getpid())); err == nil {
		c.proc = p
	} else {
		logWarn("process", err)
	}
	return c
}

func (c *collector) collect(now time.Time) []*Point {
	cur := &counters{at: now}
	var points []*Point
	var elapsed float64
	if c.prev != nil {
		elapsed = now.Sub(c.prev.at).Seconds()
	}
	rate := func(curV, prevV uint64) float64 {
		if elapsed <= 0 || curV < prevV {
			return nan()
		}
		return float64(curV-prevV) / elapsed
	}

	points = append(points, c.collectCPU(cur)...)
	points = append(points, c.collectMem())
	points = append(points, c.collectDisk()...)
	points = append(points, c.collectDiskIO(cur, rate)...)
	points = append(points, c.collectNet(cur, rate)...)
	points = append(points, c.collectSys())
	points = append(points, c.collectProc(cur, elapsed))
	c.prev = cur
	return points
}

func nan() float64 {
	return math.NaN()
}

func (c *collector) collectCPU(cur *counters) []*Point {
	p := newPoint(tableCPU)
	points := []*Point{p}
	if total, err := cpu.Times(false); err == nil && len(total) > 0 {
		cur.cpuTotal = total[0]
		if c.prev != nil {
			p.set("usage", cpuUsage(c.prev.cpuTotal, cur.cpuTotal))
		}
	} else if err != nil {
		c.logWarn("cpu", err)
	}
	if avg, err := load.Avg(); err == nil {
		p.set("load1", avg.Load1).set("load5", avg.Load5).set("load15", avg.Load15)
	}
	if cores, err := cpu.Times(true); err == nil {
		cur.cpuCores = cores
		if c.prev != nil && len(c.prev.cpuCores) == len(cores) {
			for i := range cores {
				points = append(points, newPoint(tableCPUCore, strconv.Itoa(i)).
					set("usage", cpuUsage(c.prev.cpuCores[i], cores[i])))
			}
		}
	}
	return points
}

// cpuUsage 按两次累计时间之差计算繁忙占比；Linux 的 guest 时间已计入 user，不重复累加
func cpuUsage(prev, cur cpu.TimesStat) float64 {
	busy := func(t cpu.TimesStat) float64 { return t.User + t.System + t.Nice + t.Irq + t.Softirq + t.Steal }
	idle := func(t cpu.TimesStat) float64 { return t.Idle + t.Iowait }
	dBusy := busy(cur) - busy(prev)
	dTotal := dBusy + idle(cur) - idle(prev)
	if dTotal <= 0 || dBusy < 0 {
		return nan()
	}
	return clampPercent(dBusy / dTotal * 100)
}

func clampPercent(v float64) float64 {
	return min(max(v, 0), 100)
}

func (c *collector) collectMem() *Point {
	p := newPoint(tableMem)
	if v, err := mem.VirtualMemory(); err == nil {
		p.set("used_pct", v.UsedPercent).set("used", float64(v.Used)).
			set("total", float64(v.Total)).set("available", float64(v.Available))
	} else {
		c.logWarn("memory", err)
	}
	if s, err := mem.SwapMemory(); err == nil {
		p.set("swap_used", float64(s.Used))
		if s.Total > 0 {
			p.set("swap_used_pct", s.UsedPercent)
		}
	}
	return p
}

func (c *collector) collectDisk() []*Point {
	parts, err := disk.Partitions(false)
	if err != nil {
		c.logWarn("disk", err)
		return nil
	}
	// 同一设备挂载多次时（如 bind mount）只保留路径最短的挂载点
	byDevice := make(map[string]disk.PartitionStat)
	for _, part := range parts {
		// macOS 的 /System/Volumes/* 等系统卷与 / 共用同一个 APFS 容器，容量完全相同
		if ignoredFsTypes[part.Fstype] || strings.HasPrefix(part.Mountpoint, "/snap/") ||
			strings.HasPrefix(part.Mountpoint, "/var/lib/docker/") || strings.HasPrefix(part.Mountpoint, "/System/") {
			continue
		}
		if old, ok := byDevice[part.Device]; !ok || len(part.Mountpoint) < len(old.Mountpoint) {
			byDevice[part.Device] = part
		}
	}
	mounts := make([]string, 0, len(byDevice))
	for _, part := range byDevice {
		mounts = append(mounts, part.Mountpoint)
	}
	sort.Strings(mounts)
	var points []*Point
	for _, mount := range mounts {
		u, err := disk.Usage(mount)
		if err != nil || u.Total == 0 {
			continue
		}
		points = append(points, newPoint(tableDisk, mount).
			set("used_pct", u.UsedPercent).set("used", float64(u.Used)).set("total", float64(u.Total)))
		if len(points) >= maxDisks {
			break
		}
	}
	return points
}

func (c *collector) collectDiskIO(cur *counters, rate func(uint64, uint64) float64) []*Point {
	stats, err := disk.IOCounters()
	if err != nil {
		return nil
	}
	cur.disk = stats
	if c.prev == nil || c.prev.disk == nil {
		return nil
	}
	names := make([]string, 0, len(stats))
	for name, s := range stats {
		// 分区和整盘同时出现时只看整盘，避免重复计量
		if _, ok := c.prev.disk[name]; ok && (s.ReadBytes > 0 || s.WriteBytes > 0) && !isPartitionOf(name, stats) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	var points []*Point
	for _, name := range names {
		s, p := stats[name], c.prev.disk[name]
		points = append(points, newPoint(tableDiskIO, name).
			set("read_bps", rate(s.ReadBytes, p.ReadBytes)).set("write_bps", rate(s.WriteBytes, p.WriteBytes)).
			set("read_iops", rate(s.ReadCount, p.ReadCount)).set("write_iops", rate(s.WriteCount, p.WriteCount)))
		if len(points) >= maxDisks {
			break
		}
	}
	return points
}

// isPartitionOf 判断 name 是否为列表中另一块盘的分区，如 sda1 之于 sda、nvme0n1p1 之于 nvme0n1
func isPartitionOf(name string, stats map[string]disk.IOCountersStat) bool {
	trimmed := strings.TrimRight(name, "0123456789")
	if trimmed == name {
		return false
	}
	for _, parent := range []string{trimmed, strings.TrimSuffix(trimmed, "p")} {
		if _, ok := stats[parent]; ok && parent != name {
			return true
		}
	}
	return false
}

func (c *collector) collectNet(cur *counters, rate func(uint64, uint64) float64) []*Point {
	stats, err := gnet.IOCounters(true)
	if err != nil {
		c.logWarn("network", err)
		return nil
	}
	cur.net = make(map[string]gnet.IOCountersStat, len(stats))
	for _, s := range stats {
		if s.BytesRecv+s.BytesSent > 0 && !ignoredIface(s.Name) {
			cur.net[s.Name] = s
		}
	}
	if c.prev == nil || c.prev.net == nil {
		return nil
	}
	names := make([]string, 0, len(cur.net))
	for name := range cur.net {
		if _, ok := c.prev.net[name]; ok {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	var points []*Point
	for _, name := range names {
		s, p := cur.net[name], c.prev.net[name]
		points = append(points, newPoint(tableNet, name).
			set("rx_bps", rate(s.BytesRecv, p.BytesRecv)).set("tx_bps", rate(s.BytesSent, p.BytesSent)).
			set("rx_pps", rate(s.PacketsRecv, p.PacketsRecv)).set("tx_pps", rate(s.PacketsSent, p.PacketsSent)).
			set("errors", rate(s.Errin+s.Errout+s.Dropin+s.Dropout, p.Errin+p.Errout+p.Dropin+p.Dropout)))
		if len(points) >= maxIfaces {
			break
		}
	}
	return points
}

func ignoredIface(name string) bool {
	for _, prefix := range ignoredIfacePrefixes {
		if strings.HasPrefix(name, prefix) {
			return true
		}
	}
	return false
}

func (c *collector) collectSys() *Point {
	p := newPoint(tableSys)
	if up, err := host.Uptime(); err == nil {
		p.set("uptime", float64(up))
	}
	if t, ok := tcpStates(); ok {
		p.set("tcp_established", float64(t.established)).set("tcp_time_wait", float64(t.timeWait)).
			set("tcp_close_wait", float64(t.closeWait)).set("tcp_listen", float64(t.listen)).set("tcp_total", float64(t.total))
	}
	return p
}

func (c *collector) collectProc(cur *counters, elapsed float64) *Point {
	p := newPoint(tableProc)
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	cur.numGC, cur.pauseNs = ms.NumGC, ms.PauseTotalNs
	p.set("heap", float64(ms.HeapAlloc)).set("goroutines", float64(runtime.NumGoroutine()))
	if c.prev != nil && elapsed > 0 && ms.NumGC >= c.prev.numGC {
		gcs := ms.NumGC - c.prev.numGC
		p.set("gc_per_min", float64(gcs)/elapsed*60)
		if gcs > 0 {
			p.set("gc_pause_ms", float64(ms.PauseTotalNs-c.prev.pauseNs)/float64(gcs)/1e6)
		} else {
			p.set("gc_pause_ms", 0)
		}
	}
	if c.proc == nil {
		return p
	}
	if t, err := c.proc.Times(); err == nil {
		cur.procCPU = t.User + t.System
		if c.prev != nil && elapsed > 0 && c.numCPU > 0 {
			p.set("cpu", clampPercent((cur.procCPU-c.prev.procCPU)/elapsed/float64(c.numCPU)*100))
		}
	}
	if m, err := c.proc.MemoryInfo(); err == nil {
		p.set("rss", float64(m.RSS))
	}
	if n, err := c.proc.NumThreads(); err == nil {
		p.set("threads", float64(n))
	}
	if n, err := c.proc.NumFDs(); err == nil {
		p.set("fds", float64(n))
	}
	return p
}

// HostInfo 为主机的静态信息，启动时采集一次
type HostInfo struct {
	Hostname        string `json:"hostname"`
	OS              string `json:"os"`
	Platform        string `json:"platform"`
	PlatformVersion string `json:"platformVersion"`
	KernelVersion   string `json:"kernelVersion"`
	Arch            string `json:"arch"`
	CPUModel        string `json:"cpuModel"`
	PhysicalCores   int    `json:"physicalCores"`
	LogicalCores    int    `json:"logicalCores"`
	MemTotal        uint64 `json:"memTotal"`
	BootTime        int64  `json:"bootTime"`
	GoVersion       string `json:"goVersion"`
	PID             int    `json:"pid"`
	StartTime       int64  `json:"startTime"`
}

func loadHostInfo(hostname string, start time.Time) HostInfo {
	info := HostInfo{
		Hostname:     hostname,
		OS:           runtime.GOOS,
		Arch:         runtime.GOARCH,
		LogicalCores: runtime.NumCPU(),
		GoVersion:    runtime.Version(),
		PID:          os.Getpid(),
		StartTime:    start.UnixMilli(),
	}
	if h, err := host.Info(); err == nil {
		info.Platform, info.PlatformVersion, info.KernelVersion = h.Platform, h.PlatformVersion, h.KernelVersion
		info.BootTime = int64(h.BootTime) * 1000
	}
	if cpus, err := cpu.Info(); err == nil && len(cpus) > 0 {
		info.CPUModel = strings.TrimSpace(cpus[0].ModelName)
	}
	if n, err := cpu.Counts(false); err == nil {
		info.PhysicalCores = n
	}
	if v, err := mem.VirtualMemory(); err == nil {
		info.MemTotal = v.Total
	}
	return info
}
