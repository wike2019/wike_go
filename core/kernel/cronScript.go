package kernel

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"time"
)

// ScriptInterpreters 为脚本任务可选的解释器，脚本写入临时文件后以「解释器 文件路径」执行
var ScriptInterpreters = []string{"bash", "sh", "python3", "node"}

// MaxScriptOutput 为执行日志保留的输出字节数，超出部分丢弃
const MaxScriptOutput = 64 << 10

func ValidInterpreter(name string) bool {
	return slices.Contains(ScriptInterpreters, name)
}

// RunScript 在当前工作目录下执行脚本并返回合并后的标准输出和标准错误；timeout 不大于 0 时不限时，
// 超时或退出码非 0 时返回错误。类 Unix 系统上超时会结束脚本启动的整个进程组
func RunScript(interpreter, script string, timeout time.Duration) (string, error) {
	if !ValidInterpreter(interpreter) {
		return "", fmt.Errorf("不支持的解释器 %q", interpreter)
	}
	file, err := os.CreateTemp("", "cronjob-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(file.Name())
	_, err = file.WriteString(script)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}

	ctx := context.Background()
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	out := &limitedBuffer{limit: MaxScriptOutput}
	cmd := exec.CommandContext(ctx, interpreter, file.Name())
	cmd.Stdout, cmd.Stderr = out, out
	cmd.WaitDelay = 5 * time.Second
	killProcessGroupOnCancel(cmd)
	err = cmd.Run()
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		err = fmt.Errorf("执行超时（超过 %s）", timeout)
	}
	return out.String(), err
}

// limitedBuffer 只保留前 limit 字节，写入永远成功，避免输出过多时脚本因管道写失败而退出
type limitedBuffer struct {
	buf       []byte
	limit     int
	truncated bool
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := b.limit - len(b.buf); room < len(p) {
		b.buf = append(b.buf, p[:max(room, 0)]...)
		b.truncated = true
	} else {
		b.buf = append(b.buf, p...)
	}
	return len(p), nil
}

func (b *limitedBuffer) String() string {
	if b.truncated {
		return string(b.buf) + "\n...（输出超过 64KB，已截断）"
	}
	return string(b.buf)
}
