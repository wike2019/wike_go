//go:build !linux

package monitor

// tcpStates 在非 Linux 系统上需调用 lsof 等外部命令，代价过高，不采集
func tcpStates() (tcpCount, bool) {
	return tcpCount{}, false
}
