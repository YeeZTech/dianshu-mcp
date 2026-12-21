// 发布草案 Prepare 的只读流程测试（本地 httptest，不访问真实站点）。
//
// Author: zhyyao
package publish

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"dianshu-mcp/dianshu"
)

// prepareTestServer 模拟发布链路的只读接口，并记录被调用的路径。
func prepareTestServer(t *testing.T) (srv *httptest.Server, paths *[]string, mu *sync.Mutex) {
	t.Helper()
	var p []string
	var m sync.Mutex
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		m.Lock()
		p = append(p, r.URL.Path)
		m.Unlock()
		answer := func(data any) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"resultCode": 100, "resultDesc": "成功", "data": data})
		}
		switch r.URL.Path {
		case "/data/trusteeship/list":
			answer([]map[string]any{{"id": 1, "publicKey": strings.Repeat("ab", 64)}})
		case "/algorithm/QueryAssessmentAlgorithm":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body["pattern"] == "download" {
				answer([]map[string]any{{"id": 305, "algorithmName": "", "hash": ""}})
				return
			}
			answer([]map[string]any{
				{"id": 305, "algorithmName": "", "hash": ""},
				{"id": 9, "algorithmName": "通用评估", "hash": strings.Repeat("cd", 32)},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &p, &m
}

func TestPrepareGeneratesDraftReadOnly(t *testing.T) {
	srv, paths, mu := prepareTestServer(t)
	dir := t.TempDir()
	src := filepath.Join(dir, "data.csv")
	if err := os.WriteFile(src, []byte("a,b\n1,2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cover := filepath.Join(dir, "cover.png")
	if err := os.WriteFile(cover, []byte("fake-png"), 0o600); err != nil {
		t.Fatal(err)
	}
	ratio := 5.0
	deps := Deps{
		Token:     "token-test",
		APIBase:   srv.URL,
		SiteBase:  srv.URL,
		DOSBase:   srv.URL,
		OutputDir: dir,
		GetUserInfo: func(ctx context.Context) (*dianshu.UserInfo, error) {
			return &dianshu.UserInfo{PrivateKey: "dummy-keystore", UserID: "user-1"}, nil
		},
	}
	res, err := Prepare(deps, Args{
		Source:             src,
		Name:               "测试数据集",
		Price:              2.5,
		Description:        "说明",
		Tag:                "a,b，a",
		Cover:              cover,
		DatasetChargeRatio: &ratio,
	})
	if err != nil {
		t.Fatalf("Prepare: %v", err)
	}
	d := res.Draft
	if d.Args.Pattern != "csv" {
		t.Fatalf("pattern = %q, want csv", d.Args.Pattern)
	}
	if d.Args.AlgorithmID != 9 {
		t.Fatalf("应跳过占位算法选 id=9，got %d", d.Args.AlgorithmID)
	}
	if d.Args.PKey != strings.Repeat("ab", 64) {
		t.Fatalf("pkey 来源错误: %s", d.Args.PKey)
	}
	if res.ConfirmCode == "" || len(res.ConfirmCode) != 6 {
		t.Fatalf("确认码异常: %q", res.ConfirmCode)
	}
	if norm := normalizeTags("a,b，a"); norm != "a;b" {
		t.Fatalf("normalizeTags = %q", norm)
	}
	if d.Args.Tag != "a;b" {
		t.Fatalf("草案里的标签应已规范化，got %q", d.Args.Tag)
	}
	// 只读：不得调用建集或上链接口。
	mu.Lock()
	defer mu.Unlock()
	for _, p := range *paths {
		if p == "/dataset/new/save" || strings.HasPrefix(p, "/chain/") {
			t.Fatalf("Prepare 不应调用写接口: %s", p)
		}
	}
	if len(*paths) < 2 {
		t.Fatalf("应调用算法查询接口, paths=%v", *paths)
	}
	// 草案能读回，确认码哈希匹配。
	loaded, _, err := LoadDraft(dir, d.DraftID)
	if err != nil {
		t.Fatalf("LoadDraft: %v", err)
	}
	if loaded.CodeHash != HashCode(res.ConfirmCode) {
		t.Fatal("确认码哈希不匹配")
	}
	// 源数据变化后应拒绝确认。
	if err := os.WriteFile(src, []byte("changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := assertDraftUnchanged(loaded); err == nil || !strings.Contains(err.Error(), "源数据") {
		t.Fatalf("源数据变化应报错，got %v", err)
	}
}

func TestPrepareRejectsControllable(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "x.csv")
	_ = os.WriteFile(src, []byte("x"), 0o600)
	deps := Deps{OutputDir: dir}
	_, err := Prepare(deps, Args{Source: src, Name: "n", Price: 1, Controllable: true})
	if err == nil || !strings.Contains(err.Error(), "安全可控") {
		t.Fatalf("应拒绝安全可控发布，got %v", err)
	}
}

func TestPrepareRejectsMissingCover(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "a.csv")
	_ = os.WriteFile(src, []byte("x"), 0o600)
	_, err := Prepare(Deps{OutputDir: dir}, Args{Source: src, Name: "n", Price: 1})
	if err == nil || !strings.Contains(err.Error(), "缺少封面") {
		t.Fatalf("应要求封面，got %v", err)
	}
}
