package repository

import "testing"

// T-P1-0081 / F-S044-02：信源站点等级映射必须来自本次调用显式传入的 map，
// 不得依赖进程级全局。回退到「先写全局、后读全局」的实现会让两租户交替调用时
// B 租户读到 A 租户的等级，下面两个用例专钉这个隔离面。

func TestSourceLevelOf_TableDriven(t *testing.T) {
	cases := []struct {
		name   string
		site   string
		self   bool
		levels map[string]string
		want   string
	}{
		{
			name:   "自家站恒A（即使显式map把它标成C）",
			site:   "rival.com",
			self:   true,
			levels: map[string]string{"rival.com": "C"},
			want:   "A",
		},
		{
			name:   "map非空且命中取map值",
			site:   "rival.com",
			self:   false,
			levels: map[string]string{"rival.com": "C"},
			want:   "C",
		},
		{
			name:   "map非空未命中退D（即便内置表有该站）",
			site:   "weibanzhushou.com",
			self:   false,
			levels: map[string]string{"rival.com": "C"},
			want:   "D",
		},
		{
			name:   "nil map回退内置默认表",
			site:   "weibanzhushou.com",
			self:   false,
			levels: nil,
			want:   "B",
		},
		{
			name:   "空map回退内置默认表",
			site:   "hubspot.com",
			self:   false,
			levels: map[string]string{},
			want:   "A",
		},
		{
			name:   "map与内置表都未命中退D",
			site:   "rival.com",
			self:   false,
			levels: nil,
			want:   "D",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := sourceLevelOf(tc.site, tc.self, tc.levels); got != tc.want {
				t.Fatalf("sourceLevelOf(%q, %v, %v) = %q，期望 %q", tc.site, tc.self, tc.levels, got, tc.want)
			}
		})
	}
}

func TestSourceLevelOf_PerCallMapIsolation(t *testing.T) {
	const site = "rival.com"
	mapA := map[string]string{site: "C"}
	mapB := map[string]string{} // 另一租户没有等级字典（service 层会传 nil，这里用空 map 等价）

	// 交替调用三次：A → B → A。任何「先写全局再读全局」的回退都会让 B 拿到 C，
	// 或让第二次 A 拿到 B 留下的空表结果。
	gotA1 := sourceLevelOf(site, false, mapA)
	gotB := sourceLevelOf(site, false, mapB)
	gotA2 := sourceLevelOf(site, false, mapA)

	if gotA1 != "C" || gotB != "D" || gotA2 != "C" {
		t.Fatalf("交替调用等级 = %q/%q/%q，期望 C/D/C；等级必须只取决于本次传入的 map", gotA1, gotB, gotA2)
	}
	if got := sourceLevelOf(site, false, nil); got != "D" {
		t.Fatalf("nil map（无等级字典）应退回 D，实际 %q", got)
	}
}
