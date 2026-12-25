# dianshu-mcp

[English](./README.md) | [简体中文](./README_zh.md)

> - GitHub: https://github.com/YeeZTech/dianshu-mcp
> - Gitee: https://gitee.com/YeeZTech/dianshu-mcp

典枢数据平台（dianshudata.com）的 MCP 服务——为 AI Agent 提供典枢平台的完整操作能力，包括登录、订单管理、数据下载、API 调用、数据集搜索等。

## 部署说明

### 方式一（推荐）：从 Releases 安装

1. 下载最新 Release 的压缩包（根据系统选择）：
   - macOS Apple Silicon（M1/M2/M3）：`macos-arm64.zip`
   - macOS Intel：`macos-amd64.zip`
   - Linux x86_64：`linux-amd64.zip`
   - Linux arm64：`linux-arm64.zip`
   - Windows x86_64：`windows-amd64.zip`
   - Windows arm64：`windows-arm64.zip`
2. 解压后会得到：
   - 可执行文件：`dianshu-mcp`（Windows 为 `dianshu-mcp.exe`）
   - skills 目录：`skills/`

### 方式二：源码编译安装

前提条件：**Go 1.22+**（所有平台）、**Git**

```bash
# 从 GitHub 克隆
git clone https://github.com/YeeZTech/dianshu-mcp.git
# 或从 Gitee 克隆
git clone https://gitee.com/YeeZTech/dianshu-mcp.git

cd dianshu-mcp
go build -o dianshu-mcp .
```

### 启动服务

默认传输为 **stdio**：可执行文件由 Agent 的 MCP 配置直接拉起，用完即退，**不开端口、无需常驻、无需手动启动**。日常使用跳过本节，直接看下面的「导入 Skills & 配置 MCP」。

如需以常驻 HTTP 服务方式运行（远程或多客户端共享接入），显式关闭 stdio：

```bash
./dianshu-mcp -stdio=false -headless=true
```

| 参数 | 默认值 | 说明 |
|------|--------|------|
| `-stdio` | `true` | 通过 stdin/stdout 提供 MCP 服务（默认）；`-stdio=false` 切换为 HTTP 监听（也可用 `DS_STDIO` 覆盖） |
| `-headless` | `false` | `true` = 后台模式（不弹浏览器）；`false` = 前台模式 |
| `-port` | `18061` | HTTP 服务端口（仅 `-stdio=false` 时生效） |
| `-output-dir` | `~/Downloads/dianshu-mcp/` | 自定义输出根目录 |
| `-env` | `production` | 运行环境：`production` / `test`；`test` 会切换站点、API、数据 API、DOS、KMS 的默认地址（也可用 `DS_ENV` 覆盖） |
| `-web-url` | `https://dianshudata.com` | 站点地址（详情页链接与 Origin/Referer，随 `-env` 切换；也可用 `DS_WEB_URL` 覆盖） |
| `-api-url` | `https://api.dianshudata.com` | 典枢 API 地址（随 `-env` 切换；也可用 `DS_API_URL` 覆盖） |
| `-data-api-url` | `https://data-api.dianshudata.com` | 数据 API 地址（随 `-env` 切换；也可用 `DS_DATA_API_URL` 覆盖） |
| `-dos-url` | `https://dos.dianshudata.com` | 发布数据上传地址（对象存储，随 `-env` 切换；也可用 `DS_DOS_URL` 覆盖） |
| `-kms-url` | `https://kms.dianshudata.com` | KMS 地址（随 `-env` 切换；也可用 `DS_KMS_URL` 覆盖） |

环境切换：
- `-env test`（或 `DS_ENV=test`）会把站点、API、数据 API、DOS、KMS 的默认地址切到 test 系列，与 dsh-dianshu-market 插件的环境预设一致。
- 显式传入的 `-api-url`、`-dos-url` 等单个地址优先于环境预设；`DS_*` 环境变量最后生效、优先级最高。
- 环境切换不会改动 cookies 文件，测试环境建议用 `-cookie-file` 单独指定，例如 `./dianshu-mcp -env test -cookie-file cookies-test.json`。
- 下载时优先使用任务返回的 `downloadList` 地址（测试环境由它给出下载域名）；只有取不到时才回退到 `https://d.dianshudata.com`。
- 登录入口也随环境切换：测试环境的 `get_login_qrcode` 会先打开典枢通行证 SSO 页，再自动进入微信扫码页；`open_login_browser` 在测试环境打开 SSO 页（支持扫码或账号密码登录）。

输出目录：
- 数据文件：`~/Downloads/dianshu-mcp/downloads/`
- API 结果：`~/Downloads/dianshu-mcp/api-data/`
- 发布草案：`~/Downloads/dianshu-mcp/publish-drafts/`（含确认码签名密钥，请勿分享）

### 导入 Skills & 配置 MCP

将 `.skill/dianshu/` 复制到对应 Agent 的 skills 目录，然后配置 MCP 连接。两步都必须完成。

