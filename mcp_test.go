package main

import (
	"context"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"dianshu-mcp/handler"
)

// TestInitMCPServer 通过内存传输连一次 MCP 会话，确认 22 个工具的入参
// schema 都能生成、注册不 panic，发布工具的注解也符合预期。
func TestInitMCPServer(t *testing.T) {
	ctx := context.Background()
	srv := initMCPServer(handler.NewApp(nil, nil))
	if srv == nil {
		t.Fatal("initMCPServer 返回 nil")
	}
	st, ct := mcp.NewInMemoryTransports()
	ss, err := srv.Connect(ctx, st, nil)
	if err != nil {
		t.Fatalf("server connect: %v", err)
	}
	defer ss.Close()
	client := mcp.NewClient(&mcp.Implementation{Name: "test", Version: "v1"}, nil)
	cs, err := client.Connect(ctx, ct, nil)
	if err != nil {
		t.Fatalf("client connect: %v", err)
	}
	defer cs.Close()

	res, err := cs.ListTools(ctx, nil)
	if err != nil {
		t.Fatalf("ListTools: %v", err)
	}
	if len(res.Tools) != 23 {
		t.Fatalf("工具数 = %d，期望 23", len(res.Tools))
	}
	byName := map[string]*mcp.Tool{}
	for _, tool := range res.Tools {
		byName[tool.Name] = tool
	}
	pd := byName["publish_data"]
	if pd == nil || pd.Annotations == nil || !pd.Annotations.ReadOnlyHint {
		t.Fatalf("publish_data 应为只读工具")
	}
	pc := byName["publish_confirm"]
	if pc == nil || pc.Annotations == nil || pc.Annotations.DestructiveHint == nil || !*pc.Annotations.DestructiveHint {
		t.Fatalf("publish_confirm 应标记 destructive")
	}
	dl := byName["dataset_listing"]
	if dl == nil || dl.Annotations == nil || dl.Annotations.DestructiveHint == nil || !*dl.Annotations.DestructiveHint {
		t.Fatalf("dataset_listing 应标记 destructive")
	}
	ed := byName["edit_dataset"]
	if ed == nil || ed.Annotations == nil || ed.Annotations.DestructiveHint == nil || !*ed.Annotations.DestructiveHint {
		t.Fatalf("edit_dataset 应标记 destructive")
	}
}
