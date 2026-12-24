// Package main - MCP server initialization and tool registration.
//
// Author: zhyyao

package main

import (
	"context"
	"runtime/debug"

	"dianshu-mcp/handler"
	"dianshu-mcp/logger"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// ── MCP Server ─────────────────────────────────────────

func initMCPServer(h *handler.App) *mcp.Server {
	srv := mcp.NewServer(
		&mcp.Implementation{Name: "dianshu-mcp", Version: "1.0.0"},
		nil,
	)
	registerTools(srv, h)
	logger.Info("MCP server initialized", "tools", 22)
	return srv
}

// boolPtr returns a pointer to the given bool value.
func boolPtr(b bool) *bool { return &b }

// ── Tool Registration ──────────────────────────────────

func registerTools(srv *mcp.Server, h *handler.App) {
	// Auth
	add0(srv, "check_login_status", "检查典枢平台的登录状态", true, false, h.CheckLoginStatus)
	add0(srv, "get_login_qrcode", "获取微信登录二维码（返回 Base64 图片），用户扫码后登录典枢平台", true, false, h.GetLoginQRCode)
	add1(srv, "wait_login", "等待用户扫码完成登录。扫码后调用此工具，会轮询检查登录状态直到成功或超时。超时默认 120 秒。", false, func(ctx context.Context, args handler.WaitLoginArgs) *handler.ToolResult {
		return h.WaitLogin(ctx, args)
	})
	add0(srv, "delete_cookies", "删除 cookies 文件，重置登录状态", false, true, h.DeleteCookies)
	add0(srv, "open_login_browser", "打开可见浏览器窗口进行登录。同时支持微信扫码和账号密码登录，适合无法扫码时使用。调用后浏览器弹窗，用户在浏览器中完成登录即可。", false, false, h.OpenLoginBrowser)
	add1(srv, "set_token", "手动设置登录 token（浏览器登录后使用）。用户在典枢网站登录后，从浏览器 DevTools → localStorage 复制 token 值，通过此工具保存。", false, func(ctx context.Context, args handler.SetTokenArgs) *handler.ToolResult {
		return h.SetToken(ctx, args)
	})

	// Order / Download
	add1(srv, "list_orders", "查询典枢平台的订单列表，支持按类型和订单编号筛选", true, h.ListOrders)
	add1(srv, "list_downloads", "列出已购买的典枢数据产品及下载信息", true, h.ListDownloads)
	add1(srv, "download_order", "通过任务编码下载并解密数据文件", false, h.DownloadOrder)

	// API
	add1(srv, "list_purchased_apis", "列出已购买的典枢 API 产品及调用信息", true, h.ListPurchasedAPIs)
	add1(srv, "get_api_detail", "获取 API 的参数列表。调用后必须把参数列表展示给用户，让用户填写具体值。禁止跳过这一步直接调 call_api。", true, h.GetAPIDetail)
	add1(srv, "call_api", "调用数据 API。params 的每个值必须由用户逐项明确提供。禁止自行推测、编造或使用默认值填充任何参数。", false, h.CallAPI)

	// Dataset
	add1(srv, "search_datasets", "搜索典枢平台上的数据集，可按关键词查找", true, h.SearchDatasets)
	add1(srv, "dataset_detail", "获取典枢数据集的详细信息，需提供数据集 ID", true, h.DatasetDetail)
	add0(srv, "homepage_recommend", "获取典枢平台首页推荐数据", true, false, h.HomepageRecommend)
	add1(srv, "my_datasets", "获取我在典枢平台上发布的数据集列表（含上下架状态）；可用 status 按 1 已上架 / 2 已下架 / 3 待审核 / 4 审核不通过筛选，keyword 按名称筛选", true, h.MyDatasets)
	add1Write(srv, "dataset_listing", "上架 / 下架 / 删除自己发布的数据集。offline 下架（立即生效，市场不可见，不是删除）；online 重新上架（提交审核，状态变「待审核」，审核通过后自动上架，不是立刻恢复）；delete 删除（不可逆，仅已下架或审核不通过的数据可删，已上架需先 offline）。先用 my_datasets 查数据集 ID 与状态；只有用户明确要求下架、重新上架或删除时才调用。", h.DatasetListing)
	add1Write(srv, "edit_dataset", "编辑自己发布的数据集的元数据（名称 / 价格 / 标签 / 说明 / 封面URL / 卖方佣金）。缺省字段沿用线上值；保存后状态变「待审核」（实测确认），需再过一轮平台审核。数据文件本身与文件后缀 pattern 不可改，换文件请重新发布。建议先把要改的字段与影响复述给用户，得到明确要求后再调用。", h.EditDataset)

	// Publish
	add1(srv, "publish_data", "生成数据集发布草案（第一步，只读体检：不加密、不上传、不建集、不上链）。返回草案与 6 位确认码，必须原样展示给用户审核；只有用户明确同意发布后，才可调用 publish_confirm。source 为本地文件或目录的绝对路径；cover 或 covers 至少一张。", true, h.PublishData)
	add1Write(srv, "publish_confirm", "确认并真正发布数据集（第二步，不可撤销：封装→上传→建集→上链）。只能在用户看过 publish_data 草案并明确说「确认发布」之后调用，draftId 与 confirmCode 必须原样使用草案里的值。", h.ConfirmPublish)

	// User
	add0(srv, "get_my_profile", "获取当前登录账号的资料信息", true, false, h.GetMyProfile)
	add0(srv, "get_my_wallet", "获取当前登录账号的钱包余额信息", true, false, h.GetMyWallet)
	add1(srv, "list_wallet_transactions", "查询钱包交易明细，支持分页", true, h.ListWalletTransactions)
}

// ── Helpers ────────────────────────────────────────────

// add0 registers a tool with no arguments.
func add0(srv *mcp.Server, name, desc string, readOnly, destructive bool, fn func(context.Context) *handler.ToolResult) {
	ann := &mcp.ToolAnnotations{Title: name, ReadOnlyHint: readOnly}
	if destructive {
		ann.DestructiveHint = boolPtr(true)
	}
	mcp.AddTool(srv,
		&mcp.Tool{Name: name, Description: desc, Annotations: ann},
		withRecover(name, func(ctx context.Context, req *mcp.CallToolRequest, _ any) (*mcp.CallToolResult, any, error) {
			r := fn(ctx)
			return toCallResult(r), nil, nil
		}),
	)
}

// add1
// add1 registers a tool with one typed argument.
func add1[T any](srv *mcp.Server, name, desc string, readOnly bool, fn func(context.Context, T) *handler.ToolResult) {
	add1Annotated(srv, name, desc, readOnly, false, fn)
}

// add1Write 注册一个带写副作用的单参数工具（标记 destructive，提醒宿主需要用户确认）。
func add1Write[T any](srv *mcp.Server, name, desc string, fn func(context.Context, T) *handler.ToolResult) {
	add1Annotated(srv, name, desc, false, true, fn)
}

// add1Annotated 注册一个单参数工具，并设置只读/破坏性注解。
func add1Annotated[T any](srv *mcp.Server, name, desc string, readOnly, destructive bool, fn func(context.Context, T) *handler.ToolResult) {
	ann := &mcp.ToolAnnotations{Title: name, ReadOnlyHint: readOnly}
	if destructive {
		ann.DestructiveHint = boolPtr(true)
	}
	mcp.AddTool(srv,
		&mcp.Tool{Name: name, Description: desc, Annotations: ann},
		withRecover(name, func(ctx context.Context, req *mcp.CallToolRequest, args T) (*mcp.CallToolResult, any, error) {
			r := fn(ctx, args)
			return toCallResult(r), nil, nil
		}),
	)
}

// withRecover 包装工具 handler 增加 panic 恢复。
// withRecover wraps a tool handler with panic recovery.

func withRecover[T any](name string, fn func(context.Context, *mcp.CallToolRequest, T) (*mcp.CallToolResult, any, error)) func(context.Context, *mcp.CallToolRequest, T) (*mcp.CallToolResult, any, error) {
	return func(ctx context.Context, req *mcp.CallToolRequest, args T) (*mcp.CallToolResult, any, error) {
		defer func() {
			if r := recover(); r != nil {
				logger.Error("tool panic", "tool", name, "panic", r)
				logger.Error("stack trace", "trace", string(debug.Stack()))
			}
		}()
		return fn(ctx, req, args)
		// toCallResult converts a ToolResult to an MCP CallToolResult.
	}
}

// toCallResult 转换 ToolResult 为 MCP CallToolResult。
// toCallResult converts a ToolResult to an MCP CallToolResult.

func toCallResult(r *handler.ToolResult) *mcp.CallToolResult {
	return &mcp.CallToolResult{Content: r.Content, IsError: r.IsError}
}
