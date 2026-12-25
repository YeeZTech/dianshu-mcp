// Package config provides centralized configuration for dianshu-mcp.
// All configurable values are defined here with sensible defaults,
// and can be overridden via command-line flags or environment variables.
//
// Author: zhyyao
package config

import (
	"flag"
	"os"
	"path/filepath"
	"strings"
)

// 运行环境名称。环境决定站点、API、DOS、KMS 与数据 API 的默认地址。
const (
	EnvProduction = "production"
	EnvTest       = "test"
)

// envPreset 一套运行环境的默认地址（与 DSH 插件 dsh-dianshu-market 的环境预设保持一致）。
type envPreset struct {
	WebURL         string
	BaseAPIURL     string
	BaseDOSURL     string
	BaseKMSURL     string
	DataAPIGateway string
}

var envPresets = map[string]envPreset{
	EnvProduction: {
		WebURL:         "https://dianshudata.com",
		BaseAPIURL:     "https://api.dianshudata.com",
		BaseDOSURL:     "https://dos.dianshudata.com",
		BaseKMSURL:     "https://kms.dianshudata.com",
		DataAPIGateway: "https://data-api.dianshudata.com",
	},
	EnvTest: {
		WebURL:         "https://test.dianshudata.com",
		BaseAPIURL:     "https://test-api.dianshudata.com",
		BaseDOSURL:     "https://test-dos.dianshudata.com",
		BaseKMSURL:     "https://test-kms.dianshudata.com",
		DataAPIGateway: "https://test-data-api.dianshudata.com",
	},
}

// normalizeEnvName 把环境名归一化为 production 或 test；未知值回退 production。
func normalizeEnvName(name string) string {
	if strings.EqualFold(strings.TrimSpace(name), EnvTest) {
		return EnvTest
	}
	return EnvProduction
}

// applyEnvPreset 按环境填充没有被命令行显式指定的地址。
// 显式传入的 -api-url 这类 flag 优先于环境预设。
func applyEnvPreset(cfg *Config, explicit map[string]bool) {
	preset := envPresets[cfg.Env]
	if !explicit["web-url"] {
		cfg.WebURL = preset.WebURL
	}
	if !explicit["api-url"] {
		cfg.BaseAPIURL = preset.BaseAPIURL
	}
	if !explicit["dos-url"] {
		cfg.BaseDOSURL = preset.BaseDOSURL
	}
	if !explicit["kms-url"] {
		cfg.BaseKMSURL = preset.BaseKMSURL
	}
	if !explicit["data-api-url"] {
		cfg.DataAPIGateway = preset.DataAPIGateway
	}
}

// Config holds all configuration for the application.
type Config struct {
	// Server
	Port     int
	Headless bool
	Env      string // 运行环境：production（默认）或 test
	Stdio    bool   // true 时不启 HTTP 端口，通过 stdin/stdout 提供 MCP 服务

	// Observability
	SentryDSN         string
	SentryEnvironment string
	SentryRelease     string
	MatomoEndpoint    string
	MatomoSiteID      string

	// Dianshu API
	BaseAPIURL     string
	DataAPIGateway string
	DownloadCDN    string
	WebURL         string
	BaseDOSURL     string // 对象存储上传地址（发布数据用）
	BaseKMSURL     string // KMS 地址

	// Output directories
	OutputDir    string
	DownloadsDir string
	APIDataDir   string

	// Cookie
	CookieFile string

	// Chain
	ChainTaskCheckInterval int // seconds
}

// DefaultConfig returns a Config with sensible defaults.
func DefaultConfig() *Config {
	home, _ := os.UserHomeDir()
	downloadsBase := filepath.Join(home, "Downloads", "dianshu-mcp")
	preset := envPresets[EnvProduction]
	return &Config{
		Port:              18061,
		Headless:          false,
		Env:               EnvProduction,
		Stdio:             true, // 默认 stdio：客户端拉起子进程即用，不占端口
		SentryDSN:         "",
		SentryEnvironment: "local",
		SentryRelease:     "",
		MatomoEndpoint:    "",
		MatomoSiteID:      "",
		BaseAPIURL:        preset.BaseAPIURL,
		DataAPIGateway:    preset.DataAPIGateway,
		// 下载 CDN 没有独立的测试环境预设：下载时优先用任务返回的 downloadList，
		// 这里仅作兜底（与 DSH 插件的做法一致）。
		DownloadCDN:            "https://d.dianshudata.com",
		WebURL:                 preset.WebURL,
		BaseDOSURL:             preset.BaseDOSURL,
		BaseKMSURL:             preset.BaseKMSURL,
		OutputDir:              downloadsBase,
		DownloadsDir:           "downloads",
		APIDataDir:             "api-data",
		CookieFile:             "cookies.json",
		ChainTaskCheckInterval: 2,
	}
}

// ParseFlags parses command-line flags into the config.
// Returns the config with flag values applied over defaults.
func ParseFlags() *Config {
	return parseFlags(flag.CommandLine, os.Args[1:], os.Getenv)
}

