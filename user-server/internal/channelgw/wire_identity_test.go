package channelgw_test

import (
	"testing"

	"hivemtk-user/internal/channelgw"
	"hivemtk-user/internal/pkg/channelbus"
)

// TestWireProtocolIdentitySingleSource 钉住“线路协议常量只有一个权威源”：
// channelgw 的导出别名必须与 internal/pkg/channelbus 完全相等，任何一侧漂移都会
// 让 bridge gateway、SageX upload、webhook ack 又退回各写一套协议值。
func TestWireProtocolIdentitySingleSource(t *testing.T) {
	if channelbus.SchemaVersion != "hivemtk.channel.v1" {
		t.Errorf("schema 漂移: %q", channelbus.SchemaVersion)
	}
	if string(channelgw.TransportHTTP) != channelbus.TransportHTTP {
		t.Errorf("transport.http 漂移: channelgw=%q channelbus=%q", channelgw.TransportHTTP, channelbus.TransportHTTP)
	}
	if channelgw.CurrentProtocolVersion != channelbus.CurrentProtocolVersion {
		t.Errorf("协议版本漂移: channelgw=%d channelbus=%d", channelgw.CurrentProtocolVersion, channelbus.CurrentProtocolVersion)
	}
	if channelbus.CurrentProtocolVersion != channelbus.ProtocolVersionV2 {
		t.Errorf("当前协议版本应为 v2，实际=%d", channelbus.CurrentProtocolVersion)
	}
}
