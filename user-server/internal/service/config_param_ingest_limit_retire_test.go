package service

import (
	"strings"
	"testing"
)

func TestGatewayBodyLimitParamIsRetired(t *testing.T) {
	for _, def := range DefaultParamDefs() {
		if def.Group != "bridge" || def.Key != "ingest_max_body_bytes" {
			continue
		}
		if !def.Deprecated {
			t.Error("固定安全请求体上限仍作为可调参数提供")
		}
		if !strings.Contains(def.Name, "已下架") {
			t.Error("参数名称未说明已下架")
		}
		if !strings.Contains(def.DeprecatedReason, "HTTPIngestMaxBodySize") {
			t.Error("下架原因未指向实际固定安全上限")
		}
		return
	}
	t.Fatal("缺少用于识别历史配置的下架记录")
}
