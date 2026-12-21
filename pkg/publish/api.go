// 发布相关的主站 API 客户端。
//
// 与浏览/下载用的 dianshu.APIClient 分开：发布接口参数更贴近站点发布向导，
// 上传与上链的响应也更慢（单请求超时给满 10 分钟）。
//
// Author: zhyyao
package publish

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"dianshu-mcp/pkg/chain"
)

const (
	publishUserAgent   = "Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) DianshuClient/1.0.0"
	publishReqTimeout  = 10 * time.Minute
	publishMaxRespHead = 200
)

// APIClient 发布接口客户端。
type APIClient struct {
	base  string
	site  string
	token string
	hc    *http.Client
}

// NewAPIClient 创建发布客户端。site 用来拼 Origin/Referer。
func NewAPIClient(base, site, token string) *APIClient {
	return &APIClient{
		base:  strings.TrimRight(strings.TrimSpace(base), "/"),
		site:  strings.TrimRight(strings.TrimSpace(site), "/"),
		token: token,
		hc:    &http.Client{},
	}
}

type apiEnvelope struct {
	ResultCode int             `json:"resultCode"`
	ResultDesc string          `json:"resultDesc"`
	Message    string          `json:"message"`
	Data       json.RawMessage `json:"data"`
}

func trimHead(s string, n int) string {
	s = strings.TrimSpace(s)
	if len(s) > n {
		return s[:n]
	}
	return s
}

