package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/pengcunfu/sigxor-router/internal/brand"
	"github.com/pengcunfu/sigxor-router/internal/config"
	"github.com/pengcunfu/sigxor-router/internal/pricing"
	"github.com/pengcunfu/sigxor-router/internal/stats"
)

// cmdStats 输出模型调用统计。
func cmdStats(cfgPath string, args []string) error {
	flags, _, err := parseFlags(args,
		flagSpec{name: "since", hasArg: true},
		flagSpec{name: "top", hasArg: true},
		flagSpec{name: "json"},
		flagSpec{name: "clear"},
		flagSpec{name: "compact"},
		flagSpec{name: "file", hasArg: true},
	)
	if err != nil {
		return err
	}

	statsPath := flags["file"]
	if statsPath == "" {
		statsPath = statsFilePath(cfgPath)
	}

	if flags["clear"] == "true" {
		return clearStatsStore(statsPath)
	}
	if flags["compact"] == "true" {
		if err := stats.CompactStore(statsPath); err != nil {
			return err
		}
		fmt.Printf("已压缩统计库: %s\n", stats.StatsStorePath(statsPath))
		return nil
	}

	rng, err := stats.ParseRange(flags["since"])
	if err != nil {
		return err
	}
	top := 0
	if v := flags["top"]; v != "" {
		top, err = strconv.Atoi(v)
		if err != nil || top <= 0 {
			return fmt.Errorf("--top 需要一个正整数")
		}
	}

	// 价格表来自配置文件；配置读不到时只是不显示费用，不影响统计。
	cfg, _ := config.LoadConfig(cfgPath)
	st, err := stats.QueryStats(statsPath, rng, 50, stats.WithCostFunc(pricing.Func(cfg)))
	if err != nil {
		return fmt.Errorf("读取调用记录失败: %w", err)
	}
	if top > 0 {
		st.ByProvider = stats.LimitBuckets(st.ByProvider, top)
		st.ByModel = stats.LimitBuckets(st.ByModel, top)
		st.ByProtocol = stats.LimitBuckets(st.ByProtocol, top)
		st.ByStatus = stats.LimitBuckets(st.ByStatus, top)
	}

	if flags["json"] == "true" {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(st)
	}
	printStatsText(stats.StatsStorePath(statsPath), st)
	return nil
}

// statsFilePath 推断调用记录文件路径。
// 优先读配置里的 stats_file，配置读不到时退回 data 目录下的默认文件名。
func statsFilePath(cfgPath string) string {
	if cfg, err := config.LoadConfig(cfgPath); err == nil && cfg.StatsFile != "" {
		return cfg.StatsFile
	}
	return filepath.Join(brand.DataDir(cfgPath), config.DefaultStatsFileName)
}

// clearStatsStore 清空统计库（不含运行日志）。
func clearStatsStore(path string) error {
	storePath := stats.StatsStorePath(path)
	if err := stats.ClearCallRecords(path); err != nil {
		return err
	}
	fmt.Printf("已清空统计数据: %s\n", storePath)
	return nil
}

// printStatsText 以文本形式打印统计结果。
func printStatsText(path string, st stats.Stats) {
	fmt.Printf("SigxorRouter 调用统计\n")
	fmt.Printf("数据源: %s\n", path)
	if st.Total == 0 {
		fmt.Println("\n暂无调用记录。")
		return
	}
	fmt.Printf("时间范围: %s ~ %s\n",
		st.From.Local().Format("2006-01-02 15:04:05"),
		st.To.Local().Format("2006-01-02 15:04:05"))
	fmt.Printf("\n总调用 %d    成功 %d    失败 %d    错误率 %.1f%%\n",
		st.Total, st.OK, st.Failed, st.ErrorRate*100)
	fmt.Printf("平均耗时 %s    中位 %s    P95 %s    最长 %s\n",
		formatDuration(st.AvgLatencyMS),
		formatDuration(st.MedianLatencyMS),
		formatDuration(st.P95LatencyMS),
		formatDuration(st.MaxLatencyMS))
	fmt.Printf("响应总量 %s\n", formatBytes(st.TotalBytes))
	fmt.Printf("token 用量  输入 %s  输出 %s  合计 %s（含缓存）\n",
		formatTokens(st.InputTokens), formatTokens(st.OutputTokens), formatTokens(st.TotalTokens))
	if st.CacheReadTokens > 0 || st.CacheWriteTokens > 0 {
		fmt.Printf("缓存 token  读 %s  写 %s\n",
			formatTokens(st.CacheReadTokens), formatTokens(st.CacheWriteTokens))
	}
	currency := st.Currency
	if currency == "" && len(st.Currencies) > 1 {
		currency = strings.Join(st.Currencies, "/")
	}
	if st.PricedCalls > 0 || st.UnpricedCalls > 0 {
		fmt.Printf("费用 %.4f %s", st.Cost, currency)
		if st.UnpricedCalls > 0 {
			fmt.Printf("（另有 %d 次调用未配置价格）", st.UnpricedCalls)
		}
		fmt.Println()
	}

	printBuckets("按 provider", st.ByProvider, currency)
	printBuckets("按协议", st.ByProtocol, currency)
	printBuckets("按模型", st.ByModel, currency)
	printBuckets("按状态码", st.ByStatus, currency)
	printBuckets("按时段", st.ByWindow, currency)
	printBuckets("按小时", st.ByHour, currency)
}

// printBuckets 打印一个维度的分布。
func printBuckets(title string, buckets []stats.StatsBucket, currency string) {
	if len(buckets) == 0 {
		return
	}
	fmt.Printf("\n%s:\n", title)
	for _, b := range buckets {
		fmt.Printf("  %-28s %6d 次  失败 %-4d  平均 %s  token %s",
			b.Name, b.Count, b.Failed, formatDuration(b.AvgLatencyMS), formatTokens(b.TotalTokens()))
		if b.PricedCalls > 0 {
			fmt.Printf("  费用 %.4f %s", b.Cost, currency)
		}
		fmt.Println()
	}
}

// formatTokens 把 token 数格式化成便于阅读的写法。
func formatTokens(n int64) string {
	switch {
	case n >= 1000000:
		return fmt.Sprintf("%.2fM", float64(n)/1000000)
	case n >= 10000:
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	default:
		return fmt.Sprintf("%d", n)
	}
}

// formatDuration 把毫秒格式化成人类可读的时间。
func formatDuration(ms int64) string {
	switch {
	case ms < 1000:
		return fmt.Sprintf("%d ms", ms)
	case ms < 60000:
		return fmt.Sprintf("%.1f s", float64(ms)/1000)
	default:
		return fmt.Sprintf("%.1f min", float64(ms)/60000)
	}
}

// formatBytes 把字节数格式化成人类可读的体积。
func formatBytes(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	default:
		return fmt.Sprintf("%.1f MB", float64(n)/(1024*1024))
	}
}

// trimQuote 去掉字符串两端的引号，用于展示取值结果。
func trimQuote(s string) string {
	s = strings.TrimSpace(s)
	if len(s) >= 2 {
		if (s[0] == '"' && s[len(s)-1] == '"') || (s[0] == '\'' && s[len(s)-1] == '\'') {
			return s[1 : len(s)-1]
		}
	}
	return s
}
