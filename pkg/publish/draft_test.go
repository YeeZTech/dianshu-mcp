// 发布草案持久化/确认码/原子占用的测试。
//
// Author: zhyyao
package publish

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
)

func newTestDraft() *Draft {
	now := time.Now().UnixMilli()
	return &Draft{
		Version:    1,
		DraftID:    GenerateDraftID(),
		CodeHash:   HashCode("ABC234"),
		CreatedAt:  now,
		ExpiresAt:  now + DraftTTLMillis,
		Source:     "/tmp/source",
		SourceType: "file",
		FileCount:  1,
		PlainBytes: 10,
	}
}

func TestDraftSaveLoadAndClaim(t *testing.T) {
	dir := t.TempDir()
	d := newTestDraft()
	if _, err := SaveDraft(dir, d); err != nil {
		t.Fatalf("SaveDraft: %v", err)
	}

	loaded, _, err := LoadDraft(dir, strings.ToUpper(d.DraftID))
	if err != nil {
		t.Fatalf("LoadDraft: %v", err)
	}
	if loaded.DraftID != d.DraftID {
		t.Fatalf("draftId 不一致")
	}

	// 错误确认码：不计占用，只累计次数。
	if _, err := ClaimDraft(dir, d.DraftID, "WRONG2"); err == nil || !strings.Contains(err.Error(), "确认码错误") {
		t.Fatalf("错误确认码应报错，got %v", err)
	}
	if _, _, err := LoadDraft(dir, d.DraftID); err != nil {
		t.Fatalf("错误确认码不应作废草案: %v", err)
	}

	// 正确确认码（大小写不敏感）：占用为 .running。
	if _, err := ClaimDraft(dir, d.DraftID, "abc234"); err != nil {
		t.Fatalf("ClaimDraft: %v", err)
	}
	// 二次确认：草案已被占用，不能再发布。
	if _, err := ClaimDraft(dir, d.DraftID, "ABC234"); err == nil {
		t.Fatal("已占用的草案不得重复确认")
	}
	// 清理 .running。
	DiscardRunning(dir, d.DraftID)
	if _, err := os.Stat(draftsDir(dir) + "/" + d.DraftID + ".running"); !os.IsNotExist(err) {
		t.Fatalf("DiscardRunning 后文件应不存在: %v", err)
	}
}

func TestDraftWrongCodeDeletesAfterFive(t *testing.T) {
	dir := t.TempDir()
	d := newTestDraft()
	if _, err := SaveDraft(dir, d); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		if _, err := ClaimDraft(dir, d.DraftID, "ZZZZZZ"); err == nil {
			t.Fatalf("第 %d 次错误确认码应失败", i+1)
		}
	}
	if _, _, err := LoadDraft(dir, d.DraftID); err == nil {
		t.Fatal("连续 5 次确认码错误后草案应作废")
	}
}

func TestDraftTamperDetected(t *testing.T) {
	dir := t.TempDir()
	d := newTestDraft()
	if _, err := SaveDraft(dir, d); err != nil {
		t.Fatal(err)
	}
	// 篡改草案文件里的明文字节数（不改签名）。
	path := draftsDir(dir) + "/" + d.DraftID + ".json"
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	m["plainBytes"] = 99
	tampered, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, tampered, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadDraft(dir, d.DraftID); err == nil {
		t.Fatal("被篡改的草案应校验失败")
	}
}

func TestDraftExpired(t *testing.T) {
	dir := t.TempDir()
	d := newTestDraft()
	d.ExpiresAt = time.Now().UnixMilli() - 1
	if _, err := SaveDraft(dir, d); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadDraft(dir, d.DraftID); err == nil {
		t.Fatal("过期草案应无效")
	}
}

func TestDraftGeneratedCodeFormat(t *testing.T) {
	for i := 0; i < 20; i++ {
		code := GenerateConfirmCode()
		if len(code) != 6 {
			t.Fatalf("确认码长度 = %d", len(code))
		}
		for _, r := range code {
			if !strings.ContainsRune(draftCodeAlphabet, r) {
				t.Fatalf("确认码含非法字符 %q", r)
			}
		}
		if id := GenerateDraftID(); len(id) != 32 {
			t.Fatalf("草案 id 长度 = %d", len(id))
		}
	}
}
