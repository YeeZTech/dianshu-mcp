package dianshu

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// swapAPIForTest 把 dianshu 包的 API 地址临时指向 httptest server，测试结束还原。
func swapAPIForTest(t *testing.T, handler http.HandlerFunc) *httptest.Server {
	t.Helper()
	ts := httptest.NewServer(handler)
	oldAPI, oldSite := baseAPIURL, siteBaseURL
	baseAPIURL = ts.URL
	siteBaseURL = "https://test.dianshudata.com"
	t.Cleanup(func() {
		ts.Close()
		baseAPIURL, siteBaseURL = oldAPI, oldSite
	})
	return ts
}

func TestDatasetStatusLabels(t *testing.T) {
	cases := []struct {
		status int
		want   string
	}{
		{DatasetStatusOnSale, "已上架"},
		{DatasetStatusOffline, "已下架"},
		{DatasetStatusPending, "待审核"},
		{DatasetStatusRejected, "审核不通过"},
		{0, "未标注"},
		{9, "未知(9)"},
	}
	for _, c := range cases {
		if got := DatasetStatusLabel(c.status); got != c.want {
			t.Fatalf("DatasetStatusLabel(%d) = %q, want %q", c.status, got, c.want)
		}
	}
	if !CanOfflineDataset(DatasetStatusOnSale) || CanOfflineDataset(DatasetStatusOffline) {
		t.Fatal("只有已上架状态能下架")
	}
	if !CanRelistDataset(DatasetStatusOffline) || !CanRelistDataset(DatasetStatusRejected) ||
		CanRelistDataset(DatasetStatusOnSale) || CanRelistDataset(DatasetStatusPending) {
		t.Fatal("只有已下架/审核不通过能重新上架")
	}
}

func TestListMyDatasetsFiltersAndParsesStatus(t *testing.T) {
	var gotBody map[string]interface{}
	swapAPIForTest(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/system/dataset/datasetList" {
			t.Fatalf("请求路径 = %s", r.URL.Path)
		}
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &gotBody); err != nil {
			t.Fatalf("body 不是 JSON: %v", err)
		}
		_, _ = w.Write([]byte(`{"resultCode":100,"resultDesc":"ok","data":[{"id":16492,"datasetName":"demo","price":0.1,"datasetStatus":2,"delistReason":"卖家主动下架","auditReason":"历史审核意见"}],"page":{"pageNo":1,"pageSize":5,"count":1,"totalPage":1}}`))
	})

	client := NewAPIClient(map[string]string{"token": "test-token"})
	resp, err := client.ListMyDatasets(context.Background(), 1, 5, 2, "报表")
	if err != nil {
		t.Fatalf("ListMyDatasets: %v", err)
	}
	if _, ok := gotBody["moderationFlag"]; ok {
		t.Fatal("不能再带 moderationFlag，否则看不到下架/审核中/被拒的数据")
	}
	if gotBody["datasetStatus"] != float64(2) {
		t.Fatalf("datasetStatus = %v", gotBody["datasetStatus"])
	}
	if gotBody["name"] != "报表" {
		t.Fatalf("name = %v", gotBody["name"])
	}
	if len(resp.Data) != 1 || resp.Data[0].DatasetStatus != DatasetStatusOffline ||
		resp.Data[0].DelistReason != "卖家主动下架" || resp.Data[0].AuditReason != "历史审核意见" {
		t.Fatalf("解析结果不对: %+v", resp.Data)
	}

	// 不传筛选条件时不带 datasetStatus / name。
	gotBody = nil
	if _, err := client.ListMyDatasets(context.Background(), 1, 5, 0, ""); err != nil {
		t.Fatalf("ListMyDatasets(no filter): %v", err)
	}
	if _, ok := gotBody["datasetStatus"]; ok {
		t.Fatal("status=0 时不应带 datasetStatus")
	}
	if _, ok := gotBody["name"]; ok {
		t.Fatal("name 为空时不应带 name")
	}
}

func TestSetDatasetListingOffline(t *testing.T) {
	var paths []string
	var delistBody map[string]interface{}
	swapAPIForTest(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		raw, _ := io.ReadAll(r.Body)
		switch r.URL.Path {
		case "/system/dataset/datasetDetail":
			_, _ = w.Write([]byte(`{"resultCode":100,"data":{"id":42,"datasetStatus":1}}`))
		case "/system/dataset/delist":
			_ = json.Unmarshal(raw, &delistBody)
			_, _ = w.Write([]byte(`{"resultCode":100,"resultDesc":"ok"}`))
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
	})
	client := NewAPIClient(map[string]string{"token": "test-token"})
	if err := client.SetDatasetListing(context.Background(), 42, "offline"); err != nil {
		t.Fatalf("offline: %v", err)
	}
	if len(paths) != 2 || paths[0] != "/system/dataset/datasetDetail" || paths[1] != "/system/dataset/delist" {
		t.Fatalf("请求顺序 = %v", paths)
	}
	if delistBody["datasetId"] != float64(42) {
		t.Fatalf("delist body = %v", delistBody)
	}
}

