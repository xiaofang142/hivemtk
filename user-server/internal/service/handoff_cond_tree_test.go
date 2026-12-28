package service

import (
	"testing"
)

func TestD20_CondTreeEvaluate(t *testing.T) {
	tree, err := ParseCondTree(`{"op":"and","conditions":[
		{"attr":"group_code","operator":"eq","value":"wecom"},
		{"op":"or","conditions":[
			{"attr":"ai_reply_count","operator":"gt","value":5},
			{"attr":"status","operator":"eq","value":"waiting"}
		]}
	]}`)
	if err != nil {
		t.Fatal(err)
	}
	if tree == nil {
		t.Fatal("ParseCondTree 交回 (nil, nil) ⇒ 非空配置却解析成 nil 树")
	}
	attrs := map[string]any{"group_code": "wecom", "ai_reply_count": 8.0, "status": "active"}
	if !tree.Evaluate(attrs) {
		t.Error("group_code=wecom 且 ai=8（>5）应通过")
	}
	attrs2 := map[string]any{"group_code": "wecom", "ai_reply_count": 1.0, "status": "active"}
	if tree.Evaluate(attrs2) {
		t.Error("ai=1 且 status!=waiting 应不通过")
	}
	attrs3 := map[string]any{"group_code": "wecom", "ai_reply_count": 1.0, "status": "waiting"}
	if !tree.Evaluate(attrs3) {
		t.Error("status=waiting 分支应通过")
	}
}

func TestD20_CondTreeValidation(t *testing.T) {
	deep := `{"op":"and","conditions":[{"op":"and","conditions":[{"op":"and","conditions":[{"attr":"x","operator":"eq","value":1}]}]}]}`
	if _, err := ParseCondTree(deep); err == nil {
		t.Error("深度>3 应拒绝")
	}
	badOp := `{"attr":"x","operator":"regex","value":".*"}`
	if _, err := ParseCondTree(badOp); err == nil {
		t.Error("非法算子应拒绝")
	}
	if _, err := ParseCondTree(""); err != nil {
		t.Errorf("空配置应返回 nil 树（不参与决策）, got %v", err)
	}
}

func TestD20_MissingAttrFalse(t *testing.T) {
	tree, err := ParseCondTree(`{"attr":"nonexistent","operator":"eq","value":"x"}`)
	if err != nil {
		t.Fatalf("ParseCondTree: %v", err)
	}
	if tree == nil {
		t.Fatal("ParseCondTree 交回 (nil, nil) ⇒ 夹具配置没解析成树，下面的 false 是 nil 守卫给的")
	}
	if tree.Evaluate(map[string]any{"other": "x"}) {
		t.Error("缺失 attr 应 false")
	}
}
