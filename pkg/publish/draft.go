// 发布草案的本机持久化。
//
// 草案 = 用户审过的完整参数快照；确认发布时必须原样执行这份快照，不能重新挑选参数。
// 文件用 HMAC-SHA256 签名防篡改，确认码只存哈希，确认时原子重命名占用（只能执行一次）。
//
// Author: zhyyao
package publish

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const draftCodeAlphabet = "23456789ABCDEFGHJKLMNPQRSTUVWXYZ"

var (
	draftIDRe = regexp.MustCompile(`^[a-f0-9]{32}$`)
)

// Draft 草案文件内容。
type Draft struct {
	Version             int         `json:"version"`
	DraftID             string      `json:"draftId"`
	CodeHash            string      `json:"codeHash"`
	CreatedAt           int64       `json:"createdAt"`
	ExpiresAt           int64       `json:"expiresAt"`
	Source              string      `json:"source"`
	SourceType          string      `json:"sourceType"`
	FileCount           int         `json:"fileCount"`
	PlainBytes          int64       `json:"plainBytes"`
	SealedBytesEstimate int64       `json:"sealedBytesEstimate"`
	SnapshotDigest      string      `json:"snapshotDigest"`
	CoversDigest        string      `json:"coversDigest"`
	CodeFails           int         `json:"codeFails,omitempty"`
	CoverItems          []CoverItem `json:"coverItems"`
	Args                Args        `json:"args"`

	// 展示用信息（来自 Prepare 阶段的查询结果）。
	AlgorithmName string `json:"algorithmName,omitempty"`
	PKeySource    string `json:"pkeySource,omitempty"`

	// Sig 对除自身外的字段做 HMAC-SHA256。
	Sig string `json:"sig,omitempty"`
}

// PrepareResult 生成草案的结果。
type PrepareResult struct {
	Draft       *Draft
	ConfirmCode string
	// EnvAPI/EnvDOS 展示用：让用户先确认「发到哪儿」。
	EnvAPI string
	EnvDOS string
}

func draftsDir(outputDir string) string {
	if strings.TrimSpace(outputDir) == "" {
		outputDir = filepath.Join(os.TempDir(), "dianshu-mcp")
	}
	return filepath.Join(outputDir, DraftDirName)
}

func draftKeyPath(outputDir string) string {
	return filepath.Join(draftsDir(outputDir), ".publish-draft-key")
}

// loadOrCreateKey 读取或创建草案签名密钥（0600）。
func loadOrCreateKey(outputDir string) ([]byte, error) {
	keyPath := draftKeyPath(outputDir)
	if data, err := os.ReadFile(keyPath); err == nil {
		key, decErr := hex.DecodeString(strings.TrimSpace(string(data)))
		if decErr != nil || len(key) != 32 {
			return nil, fmt.Errorf("草案签名密钥文件损坏：%s", keyPath)
		}
		return key, nil
	}
	if err := os.MkdirAll(draftsDir(outputDir), 0o700); err != nil {
		return nil, fmt.Errorf("创建草案目录失败: %w", err)
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("生成草案签名密钥失败: %w", err)
	}
	f, err := os.OpenFile(keyPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		// 并发创建：另一个进程先写了，读它的。
		if os.IsExist(err) {
			return loadOrCreateKey(outputDir)
		}
		return nil, fmt.Errorf("写入草案签名密钥失败: %w", err)
	}
	if _, err := f.WriteString(hex.EncodeToString(key) + "\n"); err != nil {
		_ = f.Close()
		return nil, fmt.Errorf("写入草案签名密钥失败: %w", err)
	}
	_ = f.Close()
	return key, nil
}

func draftSigPayload(d *Draft) ([]byte, error) {
	c := *d
	c.Sig = ""
	return json.Marshal(&c)
}

func signDraft(d *Draft, key []byte) error {
	payload, err := draftSigPayload(d)
	if err != nil {
		return err
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(payload)
	d.Sig = hex.EncodeToString(mac.Sum(nil))
	return nil
}

func verifyDraftSig(d *Draft, key []byte) bool {
	payload, err := draftSigPayload(d)
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write(payload)
	want := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(want), []byte(d.Sig))
}

