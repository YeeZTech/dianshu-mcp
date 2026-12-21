// Package dianshu - see README for details.
//
// Author: zhyyao

package dianshu

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/proto"
	"github.com/sirupsen/logrus"
)

// 典枢 SSO 登录页面（同时支持微信扫码和账号密码登录）
const DianshuSSOLoginURL = "https://sso.dianshudata.com/login/oauth/authorize?client_id=fcdfeb6531b13151851f&response_type=code&redirect_uri=https://account.dianshudata.com/callback/&scope=read&state=https://dianshudata.com/callback"

// 微信开放平台 QR 码登录 URL（旧版，仅扫码无密码）
const WeChatQRLoginURL = "https://open.weixin.qq.com/connect/qrconnect?appid=wxb99c7869527dc265&redirect_uri=https://sso.dianshudata.com/callback&scope=snsapi_login&response_type=code&state=P2NsaWVudF9pZD1mY2RmZWI2NTMxYjEzMTUxODUxZiZyZXNwb25zZV90eXBlPWNvZGUmcmVkaXJlY3RfdXJpPWh0dHBzJTNBJTJGJTJGYWNjb3VudC5kaWFuc2h1ZGF0YS5jb20lMkZjYWxsYmFjayUyRiZzY29wZT1yZWFkJnN0YXRlPWh0dHBzJTNBJTJGJTJGZGlhbnNodWRhdGEuY29tJTJGY2FsbGJhY2smYXBwbGljYXRpb249ZGlhbnNodSZwcm92aWRlcj1wcm92aWRlcl9sb2dpbl93ZWNoYXQmbWV0aG9kPXNpZ251cA==#wechat_redirect"

// LoginCheckResult 登录检查结果
type LoginCheckResult struct {
	IsLogin  bool      `json:"isLogin"`
	Nickname string    `json:"nickname,omitempty"`
	UserID   string    `json:"userId,omitempty"`
	UserInfo *UserInfo `json:"userInfo,omitempty"`
	Error    string    `json:"error,omitempty"`
}

// GetLoginQRCode 获取微信登录二维码
func GetLoginQRCode(ctx context.Context, headless bool) ([]byte, string, error) {
	browser, err := NewBrowser(ctx, headless)
	if err != nil {
		return nil, "", fmt.Errorf("启动浏览器失败: %w", err)
	}
	defer browser.Close()

	page, err := NewPage(browser)
	if err != nil {
		return nil, "", fmt.Errorf("创建页面失败: %w", err)
	}
	defer page.Close()

	logrus.Info("正在打开微信登录二维码页面...")
	if err := page.Navigate(LoginEntryURL()); err != nil {
		return nil, "", fmt.Errorf("打开微信二维码页失败: %w", err)
	}
	time.Sleep(5 * time.Second)
	// 测试环境的登录入口是 SSO 账号页，需要再点进微信登录才会出现二维码。
	clickWeChatProvider(page)
	time.Sleep(3 * time.Second)

	screenshot, err := page.Screenshot(true, nil)
	if err != nil {
		return nil, "", fmt.Errorf("截图失败: %w", err)
	}

	text := "请使用微信扫描二维码登录典枢平台\n二维码有效期约 5 分钟"
	return screenshot, text, nil
}

// WaitForWeChatLogin 等待微信扫码登录完成
// 返回所有 cookies（name→value map）
func WaitForWeChatLogin(ctx context.Context, headless bool, timeout time.Duration) (map[string]string, error) {
	browser, err := NewBrowser(ctx, headless)
	if err != nil {
		return nil, fmt.Errorf("启动浏览器失败: %w", err)
	}
	defer browser.Close()

	page, err := NewPage(browser)
	if err != nil {
		return nil, fmt.Errorf("创建页面失败: %w", err)
	}
	defer page.Close()

	logrus.Info("正在打开微信登录二维码页面...")
	if err := page.Navigate(LoginEntryURL()); err != nil {
		return nil, fmt.Errorf("打开微信登录页失败: %w", err)
	}
	time.Sleep(5 * time.Second)

	logrus.Info("等待用户扫码登录（请用微信扫描二维码）...")

	startTime := time.Now()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
			if time.Since(startTime) > timeout {
				return nil, fmt.Errorf("登录超时（%v），请重新获取二维码", timeout)
			}

			urlObj, err := page.Evaluate(&rod.EvalOptions{JS: "() => window.location.href"})
			if err != nil {
				continue
			}
			urlStr := urlObj.Value.String()

			if contains(urlStr, "open.weixin.qq.com") || contains(urlStr, "sso.dianshudata.com/callback") {
				continue
			}

			if contains(urlStr, "dianshudata.com") {
				time.Sleep(3 * time.Second)

				cookieMap := make(map[string]string)

				// 先从 localStorage 拿 token
				tokenObj, err := page.Evaluate(&rod.EvalOptions{JS: "() => localStorage.getItem('token')"})
				if err == nil && tokenObj != nil && tokenObj.Value.String() != "" {
					cookieMap["token"] = tokenObj.Value.String()
					logrus.Info("从 localStorage 获取到 token")
				}

				// 再从 page cookies 拿所有 cookies
				cookies, err := page.Cookies(nil)
				if err == nil {
					for _, c := range cookies {
						cookieMap[c.Name] = c.Value
					}
					logrus.Infof("从 page cookies 获取到 %d 个 cookies", len(cookies))
				}

				// 只要有 token 就算登录成功
				if token, ok := cookieMap["token"]; ok && token != "" {
					return cookieMap, nil
				}

				continue
			}
		}
	}
}

