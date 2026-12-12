package service

import (
	"strings"
	"testing"
)

func TestInboundGroupContextTags(t *testing.T) {
	cases := []struct {
		name string
		want []string
	}{
		{"成都金牛区小麻将搭子群", []string{"群:娱乐社交"}},
		{"年末成都催婚交友群", []string{"群:交友"}},
		{"成都闲置群", []string{"群:二手闲置"}},
		{"成都钓鱼佬集中营", []string{"群:运动户外"}},
		{"HiveMTK 开源项目技术交流群", []string{"群:技术交流"}},
		{"", nil},
		{"随意聊天", nil},
	}
	for _, tc := range cases {
		got := inboundGroupContextTags(tc.name)
		if len(got) != len(tc.want) {
			t.Errorf("群名 %q 期望 %v，实际 %v", tc.name, tc.want, got)
			continue
		}
		for i := range tc.want {
			if got[i] != tc.want[i] {
				t.Errorf("群名 %q 第 %d 项期望 %s，实际 %s", tc.name, i, tc.want[i], got[i])
			}
		}
	}
}

func TestInboundGroupContextTagsCappedAtTwo(t *testing.T) {
	got := inboundGroupContextTags("成都相亲交友二手闲置钓鱼露营群")
	if len(got) > 2 {
		t.Fatalf("单群最多两个语境标签，实际 %v", got)
	}
	for _, tag := range got {
		if !strings.HasPrefix(tag, "群:") {
			t.Errorf("语境标签必须带群前缀以示区分，实际 %s", tag)
		}
	}
}