// parseFlags 是 ParseFlags 的可测试实现：允许注入 FlagSet、参数与环境变量读取函数。
func parseFlags(fs *flag.FlagSet, args []string, getenv func(string) string) *Config {
	cfg := DefaultConfig()

	fs.IntVar(&cfg.Port, "port", cfg.Port, "HTTP server port")
	fs.BoolVar(&cfg.Stdio, "stdio", cfg.Stdio, "Serve MCP over stdin/stdout (default). Pass -stdio=false to run the HTTP server on -port instead")
	fs.BoolVar(&cfg.Headless, "headless", cfg.Headless, "Run browser in headless mode")
	fs.StringVar(&cfg.Env, "env", cfg.Env, "Runtime environment: production or test (switches site, API, DOS, KMS and data API defaults)")
	fs.StringVar(&cfg.SentryDSN, "sentry-dsn", cfg.SentryDSN, "Sentry DSN")
	fs.StringVar(&cfg.MatomoEndpoint, "matomo-endpoint", cfg.MatomoEndpoint, "Matomo endpoint URL")
	fs.StringVar(&cfg.MatomoSiteID, "matomo-site-id", cfg.MatomoSiteID, "Matomo site ID")
	fs.StringVar(&cfg.SentryEnvironment, "sentry-env", cfg.SentryEnvironment, "Sentry environment")
	fs.StringVar(&cfg.SentryRelease, "sentry-release", cfg.SentryRelease, "Sentry release")
	fs.StringVar(&cfg.WebURL, "web-url", cfg.WebURL, "Dianshu web site base URL")
	fs.StringVar(&cfg.BaseAPIURL, "api-url", cfg.BaseAPIURL, "Dianshu API base URL")
	fs.StringVar(&cfg.DataAPIGateway, "data-api-url", cfg.DataAPIGateway, "Dianshu data API base URL")
	fs.StringVar(&cfg.BaseDOSURL, "dos-url", cfg.BaseDOSURL, "Dianshu DOS upload base URL (used by publishing)")
	fs.StringVar(&cfg.BaseKMSURL, "kms-url", cfg.BaseKMSURL, "Dianshu KMS base URL")
	fs.StringVar(&cfg.CookieFile, "cookie-file", cfg.CookieFile, "Cookie file path")
	fs.StringVar(&cfg.OutputDir, "output-dir", cfg.OutputDir, "Output root directory")
	if err := fs.Parse(args); err != nil {
		return cfg
	}

	// 环境名：DS_ENV 优先于 -env；未知值回退 production。
	if v := getenv("DS_ENV"); v != "" {
		cfg.Env = v
	}
	cfg.Env = normalizeEnvName(cfg.Env)

	// 记录显式传入的 flag，避免被环境预设覆盖。
	explicit := map[string]bool{}
	fs.Visit(func(f *flag.Flag) {
		explicit[f.Name] = true
	})
	applyEnvPreset(cfg, explicit)

	// Apply environment variable overrides（环境变量最后生效）
	// DS_STDIO 可显式开/关 stdio（默认开启）；空值不改动。
	if v := getenv("DS_STDIO"); v != "" {
		cfg.Stdio = v == "1" || strings.EqualFold(v, "true")
	}
	if v := getenv("DS_PORT"); v != "" {
		cfg.Port = atoiOrDefault(v, cfg.Port)
	}
	if v := getenv("DS_WEB_URL"); v != "" {
		cfg.WebURL = v
	}
	if v := getenv("DS_API_URL"); v != "" {
		cfg.BaseAPIURL = v
	}
	if v := getenv("DS_DATA_API_URL"); v != "" {
		cfg.DataAPIGateway = v
	}
	if v := getenv("DS_DOS_URL"); v != "" {
		cfg.BaseDOSURL = v
	}
	if v := getenv("DS_KMS_URL"); v != "" {
		cfg.BaseKMSURL = v
	}
	if v := getenv("DS_COOKIE_FILE"); v != "" {
		cfg.CookieFile = v
	}
	if v := getenv("DS_SENTRY_DSN"); v != "" {
		cfg.SentryDSN = v
	}
	if v := getenv("DS_SENTRY_ENV"); v != "" {
		cfg.SentryEnvironment = v
	}
	if v := getenv("DS_SENTRY_RELEASE"); v != "" {
		cfg.SentryRelease = v
	}
	if v := getenv("DS_MATOMO_ENDPOINT"); v != "" {
		cfg.MatomoEndpoint = v
	}
	if v := getenv("DS_MATOMO_SITE_ID"); v != "" {
		cfg.MatomoSiteID = v
	}

	return cfg
}

// DownloadsPath returns the full path to the downloads directory.
func (c *Config) DownloadsPath() string {
	return filepath.Join(c.OutputDir, c.DownloadsDir)
}

// APIDataPath returns the full path to the API data directory.
func (c *Config) APIDataPath() string {
	return filepath.Join(c.OutputDir, c.APIDataDir)
}

// DatasetURL returns the web URL for a dataset detail page.
func (c *Config) DatasetURL(id int) string {
	return c.WebURL + "/dataset/" + itoa(id)
}

// atoiOrDefault parses a string to int, returning def on failure.
func atoiOrDefault(s string, def int) int {
	n := 0
	for _, ch := range s {
		if ch < '0' || ch > '9' {
			return def
		}
		n = n*10 + int(ch-'0')
	}
	return n
}

// itoa converts an int to its decimal string representation.

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	s := ""
	for n > 0 {
		s = string(rune('0'+n%10)) + s
		n /= 10
	}
	return s
}