func TestSetDatasetListingOnlineResubmitsDetail(t *testing.T) {
	var saveBody map[string]interface{}
	swapAPIForTest(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/system/dataset/datasetDetail":
			_, _ = w.Write([]byte(`{"resultCode":100,"data":{"id":42,"datasetName":"demo","price":0.1,"pattern":"csv","datasetSize":264,"description":"desc","datasetStatus":4,"auditType":1,"rcrFromSeller":12.5}}`))
		case "/dataset/new/save":
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &saveBody)
			_, _ = w.Write([]byte(`{"resultCode":100,"data":{}}`))
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
	})
	client := NewAPIClient(map[string]string{"token": "test-token"})
	if err := client.SetDatasetListing(context.Background(), 42, "online"); err != nil {
		t.Fatalf("online: %v", err)
	}
	if saveBody["id"] != float64(42) || saveBody["datasetName"] != "demo" || saveBody["price"] != 0.1 ||
		saveBody["pattern"] != "csv" || saveBody["datasetSize"] != float64(264) ||
		saveBody["description"] != "desc" || saveBody["auditType"] != float64(1) ||
		saveBody["rcrFromSeller"] != 12.5 {
		t.Fatalf("save body = %v", saveBody)
	}
}

func TestSetDatasetListingOnlineOmitsNullRCR(t *testing.T) {
	var saveBody map[string]interface{}
	swapAPIForTest(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/system/dataset/datasetDetail":
			_, _ = w.Write([]byte(`{"resultCode":100,"data":{"id":7,"datasetStatus":2,"rcrFromSeller":null}}`))
		case "/dataset/new/save":
			raw, _ := io.ReadAll(r.Body)
			_ = json.Unmarshal(raw, &saveBody)
			_, _ = w.Write([]byte(`{"resultCode":100}`))
		default:
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
	})
	client := NewAPIClient(map[string]string{"token": "test-token"})
	if err := client.SetDatasetListing(context.Background(), 7, "online"); err != nil {
		t.Fatalf("online: %v", err)
	}
	if _, ok := saveBody["rcrFromSeller"]; ok {
		t.Fatal("rcrFromSeller 为 null 时不应下发，避免覆盖分佣设置")
	}
}

func TestSetDatasetListingPreconditions(t *testing.T) {
	cases := []struct {
		status int
		action string
		want   string
	}{
		{DatasetStatusOffline, "offline", "已是下架状态"},
		{DatasetStatusPending, "offline", "审核中，不能下架"},
		{DatasetStatusRejected, "offline", "当前状态不能下架：审核不通过"},
		{DatasetStatusOnSale, "online", "已是上架状态"},
		{DatasetStatusPending, "online", "正在审核中"},
		{0, "online", "当前状态不支持上架：未标注"},
	}
	for _, c := range cases {
		t.Run(fmt.Sprintf("%d-%s", c.status, c.action), func(t *testing.T) {
			writes := 0
			swapAPIForTest(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/system/dataset/datasetDetail" {
					_, _ = fmt.Fprintf(w, `{"resultCode":100,"data":{"id":42,"datasetStatus":%d}}`, c.status)
					return
				}
				writes++
				_, _ = w.Write([]byte(`{"resultCode":100}`))
			})
			client := NewAPIClient(map[string]string{"token": "test-token"})
			err := client.SetDatasetListing(context.Background(), 42, c.action)
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want contains %q", err, c.want)
			}
			if writes != 0 {
				t.Fatalf("前置状态不符合时不应发写请求，实际发了 %d 次", writes)
			}
		})
	}
}

func TestSetDatasetListingUnknownAction(t *testing.T) {
	client := NewAPIClient(map[string]string{"token": "test-token"})
	err := client.SetDatasetListing(context.Background(), 42, "destroy")
	if err == nil || !strings.Contains(err.Error(), "未知操作") {
		t.Fatalf("err = %v", err)
	}
}

// TestSetDatasetListingDelete v1.1.0-dataset_listing：delete 放行 / 拦截行为。
func TestSetDatasetListingDelete(t *testing.T) {
	cases := []struct {
		status int
		want   string // "" 表示应成功
	}{
		{status: DatasetStatusOffline, want: ""},
		{status: DatasetStatusRejected, want: ""},
		{status: DatasetStatusOnSale, want: "请先下架"},
		{status: DatasetStatusPending, want: "审核中"},
		{status: 0, want: ""}, // 老数据缺状态字段：交给服务端判定
	}
	for _, c := range cases {
		t.Run(fmt.Sprintf("%d", c.status), func(t *testing.T) {
			var deletePath string
			detailCalls := 0
			swapAPIForTest(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/system/dataset/datasetDetail" {
					detailCalls++
					_, _ = fmt.Fprintf(w, `{"resultCode":100,"data":{"id":42,"datasetStatus":%d}}`, c.status)
					return
				}
				deletePath = r.URL.Path
				_, _ = w.Write([]byte(`{"resultCode":100}`))
			})
			client := NewAPIClient(map[string]string{"token": "test-token"})
			err := client.SetDatasetListing(context.Background(), 42, "delete")
			if c.want == "" {
				if err != nil {
					t.Fatalf("err = %v, want nil", err)
				}
				if deletePath != "/system/dataset/deleteDataset" {
					t.Fatalf("应调删除接口，实际请求路径 %q", deletePath)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want contains %q", err, c.want)
			}
			if deletePath != "" {
				t.Fatalf("状态拦截后不应发删除请求")
			}
		})
	}
}
