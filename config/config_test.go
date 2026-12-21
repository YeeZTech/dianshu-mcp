package config

import (
	"flag"
	"io"
	"testing"
)

// newTestFlagSet 新建独立的 FlagSet，避免测试之间共享全局 flag.CommandLine。
func newTestFlagSet(t *testing.T) *flag.FlagSet {
	t.Helper()
	fs := flag.NewFlagSet("dianshu-mcp-test", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	return fs
}

// noEnv 返回空环境变量。
func noEnv(string) string { return "" }

// envFrom 用 map 模拟环境变量。
func envFrom(m map[string]string) func(string) string {
	return func(key string) string { return m[key] }
}

func TestDefaultConfigIsProduction(t *testing.T) {
	cfg := DefaultConfig()
	if cfg.Env != EnvProduction {
		t.Fatalf("Env = %q, want %q", cfg.Env, EnvProduction)
	}
	if cfg.WebURL != "https://dianshudata.com" || cfg.BaseAPIURL != "https://api.dianshudata.com" {
		t.Fatalf("默认地址不是生产环境: %+v", cfg)
	}
	if cfg.BaseKMSURL != "https://kms.dianshudata.com" || cfg.BaseDOSURL != "https://dos.dianshudata.com" {
		t.Fatalf("默认 KMS/DOS 地址不对: %+v", cfg)
	}
}

func TestParseFlagsTestEnvSwitchesEndpoints(t *testing.T) {
	cfg := parseFlags(newTestFlagSet(t), []string{"-env", "test"}, noEnv)
	if cfg.Env != EnvTest {
		t.Fatalf("Env = %q, want %q", cfg.Env, EnvTest)
	}
	cases := map[string]struct{ got, want string }{
		"WebURL":         {cfg.WebURL, "https://test.dianshudata.com"},
		"BaseAPIURL":     {cfg.BaseAPIURL, "https://test-api.dianshudata.com"},
		"BaseDOSURL":     {cfg.BaseDOSURL, "https://test-dos.dianshudata.com"},
		"BaseKMSURL":     {cfg.BaseKMSURL, "https://test-kms.dianshudata.com"},
		"DataAPIGateway": {cfg.DataAPIGateway, "https://test-data-api.dianshudata.com"},
	}
	for name, c := range cases {
		if c.got != c.want {
			t.Errorf("%s = %q, want %q", name, c.got, c.want)
		}
	}
}

func TestParseFlagsExplicitURLWinsOverEnvPreset(t *testing.T) {
	cfg := parseFlags(newTestFlagSet(t), []string{"-env=test", "-api-url=https://custom.example/api"}, noEnv)
	if cfg.BaseAPIURL != "https://custom.example/api" {
		t.Fatalf("显式 -api-url 被环境预设覆盖了: %q", cfg.BaseAPIURL)
	}
	if cfg.BaseDOSURL != "https://test-dos.dianshudata.com" {
		t.Fatalf("未显式指定的地址应使用 test 预设: %q", cfg.BaseDOSURL)
	}
}

func TestParseFlagsEnvVarOverridesFlag(t *testing.T) {
	cfg := parseFlags(newTestFlagSet(t), []string{"-env=production"}, envFrom(map[string]string{"DS_ENV": "test"}))
	if cfg.Env != EnvTest {
		t.Fatalf("DS_ENV 应覆盖 -env: %q", cfg.Env)
	}
	if cfg.BaseAPIURL != "https://test-api.dianshudata.com" {
		t.Fatalf("DS_ENV=test 后地址没有切到 test: %q", cfg.BaseAPIURL)
	}
}

func TestParseFlagsExplicitEnvVarURLWins(t *testing.T) {
	cfg := parseFlags(newTestFlagSet(t), []string{"-env=test"}, envFrom(map[string]string{
		"DS_API_URL": "https://custom.example/api",
		"DS_KMS_URL": "https://custom.example/kms",
	}))
	if cfg.BaseAPIURL != "https://custom.example/api" {
		t.Fatalf("DS_API_URL 应最后生效: %q", cfg.BaseAPIURL)
	}
	if cfg.BaseKMSURL != "https://custom.example/kms" {
		t.Fatalf("DS_KMS_URL 应最后生效: %q", cfg.BaseKMSURL)
	}
	if cfg.BaseDOSURL != "https://test-dos.dianshudata.com" {
		t.Fatalf("其余地址应仍为 test 预设: %q", cfg.BaseDOSURL)
	}
}

func TestParseFlagsUnknownEnvFallsBackToProduction(t *testing.T) {
	cfg := parseFlags(newTestFlagSet(t), []string{"-env=staging"}, noEnv)
	if cfg.Env != EnvProduction {
		t.Fatalf("未知环境应回退 production，得到 %q", cfg.Env)
	}
	if cfg.BaseAPIURL != "https://api.dianshudata.com" {
		t.Fatalf("未知环境的地址应回退 production: %q", cfg.BaseAPIURL)
	}
}
