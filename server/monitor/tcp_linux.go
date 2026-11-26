package monitor

import "os"

// tcpStates 直接解析 /proc/net/tcp，避免 gopsutil 为关联进程而遍历全部进程的文件句柄
func tcpStates() (tcpCount, bool) {
	var total tcpCount
	ok := false
	for _, path := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		f, err := os.Open(path)
		if err != nil {
			continue
		}
		total.add(parseProcTCP(f))
		f.Close()
		ok = true
	}
	return total, ok
}
