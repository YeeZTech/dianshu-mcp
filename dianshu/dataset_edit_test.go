// dataset_edit.go 单测：详情合并、状态拦截、body 组装。
//
// Author: zhyyao
package dianshu

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
)

// editDetailJSON 模拟「我的数据集详情」返回（字段集与 test 环境实测一致）。
const editDetailJSON = `{"resultCode":100,"data":{
	"id":42,"datasetName":"旧名称","price":0.1,"pattern":"csv",
	"tag":"旧;标签;","description":"旧说明","descFormat":"markdown",
	"imageList":[{"imageUrl":"https://cdn.demo/a.png","imageOrder":1}],
	"datasetStatus":1,"auditType":0,"rcrFromSeller":5,
	"hash":"abc123","assessmentMethodIdList":[{"id":7,"hash":"h7"}],"serverType":0}}`

func captureSaveBody(t *testing.T, detailJSON string, edit DatasetEdit) (map[string]any, error) {
	t.Helper()
	var body map[string]any
	var saveCalled bool
	swapAPIForTest(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/system/dataset/datasetDetail":
			_, _ = io.WriteString(w, detailJSON)
		case "/dataset/new/save":
			saveCalled = true
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &body)
			_, _ = w.Write([]byte(`{"resultCode":100,"data":{"datasetId":42}}`))
		default:
			t.Errorf("意外请求路径 %s", r.URL.Path)
		}
	})
	client := NewAPIClient(map[string]string{"token": "test-token"})
	err := client.EditDataset(context.Background(), 42, edit)
	if err != nil {
		return nil, err
	}
	if !saveCalled {
		return nil, fmt.Errorf("没有调用 /dataset/new/save")
	}
	return body, nil
}

func TestEditDatasetInheritsUnsetFields(t *testing.T) {
	name := "新名称"
	body, err := captureSaveBody(t, editDetailJSON, DatasetEdit{DatasetName: &name})
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if body["datasetName"] != "新名称" {
		t.Fatalf("datasetName = %v", body["datasetName"])
	}
	// 未传的字段必须原样继承详情
	if body["price"] != 0.1 || body["pattern"] != "csv" || body["tag"] != "旧;标签;" {
		t.Fatalf("继承字段被改掉: price=%v pattern=%v tag=%v", body["price"], body["pattern"], body["tag"])
	}
	if body["description"] != "旧说明" || body["descFormat"] != "markdown" {
		t.Fatalf("说明字段没继承: %v / %v", body["description"], body["descFormat"])
	}
	images, _ := body["imageList"].([]any)
	if len(images) != 1 {
		t.Fatalf("imageList 没继承: %v", body["imageList"])
	}
	if body["rcrFromSeller"] != float64(5) {
		t.Fatalf("rcrFromSeller 没继承: %v", body["rcrFromSeller"])
	}
	if body["auditType"] != float64(0) {
		t.Fatalf("auditType = %v", body["auditType"])
	}
	// datasetSize 详情里没有 → body 不应带
	if _, ok := body["datasetSize"]; ok {
		t.Fatalf("详情没有 datasetSize 时不应带该键")
	}
	// 编辑省略 estimateAlgorithmList（服务端实测接受，见 dataset_edit.go 头注释）
	if _, ok := body["estimateAlgorithmList"]; ok {
		t.Fatalf("不应带 estimateAlgorithmList")
	}
	if body["id"] != float64(42) {
		t.Fatalf("id = %v", body["id"])
	}
}

func TestEditDatasetReplacesImagesAndPrice(t *testing.T) {
	price := 2.5
	body, err := captureSaveBody(t, editDetailJSON, DatasetEdit{
		Price:     &price,
		ImageURLs: []string{"https://cdn.demo/1.png", "https://cdn.demo/2.png"},
	})
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if body["price"] != 2.5 {
		t.Fatalf("price = %v", body["price"])
	}
	images, _ := body["imageList"].([]any)
	if len(images) != 2 {
		t.Fatalf("imageList = %v", body["imageList"])
	}
	first, _ := images[0].(map[string]any)
	if first["imageUrl"] != "https://cdn.demo/1.png" || first["imageOrder"] != float64(1) {
		t.Fatalf("封面顺序不对: %v", first)
	}
}

func TestEditDatasetDescFormatDetect(t *testing.T) {
	desc := "<p>富文本说明</p>"
	body, err := captureSaveBody(t, editDetailJSON, DatasetEdit{Description: &desc})
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	// 详情原本是 markdown，但正文换成 HTML 且没显式给格式 → 跟随正文形态
	if body["descFormat"] != "html" {
		t.Fatalf("descFormat = %v, want html", body["descFormat"])
	}
	// 显式给格式优先
	format := "markdown"
	md := "# 标题说明"
	body, err = captureSaveBody(t, editDetailJSON, DatasetEdit{Description: &md, DescFormat: &format})
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if body["descFormat"] != "markdown" {
		t.Fatalf("descFormat = %v", body["descFormat"])
	}
}

func TestEditDatasetBlocksPending(t *testing.T) {
	pending := strings.Replace(editDetailJSON, `"datasetStatus":1`, `"datasetStatus":3`, 1)
	name := "随便"
	saveTouched := false
	swapAPIForTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/dataset/new/save" {
			saveTouched = true
		}
		if r.URL.Path == "/system/dataset/datasetDetail" {
			_, _ = io.WriteString(w, pending)
			return
		}
		_, _ = w.Write([]byte(`{"resultCode":100}`))
	})
	client := NewAPIClient(map[string]string{"token": "test-token"})
	err := client.EditDataset(context.Background(), 42, DatasetEdit{DatasetName: &name})
	if err == nil || !strings.Contains(err.Error(), "审核中") {
		t.Fatalf("err = %v", err)
	}
	if saveTouched {
		t.Fatalf("审核中不应发 save 请求")
	}
}

func TestEditDatasetMissingRCRNotOverridden(t *testing.T) {
	// 详情 rcrFromSeller 为 null → 未显式改动时 body 不带该键（与 relist 同款保护）
	noRCR := strings.Replace(editDetailJSON, `"rcrFromSeller":5`, `"rcrFromSeller":null`, 1)
	name := "改名"
	body, err := captureSaveBody(t, noRCR, DatasetEdit{DatasetName: &name})
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if _, ok := body["rcrFromSeller"]; ok {
		t.Fatalf("null 分佣不应被覆盖写出: %v", body["rcrFromSeller"])
	}
	// 显式给值则写出
	rcr := 20.0
	body, err = captureSaveBody(t, noRCR, DatasetEdit{RCRFromSeller: &rcr})
	if err != nil {
		t.Fatalf("err = %v", err)
	}
	if body["rcrFromSeller"] != 20.0 {
		t.Fatalf("rcrFromSeller = %v", body["rcrFromSeller"])
	}
}
