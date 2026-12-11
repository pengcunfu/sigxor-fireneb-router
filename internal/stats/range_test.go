package stats

import (
	"testing"
	"time"
)

func TestParseRangeDayPresets(t *testing.T) {
	now := time.Now()

	today, err := ParseRange("today")
	if err != nil {
		t.Fatal(err)
	}
	if today.Until.Sub(today.Since) != 24*time.Hour {
		t.Errorf("today 区间长度 = %v, want 24h", today.Until.Sub(today.Since))
	}
	if now.Before(today.Since) || !now.Before(today.Until) {
		t.Errorf("当前时间不在 today 区间内: %v ~ %v", today.Since, today.Until)
	}
	if today.Since.Hour() != 0 || today.Since.Minute() != 0 || today.Since.Second() != 0 {
		t.Errorf("today 起点不是 00:00: %v", today.Since)
	}

	yesterday, err := ParseRange("昨天")
	if err != nil {
		t.Fatal(err)
	}
	if yesterday.Until.Sub(yesterday.Since) != 24*time.Hour {
		t.Errorf("yesterday 区间长度 = %v, want 24h", yesterday.Until.Sub(yesterday.Since))
	}
	if !yesterday.Until.Equal(today.Since) {
		t.Errorf("yesterday 终点 = %v, want today 起点 %v", yesterday.Until, today.Since)
	}

	rolling, err := ParseRange("24h")
	if err != nil {
		t.Fatal(err)
	}
	if !rolling.Until.IsZero() {
		t.Errorf("24h 不应设置终点: %v", rolling.Until)
	}
	if d := now.Sub(rolling.Since); d < 24*time.Hour-time.Minute || d > 24*time.Hour+time.Minute {
		t.Errorf("24h 起点偏差过大: %v", d)
	}

	day, err := ParseRange("2026-12-01")
	if err != nil {
		t.Fatal(err)
	}
	if day.Since.Format("2006-01-02") != "2026-12-01" || !day.Until.IsZero() {
		t.Errorf("日期范围 = %+v, want 2026-12-01 起、无终点", day)
	}

	if _, err := ParseRange("bogus"); err == nil {
		t.Error("非法参数应返回错误")
	}
}

func TestFilterRange(t *testing.T) {
	base := time.Date(2026, 12, 11, 0, 0, 0, 0, time.Local)
	records := []CallRecord{
		{Timestamp: base.Add(-time.Second)},   // 昨天 23:59:59
		{Timestamp: base},                     // 今天 00:00
		{Timestamp: base.Add(12 * time.Hour)}, // 今天中午
		{Timestamp: base.AddDate(0, 0, 1)},    // 明天 00:00
	}
	got := FilterRange(records, TimeRange{Since: base, Until: base.AddDate(0, 0, 1)})
	if len(got) != 2 {
		t.Fatalf("区间内记录数 = %d, want 2", len(got))
	}
	if !got[0].Timestamp.Equal(base) || !got[1].Timestamp.Equal(base.Add(12*time.Hour)) {
		t.Errorf("过滤结果不正确: %+v", got)
	}

	// 只设起点时沿用旧的「>= since」语义。
	got = FilterRange(records, TimeRange{Since: base})
	if len(got) != 3 {
		t.Fatalf("只设起点时记录数 = %d, want 3", len(got))
	}

	// 两端都为零值时返回原切片。
	if all := FilterRange(records, TimeRange{}); len(all) != len(records) {
		t.Errorf("空区间应返回全部记录")
	}
}
