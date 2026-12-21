// 密封文件（.sealed）封装与校验。
//
// 格式（与站点客户端逐字节对齐）：
//
//	重复 { [itemSize:8 LE][cipher_package] }
//	cipher_package = [encrypted][iv:12][generatedPub:64][tag:16]（AAD prefix = 0x02）
//	文件尾部 = blockInfo[32B] × N + header[64B]
//
// 明文每 64KiB 一块，包成 NT item：[4B 保留 0][8B LE len][chunk]，
// data_hash 是从 keccak256("Fidelius") 开始的滚动哈希。
//
// Author: zhyyao
package publish

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"hash"
	"io"
	"os"
	"regexp"

	"golang.org/x/crypto/sha3"

	"dianshu-mcp/pkg/crypto"
)

const (
	sealHeaderSize      = 64
	sealBlockInfoSize   = 32
	sealItemsPerBlock   = 256
	sealPackageTag      = 0x82c4e8d8
	sealMagicHex        = "1fe2ef7f3ed18847"
	sealFileVersion     = 2
	sealHashSeed        = "Fidelius"
	sealMaxItemSize     = 64 * 1024
	sealNTItemHeaderLen = 12
	sealNTRecHeaderLen  = 8
	sealNTRecHeaderSize = 8
)

var (
	hex128Re = regexp.MustCompile(`^[0-9a-fA-F]{128}$`)
	hex64Re  = regexp.MustCompile(`^[0-9a-fA-F]{64}$`)
)

// sealHashResult SealFile 的返回结果。
type sealHashResult struct {
	DataHash     string
	HashSig      string
	ShuPublicKey string
	FileSize     int64 // 明文大小
	ItemNumber   int
	BlockNumber  int
}

func newKeccak() hash.Hash { return sha3.NewLegacyKeccak256() }

// Keccak256 计算拼接后的 keccak256 摘要。
func Keccak256(parts ...[]byte) []byte {
	h := newKeccak()
	for _, p := range parts {
		_, _ = h.Write(p)
	}
	return h.Sum(nil)
}

// toNTItem 把明文分块包成 NT item：[4B 0][8B LE len][chunk]。
func toNTItem(chunk []byte) []byte {
	item := make([]byte, sealNTItemHeaderLen+len(chunk))
	binary.LittleEndian.PutUint64(item[4:12], uint64(len(chunk)))
	copy(item[12:], chunk)
	return item
}

// batchToPackage 把一组 NT item 打成 NT package（交错布局 [len][data]）。
func batchToPackage(items [][]byte) []byte {
	total := 12
	for _, it := range items {
		total += 8 + len(it)
	}
	buf := make([]byte, total)
	binary.LittleEndian.PutUint32(buf[0:4], sealPackageTag)
	binary.LittleEndian.PutUint64(buf[4:12], uint64(len(items)))
	off := 12
	for _, it := range items {
		binary.LittleEndian.PutUint64(buf[off:off+8], uint64(len(it)))
		off += 8
		copy(buf[off:], it)
		off += len(it)
	}
	return buf
}

// encodeBlockInfo 32B block 信息：四个 LE uint64。
func encodeBlockInfo(startItem, endItem, startPos, endPos uint64) []byte {
	buf := make([]byte, sealBlockInfoSize)
	binary.LittleEndian.PutUint64(buf[0:8], startItem)
	binary.LittleEndian.PutUint64(buf[8:16], endItem)
	binary.LittleEndian.PutUint64(buf[16:24], startPos)
	binary.LittleEndian.PutUint64(buf[24:32], endPos)
	return buf
}

// encodeSealHeader 64B 文件头。
func encodeSealHeader(blockNumber, itemNumber uint64, dataHash []byte) []byte {
	buf := make([]byte, sealHeaderSize)
	magic, _ := hex.DecodeString(sealMagicHex)
	copy(buf[0:8], magic)
	binary.LittleEndian.PutUint64(buf[8:16], sealFileVersion)
	binary.LittleEndian.PutUint64(buf[16:24], blockNumber)
	binary.LittleEndian.PutUint64(buf[24:32], itemNumber)
	copy(buf[32:64], dataHash)
	return buf
}

