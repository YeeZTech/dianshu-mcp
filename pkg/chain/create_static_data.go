// 发布数据集上链：createStaticData 的 ABI 编码、dry-run 参数与本地签名。
//
// 与站点发布逻辑逐字段对齐：
//
//	createStaticData(bytes32 hash, string metaJson, uint256 price, bytes publicKey, bytes hashSig)
//
// price 以 1e-6 元为单位。
//
// Author: zhyyao
package chain

import (
	"encoding/hex"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	ethcrypto "github.com/ethereum/go-ethereum/crypto"
)

// CreateStaticDataSig 发布数据集上链的方法签名。
const CreateStaticDataSig = "createStaticData(bytes32,string,uint256,bytes,bytes)"

var addressRe = regexp.MustCompile(`^[0-9a-fA-F]{40}$`)

// CreateStaticDataFields createStaticData 的五个入参。
type CreateStaticDataFields struct {
	Hash      string
	MetaJSON  string
	Price     float64
	PublicKey string
	HashSig   string
}

func decodeHexExact(name, value string, n int) ([]byte, error) {
	s := value
	if len(s) >= 2 && (s[:2] == "0x" || s[:2] == "0X") {
		s = s[2:]
	}
	if len(s) != n*2 {
		return nil, fmt.Errorf("%s 格式异常：需要 %d 位十六进制", name, n*2)
	}
	b, err := hex.DecodeString(s)
	if err != nil {
		return nil, fmt.Errorf("%s 格式异常：需要 %d 位十六进制", name, n*2)
	}
	return b, nil
}

// uint256Word 把非负整数编码成 32 字节大端。
func uint256Word(v *big.Int) ([]byte, error) {
	if v == nil || v.Sign() < 0 {
		return nil, fmt.Errorf("uint256 不能为负数")
	}
	b := v.Bytes()
	if len(b) > 32 {
		return nil, fmt.Errorf("uint256 溢出 / overflow")
	}
	word := make([]byte, 32)
	copy(word[32-len(b):], b)
	return word, nil
}

// encodeDynamicBytes 编码 bytes：32B 长度 + 数据 + 右补零到 32B 对齐。
func encodeDynamicBytes(data []byte) []byte {
	pad := (32 - len(data)%32) % 32
	buf := make([]byte, 32+len(data)+pad)
	copy(buf[:32], leftPad32(uint64(len(data))))
	copy(buf[32:], data)
	return buf
}

func leftPad32(n uint64) []byte {
	b := make([]byte, 32)
	for i := 31; i >= 0 && n > 0; i-- {
		b[i] = byte(n & 0xff)
		n >>= 8
	}
	return b
}

// EncodeCreateStaticData 生成 createStaticData 的 calldata（selector + ABI 参数）。
func EncodeCreateStaticData(fields CreateStaticDataFields) ([]byte, error) {
	hashBytes, err := decodeHexExact("hash", fields.Hash, 32)
	if err != nil {
		return nil, err
	}
	pubBytes, err := decodeHexExact("publicKey", fields.PublicKey, 64)
	if err != nil {
		return nil, err
	}
	sigBytes, err := decodeHexExact("hashSig", fields.HashSig, 65)
	if err != nil {
		return nil, err
	}
	if math.IsNaN(fields.Price) || math.IsInf(fields.Price, 0) || fields.Price < 0 {
		return nil, fmt.Errorf("price 非法")
	}
	priceUnits := int64(math.Floor(fields.Price * 1_000_000))
	priceWord, err := uint256Word(big.NewInt(priceUnits))
	if err != nil {
		return nil, err
	}

	metaEnc := encodeDynamicBytes([]byte(fields.MetaJSON))
	pubEnc := encodeDynamicBytes(pubBytes)
	sigEnc := encodeDynamicBytes(sigBytes)

	const headSize = 5 * 32
	offMeta := headSize
	offPub := offMeta + len(metaEnc)
	offSig := offPub + len(pubEnc)

	selector := ethcrypto.Keccak256([]byte(CreateStaticDataSig))[:4]
	out := make([]byte, 0, headSize+len(metaEnc)+len(pubEnc)+len(sigEnc)+4)
	out = append(out, selector...)
	out = append(out, hashBytes...)
	out = append(out, leftPad32(uint64(offMeta))...)
	out = append(out, priceWord...)
	out = append(out, leftPad32(uint64(offPub))...)
	out = append(out, leftPad32(uint64(offSig))...)
	out = append(out, metaEnc...)
	out = append(out, pubEnc...)
	out = append(out, sigEnc...)
	return out, nil
}

// BuildCreateStaticDataDryRun 构造 dry-run 请求参数（不广播交易）。
func BuildCreateStaticDataDryRun(init *InitTxResponse, fields CreateStaticDataFields) (map[string]any, error) {
	callData, err := EncodeCreateStaticData(fields)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"functionName":    "createStaticData",
		"contractAddress": init.ContractAddress,
		"nonce":           strconv.Itoa(init.Nonce),
		"gasPrice":        strconv.Itoa(init.GasPrice),
		"gasLimit":        strconv.Itoa(init.GasLimit),
		"functionEncoder": "0x" + hex.EncodeToString(callData),
	}, nil
}

// SignCreateStaticDataTx 用用户私钥对 createStaticData 交易做 EIP-155 本地签名。
func SignCreateStaticDataTx(init *InitTxResponse, fields CreateStaticDataFields, priKeyHex string) (string, error) {
	addrHex := strings.TrimPrefix(strings.TrimPrefix(init.ContractAddress, "0x"), "0X")
	if !addressRe.MatchString(addrHex) {
		return "", fmt.Errorf("contractAddress 非法 / bad address")
	}
	callData, err := EncodeCreateStaticData(fields)
	if err != nil {
		return "", err
	}
	key, err := ethcrypto.HexToECDSA(priKeyHex)
	if err != nil {
		return "", fmt.Errorf("解析私钥失败: %w", err)
	}
	tx := types.NewTransaction(
		uint64(init.Nonce),
		common.HexToAddress(addrHex),
		big.NewInt(0),
		uint64(init.GasLimit),
		big.NewInt(int64(init.GasPrice)),
		callData,
	)
	signed, err := types.SignTx(tx, types.NewEIP155Signer(big.NewInt(int64(init.ChainID))), key)
	if err != nil {
		return "", fmt.Errorf("签名失败: %w", err)
	}
	raw, err := signed.MarshalBinary()
	if err != nil {
		return "", fmt.Errorf("序列化交易失败: %w", err)
	}
	return "0x" + hex.EncodeToString(raw), nil
}
