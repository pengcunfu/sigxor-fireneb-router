package cli

import (
	"fmt"
	"io/fs"
	"net/http"
	"time"

	"github.com/pengcunfu/sigxor-router/internal/config"
	"github.com/pengcunfu/sigxor-router/internal/keys"
	"github.com/pengcunfu/sigxor-router/internal/web"
)

// cmdWeb 单独启动统计面板。
//
// 代理运行时可以直接打开代理地址下的 /dashboard/（访问 / 也会跳转过去），
// 这个命令用于代理没在跑时单独查看历史记录。
func cmdWeb(cfgPath string, opts Options, args []string) error {
	flags, _, err := parseFlags(args,
		flagSpec{name: "addr", hasArg: true},
		flagSpec{name: "file", hasArg: true},
	)
	if err != nil {
		return err
	}

	addr := flags["addr"]
	if addr == "" {
		addr = "127.0.0.1:4168"
	}
	statsPath := flags["file"]
	if statsPath == "" {
		statsPath = statsFilePath(cfgPath)
	}

	// 配置读得到才能在面板里切换默认模型，读不到就只做只读统计。
	cfg, err := config.LoadConfig(cfgPath)
	if err != nil {
		fmt.Printf("警告: 读取配置失败，模型切换不可用: %v\n", err)
	}
	holder := config.NewConfigHolder(cfgPath, cfg)
	ks, err := keys.Load(keys.PathForConfig(cfgPath))
	if err != nil {
		return err
	}

	// 面板前端产物已随二进制嵌入，独立启动时也能在浏览器里看到完整面板。
	// 读取失败（例如精简构建没有前端产物）时退回内置提示页。
	var static fs.FS
	if opts.Assets != nil {
		static, _ = fs.Sub(opts.Assets, "frontend/dist")
	}

	handler, err := web.NewHandler(statsPath,
		web.WithConfig(holder),
		web.WithAbout(opts.About),
		web.WithChangelog(opts.Changelog),
		web.WithNotice(opts.Notice),
		web.WithAutostart(cfgPath),
		web.WithKeys(ks),
		web.WithStaticFS(static),
	)
	if err != nil {
		return err
	}

	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 15 * time.Second,
	}

	fmt.Printf("统计面板已启动: http://%s/dashboard/\n", addr)
	fmt.Printf("数据源: %s\n", statsPath)
	fmt.Println("按 Ctrl+C 停止")
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		return err
	}
	return nil
}