// GenerateDraftID 生成 32 位 hex 的草案 id。
func GenerateDraftID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	return hex.EncodeToString(b)
}

// GenerateConfirmCode 生成 6 位确认码（字母表去掉了 0/O/1/I 等易混字符）。
func GenerateConfirmCode() string {
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		return ""
	}
	out := make([]byte, 6)
	for i := range b {
		out[i] = draftCodeAlphabet[int(b[i])%len(draftCodeAlphabet)]
	}
	return string(out)
}

// HashCode 计算确认码哈希（大小写不敏感）。
func HashCode(code string) string {
	sum := sha256.Sum256([]byte(strings.ToUpper(strings.TrimSpace(code))))
	return hex.EncodeToString(sum[:])
}

// SaveDraft 保存草案（原子写：先写临时文件再 rename）。
func SaveDraft(outputDir string, d *Draft) (string, error) {
	if d.Version == 0 {
		d.Version = 1
	}
	key, err := loadOrCreateKey(outputDir)
	if err != nil {
		return "", err
	}
	if err := signDraft(d, key); err != nil {
		return "", fmt.Errorf("签名草案失败: %w", err)
	}
	data, err := json.MarshalIndent(d, "", "  ")
	if err != nil {
		return "", fmt.Errorf("序列化草案失败: %w", err)
	}
	dir := draftsDir(outputDir)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("创建草案目录失败: %w", err)
	}
	file := filepath.Join(dir, d.DraftID+".json")
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return "", fmt.Errorf("写入草案失败: %w", err)
	}
	if err := os.Rename(tmp, file); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("写入草案失败: %w", err)
	}
	return file, nil
}

// LoadDraft 读取并校验草案（签名、有效期）。任何异常都返回统一的“不存在或已过期”错误。
func LoadDraft(outputDir, draftID string) (*Draft, string, error) {
	draftID = strings.ToLower(strings.TrimSpace(draftID))
	if !draftIDRe.MatchString(draftID) {
		return nil, "", fmt.Errorf("发布草案不存在或已过期（默认 30 分钟），请重新生成草案再确认")
	}
	file := filepath.Join(draftsDir(outputDir), draftID+".json")
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, "", fmt.Errorf("发布草案不存在或已过期（默认 30 分钟），请重新生成草案再确认")
	}
	var d Draft
	if err := json.Unmarshal(data, &d); err != nil {
		return nil, "", fmt.Errorf("发布草案不存在或已过期（默认 30 分钟），请重新生成草案再确认")
	}
	key, err := loadOrCreateKey(outputDir)
	if err != nil {
		return nil, "", err
	}
	if !verifyDraftSig(&d, key) || d.DraftID != draftID || d.ExpiresAt <= time.Now().UnixMilli() {
		_ = os.Remove(file)
		return nil, "", fmt.Errorf("发布草案不存在或已过期（默认 30 分钟），请重新生成草案再确认")
	}
	return &d, file, nil
}

// ClaimDraft 核对确认码并原子占用草案（.json → .running）。
// 确认码连续错误 5 次会删除草案。
func ClaimDraft(outputDir, draftID, confirmCode string) (*Draft, error) {
	d, file, err := LoadDraft(outputDir, draftID)
	if err != nil {
		return nil, err
	}
	if d.CodeHash != HashCode(confirmCode) {
		d.CodeFails++
		if d.CodeFails >= 5 {
			_ = os.Remove(file)
			return nil, fmt.Errorf("确认码错误次数过多，草案已作废，请重新生成草案")
		}
		if _, saveErr := SaveDraft(outputDir, d); saveErr != nil {
			return nil, saveErr
		}
		return nil, fmt.Errorf("确认码错误（还可重试 %d 次）", 5-d.CodeFails)
	}
	running := strings.TrimSuffix(file, ".json") + ".running"
	if err := os.Rename(file, running); err != nil {
		return nil, fmt.Errorf("这份草案已经执行过或正在执行，不能重复发布（请重新生成草案）")
	}
	return d, nil
}

// DiscardRunning 发布成功后删除已占用的草案。
func DiscardRunning(outputDir, draftID string) {
	_ = os.Remove(filepath.Join(draftsDir(outputDir), strings.ToLower(draftID)+".running"))
}
