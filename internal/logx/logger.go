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

// DefaultRetentionDays 是日志文件的默认保留天数（含当天）。
const DefaultRetentionDays = 7

// Logger 是极简的并发安全日志器：控制台 + 按日切分的日志文件。
type Logger struct {
	mu        sync.Mutex
	out       io.Writer
	f         *os.File
	basePath  string
	day       string
	retention int
	// lastCleanDay 记录上次清理过期日志的日期，跨天切换时再清理一次。
	lastCleanDay string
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
	return NewLoggerWithRetention(path, DefaultRetentionDays)
}

// NewLoggerWithRetention 创建日志器，并按 retention 天清理过期的按日文件。
// retention <= 0 表示不自动清理；保留天数包含当天（7 天即今天 + 前 6 天）。
func NewLoggerWithRetention(path string, retention int) *Logger {
	l := &Logger{
		out:       os.Stdout,
		basePath:  strings.TrimSpace(path),
		retention: retention,
	}
	if l.basePath == "" {
		return l
	}
	if err := l.openDayLocked(time.Now()); err != nil {
		fmt.Fprintf(os.Stderr, "警告: 打开日志文件失败（仅输出到控制台）: %v\n", err)
		l.basePath = ""
		return &Logger{out: os.Stdout}
	}
	l.cleanupLocked(time.Now())
	return l
}

// cleanupLocked 删除超过保留天数的按日日志文件。调用方持有锁。
//
// 只匹配与当前日志同一个基名、日期后缀合法的文件，
// 不会碰同目录里的其他日志或用户文件。
func (l *Logger) cleanupLocked(now time.Time) {
	if l.basePath == "" || l.retention <= 0 {
		return
	}
	day := now.In(time.Local).Format("2006-01-02")
	if l.lastCleanDay == day {
		return
	}
	l.lastCleanDay = day
	cutoff := startOfDay(now).AddDate(0, 0, -(l.retention - 1))
	prefix, suffix := dailyFilePattern(l.basePath)
	entries, err := os.ReadDir(filepath.Dir(l.basePath))
	if err != nil {
		return
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, suffix) {
			continue
		}
		mid := strings.TrimSuffix(strings.TrimPrefix(name, prefix), suffix)
		day, err := time.ParseInLocation("2006-01-02", mid, time.Local)
		if err != nil {
			continue
		}
		if day.Before(cutoff) {
			_ = os.Remove(filepath.Join(filepath.Dir(l.basePath), name))
		}
	}
}

// dailyFilePattern 返回按日日志文件名在日期前后的固定部分。
// fireneb-router.log -> ("fireneb-router.", ".log")
// noext -> ("noext.", ".log")
func dailyFilePattern(base string) (prefix, suffix string) {
	name := filepath.Base(strings.TrimSpace(base))
	ext := filepath.Ext(name)
	if ext == "" {
		return name + ".", ".log"
	}
	return strings.TrimSuffix(name, ext) + ".", ext
}

func startOfDay(t time.Time) time.Time {
	t = t.In(time.Local)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.Local)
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
		return
	}
	l.cleanupLocked(time.Now())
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
