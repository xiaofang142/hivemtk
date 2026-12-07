package service

import (
	"testing"

	"hivemtk-user/internal/model"
)

func TestAvatarIdentity(t *testing.T) {
	cases := []struct {
		name string
		url  string
		want string
	}{
		{
			name: "抖音头像抽身份段，去掉尺寸后缀与查询串",
			url:  "https://p3.douyinpic.com/img/aweme-avatar/tos-cn-avt-0015_1f63eab5bb61351c2435a7a2285b74b8~c5_168x168.webp?biz_tag=aweme_im&from=3782654143",
			want: "tos-cn-avt-0015_1f63eab5bb61351c2435a7a2285b74b8",
		},
		{
			name: "抖音自身头像带签名查询串，归一化去掉扩展名",
			url:  "https://p3-pc-sign.douyinpic.com/aweme/100x100/aweme-avatar/tos-cn-i-0813c001_o03DS89H2Ae2M1AQAfNQAfI06CDXIVEfqmbUAE.jpeg?lk3s=93de098e&x-expires=1796774400",
			want: "tos-cn-i-0813c001_o03DS89H2Ae2M1AQAfNQAfI06CDXIVEfqmbUAE",
		},
		{
			name: "小红书头像",
			url:  "https://sns-avatar-qc.xhscdn.com/avatar/1040g2jo3240i263cnu6g5qe64shcn",
			want: "1040g2jo3240i263cnu6g5qe64shcn",
		},
		{name: "空串不猜", url: "", want: ""},
		{name: "无身份段的 URL 不猜", url: "https://example.com/a.png", want: ""},
		{name: "身份段过短不猜", url: "https://x/avatar/abc", want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := avatarIdentity(tc.url); got != tc.want {
				t.Fatalf("avatarIdentity(%q) = %q, want %q", tc.url, got, tc.want)
			}
		})
	}
}

func TestResolveInboundDirection(t *testing.T) {
	const (
		selfAvatar  = "https://x/img/aweme-avatar/tos-cn-i-0813c001_selfaaaaaaaaaaaa"
		peerAvatar  = "https://x/img/aweme-avatar/tos-cn-avt-0015_peerbbbbbbbbbbbb"
		otherAvatar = "https://x/img/aweme-avatar/tos-cn-avt-0015_othercccccccccc"
	)
	cases := []struct {
		name     string
		ev       InboundDirectionEvidence
		want     string
		evidence string
	}{
		{
			name:     "发送者头像等于账号自身头像 -> self",
			ev:       InboundDirectionEvidence{SenderAvatar: selfAvatar, SelfAvatar: selfAvatar, PeerAvatar: peerAvatar},
			want:     "self",
			evidence: "avatar_self",
		},
		{
			name:     "单聊发送者头像等于对方头像 -> customer",
			ev:       InboundDirectionEvidence{SenderAvatar: peerAvatar, SelfAvatar: selfAvatar, PeerAvatar: peerAvatar},
			want:     "customer",
			evidence: "avatar_peer",
		},
		{
			name:     "头像都认不出时退回名称：发送者名等于账号自身名 -> self",
			ev:       InboundDirectionEvidence{SenderName: "hivemtk", SelfName: "hivemtk", PeerName: "雪大王"},
			want:     "self",
			evidence: "name_self",
		},
		{
			name:     "头像都认不出时退回名称：发送者名等于对方名 -> customer",
			ev:       InboundDirectionEvidence{SenderName: "雪大王", SelfName: "hivemtk", PeerName: "雪大王"},
			want:     "customer",
			evidence: "name_peer",
		},
		{
			name:     "名称大小写不敏感",
			ev:       InboundDirectionEvidence{SenderName: "HiveMTK", SelfName: "hivemtk"},
			want:     "self",
			evidence: "name_self",
		},
		{
			name:     "账号自身与对方头像相同 -> 头像失去区分力，不猜",
			ev:       InboundDirectionEvidence{SenderAvatar: selfAvatar, SelfAvatar: selfAvatar, PeerAvatar: selfAvatar},
			want:     "unknown",
			evidence: "avatar_ambiguous",
		},
		{
			name:     "名称为账号自身名同时也是对方名 -> 不猜",
			ev:       InboundDirectionEvidence{SenderName: "hivemtk", SelfName: "hivemtk", PeerName: "hivemtk"},
			want:     "unknown",
			evidence: "name_ambiguous",
		},
		{
			name:     "头像双方都知道但发送者既非自己也非对方 -> 不猜",
			ev:       InboundDirectionEvidence{SenderAvatar: otherAvatar, SelfAvatar: selfAvatar, PeerAvatar: peerAvatar, SenderName: "陌生人", SelfName: "hivemtk", PeerName: "雪大王"},
			want:     "unknown",
			evidence: "avatar_unmatched",
		},
		{
			name:     "群聊不按对方名/头像判 customer（群名不是成员）",
			ev:       InboundDirectionEvidence{SenderName: "群成员甲", PeerName: "群成员甲", IsGroup: true},
			want:     "unknown",
			evidence: "no_evidence",
		},
		{
			name:     "群聊里仍可依账号自身名判 self",
			ev:       InboundDirectionEvidence{SenderName: "hivemtk", SelfName: "hivemtk", IsGroup: true},
			want:     "self",
			evidence: "name_self",
		},
		{
			name:     "任何证据都没有 -> unknown",
			ev:       InboundDirectionEvidence{},
			want:     "unknown",
			evidence: "no_evidence",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ResolveInboundDirection(tc.ev)
			if got.Direction != tc.want || got.Evidence != tc.evidence {
				t.Fatalf("ResolveInboundDirection = %+v, want direction=%s evidence=%s", got, tc.want, tc.evidence)
			}
		})
	}
}

func TestApplyInboundDirectionOverridesFrontendConclusion(t *testing.T) {
	event := &model.MessageEvent{SenderType: "self"}
	changed := ApplyInboundDirection(event, InboundDirection{Direction: "customer", Evidence: "avatar_peer"})
	if !changed {
		t.Fatal("前端 self 与服务端 customer 冲突时应覆盖")
	}
	if event.SenderType != "customer" {
		t.Fatalf("SenderType = %q, want customer", event.SenderType)
	}
	if event.Extra["direction_decided_by"] != "server" {
		t.Fatalf("未标记判定来源: %v", event.Extra)
	}
	if event.Extra["direction_previous"] != "self" {
		t.Fatalf("未保留前端原值: %v", event.Extra)
	}
	if event.Extra["sender_type"] != "customer" {
		t.Fatalf("Extra.sender_type 未同步: %v", event.Extra)
	}
}

func TestApplyInboundDirectionKeepsWhenAgreed(t *testing.T) {
	event := &model.MessageEvent{SenderType: "customer"}
	changed := ApplyInboundDirection(event, InboundDirection{Direction: "customer", Evidence: "avatar_peer"})
	if changed {
		t.Fatal("前后端一致时不应算作覆盖")
	}
	if event.SenderType != "customer" {
		t.Fatalf("SenderType 被意外改写: %q", event.SenderType)
	}
	if event.Extra["direction_decided_by"] != "server" {
		t.Fatalf("一致时也应记录判定来源: %v", event.Extra)
	}
}
