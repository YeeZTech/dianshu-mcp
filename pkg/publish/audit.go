// 发布审计参数：证明“这份数据是我加密的，且只允许指定算法环境解开”。
//
// Author: zhyyao
package publish

import (
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"dianshu-mcp/pkg/crypto"
)

// barePkey 把公钥收敛成 128 位小写裸 hex：去 0x、去未压缩前缀 04。
func barePkey(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "0x"), "0X")
	s = strings.ToLower(s)
	if len(s) == 130 && strings.HasPrefix(s, "04") {
		s = s[2:]
	}
	return s
}

func assertHex(name, value string, n int) error {
	if len(value) != n {
		return fmt.Errorf("%s 格式异常：需要 %d 位十六进制", name, n)
	}
	if _, err := hex.DecodeString(value); err != nil {
		return fmt.Errorf("%s 格式异常：需要 %d 位十六进制", name, n)
	}
	return nil
}

// BuildAuditParam 按站点发布逻辑构造单个算法的审计参数。
//
//	sig    = EIP-191 签名(用户私钥, 典公钥 || 算法哈希)
//	secret = 0x01 前缀的转发密钥包（把用户私钥用典公钥再包一层）
func BuildAuditParam(dataHash, publicKey, privateKey, pkey, algorithmHash string) (*AuditParam, error) {
	publicKey = strings.ToLower(publicKey)
	algorithmHash = strings.ToLower(algorithmHash)
	if err := assertHex("dataHash", dataHash, 64); err != nil {
		return nil, err
	}
	if err := assertHex("publicKey", publicKey, 128); err != nil {
		return nil, err
	}
	if err := assertHex("privateKey", privateKey, 64); err != nil {
		return nil, err
	}
	if err := assertHex("pkey", pkey, 128); err != nil {
		return nil, err
	}
	if err := assertHex("algorithmHash", algorithmHash, 64); err != nil {
		return nil, err
	}

	pkeyBytes, _ := hex.DecodeString(pkey)
	algorithmBytes, _ := hex.DecodeString(algorithmHash)
	msg := make([]byte, 0, len(pkeyBytes)+len(algorithmBytes))
	msg = append(msg, pkeyBytes...)
	msg = append(msg, algorithmBytes...)
	sig, err := crypto.SignMessage(privateKey, msg)
	if err != nil {
		return nil, fmt.Errorf("签名审计参数失败: %w", err)
	}
	_, encryptedSkey, _, err := crypto.GenerateForwardSecretKey(pkey, privateKey)
	if err != nil {
		return nil, fmt.Errorf("加密转发私钥失败: %w", err)
	}
	return &AuditParam{
		DataHash:               dataHash,
		DataShuPublicKey:       publicKey,
		EncryptedShuPrivateKey: hex.EncodeToString(encryptedSkey),
		ShuKeyForwardSignature: hex.EncodeToString(sig),
		AllowedEnclaveHash:     algorithmHash,
	}, nil
}

// BuildEstimateAlgorithmList 为每个选中的评估算法生成一份审计参数。
func BuildEstimateAlgorithmList(algorithms []Algorithm, dataHash, publicKey, privateKey, pkey string) ([]EstimateAlgorithmList, error) {
	out := make([]EstimateAlgorithmList, 0, len(algorithms))
	for _, a := range algorithms {
		audit, err := BuildAuditParam(dataHash, publicKey, privateKey, pkey, a.Hash)
		if err != nil {
			return nil, err
		}
		raw, err := json.Marshal(audit)
		if err != nil {
			return nil, err
		}
		out = append(out, EstimateAlgorithmList{
			AlgorithmID: a.ID,
			AuditParam:  string(raw),
			ForwardSig:  audit.ShuKeyForwardSignature,
		})
	}
	return out, nil
}

// Algorithm 评估算法（/algorithm/QueryAssessmentAlgorithm 返回）。
type Algorithm struct {
	ID            int    `json:"id"`
	AlgorithmName string `json:"algorithmName"`
	Name          string `json:"name"`
	Hash          string `json:"hash"`
}

// DisplayName 返回算法展示名（兼容 algorithmName / name 两种字段）。
func (a Algorithm) DisplayName() string {
	if strings.TrimSpace(a.AlgorithmName) != "" {
		return a.AlgorithmName
	}
	return a.Name
}

// Usable 是否为可用算法（过滤平台占位条目）。
func (a Algorithm) Usable() bool { return a.DisplayName() != "" }