以下示例均为默认的 stdio 接入：把 `command` 换成解压后 `dianshu-mcp` 可执行文件的**绝对路径**。若你按上文以 `-stdio=false` 起了常驻 HTTP 服务，则把示例中的服务器条目换成 `"transport": "streamable-http"` + `"url": "http://<服务器地址>:18061/mcp"`（Claude Code 用 `"type"` 字段）。

#### Hermes

**导入 Skills：** `cp -r .skill/dianshu ~/.hermes/skills/`

**配置 MCP（`~/.hermes/config.yaml`）：**
```yaml
mcp_servers:
  dianshu-mcp:
    command: /absolute/path/to/dianshu-mcp
    args: []
```
或通过命令：`hermes config set mcp_servers.dianshu-mcp.command /absolute/path/to/dianshu-mcp`

#### Claude Code

**导入 Skills：** `cp -r .skill/dianshu .claude/skills/`

**配置 MCP（`.claude/settings.json`）：**
```json
{
  "mcpServers": {
    "dianshu-mcp": {
      "command": "/absolute/path/to/dianshu-mcp",
      "args": []
    }
  }
}
```
> ⚠️ Claude Code 的 stdio 配置无需 `type` 字段；若改用 HTTP 接入，需写 `"type": "streamable-http"`，而非 `"transport"`。

#### Cursor

**导入 Skills：** `cp -r .skill/dianshu .cursor/skills/`

**配置 MCP（`.cursor/mcp.json`）：**
```json
{
  "mcpServers": {
    "dianshu-mcp": {
      "command": "/absolute/path/to/dianshu-mcp",
      "args": []
    }
  }
}
```

#### Trae / Trae Solo

**导入 Skills：** `cp -r .skill/dianshu .trae/skills/`

**配置 MCP：** 打开设置 → MCP → 手动添加（类型选本地命令），或编辑 `.trae/mcp.json`：
```json
{
  "mcpServers": {
    "dianshu-mcp": {
      "command": "/absolute/path/to/dianshu-mcp",
      "args": []
    }
  }
}
```

#### WorkBuddy

**导入 Skills：** `cp -r .skill/dianshu .workbuddy/skills/`

**配置 MCP：** 点击侧栏 CodeBuddy Settings → MCP → Add MCP，在 JSON 中添加，或编辑 `.workbuddy/mcp.json`：
```json
{
  "mcpServers": {
    "dianshu-mcp": {
      "command": "/absolute/path/to/dianshu-mcp",
      "args": []
    }
  }
}
```

#### Augment Code

**导入 Skills：** `cp -r .skill/dianshu .augment/skills/`

**配置 MCP（`.augment/mcp.json`）：**
```json
{
  "mcpServers": {
    "dianshu-mcp": {
      "command": "/absolute/path/to/dianshu-mcp",
      "args": []
    }
  }
}
```

#### Windsurf

**导入 Skills：** `cp -r .skill/dianshu .windsurf/skills/`

**配置 MCP（`.windsurf/mcp.json`）：**
```json
{
  "mcpServers": {
    "dianshu-mcp": {
      "command": "/absolute/path/to/dianshu-mcp",
      "args": []
    }
  }
}
```

#### 通义灵码

**导入 Skills：** `cp -r .skill/dianshu .tongyi/skills/`

**配置 MCP：** 右上角头像 → 个人设置 → MCP 服务 → + → 手工添加（类型选本地命令/stdio，填可执行文件绝对路径），或编辑 `.tongyi/mcp.json`：
```json
{
  "mcpServers": {
    "dianshu-mcp": {
      "command": "/absolute/path/to/dianshu-mcp",
      "args": []
    }
  }
}
```

#### VS Code / Cline

**导入 Skills：** `cp -r .skill/dianshu .vscode/skills/`

**配置 MCP（项目根目录 `mcp.json` 或 Cline 扩展设置）：**
```json
{
  "mcpServers": {
    "dianshu-mcp": {
      "command": "/absolute/path/to/dianshu-mcp",
      "args": []
    }
  }
}
```

### 开始使用

Agent 连接成功后，说「登录典枢」即可扫码登录。之后可用自然语言操作：

- 「帮我查已购数据」→ 列出所有订单
- 「下载任务 xxx」→ 自动下载并解密
- 「搜索天气数据集」→ 搜索平台数据
- 「调用小红书 API」→ 调用已购数据 API

---

## 常见问题

### 安装后 Agent 没有加载到 MCP 工具？

Skills 和 MCP 是两个独立配置，漏了任何一个都会失败。逐一确认：

1. Skills 已复制到 Agent 的 skills 目录？
2. MCP 配置文件中已添加 `dianshu-mcp` 条目？stdio 接入确认 `command` 是可执行文件的绝对路径且有执行权限；HTTP 接入确认服务已用 `-stdio=false` 启动、地址端口正确。
3. 重启 Agent

仍不行则手动调用 `check_login_status` 验证连接。

---

## MCP 工具清单（22 个）

### 账户与登录