// CheckLoginStatus 检查登录状态
func CheckLoginStatus(ctx context.Context, cookies map[string]string) (*LoginCheckResult, error) {
	if len(cookies) == 0 {
		return &LoginCheckResult{IsLogin: false}, nil
	}

	userInfo, err := GetUserInfo(ctx, cookies)
	if err != nil {
		return &LoginCheckResult{
			IsLogin: false,
			Error:   err.Error(),
		}, nil
	}

	return &LoginCheckResult{
		IsLogin:  true,
		Nickname: userInfo.Nickname,
		UserID:   userInfo.UserID,
		UserInfo: userInfo,
	}, nil
}

// GetLoginQRCodeOnly 仅获取二维码截图，不等待扫码。
func GetLoginQRCodeOnly(ctx context.Context, headless bool) ([]byte, string, error) {
	browser, err := NewBrowser(ctx, headless)
	if err != nil {
		return nil, "", fmt.Errorf("启动浏览器失败: %w", err)
	}
	defer browser.Close()

	page, err := NewPage(browser)
	if err != nil {
		return nil, "", fmt.Errorf("创建页面失败: %w", err)
	}
	defer page.Close()

	if err := page.Navigate(LoginEntryURL()); err != nil {
		return nil, "", fmt.Errorf("打开微信二维码页失败: %w", err)
	}
	time.Sleep(5 * time.Second)
	clickWeChatProvider(page)
	time.Sleep(3 * time.Second)

	screenshot, err := page.Screenshot(true, nil)
	if err != nil {
		return nil, "", fmt.Errorf("截图失败: %w", err)
	}

	return screenshot, "请使用微信扫描二维码登录典枢平台\n二维码有效期约 5 分钟", nil
}

// OpenLoginPage 打开微信登录页面并返回浏览器和页面引用（调用方负责管理生命周期）。
// OpenLoginPage opens the WeChat login page and returns browser + page references.
func OpenLoginPage(ctx context.Context, headless bool) (*rod.Browser, *rod.Page, error) {
	browser, err := NewBrowser(ctx, headless)
	if err != nil {
		return nil, nil, fmt.Errorf("启动浏览器失败: %w", err)
	}

	page, err := NewPage(browser)
	if err != nil {
		browser.Close()
		return nil, nil, fmt.Errorf("创建页面失败: %w", err)
	}

	_ = proto.NetworkSetUserAgentOverride{AcceptLanguage: "zh-CN,zh;q=0.9"}.Call(page)
	if err := page.Navigate(LoginEntryURL()); err != nil {
		browser.Close()
		return nil, nil, fmt.Errorf("打开微信二维码页失败: %w", err)
	}
	// 设置较大的视口以获取更清晰的二维码截图
	_ = page.SetViewport(&proto.EmulationSetDeviceMetricsOverride{Width: 800, Height: 800, DeviceScaleFactor: 2})
	time.Sleep(5 * time.Second)
	// 测试环境会先落到 SSO 密码登录页，自动打开其中的微信扫码入口。
	clickWeChatProvider(page)
	time.Sleep(3 * time.Second)

	return browser, page, nil
}

// clickWeChatProvider 在 SSO 登录页上找到微信登录入口并点击进入微信扫码页。
// 生产环境的登录入口本身就是微信扫码页；测试环境的 SSO 页(新版)用按钮 + 图片、
// 旧版用 a 标签，这里两种都兼容。找不到入口时最多等 10 秒，不影响原流程。
func clickWeChatProvider(page *rod.Page) {
	deadline := time.Now().Add(10 * time.Second)
	for {
		obj, err := page.Evaluate(&rod.EvalOptions{JS: `() => {
			if (location.href.includes('open.weixin.qq.com/connect/qrconnect')) return 'already';
			const a = document.querySelector('a[href*="open.weixin.qq.com/connect/qrconnect"]');
			if (a) { a.click(); return 'clicked'; }
			const img = [...document.querySelectorAll('img')].find(
				e => (e.getAttribute('alt') || '').includes('微信') || (e.getAttribute('src') || '').includes('social_wechat')
			);
			if (img) { (img.closest('button,a') || img).click(); return 'clicked'; }
			return '';
		}`})
		if err == nil && obj != nil {
			switch obj.Value.String() {
			case "already", "clicked":
				return
			}
		}
		if time.Now().After(deadline) {
			return
		}
		time.Sleep(500 * time.Millisecond)
	}
}

