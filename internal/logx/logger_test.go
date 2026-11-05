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