// SealFile 把 inPath 封装成密封文件 outPath。
func SealFile(inPath, outPath, publicKey, privateKey string) (res *sealHashResult, err error) {
	if inPath == "" || outPath == "" {
		return nil, fmt.Errorf("sealFile 需要 inPath 与 outPath")
	}
	if !hex128Re.MatchString(publicKey) {
		return nil, fmt.Errorf("公钥格式异常：需要 128 位十六进制（64 字节裸公钥）")
	}
	if !hex64Re.MatchString(privateKey) {
		return nil, fmt.Errorf("私钥格式异常：需要 64 位十六进制")
	}
	pubHex := lower(publicKey)

	in, err := os.Open(inPath)
	if err != nil {
		return nil, fmt.Errorf("打开源文件失败: %w", err)
	}
	defer in.Close()

	out, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, fmt.Errorf("创建密封文件失败: %w", err)
	}
	closed := false
	defer func() {
		if !closed {
			_ = out.Close()
		}
		if err != nil {
			_ = os.Remove(outPath)
		}
	}()

	rolling := Keccak256([]byte(sealHashSeed))
	var blockInfos [][]byte
	var curBlock []byte
	itemNumber := 0
	filePos := uint64(0)
	var plainSize int64

	chunk := make([]byte, sealMaxItemSize)
	for {
		n, readErr := in.Read(chunk)
		if n > 0 {
			item := toNTItem(chunk[:n])
			rolling = Keccak256(rolling, item)
			pkg := batchToPackage([][]byte{item})
			cipher, encErr := crypto.GenerateEncryptedInput(pubHex, pkg)
			if encErr != nil {
				return nil, fmt.Errorf("加密块失败: %w", encErr)
			}
			lenBuf := make([]byte, 8)
			binary.LittleEndian.PutUint64(lenBuf, uint64(len(cipher)))
			if _, wErr := out.Write(lenBuf); wErr != nil {
				return nil, fmt.Errorf("写入封装文件失败: %w", wErr)
			}
			if _, wErr := out.Write(cipher); wErr != nil {
				return nil, fmt.Errorf("写入封装文件失败: %w", wErr)
			}
			recordSize := uint64(8 + len(cipher))
			startPos := filePos
			filePos += recordSize
			plainSize += int64(n)
			if curBlock == nil {
				curBlock = encodeBlockInfo(uint64(itemNumber), uint64(itemNumber+1), startPos, filePos)
			} else {
				binary.LittleEndian.PutUint64(curBlock[8:16], uint64(itemNumber+1))
				binary.LittleEndian.PutUint64(curBlock[24:32], filePos)
			}
			itemNumber++
			if itemNumber%sealItemsPerBlock == 0 {
				blockInfos = append(blockInfos, curBlock)
				curBlock = nil
			}
		}
		if readErr != nil {
			if readErr == io.EOF {
				break
			}
			return nil, fmt.Errorf("读取源文件失败: %w", readErr)
		}
	}

	if itemNumber == 0 {
		return nil, fmt.Errorf("源文件为空，无法发布 / empty file")
	}
	if curBlock != nil {
		blockInfos = append(blockInfos, curBlock)
	}
	for _, bi := range blockInfos {
		if _, wErr := out.Write(bi); wErr != nil {
			return nil, fmt.Errorf("写入 blockInfo 失败: %w", wErr)
		}
	}
	header := encodeSealHeader(uint64(len(blockInfos)), uint64(itemNumber), rolling)
	if _, wErr := out.Write(header); wErr != nil {
		return nil, fmt.Errorf("写入文件头失败: %w", wErr)
	}
	if wErr := out.Close(); wErr != nil {
		return nil, fmt.Errorf("写入封装文件失败: %w", wErr)
	}
	closed = true

	sig, signErr := crypto.SignMessage(privateKey, rolling)
	if signErr != nil {
		return nil, fmt.Errorf("签名 data_hash 失败: %w", signErr)
	}
	return &sealHashResult{
		DataHash:     hex.EncodeToString(rolling),
		HashSig:      hex.EncodeToString(sig),
		ShuPublicKey: pubHex,
		FileSize:     plainSize,
		ItemNumber:   itemNumber,
		BlockNumber:  len(blockInfos),
	}, nil
}

// VerifyResult 密封文件自检结果。
type VerifyResult struct {
	Bytes    int64
	Items    int
	Verified bool
	DataHash string
}

