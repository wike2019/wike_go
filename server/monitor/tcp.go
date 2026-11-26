package monitor

import (
	"bufio"
	"io"
	"strings"
)

type tcpCount struct {
	established, timeWait, closeWait, listen, total int
}

func (c *tcpCount) add(o tcpCount) {
	c.established += o.established
	c.timeWait += o.timeWait
	c.closeWait += o.closeWait
	c.listen += o.listen
	c.total += o.total
}

// parseProcTCP 解析 /proc/net/tcp 格式，第 4 列为十六进制的连接状态
func parseProcTCP(r io.Reader) tcpCount {
	var c tcpCount
	sc := bufio.NewScanner(r)
	sc.Scan() // 表头
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 4 {
			continue
		}
		c.total++
		switch fields[3] {
		case "01":
			c.established++
		case "06":
			c.timeWait++
		case "08":
			c.closeWait++
		case "0A":
			c.listen++
		}
	}
	return c
}
