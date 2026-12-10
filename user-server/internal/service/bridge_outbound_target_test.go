package service

import (
	"context"
	"testing"

	"hivemtk-user/internal/model"
)

func TestBridgeOutboundExtraGroupTargetName(t *testing.T) {
	hubMsg := &model.MessageHub{
		IsGroup: true,
		GroupID: "group-sha-1",
		Extra: model.JSONMap{
			"group_name":    "喝酒的来",
			"sender_name":   "成员甲",
			"ctx.peer_name": "喝酒的来",
		},
	}
	extra := bridgeOutboundExtra(context.Background(), hubMsg, 0)
	if extra["target_name"] != "喝酒的来" {
		t.Fatalf("target_name = %v, want 喝酒的来", extra["target_name"])
	}
	if extra["target_type"] != "group" {
		t.Fatalf("target_type = %v, want group", extra["target_type"])
	}
	if extra["is_group"] != true {
		t.Fatalf("is_group = %v, want true", extra["is_group"])
	}
	if extra["group_id"] != "group-sha-1" {
		t.Fatalf("group_id = %v, want group-sha-1", extra["group_id"])
	}
	if extra["group_name"] != "喝酒的来" {
		t.Fatalf("group_name = %v, want 喝酒的来", extra["group_name"])
	}
}

func TestBridgeOutboundExtraGroupFallsBackToPeerName(t *testing.T) {
	hubMsg := &model.MessageHub{
		IsGroup: true,
		GroupID: "group-sha-2",
		Extra: model.JSONMap{
			"sender_name":   "成员乙",
			"ctx.peer_name": "成都成华姐妹喝酒群",
		},
	}
	extra := bridgeOutboundExtra(context.Background(), hubMsg, 0)
	if extra["target_name"] != "成都成华姐妹喝酒群" {
		t.Fatalf("target_name = %v, want 成都成华姐妹喝酒群", extra["target_name"])
	}
}

func TestBridgeOutboundExtraGroupWithoutNameOmitsTargetName(t *testing.T) {
	hubMsg := &model.MessageHub{
		IsGroup: true,
		GroupID: "group-sha-3",
		Extra: model.JSONMap{
			"sender_name": "成员丙",
		},
	}
	extra := bridgeOutboundExtra(context.Background(), hubMsg, 0)
	if _, exists := extra["target_name"]; exists {
		t.Fatalf("target_name must be absent for unnamed group, got %v", extra["target_name"])
	}
	if _, exists := extra["group_name"]; exists {
		t.Fatalf("group_name must be absent for unnamed group, got %v", extra["group_name"])
	}
	if extra["target_type"] != "group" || extra["is_group"] != true {
		t.Fatalf("target_type/is_group = %v/%v, want group/true", extra["target_type"], extra["is_group"])
	}
}

func TestBridgeOutboundExtraPrivateTargetName(t *testing.T) {
	hubMsg := &model.MessageHub{
		SenderName: "张三",
		Extra:      model.JSONMap{},
	}
	extra := bridgeOutboundExtra(context.Background(), hubMsg, 0)
	if extra["target_name"] != "张三" {
		t.Fatalf("target_name = %v, want 张三", extra["target_name"])
	}
	if extra["target_type"] != "private" {
		t.Fatalf("target_type = %v, want private", extra["target_type"])
	}
	if _, exists := extra["is_group"]; exists {
		t.Fatalf("is_group must be absent for private target, got %v", extra["is_group"])
	}
}

func TestBridgeOutboundExtraPrivateFallsBackToExtraSenderName(t *testing.T) {
	hubMsg := &model.MessageHub{
		Extra: model.JSONMap{
			"sender_name": "李四",
		},
	}
	extra := bridgeOutboundExtra(context.Background(), hubMsg, 0)
	if extra["target_name"] != "李四" {
		t.Fatalf("target_name = %v, want 李四", extra["target_name"])
	}
}

func TestApplyBridgeTargetExtraNilSource(t *testing.T) {
	extra := model.JSONMap{}
	applyBridgeTargetExtra(extra, nil)
	if len(extra) != 0 {
		t.Fatalf("extra must stay empty for nil source, got %v", extra)
	}
	applyBridgeTargetExtra(nil, &model.MessageHub{IsGroup: true})
}
