package logx

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDailyLogPath(t *testing.T) {
	day := time.Date(2026, 11, 5, 15, 0, 0, 0, time.Local)
	cases := []struct {
		base string
		want string
	}{
		{"fireneb-router.log", "fireneb-router.2026-11-05.log"},
		{filepath.Join("logs", "app.log"), filepath.Join("logs", "app.2026-11-05.log")},
		{"noext", "noext.2026-11-05.log"},
	}
	for _, c := range cases {
		if got := DailyLogPath(c.base, day); got != c.want {
			t.Errorf("DailyLogPath(%q) = %q, want %q", c.base, got, c.want)
		}
	}
}

func TestLoggerDailyFile(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "test.log")
	lg := NewLogger(base)
	lg.Printf("hello")
	if err := lg.Close(); err != nil {
		t.Fatal(err)
	}
	day := time.Now().Format("2006-01-02")
	want := filepath.Join(dir, "test."+day+".log")
	if _, err := os.Stat(want); err != nil {
		t.Fatalf("日志文件不存在: %s (%v)", want, err)
	}
}

// TestLoggerRetention 验证只保留最近 7 天（含今天）的按日日志，
// 且不会误删同目录里的其他文件。
func TestLoggerRetention(t *testing.T) {
	dir := t.TempDir()
	base := filepath.Join(dir, "app.log")
	now := time.Now()

	keep := map[string]bool{
		DailyLogPath(base, now):                        true,
		DailyLogPath(base, now.AddDate(0, 0, -6)):      true,
		DailyLogPath(base, now.AddDate(0, 0, -7)):      false,
		DailyLogPath(base, now.AddDate(0, 0, -30)):     false,
		filepath.Join(dir, "unrelated.2020-01-01.log"): true,
		filepath.Join(dir, "app.log"):                  true,
	}
	for path := range keep {
		if err := os.WriteFile(path, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	lg := NewLoggerWithRetention(base, 7)
	lg.Printf("hello")
	if err := lg.Close(); err != nil {
		t.Fatal(err)
	}

	for path, want := range keep {
		_, err := os.Stat(path)
		exists := err == nil
		if exists != want {
			t.Errorf("%s 存在 = %v, want %v", filepath.Base(path), exists, want)
		}
	}
}