func (c *APIClient) post(ctx context.Context, path string, body any, errPrefix string) (json.RawMessage, error) {
	if c.token == "" {
		return nil, fmt.Errorf("未登录：发布数据需要典枢登录态")
	}
	rawBody, err := json.Marshal(body) // body 为 nil 时得到 "null"，与站点请求一致
	if err != nil {
		return nil, fmt.Errorf("序列化请求体失败: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, publishReqTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+path, bytes.NewReader(rawBody))
	if err != nil {
		return nil, fmt.Errorf("创建请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", publishUserAgent)
	req.Header.Set("Origin", c.site)
	req.Header.Set("Referer", c.site+"/")
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("token", c.token)

	resp, err := c.hc.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%s: 请求超时或已取消 / cancelled", errPrefix)
		}
		return nil, fmt.Errorf("%s: 请求失败: %w", errPrefix, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("%s: 读取响应失败: %w", errPrefix, err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d %s", errPrefix, resp.StatusCode, trimHead(string(raw), publishMaxRespHead))
	}
	var env apiEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return nil, fmt.Errorf("%s: 响应不是合法 JSON", errPrefix)
	}
	if env.ResultCode != 100 {
		reason := env.ResultDesc
		if reason == "" {
			reason = env.Message
		}
		if reason == "" {
			reason = trimHead(string(raw), publishMaxRespHead)
		}
		return nil, fmt.Errorf("%s: %s（resultCode=%d）", errPrefix, reason, env.ResultCode)
	}
	return env.Data, nil
}

// TrusteeshipAlgorithm 托管算法（/data/trusteeship/list），publicKey 是平台 PKEY。
type TrusteeshipAlgorithm struct {
	ID        int    `json:"id"`
	PublicKey string `json:"publicKey"`
	UploadURL string `json:"uploadUrl"`
}

// GetAlgorithmList 查询托管算法列表。
func (c *APIClient) GetAlgorithmList(ctx context.Context) ([]TrusteeshipAlgorithm, error) {
	data, err := c.post(ctx, "/data/trusteeship/list", nil, "查询托管算法失败")
	if err != nil {
		return nil, err
	}
	var out []TrusteeshipAlgorithm
	if len(data) > 0 && string(data) != "null" {
		if err := json.Unmarshal(data, &out); err != nil {
			return nil, fmt.Errorf("解析托管算法列表失败: %w", err)
		}
	}
	return out, nil
}

// GetAssessmentAlgorithm 查询评估算法。pattern 是文件后缀（zip / csv / txt…）。
func (c *APIClient) GetAssessmentAlgorithm(ctx context.Context, pattern, securityLevel string) ([]Algorithm, error) {
	body := map[string]any{"pattern": pattern}
	if securityLevel != "" {
		body["securityLevel"] = securityLevel
	}
	data, err := c.post(ctx, "/algorithm/QueryAssessmentAlgorithm", body, "查询评估算法失败")
	if err != nil {
		return nil, err
	}
	var out []Algorithm
	if len(data) > 0 && string(data) != "null" {
		if err := json.Unmarshal(data, &out); err != nil {
			return nil, fmt.Errorf("解析评估算法列表失败: %w", err)
		}
	}
	return out, nil
}

// PutDataResult 建数据集接口返回值。
type PutDataResult struct {
	DatasetID   int64  `json:"datasetId"`
	DatasetCode string `json:"datasetCode"`
}

// PutData 调用 /dataset/new/save 创建数据集。
func (c *APIClient) PutData(ctx context.Context, body map[string]any) (*PutDataResult, error) {
	data, err := c.post(ctx, "/dataset/new/save", body, "发布数据失败")
	if err != nil {
		return nil, err
	}
	var out PutDataResult
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("解析发布结果失败: %w", err)
	}
	if out.DatasetID == 0 || out.DatasetCode == "" {
		return nil, fmt.Errorf("发布接口没有返回 datasetId/datasetCode")
	}
	return &out, nil
}

// UploadFile 上传封面/图片到站点图床，返回 https 地址。
func (c *APIClient) UploadFile(ctx context.Context, filePath string) (string, error) {
	if c.token == "" {
		return "", fmt.Errorf("未登录：发布数据需要典枢登录态")
	}
	content, err := os.ReadFile(filePath)
	if err != nil {
		return "", fmt.Errorf("读取上传文件失败: %w", err)
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, err := mw.CreateFormFile("file", filepath.Base(filePath))
	if err != nil {
		return "", fmt.Errorf("构建上传表单失败: %w", err)
	}
	if _, err := part.Write(content); err != nil {
		return "", fmt.Errorf("构建上传表单失败: %w", err)
	}
	if err := mw.Close(); err != nil {
		return "", fmt.Errorf("构建上传表单失败: %w", err)
	}
	ctx, cancel := context.WithTimeout(ctx, publishReqTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.base+"/common/upload", &buf)
	if err != nil {
		return "", fmt.Errorf("创建上传请求失败: %w", err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("User-Agent", publishUserAgent)
	req.Header.Set("Origin", c.site)
	req.Header.Set("Referer", c.site+"/")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("token", c.token)

	resp, err := c.hc.Do(req)
	if err != nil {
		return "", fmt.Errorf("上传文件失败: %w", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return "", fmt.Errorf("上传文件失败: 读取响应失败: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("上传文件失败: HTTP %d %s", resp.StatusCode, trimHead(string(raw), publishMaxRespHead))
	}
	var env apiEnvelope
	if err := json.Unmarshal(raw, &env); err != nil {
		return "", fmt.Errorf("上传文件失败: 响应不是合法 JSON")
	}
	if env.ResultCode != 100 || len(env.Data) == 0 || string(env.Data) == "null" {
		reason := env.ResultDesc
		if reason == "" {
			reason = "服务端未返回地址"
		}
		return "", fmt.Errorf("上传文件失败: %s", reason)
	}
	urlValue, ok := extractUploadURL(env.Data)
	if !ok || !(strings.HasPrefix(urlValue, "http://") || strings.HasPrefix(urlValue, "https://")) {
		return "", fmt.Errorf("上传文件失败: 服务端返回的地址不可用（%s）", trimHead(string(env.Data), 120))
	}
	return urlValue, nil
}

func extractUploadURL(data json.RawMessage) (string, bool) {
	var s string
	if err := json.Unmarshal(data, &s); err == nil && s != "" {
		return s, true
	}
	var obj struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(data, &obj); err == nil && obj.URL != "" {
		return obj.URL, true
	}
	var arr []struct {
		URL string `json:"url"`
	}
	if err := json.Unmarshal(data, &arr); err == nil && len(arr) > 0 && arr[0].URL != "" {
		return arr[0].URL, true
	}
	return "", false
}

// InitDataTransaction 初始化 createStaticData 上链交易。
func (c *APIClient) InitDataTransaction(ctx context.Context) (*chain.InitTxResponse, error) {
	data, err := c.post(ctx, "/chain/transaction/initDataTransaction", map[string]any{"functionName": "createStaticData"}, "初始化链上交易失败")
	if err != nil {
		return nil, err
	}
	var out chain.InitTxResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("解析初始化链上交易响应失败: %w", err)
	}
	return &out, nil
}

// DryRunDataTransaction 估算 gas（不发广播）。
func (c *APIClient) DryRunDataTransaction(ctx context.Context, params map[string]any) error {
	_, err := c.post(ctx, "/chain/transaction/dryRunDataTransaction", params, "链上交易 dry-run 失败")
	return err
}

// SendDataTransaction 发送已签名的 createStaticData 交易。
func (c *APIClient) SendDataTransaction(ctx context.Context, datasetCode, signedTx string) (*chain.SendTxResponse, error) {
	body := map[string]any{
		"UUID":                datasetCode,
		"signedTransactionTx": signedTx,
		"functionName":        "createStaticData",
	}
	data, err := c.post(ctx, "/chain/transaction/sendDataTransaction", body, "发送链上交易失败")
	if err != nil {
		return nil, err
	}
	var out chain.SendTxResponse
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("解析发送链上交易响应失败: %w", err)
	}
	return &out, nil
}

// CheckDatasetStatus 查询数据集上链状态。publishStatus：0/1 待处理，2 成功，3 失败。
func (c *APIClient) CheckDatasetStatus(ctx context.Context, datasetCode string) (int, error) {
	data, err := c.post(ctx, "/dataset/check/dataset", map[string]any{"datasetCode": datasetCode}, "查询数据集状态失败")
	if err != nil {
		return 0, err
	}
	var out struct {
		PublishStatus int `json:"publishStatus"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return 0, fmt.Errorf("解析数据集状态响应失败: %w", err)
	}
	return out.PublishStatus, nil
}