| 工具 | 说明 |
|------|------|
| `check_login_status` | 检查典枢登录状态 |
| `get_login_qrcode` | 获取微信扫码登录二维码（渲染在聊天中） |
| `wait_login` | 等待扫码完成（配合 get_login_qrcode） |
| `open_login_browser` | 打开浏览器登录（支持扫码+账号密码） |
| `set_token` | 手动保存登录 token（浏览器登录备选） |
| `delete_cookies` | 清除登录态，切换账号 |

### 订单与下载

| 工具 | 说明 |
|------|------|
| `list_orders` | 查询订单列表，支持按类型 / 编号筛选 |
| `list_downloads` | 列出已购买的可下载数据产品 |
| `download_order` | 通过任务编码下载并解密数据文件 |
| `list_purchased_apis` | 列出已购买的数据 API |
| `get_api_detail` | 获取 API 的详细参数信息 |
| `call_api` | 调用已购买的数据 API（自动加解密） |

### 数据集搜索

| 工具 | 说明 |
|------|------|
| `search_datasets` | 按关键词搜索典枢平台数据集 |
| `dataset_detail` | 获取数据集详细信息 |
| `homepage_recommend` | 获取首页推荐（热门 / 高分数据集等） |
| `my_datasets` | 获取我发布的数据集列表（带上下架状态标签，可用 `status` 按 1 已上架 / 2 已下架 / 3 待审核 / 4 审核不通过筛选，`keyword` 按名称筛选） |
| `dataset_listing` | 上架 / 下架自己发布的数据集（`offline` 立即下架；`online` 重新提交审核） |

### 发布数据集（两段式）

| 工具 | 说明 |
|------|------|
| `publish_data` | 生成发布草案和确认码；只读体检，不加密、不上传、不建集、不上链 |
| `publish_confirm` | 用户明确同意后，凭草案 id + 确认码真正执行发布（不可撤销） |

> 发布必须分两步：先调用 `publish_data` 生成草案，把草案完整展示给用户审核；用户明确同意后，才调用 `publish_confirm`。
> 草案 30 分钟有效且只能执行一次；源数据或封面在草案生成后被修改会被拒绝。
> 当前支持公开交付（`SL_PERMISSIVE`）、平台审计或自有服务器审计；暂不支持安全可控交付（`SL_SECURED`）。

### 数据集上下架

- `my_datasets` 会显示每条数据的上下架状态：`已上架` / `已下架` / `待审核` / `审核不通过`，并带上 `下架原因` 或被拒时的 `审核意见`。
- `dataset_listing` 的 `action=offline` 立即下架（不是删除，市场不可见）；`action=online` 重新上架是**提交审核**，状态变为「待审核」，审核通过后才恢复，不是立刻上架。
- 只有「已上架」能下架；只有「已下架 / 审核不通过」能重新上架；审核中的数据集不能操作。

### 个人中心

| 工具 | 说明 |
|------|------|
| `get_my_profile` | 获取当前账号资料 |
| `get_my_wallet` | 获取钱包余额 |
| `list_wallet_transactions` | 查看钱包交易明细 |

---

## 项目结构

```
dianshu-mcp/
├── main.go                  # 入口
├── server.go                # 应用容器
├── routes.go                # HTTP 路由
├── mcp.go                   # MCP 工具注册（22 个工具）
├── config/config.go         # 统一配置
├── logger/logger.go         # 统一日志
├── handler/handler.go       # MCP 处理层（publish.go：发布；listing.go：上下架）
├── service/service.go       # 业务层（publish.go：发布；listing.go：上下架）
├── dianshu/                 # 典枢平台 HTTP 客户端
│   ├── api.go               # API 端点
│   ├── auth.go              # 微信扫码登录
│   ├── browser.go           # go-rod 浏览器
│   ├── cookies.go           # Cookie 持久化
│   ├── types.go             # 数据类型
│   ├── dataset_types.go     # 数据集类型
│   └── dataset_listing.go   # 上下架状态与接口
├── pkg/                     # 独立 SDK 模块（与业务解耦）
│   ├── chain/               # 链上操作（chain.go + signer.go）
│   ├── crypto/              # 加密模块（ECDH+AES-CMAC+AES-GCM）
│   ├── kms/                 # KMS 集成
│   ├── pipeline/            # 下载管线
│   ├── publish/             # 发布管线（密封、草案、DOS 上传、建集与上链）
│   └── sdk/                 # 数据 API SDK
├── .skill/dianshu/  # Agent Skill（主 + 5 子 skill）
├── go.mod / go.sum
└── README.md
```

## 技术栈

- 语言：Go 1.22+
- Web 框架：Gin
- MCP SDK：`github.com/modelcontextprotocol/go-sdk`
- 浏览器自动化：`github.com/go-rod/rod`
- 加密：`github.com/decred/dcrd/dcrec/secp256k1/v4`
- 以太坊连接：`github.com/ethereum/go-ethereum`

## 开发

```bash
go build -o dianshu-mcp .
go fmt ./...
go test ./...
```

## 协议

MIT