// VerifySealedFile 用用户私钥解密每个包并重算滚动哈希，校验头部 dataHash。
func VerifySealedFile(filePath, skeyHex string) (*VerifyResult, error) {
	f, err := os.Open(filePath)
	if err != nil {
		return nil, fmt.Errorf("打开密封文件失败: %w", err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("读取密封文件信息失败: %w", err)
	}
	size := st.Size()
	if size < sealHeaderSize {
		return nil, fmt.Errorf("文件太小（%d 字节），不是密封文件", size)
	}
	header := make([]byte, sealHeaderSize)
	if _, err := f.ReadAt(header, size-sealHeaderSize); err != nil {
		return nil, fmt.Errorf("读取密封文件头失败: %w", err)
	}
	magic := hex.EncodeToString(header[0:8])
	if magic != sealMagicHex {
		return nil, fmt.Errorf("不是密封文件：末尾魔数为 %s，期望 %s", magic, sealMagicHex)
	}
	version := binary.LittleEndian.Uint64(header[8:16])
	if version != sealFileVersion {
		return nil, fmt.Errorf("不支持的密封文件版本：%d（期望 %d）", version, sealFileVersion)
	}
	blockNumber := binary.LittleEndian.Uint64(header[16:24])
	itemNumber := binary.LittleEndian.Uint64(header[24:32])
	dataHash := hex.EncodeToString(header[32:64])
	metaSize := int64(sealHeaderSize) + int64(blockNumber)*sealBlockInfoSize
	if size <= metaSize {
		return nil, fmt.Errorf("密封文件只有元信息、没有数据块")
	}
	contentSize := size - metaSize

	rolling := Keccak256([]byte(sealHashSeed))
	offset := int64(0)
	var bytesTotal int64
	items := 0
	lenBuf := make([]byte, 8)
	for offset+8 <= contentSize {
		if _, err := f.ReadAt(lenBuf, offset); err != nil {
			return nil, fmt.Errorf("读取密封记录长度失败: %w", err)
		}
		recordSize := int64(binary.LittleEndian.Uint64(lenBuf))
		offset += 8
		if recordSize <= 0 || offset+recordSize > contentSize {
			return nil, fmt.Errorf("密封文件第 %d 条记录长度非法", items+1)
		}
		cipher := make([]byte, recordSize)
		if _, err := f.ReadAt(cipher, offset); err != nil {
			return nil, fmt.Errorf("读取密封记录失败: %w", err)
		}
		offset += recordSize
		decrypted, err := crypto.DecryptInput(skeyHex, cipher)
		if err != nil {
			return nil, fmt.Errorf("解密块失败（GCM 认证不通过：密文被篡改，或密钥不对）: %w", err)
		}
		plainItems, err := ntPackageToItems(decrypted)
		if err != nil {
			return nil, err
		}
		for _, plain := range plainItems {
			// 还原参与哈希的原始 NT item：前 4 字节恒为 0。
			raw := make([]byte, sealNTItemHeaderLen+len(plain))
			binary.LittleEndian.PutUint64(raw[4:12], uint64(len(plain)))
			copy(raw[12:], plain)
			rolling = Keccak256(rolling, raw)
			bytesTotal += int64(len(plain))
			items++
		}
	}
	if uint64(items) != itemNumber {
		return nil, fmt.Errorf("密封文件 item 数量不一致：头部 %d，实际 %d", itemNumber, items)
	}
	return &VerifyResult{
		Bytes:    bytesTotal,
		Items:    items,
		Verified: hex.EncodeToString(rolling) == dataHash,
		DataHash: dataHash,
	}, nil
}

// ntPackageToItems 解析 NT package 并返回每个 item 去掉 12 字节内层头后的明文。
func ntPackageToItems(pkg []byte) ([][]byte, error) {
	if len(pkg) < 12 {
		return nil, fmt.Errorf("NT 包太短，无法解析")
	}
	tag := binary.LittleEndian.Uint32(pkg[0:4])
	if tag != sealPackageTag {
		return nil, fmt.Errorf("NT 包标记异常：0x%x（期望 0x%x）", tag, uint32(sealPackageTag))
	}
	count := binary.LittleEndian.Uint64(pkg[4:12])
	if count < 1 {
		return nil, fmt.Errorf("NT 包内没有 item")
	}
	cursor := 12
	out := make([][]byte, 0, count)
	for i := 0; i < int(count); i++ {
		if cursor+8 > len(pkg) {
			return nil, fmt.Errorf("NT 包第 %d 项长度越界", i+1)
		}
		n := int(binary.LittleEndian.Uint64(pkg[cursor : cursor+8]))
		cursor += 8
		if n < 0 || cursor+n > len(pkg) {
			return nil, fmt.Errorf("NT 包第 %d 项数据越界", i+1)
		}
		item := pkg[cursor : cursor+n]
		cursor += n
		if len(item) < sealNTItemHeaderLen {
			return nil, fmt.Errorf("item 太短，缺少内层头")
		}
		innerLen := int(binary.LittleEndian.Uint64(item[4:12]))
		body := item[12:]
		if innerLen != len(body) {
			return nil, fmt.Errorf("item 长度字段（%d）与实际数据（%d）不一致", innerLen, len(body))
		}
		out = append(out, body)
	}
	return out, nil
}

// EstimateSealedSize 估算封装后的文件大小（草案阶段不真正加密）。
// 与站点客户端的估算公式一致：68 + 明文大小 + 132 × 块数。
func EstimateSealedSize(plainBytes int64) int64 {
	if plainBytes < 0 {
		plainBytes = 0
	}
	blocks := (plainBytes+sealMaxItemSize-1)/sealMaxItemSize + 1
	return 68 + plainBytes + 132*blocks
}

// lower 把字符串转小写（避免引入 strings 只为一处调用时的重复导入冲突）。
func lower(s string) string {
	b := []byte(s)
	for i := range b {
		if b[i] >= 'A' && b[i] <= 'Z' {
			b[i] += 'a' - 'A'
		}
	}
	return string(b)
}
