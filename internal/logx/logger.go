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

// Logger 是极简的并发安全日志器：控制台 + 按日切分的日志文件。
type Logger struct {
	mu       sync.Mutex
	out      io.Writer
	f        *os.File
	basePath string
	day      string
}

// DailyLogPath 根据配置里的 log_file 生成某天的实际日志路径。
// 例如 fireneb-router.log -> fireneb-router.2026-11-05.log
func DailyLogPath(base string, day time.Time) string {
	base = strings.TrimSpace(base)
	if base == "" {
		return ""
	}
	d := day.In(time.Local).Format("2006-01-02")
	ext := filepath.Ext(base)
	if ext == "" {
		return base + "." + d + ".log"
	}
	name := strings.TrimSuffix(base, ext)
	return name + "." + d + ext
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

// CurrentLogPath 返回当前正在写入的日志文件路径；仅控制台时返回空。
func (l *Logger) CurrentLogPath() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.basePath == "" {
		return ""
	}
	return DailyLogPath(l.basePath, parseDay(l.day))
}

func parseDay(day string) time.Time {
	if day == "" {
		return time.Now()
	}
	t, err := time.ParseInLocation("2006-01-02", day, time.Local)
	if err != nil {
		return time.Now()
	}
	return t
}

func NewLogger(path string) *Logger {
	l := &Logger{out: os.Stdout, basePath: strings.TrimSpace(path)}
	if l.basePath == "" {
		return l
	}
	if err := l.openDayLocked(time.Now()); err != nil {
		fmt.Fprintf(os.Stderr, "警告: 打开日志文件失败（仅输出到控制台）: %v\n", err)
		l.basePath = ""
		return &Logger{out: os.Stdout}
	}
	return l
}

func (l *Logger) openDayLocked(now time.Time) error {
	day := now.In(time.Local).Format("2006-01-02")
	path := DailyLogPath(l.basePath, now)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("创建日志目录失败: %w", err)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return fmt.Errorf("打开日志文件 %s 失败: %w", path, err)
	}
	if l.f != nil {
		_ = l.f.Close()
	}
	l.f = f
	l.day = day
	if os.Getenv(DaemonEnvKey) == "1" {
		l.out = f
	} else {
		l.out = teeWriter{console: os.Stdout, file: f}
	}
	return nil
}

func (l *Logger) ensureDayLocked() {
	if l.basePath == "" {
		return
	}
	today := time.Now().In(time.Local).Format("2006-01-02")
	if l.day == today && l.f != nil {
		return
	}
	if err := l.openDayLocked(time.Now()); err != nil {
		fmt.Fprintf(os.Stderr, "警告: 切换日志文件失败: %v\n", err)
	}
}

func (l *Logger) Printf(format string, args ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ensureDayLocked()
	if l.out == nil {
		return
	}
	fmt.Fprintf(l.out, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, args...))
}

func (l *Logger) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.f != nil {
		err := l.f.Close()
		l.f = nil
		return err
	}
	return nil
}

type teeWriter struct {
	console io.Writer
	file    io.Writer
}

func (t teeWriter) Write(p []byte) (int, error) {
	if t.console != nil {
		_, _ = t.console.Write(p)
	}
	if t.file == nil {
		return len(p), nil
	}
	return t.file.Write(p)
}

// logWriter 把标准库 log（ReverseProxy.ErrorLog）接入本日志器。
type logWriter struct{ l *Logger }

func (w logWriter) Write(p []byte) (int, error) {
	w.l.Printf("%s", strings.TrimRight(string(p), "\r\n"))
	return len(p), nil
}
