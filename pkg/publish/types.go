// Package publish 实现数据集发布链路：只读体检生成草案、密封封装、DOS 上传、建集与上链。
//
// 发布不可撤销（建数据集 + 上链后开始对外展示），因此严格采用两段式：
// Prepare 只读体检并生成草案；用户确认后 Confirm 才真正执行。
//
// Author: zhyyao
package publish

import (
	"context"
	"time"

	"dianshu-mcp/dianshu"
)

// 发布相关常量。
const (
	// MinPrice 平台允许的最低售价（元）。
	MinPrice = 0.1
	// PollInterval 上链状态轮询间隔。
	PollInterval = 3 * time.Second
	// PollMaxTries 上链状态最大轮询次数（约 3 分钟）。
	PollMaxTries = 60
	// MaxTagsLength 平台数据集标签字段上限。
	MaxTagsLength = 2000
	// DraftTTLMillis 草案有效期（毫秒）。
	DraftTTLMillis = 30 * 60 * 1000
	// DraftDirName 草案目录名，位于输出目录下。
	DraftDirName = "publish-drafts"
)

// Args 发布入参。既是 MCP 工具的入参（由 handler 转换而来），也是草案里冻结的审阅对象。
type Args struct {
	Source               string   `json:"source"`
	Name                 string   `json:"name"`
	Price                float64  `json:"price"`
	Pattern              string   `json:"pattern,omitempty"`
	Description          string   `json:"description,omitempty"`
	Tag                  string   `json:"tag,omitempty"`
	Cover                string   `json:"cover,omitempty"`
	Covers               []string `json:"covers,omitempty"`
	Controllable         bool     `json:"controllable,omitempty"`
	SecurityLevel        string   `json:"securityLevel,omitempty"`
	AuditType            int      `json:"auditType,omitempty"`
	ServerURL            string   `json:"serverUrl,omitempty"`
	ServerPublicKey      string   `json:"serverPublicKey,omitempty"`
	AlgorithmID          int      `json:"algorithmId,omitempty"`
	EstimateAlgorithmIDs []int    `json:"estimateAlgorithmIds,omitempty"`
	RCRFromSeller        float64  `json:"rcrFromSeller,omitempty"`
	DatasetChargeRatio   *float64 `json:"datasetChargeRatio,omitempty"`
	DescFormat           string   `json:"descFormat,omitempty"`
	DescriptionTxt       string   `json:"descriptionTxt,omitempty"`

	// 以下字段由草案生成阶段写入并冻结，调用方不应直接传。
	PKey          string `json:"pkey,omitempty"`
	AlgorithmHash string `json:"algorithmHash,omitempty"`
	ExpectDigest  string `json:"__expectDigest,omitempty"`
	AlgorithmName string `json:"algorithmName,omitempty"`
	PKeySource    string `json:"pkeySource,omitempty"`
}

// CoverItem 封面的规范化描述，用于草案指纹与生成结果展示。
type CoverItem struct {
	Kind  string `json:"kind"` // url | file
	Value string `json:"value"`
	Bytes int64  `json:"bytes,omitempty"`
}

// Deps 发布链路需要的外部依赖。
type Deps struct {
	Token       string
	APIBase     string
	SiteBase    string
	DOSBase     string
	OutputDir   string
	GetUserInfo func(ctx context.Context) (*dianshu.UserInfo, error)
	Log         func(format string, args ...any)
}

// UserKeys 用户钱包私钥与公钥（均无 0x 前缀的小写 hex）。
type UserKeys struct {
	PrivateKey string
	PublicKey  string
	UserNo     string
}

// SourceSnapshot 源文件的快照，用于确认时判断“审过的内容”是否被改过。
type SourceSnapshot struct {
	SourceType string
	FileCount  int
	Bytes      int64
	Digest     string
}

// SealedMeta 密封文件对应的 .meta.json 明文三元组。
type SealedMeta struct {
	DataHash     string `json:"data_hash"`
	HashSig      string `json:"hash_sig"`
	ShuPublicKey string `json:"shu_public_key"`
}

// AuditParam 审计参数（站点发布接口与 estimateAlgorithmList 共同使用）。
type AuditParam struct {
	DataHash               string `json:"dataHash"`
	DataShuPublicKey       string `json:"dataShuPublicKey"`
	EncryptedShuPrivateKey string `json:"encryptedShuPrivateKey"`
	ShuKeyForwardSignature string `json:"shuKeyForwardSignature"`
	AllowedEnclaveHash     string `json:"allowedEnclaveHash"`
}

// EstimateAlgorithmList 发布时附带的评估算法审计参数列表。
type EstimateAlgorithmList struct {
	AlgorithmID int    `json:"algorithmId"`
	AuditParam  string `json:"auditParam"`
	ForwardSig  string `json:"forwardSig"`
}

// 上链结果。
type ChainResult struct {
	TxHash        string `json:"txHash"`
	PublishStatus int    `json:"publishStatus"`
}

// Result 真正发布完成后的结果。
type Result struct {
	DatasetID         int64       `json:"datasetId"`
	DatasetCode       string      `json:"datasetCode"`
	DatasetName       string      `json:"datasetName"`
	DatasetSize       int64       `json:"datasetSize"`       // 封装后大小
	DatasetActualSize int64       `json:"datasetActualSize"` // 明文大小
	SecurityLevel     string      `json:"securityLevel"`
	SealedFileURI     string      `json:"sealedFileUri"`
	MetaFileURI       string      `json:"metaFileUri"`
	DataHash          string      `json:"dataHash"`
	Transaction       ChainResult `json:"transaction"`
	URL               string      `json:"url"`
}
