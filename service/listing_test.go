package service

import (
	"strings"
	"testing"

	"dianshu-mcp/dianshu"
)

func TestFormatMyDatasetListShowsStatusAndReasons(t *testing.T) {
	result := &dianshu.MyDatasetListResponse{
		Page: dianshu.PageInfo{PageNo: 1, TotalPage: 2, Count: 3},
		Data: []dianshu.MyDatasetItem{
			{ID: 1, DatasetName: "已上架数据集", Price: 0.1, DatasetStatus: dianshu.DatasetStatusOnSale, AuditReason: "历史审核意见"},
			{ID: 2, DatasetName: "已下架数据集", Price: 1, DatasetStatus: dianshu.DatasetStatusOffline, DelistReason: "卖家主动下架"},
			{ID: 3, DatasetName: "被拒数据集", Price: 2, DatasetStatus: dianshu.DatasetStatusRejected, DelistReason: "审核不通过", AuditReason: "请补充数据说明"},
		},
	}
	out := formatMyDatasetList(result)
	for _, want := range []string{
		"我的数据集（第 1/2 页，共 3 条）",
		"ID: 1 | 价格: 0.1000 | 状态: 已上架",
		"ID: 2 | 价格: 1.0000 | 状态: 已下架",
		"ID: 3 | 价格: 2.0000 | 状态: 审核不通过",
		"下架原因: 卖家主动下架",
		"审核意见: 请补充数据说明",
	} {
		if !strings.Contains(out, want) {
			t.Fatalf("输出缺少 %q:\n%s", want, out)
		}
	}
	// 已上架数据不应把历史 AuditReason 当审核意见展示（审核意见只在被拒时展示）。
	if strings.Contains(out, "审核意见: 历史审核意见") {
		t.Fatalf("已上架数据不应展示审核意见:\n%s", out)
	}
}

func TestFormatMyDatasetListEmpty(t *testing.T) {
	if got := formatMyDatasetList(nil); got != "暂无发布的数据集" {
		t.Fatalf("nil 结果文案 = %q", got)
	}
	if got := formatMyDatasetList(&dianshu.MyDatasetListResponse{}); got != "暂无发布的数据集" {
		t.Fatalf("空列表文案 = %q", got)
	}
}
