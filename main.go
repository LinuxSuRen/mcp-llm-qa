package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

var version = "dev"

func main() {
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Println(version)
		return
	}
	if err := run(); err != nil {
		slog.Error("服务退出", "error", err)
		os.Exit(1)
	}
}

func run() error {
	home, err := os.UserHomeDir()
	if err != nil {
		return fmt.Errorf("获取用户目录: %w", err)
	}
	listen := flag.String("listen", "127.0.0.1:18100", "HTTP 监听地址")
	dataDir := flag.String("data-dir", filepath.Join(home, ".local", "share", "mcp-llm-qa"), "配置和令牌目录")
	flag.Parse()
	if flag.NArg() != 0 {
		return fmt.Errorf("未知参数: %s", flag.Arg(0))
	}
	store, err := openStore(*dataDir)
	if err != nil {
		return err
	}
	app, err := newApp(store)
	if err != nil {
		return err
	}
	srv := &http.Server{
		Addr: *listen, Handler: app.handler(), ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout: 15 * time.Second, WriteTimeout: 35 * time.Second, IdleTimeout: 60 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.ListenAndServe() }()
	slog.Info("服务启动", "listen", *listen, "data_dir", *dataDir)
	select {
	case err := <-serveErr:
		if err != nil && err != http.ErrServerClosed {
			return err
		}
	case <-ctx.Done():
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return srv.Shutdown(shutdownCtx)
}
