// createStaticData ABI 编码与本地签名的测试。
//
// Author: zhyyao
package chain

import (
	"encoding/hex"
	"encoding/json"
	"math/big"
	"strings"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	ethcrypto "github.com/ethereum/go-ethereum/crypto"
)

func testStaticFields(t *testing.T) CreateStaticDataFields {
	t.Helper()
	return CreateStaticDataFields{
		Hash:      strings.Repeat("ab", 32),
		MetaJSON:  `{"data_hash":"x"}`,
		Price:     12.34,
		PublicKey: strings.Repeat("cd", 64),
		HashSig:   strings.Repeat("ef", 65),
	}
}

func TestEncodeCreateStaticDataLayout(t *testing.T) {
	f := testStaticFields(t)
	enc, err := EncodeCreateStaticData(f)
	if err != nil {
		t.Fatalf("EncodeCreateStaticData: %v", err)
	}
	sel := ethcrypto.Keccak256([]byte(CreateStaticDataSig))[:4]
	if string(enc[:4]) != string(sel) {
		t.Fatalf("selector 不符: %x", enc[:4])
	}
	word := func(i int) []byte { return enc[4+32*i : 4+32*(i+1)] }
	// 槽 0：hash
	if hex.EncodeToString(word(0)) != f.Hash {
		t.Fatalf("hash 槽错误")
	}
	// 槽 1：metaJson 偏移 = 5 个 word
	if new(big.Int).SetBytes(word(1)).Int64() != 160 {
		t.Fatalf("metaJson offset 错误")
	}
	// 槽 2：price = floor(12.34 * 1e6)
	if got := new(big.Int).SetBytes(word(2)).Int64(); got != 12340000 {
		t.Fatalf("price = %d, want 12340000", got)
	}
	// 槽 3/4 偏移随动态段增长：meta 段 = 32 + ceil(len/32)*32
	metaLen := (len(f.MetaJSON) + 31) / 32 * 32
	pubOff := 160 + 32 + metaLen
	if new(big.Int).SetBytes(word(3)).Int64() != int64(pubOff) {
		t.Fatalf("publicKey offset = %d, want %d", new(big.Int).SetBytes(word(3)).Int64(), pubOff)
	}
	// 动态段长度字段
	metaWord := enc[4+160 : 4+160+32]
	if new(big.Int).SetBytes(metaWord).Int64() != int64(len(f.MetaJSON)) {
		t.Fatalf("metaJson 长度字段错误")
	}
}

func TestSignCreateStaticDataRecoverSender(t *testing.T) {
	key, err := ethcrypto.GenerateKey()
	if err != nil {
		t.Fatal(err)
	}
	init := &InitTxResponse{
		Nonce:           7,
		GasPrice:        20000000000,
		GasLimit:        5000000,
		ContractAddress: "0x0123456789012345678901234567890123456789",
		ChainID:         103739,
	}
	f := testStaticFields(t)
	signedHex, err := SignCreateStaticDataTx(init, f, hex.EncodeToString(ethcrypto.FromECDSA(key)))
	if err != nil {
		t.Fatalf("SignCreateStaticDataTx: %v", err)
	}
	raw, err := hex.DecodeString(strings.TrimPrefix(signedHex, "0x"))
	if err != nil {
		t.Fatal(err)
	}
	tx := new(types.Transaction)
	if err := tx.UnmarshalBinary(raw); err != nil {
		t.Fatalf("UnmarshalBinary: %v", err)
	}
	signer := types.NewEIP155Signer(big.NewInt(103739))
	sender, err := types.Sender(signer, tx)
	if err != nil {
		t.Fatalf("Sender: %v", err)
	}
	want := ethcrypto.PubkeyToAddress(key.PublicKey)
	if sender != want {
		t.Fatalf("sender = %s, want %s", sender.Hex(), want.Hex())
	}
	if tx.To().Hex() != strings.ToLower(init.ContractAddress) && common.HexToAddress(init.ContractAddress) != *tx.To() {
		t.Fatalf("to = %v", tx.To())
	}
	if tx.Nonce() != 7 || tx.Gas() != 5000000 || tx.GasPrice().Int64() != 20000000000 {
		t.Fatalf("tx 字段不符: nonce=%d gas=%d price=%d", tx.Nonce(), tx.Gas(), tx.GasPrice())
	}
}

func TestBuildDryRunUsesStringNumbers(t *testing.T) {
	init := &InitTxResponse{
		Nonce: 3, GasPrice: 2000000000, GasLimit: 300000,
		ContractAddress: "0x" + strings.Repeat("11", 20), ChainID: 1314,
	}
	dry, err := BuildCreateStaticDataDryRun(init, testStaticFields(t))
	if err != nil {
		t.Fatal(err)
	}
	if dry["functionName"] != "createStaticData" || dry["nonce"] != "3" || dry["gasPrice"] != "2000000000" || dry["gasLimit"] != "300000" {
		b, _ := json.Marshal(dry)
		t.Fatalf("dry-run 字段不符: %s", b)
	}
	if _, ok := dry["functionEncoder"].(string); !ok {
		t.Fatal("functionEncoder 应为 0x 开头的 hex 字符串")
	}
}

func TestSignRejectsBadAddress(t *testing.T) {
	key, _ := ethcrypto.GenerateKey()
	init := &InitTxResponse{ContractAddress: "0x1234", ChainID: 1}
	if _, err := SignCreateStaticDataTx(init, testStaticFields(t), hex.EncodeToString(ethcrypto.FromECDSA(key))); err == nil {
		t.Fatal("非法合约地址应拒绝签名")
	}
}
