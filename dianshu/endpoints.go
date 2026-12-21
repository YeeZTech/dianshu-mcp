package dianshu

import "strings"

// 服务地址默认指向生产环境，启动时由 SetEndpoints 按运行环境覆盖。
var (
	baseAPIURL         = "https://api.dianshudata.com"
	dataAPIGateway     = "https://data-api.dianshudata.com"
	siteBaseURL        = "https://dianshudata.com"
	downloadCDNBaseURL = "https://d.dianshudata.com"
)

// SetEndpoints 设置站点、API、数据 API 与下载 CDN 的基础地址。
// 空字符串表示保持默认值；去掉尾部斜杠，避免拼接出双斜杠。
func SetEndpoints(api, dataAPI, site, cdn string) {
	setEndpoint(&baseAPIURL, api)
	setEndpoint(&dataAPIGateway, dataAPI)
	setEndpoint(&siteBaseURL, site)
	setEndpoint(&downloadCDNBaseURL, cdn)
}

// SiteBaseURL 返回站点地址，用于 Origin/Referer 与详情页链接。
func SiteBaseURL() string {
	return siteBaseURL
}

// DownloadCDNBaseURL 返回兜底下载 CDN 地址。
func DownloadCDNBaseURL() string {
	return downloadCDNBaseURL
}

// setEndpoint 把非空地址写入包级变量（去掉首尾空白与尾部斜杠）。
func setEndpoint(dst *string, value string) {
	if v := strings.TrimRight(strings.TrimSpace(value), "/"); v != "" {
		*dst = v
	}
}

// LoginEntryURL 返回登录入口地址。
// 生产环境沿用直接打开微信二维码页面；其他环境打开当前站点的 /login 路由，
// 由站点自己带着正确的 SSO client_id、redirect_uri 和 state 跳到对应环境的 SSO。
func LoginEntryURL() string {
	if siteBaseURL == "https://dianshudata.com" {
		return WeChatQRLoginURL
	}
	return siteBaseURL + "/login"
}
