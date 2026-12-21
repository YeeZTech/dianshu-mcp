package pipeline

import (
	"testing"

	"dianshu-mcp/dianshu"
)

func TestPickDownloadURL(t *testing.T) {
	if got := pickDownloadURL(nil); got != "" {
		t.Fatalf("nil task 应返回空: %q", got)
	}
	if got := pickDownloadURL(&dianshu.TaskItem{}); got != "" {
		t.Fatalf("没有 downloadList 应返回空: %q", got)
	}

	task := &dianshu.TaskItem{
		DownloadList: map[string][]dianshu.DownloadURL{
			"b": {{URL: "https://b.example/file"}},
			"a": {{URL: "  "}, {URL: "https://a.example/file"}},
		},
	}
	if got := pickDownloadURL(task); got != "https://a.example/file" {
		t.Fatalf("应取排序后第一组的第一个非空 URL，得到 %q", got)
	}
}
