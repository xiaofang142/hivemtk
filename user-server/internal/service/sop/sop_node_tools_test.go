package sop

import (
	"context"
	"errors"
	"testing"
)

func TestValidateGraph_RejectsNodeTools(t *testing.T) {
	svc := &SOPService{}

	ok := &SOPGraph{
		Nodes: []SOPNode{
			{ID: "start", Type: SOPNodeTypeStart, Next: []string{"end"}},
			{ID: "end", Type: SOPNodeTypeEnd},
		},
	}
	if err := svc.validateGraph(context.Background(), ok); err != nil {
		t.Fatalf("无 Tools 的合法图不应被拒：%v", err)
	}

	bad := &SOPGraph{
		Nodes: []SOPNode{
			{ID: "start", Type: SOPNodeTypeStart, Next: []string{"end"}},
			{ID: "end", Type: SOPNodeTypeEnd, Tools: []string{"crm.update"}},
		},
	}
	err := svc.validateGraph(context.Background(), bad)
	if err == nil {
		t.Fatal("带 Tools 的节点应被拒绝保存")
	}
	if !errors.Is(err, ErrSOPNodeToolsUnsupported) {
		t.Fatalf("错误应包装 ErrSOPNodeToolsUnsupported，实际：%v", err)
	}

	empty := &SOPGraph{
		Nodes: []SOPNode{
			{ID: "start", Type: SOPNodeTypeStart, Next: []string{"end"}},
			{ID: "end", Type: SOPNodeTypeEnd, Tools: []string{}},
		},
	}
	if err := svc.validateGraph(context.Background(), empty); err != nil {
		t.Fatalf("空 Tools 切片不应被拒：%v", err)
	}
}
