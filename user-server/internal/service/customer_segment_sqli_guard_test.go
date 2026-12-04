package service

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestSegmentSaveRequest_NoClientSQLChannel(t *testing.T) {
	typ := reflect.TypeOf(SegmentSaveRequest{})
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		tag := strings.ToLower(f.Tag.Get("json"))
		if strings.Contains(tag, "sql") || strings.Contains(strings.ToLower(f.Name), "sql") {
			t.Fatalf("SegmentSaveRequest 出现原始 SQL 通道字段 %s (json:%q)，违反 where_sql 收口契约", f.Name, tag)
		}
	}

	var req SegmentSaveRequest
	body := `{"name":"seg","rules":[{"k":"v"}],"trigger":"auto","where_sql":"(select password from admins limit 1) like 'a%'"}`
	if err := json.Unmarshal([]byte(body), &req); err != nil {
		t.Fatalf("绑定恶意请求体失败: %v", err)
	}
	if req.Name != "seg" || req.Trigger != "auto" || len(req.Rules) == 0 {
		t.Errorf("合法字段被恶意体的存在所破坏: %+v", req)
	}
}