// PollLoginPage 轮询登录页面直到用户扫码完成，返回 cookies。
// PollLoginPage polls the login page until user scans QR code.
func PollLoginPage(page *rod.Page, timeout time.Duration) (map[string]string, error) {
	startTime := time.Now()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	for range ticker.C {
		if time.Since(startTime) > timeout {
			return nil, fmt.Errorf("登录超时（%v），请重新获取二维码", timeout)
		}

		urlObj, err := page.Evaluate(&rod.EvalOptions{JS: "() => window.location.href"})
		if err != nil {
			continue
		}
		urlStr := urlObj.Value.String()

		// 还在 SSO 页面或微信授权页，继续等待
		if contains(urlStr, "open.weixin.qq.com") || contains(urlStr, "sso.dianshudata.com") {
			continue
		}

		// 登录成功，跳转到了典枢站内
		if contains(urlStr, "dianshudata.com") {
			// 回调页还要用 URL 里的 code 去换站点 token 并写入 localStorage/cookie，
			// 这一步是异步的，给最多 30 秒等它落盘；期间 token 可能还取不到。
			deadline := time.Now().Add(30 * time.Second)
			for {
				time.Sleep(time.Second)
				cookies, err := CaptureLoginResult(page, nil)
				if err == nil {
					return cookies, nil
				}
				if time.Now().After(deadline) {
					return nil, fmt.Errorf("登录已跳转回站点，但未拿到登录凭证（授权码兑换可能失败），请重新扫码")
				}
			}
		}
	}
	return nil, fmt.Errorf("登录轮询异常退出")
}

// CaptureLoginResult 从已登录页面提取 cookies 和 token。

// WaitForLogin 打开可见浏览器，导航到典枢 SSO 登录页，等待用户扫码或密码登录后返回 cookies。
// WaitForLogin opens a visible browser for login and returns cookies after success.
func WaitForLogin(ctx context.Context, headless bool, timeout time.Duration) (map[string]string, error) {
	browser, err := NewBrowser(ctx, headless)
	if err != nil {
		return nil, fmt.Errorf("启动浏览器失败: %w", err)
	}
	defer browser.Close()

	page, err := NewPage(browser)
	if err != nil {
		return nil, fmt.Errorf("创建页面失败: %w", err)
	}
	defer page.Close()

	_ = proto.NetworkSetUserAgentOverride{AcceptLanguage: "zh-CN,zh;q=0.9"}.Call(page)
	if err := page.Navigate(LoginEntryURL()); err != nil {
		return nil, fmt.Errorf("打开典枢登录页失败: %w", err)
	}
	time.Sleep(3 * time.Second)

	return PollLoginPage(page, timeout)
}

// CaptureLoginResult 从已登录页面提取 cookies 和 token。
// CaptureLoginResult extracts cookies and token from a logged-in page.
func CaptureLoginResult(page *rod.Page, _ map[string]string) (map[string]string, error) {
	cookieMap := make(map[string]string)

	tokenObj, err := page.Evaluate(&rod.EvalOptions{JS: "() => localStorage.getItem('token')"})
	if err == nil && tokenObj != nil {
		if token := strings.TrimSpace(tokenObj.Value.String()); isValidToken(token) {
			cookieMap["token"] = token
			logrus.Info("从 localStorage 获取到 token")
		}
	}

	cookies, err := page.Cookies(nil)
	if err == nil {
		for _, c := range cookies {
			cookieMap[c.Name] = c.Value
		}
		logrus.Infof("从 page cookies 获取到 %d 个 cookies", len(cookies))
	}

	if token := strings.TrimSpace(cookieMap["token"]); isValidToken(token) {
		cookieMap["token"] = token
		return cookieMap, nil
	}

	return nil, fmt.Errorf("未能获取到登录凭证")
}

// isValidToken 判断 localStorage/cookie 里的 token 是否是真正的站点 token。
// localStorage 没有 token 时 JS 返回 null，rod 取值会变成 "<nil>"，必须排除。
func isValidToken(token string) bool {
	if token == "" || token == "<nil>" || token == "null" {
		return false
	}
	return len(token) > 20 && strings.Count(token, ".") == 2
}
