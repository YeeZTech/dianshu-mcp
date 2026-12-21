package dianshu

import "testing"

func TestSetEndpointsTrimsAndApplies(t *testing.T) {
	oldAPI, oldData, oldSite, oldCDN := baseAPIURL, dataAPIGateway, siteBaseURL, downloadCDNBaseURL
	defer func() {
		baseAPIURL, dataAPIGateway, siteBaseURL, downloadCDNBaseURL = oldAPI, oldData, oldSite, oldCDN
	}()

	SetEndpoints("https://test-api.dianshudata.com/", "https://test-data-api.dianshudata.com", "https://test.dianshudata.com/", "")
	if baseAPIURL != "https://test-api.dianshudata.com" {
		t.Fatalf("baseAPIURL = %q", baseAPIURL)
	}
	if dataAPIGateway != "https://test-data-api.dianshudata.com" {
		t.Fatalf("dataAPIGateway = %q", dataAPIGateway)
	}
	if SiteBaseURL() != "https://test.dianshudata.com" {
		t.Fatalf("SiteBaseURL = %q", SiteBaseURL())
	}
	if DownloadCDNBaseURL() != oldCDN {
		t.Fatalf("空的 cdn 参数不应覆盖原值，得到 %q", DownloadCDNBaseURL())
	}

	// 空参数保持原值。
	SetEndpoints("", "", "", "")
	if baseAPIURL != "https://test-api.dianshudata.com" || SiteBaseURL() != "https://test.dianshudata.com" {
		t.Fatalf("空参数不应覆盖已有地址: api=%q site=%q", baseAPIURL, SiteBaseURL())
	}
}

func TestLoginEntryURLProduction(t *testing.T) {
	oldSite := siteBaseURL
	defer func() { siteBaseURL = oldSite }()

	siteBaseURL = "https://dianshudata.com"
	if got := LoginEntryURL(); got != WeChatQRLoginURL {
		t.Fatalf("生产环境应沿用微信二维码页，得到 %q", got)
	}
}

func TestLoginEntryURLTestEnv(t *testing.T) {
	oldSite := siteBaseURL
	defer func() { siteBaseURL = oldSite }()

	siteBaseURL = "https://test.dianshudata.com"
	// 测试环境必须走站点自己的 /login：它会带上对应环境的 client_id、
	// redirect_uri 和 state 再跳转 SSO，手拼 SSO 地址会导致授权码交换失败。
	if got := LoginEntryURL(); got != "https://test.dianshudata.com/login" {
		t.Fatalf("LoginEntryURL = %q", got)
	}
}
