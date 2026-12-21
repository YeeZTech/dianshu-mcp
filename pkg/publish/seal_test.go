// 密封文件封装/校验的本机往返测试。
//
// Author: zhyyao
package publish

import (
	"crypto/rand"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	ethcrypto "github.com/ethereum/go-ethereum/crypto"

	"dianshu-mcp/pkg/crypto"
)

// newTestKeypair 生成一对临时密钥（每次测试随机，不硬编码测试私钥）。
func newTestKeypair(t *testing.T) (priv, pub string) {
	t.Helper()
	key, err := ethcrypto.GenerateKey()
	if err != nil {
		t.Fatalf("生成测试私钥失败: %v", err)
	}
	priv = hex.EncodeToString(ethcrypto.FromECDSA(key))
	pub, err = crypto.PublicKeyFromPrivate(priv)
	if err != nil {
		t.Fatalf("推导测试公钥失败: %v", err)
	}
	return priv, pub
}

func TestSealVerifyRoundTrip(t *testing.T) {
	priv, pub := newTestKeypair(t)
	dir := t.TempDir()
	inPath := filepath.Join(dir, "in.bin")
	outPath := filepath.Join(dir, "out.sealed")

	plain := make([]byte, 150000) // 3 个 64KiB 分块
	if _, err := rand.Read(plain); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(inPath, plain, 0o600); err != nil {
		t.Fatal(err)
	}

	res, err := SealFile(inPath, outPath, pub, priv)
	if err != nil {
		t.Fatalf("SealFile: %v", err)
	}
	if res.ItemNumber != 3 {
		t.Fatalf("itemNumber = %d, want 3", res.ItemNumber)
	}
	if res.BlockNumber != 1 {
		t.Fatalf("blockNumber = %d, want 1", res.BlockNumber)
	}
	if res.FileSize != int64(len(plain)) {
		t.Fatalf("fileSize = %d, want %d", res.FileSize, len(plain))
	}
	if len(res.DataHash) != 64 || len(res.HashSig) != 130 {
		t.Fatalf("dataHash/hashSig 长度异常: %d/%d", len(res.DataHash), len(res.HashSig))
	}

	vr, err := VerifySealedFile(outPath, priv)
	if err != nil {
		t.Fatalf("VerifySealedFile: %v", err)
	}
	if !vr.Verified || vr.Bytes != int64(len(plain)) || vr.Items != 3 {
		t.Fatalf("verify result = %+v", vr)
	}
	if vr.DataHash != res.DataHash {
		t.Fatalf("dataHash 不一致: %s vs %s", vr.DataHash, res.DataHash)
	}
}

func TestSealVerifyWrongKeyFails(t *testing.T) {
	priv, pub := newTestKeypair(t)
	otherPriv, _ := newTestKeypair(t)
	dir := t.TempDir()
	inPath := filepath.Join(dir, "in.bin")
	outPath := filepath.Join(dir, "out.sealed")
	_ = os.WriteFile(inPath, []byte("hello sealed"), 0o600)

	if _, err := SealFile(inPath, outPath, pub, priv); err != nil {
		t.Fatalf("SealFile: %v", err)
	}
	if _, err := VerifySealedFile(outPath, otherPriv); err == nil {
		t.Fatal("用错误私钥校验应失败")
	}
}

func TestSealEmptyFileRejected(t *testing.T) {
	priv, pub := newTestKeypair(t)
	dir := t.TempDir()
	inPath := filepath.Join(dir, "empty.bin")
	outPath := filepath.Join(dir, "empty.sealed")
	_ = os.WriteFile(inPath, nil, 0o600)

	if _, err := SealFile(inPath, outPath, pub, priv); err == nil {
		t.Fatal("空文件应拒绝发布")
	}
}

func TestEstimateSealedSize(t *testing.T) {
	// 插件公式：68 + n + 132 * (ceil(n/65536) + 1)
	cases := []struct {
		n, want int64
	}{
		{1, 68 + 1 + 132*2},
		{65536, 68 + 65536 + 132*2},
		{65537, 68 + 65537 + 132*3},
	}
	for _, c := range cases {
		if got := EstimateSealedSize(c.n); got != c.want {
			t.Fatalf("EstimateSealedSize(%d) = %d, want %d", c.n, got, c.want)
		}
	}
}
