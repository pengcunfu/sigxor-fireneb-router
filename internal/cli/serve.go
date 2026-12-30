package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/pengcunfu/sigxor-router/internal/brand"
	"github.com/pengcunfu/sigxor-router/internal/config"
	"github.com/pengcunfu/sigxor-router/internal/daemon"
	"github.com/pengcunfu/sigxor-router/internal/devmode"
	"github.com/pengcunfu/sigxor-router/internal/keys"
	"github.com/pengcunfu/sigxor-router/internal/logx"
	"github.com/pengcunfu/sigxor-router/internal/proxy"
	"github.com/pengcunfu/sigxor-router/internal/stats"
	"github.com/pengcunfu/sigxor-router/internal/web"
)

// cmdServe 以纯 HTTP 服务运行代理与 Web 面板，供远程服务器部署使用。
//
// 与 run 的区别：不启动 Wails 窗口和托盘，面板与 API 全部由进程内的
// http.Server 提供，可跨平台运行于 Linux，并可交给 systemd / Docker 托管。
func cmdServe(cfgPath string, opts Options, args []string) error {
	flags, rest, err := parseFlags(args,
		flagSpec{name: "addr", hasArg: true},
		flagSpec{name: "admin-token", hasArg: true},
	)
	if err != nil {
		return err
	}
	if len(rest) > 0 {
		return fmt.Errorf("命令 serve 不接受位置参数: %s", strings.Join(rest, " "))
	}

	adminToken := strings.TrimSpace(flags["admin-token"])
	if adminToken == "" {
		adminToken = strings.TrimSpace(os.Getenv(adminTokenEnv))
	}

	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		return err
	}
	listen := cfg.Listen
	if addr := strings.TrimSpace(flags["addr"]); addr != "" {
		listen = addr
	}
	// 让面板里的「快速接入」等展示使用实际监听地址；
	// 仅改内存，不写回 config.json。
	cfg.Listen = listen

	// 同一份配置只允许一个实例，避免抢端口和写坏统计库。
	// 开发模式不做此项限制，便于和正式版或多开发实例同时运行。
	if !devmode.Enabled {
		if info, ok := daemon.LivingInstance(cfgPath); ok {
			return fmt.Errorf("%s 已在运行 (PID %d)", brand.Name, info.PID)
		}
	}

	lg := logx.NewLoggerWithRetention(cfg.LogFile, cfg.RetentionDays())
	defer lg.Close()

	rec, err := stats.NewStatsRecorder(cfg.StatsFile,
		stats.WithRetentionDays(cfg.CallRecordRetentionDays()),
		stats.WithPayloadRetentionDays(cfg.CallPayloadRetentionDays()))
	if err != nil {
		lg.Printf("警告: 打开调用记录文件失败: %v", err)
	}
	if rec != nil {
		defer rec.Close()
	}

	// 凭证文件损坏时拒绝启动，避免静默退回无鉴权状态。
	ks, err := keys.Load(keys.PathForConfig(cfgPath))
	if err != nil {
		return err
	}
	holder := config.NewConfigHolder(cfgPath, cfg)

	// 面板前端产物随二进制嵌入，线上无需额外部署静态文件。
	if opts.Assets == nil {
		return fmt.Errorf("缺少内嵌前端资源")
	}
	static, err := fs.Sub(opts.Assets, "frontend/dist")
	if err != nil {
		return fmt.Errorf("读取内置面板资源失败: %w", err)
	}
	dash, err := web.NewHandler(cfg.StatsFile,
		web.WithConfig(holder),
		web.WithAbout(opts.About),
		web.WithChangelog(opts.Changelog),
		web.WithNotice(opts.Notice),
		web.WithKeys(ks),
		web.WithRecorder(rec),
		web.WithStaticFS(static),
		web.WithAdminToken(adminToken),
	)
	if err != nil {
		return err
	}

	handler := proxy.NewProxy(cfg, lg,
		proxy.WithStats(rec),
		proxy.WithDashboard(dash),
		proxy.WithConfigHolder(holder),
		proxy.WithKeys(ks),
	)

	pidFile := daemon.PIDFilePath(cfgPath)
	myPID := os.Getpid()
	_ = os.Remove(daemon.ResolvePIDFile(cfgPath))
	daemon.RemoveLegacyPIDFiles(cfgPath)
	if err := daemon.WritePIDFile(pidFile, myPID); err != nil {
		lg.Printf("警告: 写入 pid 文件 %s 失败: %v", pidFile, err)
	}
	defer daemon.RemovePIDFileIfMatches(pidFile, myPID)

	srv := &http.Server{
		Addr:              listen,
		Handler:           handler,
		ReadHeaderTimeout: 15 * time.Second,
	}

	lg.Printf("%s %s 启动 | 监听 %s | 配置 %s", brand.Name, opts.Version, listen, cfgPath)
	lg.Printf("面板 http://%s%s | 调用记录 %s", listen, web.Prefix, cfg.StatsFile)
	lg.Printf("运行日志 %s | 保留 %s | 调用记录保留 %s | 调用详情保留 %s",
		cfg.LogFile, retentionLabel(cfg.RetentionDays()), retentionLabel(cfg.CallRecordRetentionDays()),
		retentionLabel(cfg.CallPayloadRetentionDays()))
	if adminToken != "" {
		lg.Printf("管理令牌已启用：面板数据接口需要登录")
	} else if !isLoopbackAddr(listen) {
		lg.Printf("警告: 监听非本机地址但未设置管理令牌，面板写操作只允许本机请求；建议设置 --admin-token 或 %s", adminTokenEnv)
	}

	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
	}

	lg.Printf("收到退出信号，正在关闭")
	// 先关统计记录器，给它所有 SSE 订阅者发结束信号，
	// 否则 srv.Shutdown 要等长连接自然断开直到超时。
	if rec != nil {
		rec.Close()
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	return nil
}

// retentionLabel 把保留天数转成日志里的可读文案。
func retentionLabel(days int) string {
	if days <= 0 {
		return "永久"
	}
	return fmt.Sprintf("%d 天", days)
}

// isLoopbackAddr 判断监听地址是否只绑定本机。
func isLoopbackAddr(addr string) bool {
	host, _, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return false
	}
	host = strings.Trim(host, "[]")
	if host == "" {
		return false
	}
	if ip := net.ParseIP(host); ip != nil {
		return ip.IsLoopback()
	}
	return strings.EqualFold(host, "localhost")
}
