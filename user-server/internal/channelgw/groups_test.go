package channelgw

import (
	"testing"

	"hivemtk-user/internal/pkg/channelgroup"
)

func TestDefaultGroupRegistryRegistersTableDrivenGroups(t *testing.T) {
	for _, seed := range channelgroup.InitialSeeds() {
		if !Default.IsGroup(seed.Code) {
			t.Fatalf("default group registry missing %s", seed.Code)
		}
	}
	sagex, ok := Default.GroupSpec(channelgroup.CodeSageX)
	if !ok || sagex.Name != "SageX 采集与桥接" || sagex.OutboundPath != OutboundPathBridgeOutbox || sagex.MineMode != MineModeBridge {
		t.Fatalf("sagex group spec=%+v ok=%v", sagex, ok)
	}
	if !Default.SupportsGroup(channelgroup.CodeSageX, TransportHTTP) {
		t.Fatal("sagex group must support http")
	}
	if !Default.SupportsGroup(channelgroup.CodeWeb, TransportWebSocket) {
		t.Fatal("web group must support websocket")
	}
	groups := Default.OutboundGroups(OutboundPathBridgeOutbox)
	if len(groups) != 1 || groups[0] != channelgroup.CodeSageX {
		t.Fatalf("bridge outbox groups=%v", groups)
	}
	if Default.MineModeOfGroup("unknown") != MineModeNone {
		t.Fatal("unknown group mine mode must be none")
	}
}

func TestDefaultRegistryResolvesLegacyChannelsToGroupCode(t *testing.T) {
	if got := Default.GroupCodeOf("douyin"); got != channelgroup.CodeSageX {
		t.Fatalf("douyin group=%q", got)
	}
	if got := Default.GroupCodeOf("telegram"); got != channelgroup.CodeTelegram {
		t.Fatalf("telegram group=%q", got)
	}
	members := Default.ChannelsInGroup(channelgroup.CodeSageX)
	if len(members) == 0 {
		t.Fatal("sagex group must expose bridge channel members")
	}
	found := false
	for _, name := range members {
		if name == "douyin" {
			found = true
		}
	}
	if !found {
		t.Fatalf("sagex members missing douyin: %v", members)
	}
}
