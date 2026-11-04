package logx

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const DaemonEnvKey = "FIRENEB_ROUTER_DAEMON"

// Logger 是极简的并发安全日志器：控制台 + 可选文件。
type Logger struct {
	mu  sync.Mutex
	out io.Writer
	f   *os.File
}

// NewWriterLogger 创建只写往 w 的日志器，不打开文件。
// 测试里用它把日志丢进 io.Discard。
func NewWriterLogger(w io.Writer) *Logger {
	return &Logger{out: w}
}

// Writer 把日志器包成 io.Writer，供标准库 log（如 ReverseProxy.ErrorLog）接入。
func (l *Logger) Writer() io.Writer {
	return logWriter{l: l}
}

func NewLogger(path string) *Logger {
	l := &Logger{out: os.Stdout}
	if path == "" {
		return l
	}
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		fmt.Fprintf(os.Stderr, "警告: 打开日志文件 %s 失败（仅输出到控制台）: %v\n", path, err)
		return l
	}
	l.f = f
	if os.Getenv(DaemonEnvKey) == "1" {
		// 后台模式：stdout 已被父进程重定向，避免重复写
		l.out = f
	} else {
		l.out = teeWriter{console: os.Stdout, file: f}
	}
	return l
}

type teeWriter struct {
	console io.Writer
	file    io.Writer
}

func (t teeWriter) Write(p []byte) (int, error) {
	// 控制台不可用时（如无控制台的计划任务）也要保证日志写入文件
	if t.console != nil {
		_, _ = t.console.Write(p)
	}
	return t.file.Write(p)
}

func (l *Logger) Printf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.out == nil {
		return
	}
	fmt.Fprintf(l.out, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, args...))
}

func (l *Logger) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f != nil {
		return l.f.Close()
	}
	return nil
}

// logWriter 把标准库 log（ReverseProxy.ErrorLog）接入本日志器。
type logWriter struct{ l *Logger }

func (w logWriter) Write(p []byte) (int, error) {
	w.l.Printf("%s", strings.TrimRight(string(p), "\r\n"))
	return len(p), nil
}
