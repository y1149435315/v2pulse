package main

import (
	"bufio"
	"context"
	"embed"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"v2pulse/internal/core"
	"v2pulse/internal/monitor"
	"v2pulse/internal/server"
	"v2pulse/internal/store"
)

//go:embed all:web
var embeddedWeb embed.FS

func main() {
	defaultDataDir := defaultAppDataDir()

	webAddr := flag.String("web", "", "Web 控制台监听地址 (默认 127.0.0.1:8787)")
	socksAddr := flag.String("socks", "", "本地 SOCKS5 网关地址 (默认 127.0.0.1:18080)")
	httpAddr := flag.String("http", "", "本地 HTTP 代理地址 (默认 127.0.0.1:18081)")
	corePath := flag.String("core", "", "指定 sing-box / xray 内核可执行文件路径")
	dataDir := flag.String("data", defaultDataDir, "配置与缓存数据目录")
	demoMode := flag.Bool("demo", false, "以内置演示节点数据运行（无需真实订阅和内核，用于预览界面）")
	allowLAN := flag.Bool("lan", false, "允许局域网设备访问 Web 控制台与代理端口")
	flag.Parse()

	ensureTermuxDNSResolver()
	monitor.InitDefaultTLS()

	st := store.New(*dataDir)
	coreMgr := core.NewManager(*dataDir)

	engine, err := monitor.NewEngine(st, coreMgr, *demoMode)
	if err != nil {
		log.Fatalf("初始化引擎失败: %v", err)
	}

	// Apply explicit CLI overrides
	cfg := engine.Config()
	if *webAddr != "" {
		cfg.WebAddr = *webAddr
	}
	if *socksAddr != "" {
		cfg.SocksAddr = *socksAddr
	}
	if *httpAddr != "" {
		cfg.HTTPAddr = *httpAddr
	}
	if *corePath != "" {
		cfg.CoreBinaryPath = *corePath
	}
	if *allowLAN {
		cfg.AllowLAN = true
	}
	if *webAddr != "" || *socksAddr != "" || *httpAddr != "" || *corePath != "" || *allowLAN {
		_, _ = engine.UpdateSettings(cfg)
	}

	if err := engine.Start(); err != nil {
		log.Fatalf("启动网关失败: %v", err)
	}
	defer engine.Stop()

	webSubFS, err := fs.Sub(embeddedWeb, "web")
	if err != nil {
		log.Fatalf("加载内嵌前端失败: %v", err)
	}

	listenWeb := cfg.WebAddr
	if listenWeb == "" {
		listenWeb = "127.0.0.1:8787"
	}
	if cfg.AllowLAN && strings.HasPrefix(listenWeb, "127.0.0.1:") {
		listenWeb = "0.0.0.0:" + strings.TrimPrefix(listenWeb, "127.0.0.1:")
	}

	srv := server.New(engine, webSubFS)
	httpSrv := &http.Server{
		Addr:              listenWeb,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		snap := engine.Snapshot()
		fmt.Println("====================================================")
		fmt.Println("  V2Pulse · 节点实时延迟 & ipx.al 质量监控网关")
		fmt.Println("====================================================")
		fmt.Printf("  Web 控制台 : http://%s\n", displayAddr(listenWeb))
		fmt.Printf("  SOCKS5 网关: %s\n", snap.Status.SocksAddr)
		fmt.Printf("  HTTP 代理  : %s\n", snap.Status.HTTPAddr)
		fmt.Printf("  代理内核   : %s (%s)\n", snap.Status.CoreEngine, statusText(snap.Status.CoreRunning))
		fmt.Printf("  数据目录   : %s\n", *dataDir)
		if *demoMode {
			fmt.Println("  运行模式   : 演示模式 (--demo)")
		}
		fmt.Println("====================================================")
		if err := httpSrv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("Web 服务启动失败: %v", err)
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	log.Println("正在优雅关闭 V2Pulse...")
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(ctx)
}

func defaultAppDataDir() string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ".v2pulse"
	}
	return filepath.Join(home, ".v2pulse")
}

func displayAddr(addr string) string {
	if strings.HasPrefix(addr, "0.0.0.0:") {
		return "127.0.0.1:" + strings.TrimPrefix(addr, "0.0.0.0:")
	}
	return addr
}

func statusText(ok bool) string {
	if ok {
		return "运行中"
	}
	return "未就绪"
}

// ensureTermuxDNSResolver fixes DNS resolution for pure-Go (CGO_ENABLED=0) binaries
// running on Android/Termux where /etc/resolv.conf does not exist.
func ensureTermuxDNSResolver() {
	if _, err := os.Stat("/etc/resolv.conf"); err == nil {
		return
	}

	var servers []string
	if prefix := os.Getenv("PREFIX"); prefix != "" {
		servers = readResolvConf(filepath.Join(prefix, "etc", "resolv.conf"))
	}
	if len(servers) == 0 {
		servers = []string{"223.5.5.5:53", "1.1.1.1:53", "8.8.8.8:53"}
	}

	net.DefaultResolver = &net.Resolver{
		PreferGo: true,
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			d := net.Dialer{Timeout: 3 * time.Second}
			var lastErr error
			for _, srv := range servers {
				conn, err := d.DialContext(ctx, "udp", srv)
				if err == nil {
					return conn, nil
				}
				lastErr = err
			}
			return nil, lastErr
		},
	}
}

func readResolvConf(path string) []string {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var servers []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "nameserver ") {
			fields := strings.Fields(line)
			if len(fields) >= 2 && net.ParseIP(fields[1]) != nil {
				servers = append(servers, net.JoinHostPort(fields[1], "53"))
			}
		}
	}
	return servers
}
