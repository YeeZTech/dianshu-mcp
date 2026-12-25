// Package main is the entry point for dianshu-mcp.
// It provides an MCP server for the Dianshu (典枢) data platform.
//
// Author: zhyyao
package main

import (
	"dianshu-mcp/config"
	"dianshu-mcp/handler"
	"dianshu-mcp/logger"
	"dianshu-mcp/pkg/matomo"
	"dianshu-mcp/pkg/observability"
	"dianshu-mcp/service"
	"strconv"
	"time"

	"github.com/getsentry/sentry-go"
)

// transportName 返回当前配置的传输名称，用于启动日志。
func transportName(cfg *config.Config) string {
	if cfg.Stdio {
		return "stdio"
	}
	return "http:" + itoa(cfg.Port)
}

// itoa 简易整数转字符串。
func itoa(n int) string {
	return strconv.Itoa(n)
}

// main is the application entry point.
func main() {
	cfg := config.ParseFlags()
	observability.ApplySentryDefaults(cfg)
	matomo.ApplyDefaults(cfg)

	logger.Info("dianshu-mcp starting", "transport", transportName(cfg), "headless", cfg.Headless, "env", cfg.Env)

	if observability.InitSentry(cfg) {
		defer sentry.Flush(2 * time.Second)
	}

	svc := service.New(cfg)
	h := handler.NewApp(svc, svc.Matomo())

	srv := newServer(h)
	if cfg.Stdio {
		if err := srv.runStdio(); err != nil {
			logger.Fatal("stdio server failed", "error", err)
		}
		return
	}
	if err := srv.start(cfg); err != nil {
		logger.Fatal("server failed to start", "error", err)
	}
}
