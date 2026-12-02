package service

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/testutil"
	"hivemtk-user/internal/repository"
)

const markerToken = "未接线"

var retiredSeedKeys = []struct{ group, key string }{
	{"bridge", "ingest_max_body_bytes"},
	{"bridge", "polling_max_timeout"},
	{"bridge", "polling_default_timeout"},
	// 2026-12-01：旧 ingest 入口删除后，gateway 固定 4 MiB，不再读取本参数。
	{"bridge", "ingest_max_body_bytes"},
	{"bridge", "max_reply_content_bytes"},
	{"pagination", "page_max_size"},
	{"pagination", "page_default_size"},
	{"agent_tool", "result_cache_ttl"},
	{"sales", "insight_limit"},
	{"lock", "ai_lock_ttl"},
	{"frontend_ui", "websocket_reconnect_max_wait_ms"},
	{"frontend_ui", "toast_duration_ms"},
	{"feedback", "bandit_min_samples_for_exploit"},
	{"feedback", "bandit_exploration_floor"},
	{"feedback", "bandit_traffic_ceiling"},
	{"channelgw", "ws_register_timeout"},
	{"channelgw", "ws_read_idle_timeout"},
	{"channelgw", "ws_write_timeout"},
	{"channelgw", "ws_push_interval"},
	{"channelgw", "ws_pipeline_timeout"},
	{"frontend_ws", "chat_max_reconnect_attempts"},
	{"frontend_ws", "chat_initial_reconnect_delay_ms"},
	{"frontend_ws", "chat_ping_interval_ms"},
	{"frontend_ws", "chat_ack_batch_interval_ms"},
	{"frontend_ws", "journey_history_max"},
	{"frontend_ws", "journey_queue_max"},
	{"frontend_ws", "journey_flush_interval_ms"},
}

func seedDefsIndex() map[string]ParamDef {
	idx := make(map[string]ParamDef, len(DefaultParamDefs()))
	for _, d := range DefaultParamDefs() {
		idx[d.Group+"."+d.Key] = d
	}
	return idx
}

func retiredCoordinates() map[string]bool {
	out := map[string]bool{}
	for _, r := range retiredSeedKeys {
		out[r.group+"."+r.key] = true
	}
	return out
}

func TestRetiredSetMatchesTheRetiredList(t *testing.T) {
	idx := seedDefsIndex()
	got := map[string]bool{}
	for coord, d := range idx {
		if d.Deprecated {
			got[coord] = true
		}
	}
	want := retiredCoordinates()
	for coord := range want {
		if !got[coord] {
			t.Errorf("%s 应标 Deprecated=true，但种子没标——它会继续在页面上提供一个改了不生效的旋钮", coord)
		}
	}
	for coord := range got {
		if !want[coord] {
			t.Errorf("%s 被标了 Deprecated，但它不在 retiredSeedKeys 里——"+
				"下架是一次产品决定，改这里要同时改清单", coord)
		}
	}
}

func TestEveryRetiredParamExplainsWhy(t *testing.T) {
	idx := seedDefsIndex()
	for _, r := range retiredSeedKeys {
		coord := r.group + "." + r.key
		d, ok := idx[coord]
		if !ok {
			t.Errorf("%s 不在 DefaultParamDefs() 里", coord)
			continue
		}
		reason := strings.TrimSpace(d.DeprecatedReason)
		if reason == "" {
			t.Errorf("%s 的 DeprecatedReason 是空的", coord)
			continue
		}
		if len([]rune(reason)) < 20 {
			t.Errorf("%s 的 DeprecatedReason 只有 %d 个字，大概率没写清「为什么接不上」：%q",
				coord, len([]rune(reason)), reason)
		}
	}
}

func TestRetiredParamsHaveNoDeadMarker(t *testing.T) {
	idx := seedDefsIndex()
	for _, r := range retiredSeedKeys {
		coord := r.group + "." + r.key
		d, ok := idx[coord]
		if !ok {
			continue
		}
		if !strings.Contains(d.Name, "已下架") {
			t.Errorf("%s 的 Name 里没有「已下架」：%q（用户要能一眼看出这个旋钮不生效）", coord, d.Name)
		}
		if strings.Contains(d.Name, markerToken) || strings.Contains(d.Description, markerToken) {
			t.Errorf("%s 仍带「%s」标注：%q / %q——下架是终态，别再留过渡态的措辞",
				coord, markerToken, d.Name, d.Description)
		}
	}
}

func newRetireFixture(t *testing.T) (*ConfigParamService, *repository.ConfigParamRepository, *gorm.DB) {
	t.Helper()
	gdb := testutil.NewTestDBOrSkip(t, &model.ConfigParam{}, &model.ConfigParamAuditLog{},
		&model.ConfigParamGroup{})
	if gdb == nil {
		t.Skip("no DB")
	}
	if err := SeedConfigParams(context.Background()); err != nil {
		t.Fatalf("SeedConfigParams: %v", err)
	}
	repo := repository.NewConfigParamRepository(gdb)
	svc := NewConfigParamService()
	SetGlobalForTest(svc)
	t.Cleanup(func() { SetGlobalForTest(nil) })
	return svc, repo, gdb
}

func TestListHidesRetiredParamsByDefault(t *testing.T) {
	svc, _, _ := newRetireFixture(t)
	ctx := context.Background()

	hidden, err := svc.List(ctx, false)
	if err != nil {
		t.Fatalf("List(false): %v", err)
	}
	shown, err := svc.List(ctx, true)
	if err != nil {
		t.Fatalf("List(true): %v", err)
	}
	if len(shown) != len(hidden)+len(retiredSeedKeys) {
		t.Errorf("List(true)=%d 条、List(false)=%d 条，差值 %d != 下架项数 %d",
			len(shown), len(hidden), len(shown)-len(hidden), len(retiredSeedKeys))
	}
	hiddenSet := map[string]bool{}
	for _, p := range hidden {
		hiddenSet[p.Group+"."+p.Key] = true
	}
	shownSet := map[string]bool{}
	for _, p := range shown {
		shownSet[p.Group+"."+p.Key] = true
	}
	for coord := range retiredCoordinates() {
		if hiddenSet[coord] {
			t.Errorf("%s 下架了却出现在默认列表里——运维会看到一个改了不生效的旋钮", coord)
		}
		if !shownSet[coord] {
			t.Errorf("%s 带 include_deprecated 也看不到——用户没法查历史值", coord)
		}
	}
}

func TestRuntimeCacheStillReadsRetiredParams(t *testing.T) {
	_, repo, gdb := newRetireFixture(t)
	ctx := context.Background()

	got, err := repo.ListByGroup(ctx, "bridge", true)
	if err != nil {
		t.Fatalf("ListByGroup(true): %v", err)
	}
	found := false
	for _, p := range got {
		if p.Key == "polling_default_timeout" {
			found = true
		}
	}
	if !found {
		t.Fatal("读取路径 ListByGroup(includeDeprecated=true) 读不到已下架参数——" +
			"将来重新接线会变成每次读都 miss 的幽灵")
	}

	if err := gdb.Model(&model.ConfigParam{}).
		Where(&model.ConfigParam{Group: "bridge", Key: "polling_default_timeout"}).
		Update("param_value", "45").Error; err != nil {
		t.Fatalf("直写库失败: %v", err)
	}
	fresh := NewConfigParamService()
	if v := fresh.GetDuration(ctx, "bridge", "polling_default_timeout", 7); v != 45*time.Second {
		t.Errorf("读取侧读到 %v，want 45s——已下架参数在读取路径上被静默丢弃了", v)
	}
}

func TestDeprecatedParamsRejectWrites(t *testing.T) {
	svc, _, _ := newRetireFixture(t)
	ctx := context.Background()

	err := svc.UpdateValue(ctx, "bridge", "polling_default_timeout", "60", 1)
	if !errors.Is(err, repository.ErrParamDeprecated) {
		t.Errorf("UpdateValue(已下架) err=%v，want ErrParamDeprecated", err)
	}
	err = svc.ResetToDefault(ctx, "bridge", "polling_default_timeout", 1)
	if !errors.Is(err, repository.ErrParamDeprecated) {
		t.Errorf("ResetToDefault(已下架) err=%v，want ErrParamDeprecated", err)
	}
	if err := svc.BulkResetGroup(ctx, "bridge", 1); err != nil {
		t.Errorf("BulkResetGroup(含下架项的组) err=%v：整组重置应该跳过下架项，不该整组失败", err)
	}
}

func mustGetRawParam(ctx context.Context, t *testing.T, gdb *gorm.DB, group, key string) model.ConfigParam {
	t.Helper()
	var p model.ConfigParam
	if err := gdb.WithContext(ctx).
		Where(&model.ConfigParam{Group: group, Key: key}).First(&p).Error; err != nil {
		t.Fatalf("取 %s.%s 失败: %v", group, key, err)
	}
	return p
}

func TestDeprecatedAtIsWrittenOnlyOnce(t *testing.T) {
	gdb := testutil.NewTestDBOrSkip(t, &model.ConfigParam{}, &model.ConfigParamAuditLog{})
	if gdb == nil {
		t.Skip("no DB")
	}
	ctx := context.Background()

	if err := gdb.Create(&model.ConfigParam{
		Group: "bridge", Key: "polling_default_timeout", Name: "旧文案",
		Description: "旧说明", ValueType: "duration", Value: "30",
		DefaultValue: "30", Deprecated: false,
	}).Error; err != nil {
		t.Fatalf("插入基线行失败: %v", err)
	}
	if err := SeedConfigParams(ctx); err != nil {
		t.Fatalf("SeedConfigParams: %v", err)
	}

	first := mustGetRawParam(ctx, t, gdb, "bridge", "polling_default_timeout")
	if !first.Deprecated {
		t.Fatal("syncParamDef 没有把存量行的 Deprecated 刷成 true")
	}
	if first.DeprecatedAt == nil {
		t.Fatal("false→true 那次必须写 DeprecatedAt")
	}
	stamp := *first.DeprecatedAt

	time.Sleep(1100 * time.Millisecond)
	if err := SeedConfigParams(ctx); err != nil {
		t.Fatalf("第二次 SeedConfigParams: %v", err)
	}
	second := mustGetRawParam(ctx, t, gdb, "bridge", "polling_default_timeout")
	if second.DeprecatedAt == nil || !second.DeprecatedAt.Equal(stamp) {
		t.Errorf("DeprecatedAt 被第二次 seed 刷新了：%v → %v"+
			"（下架日期是排查「何时开始变」的线索，不能每次启动都冲掉）",
			stamp, second.DeprecatedAt)
	}
}

func TestParamGroupCoversEverySeedGroup(t *testing.T) {
	declared := map[string]ParamGroupDef{}
	for _, d := range DefaultParamGroupDefs() {
		declared[d.Group] = d
	}
	for _, d := range DefaultParamDefs() {
		g, ok := declared[d.Group]
		if !ok {
			t.Errorf("参数组 %q 没有在 DefaultParamGroupDefs() 里登记中文名——侧栏会回落显示英文", d.Group)
			continue
		}
		if strings.TrimSpace(g.Label) == "" {
			t.Errorf("参数组 %q 的 Label 是空的", d.Group)
		}
	}
}

func TestSeedGroupsAreAllDeclared(t *testing.T) {
	used := map[string]bool{}
	for _, d := range DefaultParamDefs() {
		used[d.Group] = true
	}
	for _, d := range DefaultParamGroupDefs() {
		if !used[d.Group] {
			t.Errorf("DefaultParamGroupDefs() 里登记了参数表不存在的组 %q——UI 会渲染出一个空分组", d.Group)
		}
	}
}

func TestParamGroupLabelsAreUniqueAndSortOrdered(t *testing.T) {
	seen := map[string]string{}
	seenOrder := map[int]string{}
	for _, d := range DefaultParamGroupDefs() {
		if prev, dup := seen[d.Label]; dup {
			t.Errorf("组 %q 与 %q 的中文名都是 %q——"+
				"侧栏会出现两列一模一样的名字，用户分不出哪个改哪个", d.Group, prev, d.Label)
		}
		seen[d.Label] = d.Group
		if d.SortOrder < 0 {
			t.Errorf("组 %q 的 SortOrder=%d 是负数", d.Group, d.SortOrder)
		}
		if d.SortOrder != 0 {
			if prev, dup := seenOrder[d.SortOrder]; dup {
				t.Errorf("组 %q 与 %q 的 SortOrder 都是 %d——"+
					"侧栏里它们的先后会退化成按 group 名兜底排序，而那个顺序对用户没有意义",
					d.Group, prev, d.SortOrder)
			}
			seenOrder[d.SortOrder] = d.Group
		}
		if strings.TrimSpace(d.Description) == "" {
			t.Errorf("组 %q 没有说明——页面上折叠起来时用户看不到这个组管什么", d.Group)
		}
	}
}

func TestSortOrderZeroSortsLast(t *testing.T) {
	gdb := testutil.NewTestDBOrSkip(t, &model.ConfigParamGroup{})
	if gdb == nil {
		t.Skip("no DB")
	}
	ctx := context.Background()
	repo := repository.NewConfigParamRepository(gdb)
	seed := []model.ConfigParamGroup{
		{Group: "zz_unranked", Label: "未排", SortOrder: 0},
		{Group: "aa_first", Label: "甲", SortOrder: 10},
		{Group: "bb_second", Label: "乙", SortOrder: 20},
	}
	if err := repo.UpsertGroups(ctx, seed); err != nil {
		t.Fatalf("UpsertGroups: %v", err)
	}
	got, err := repo.ListGroups(ctx)
	if err != nil {
		t.Fatalf("ListGroups: %v", err)
	}
	order := make([]string, 0, len(got))
	for _, g := range got {
		order = append(order, g.Group)
	}
	want := []string{"aa_first", "bb_second", "zz_unranked"}
	if len(order) != len(want) {
		t.Fatalf("返回 %d 组，want %d：%v", len(order), len(want), order)
	}
	for i := range want {
		if order[i] != want[i] {
			t.Fatalf("排序结果 = %v，want %v（sort_order=0 的组必须排最后）", order, want)
		}
	}
}

func TestSeedParamGroupsIsIdempotent(t *testing.T) {
	gdb := testutil.NewTestDBOrSkip(t, &model.ConfigParamGroup{})
	if gdb == nil {
		t.Skip("no DB")
	}
	ctx := context.Background()

	if err := SeedParamGroups(ctx, repository.NewConfigParamRepository(gdb)); err != nil {
		t.Fatalf("SeedParamGroups: %v", err)
	}
	repo := repository.NewConfigParamRepository(gdb)
	first, err := repo.ListGroups(ctx)
	if err != nil {
		t.Fatalf("ListGroups: %v", err)
	}
	if len(first) != len(DefaultParamGroupDefs()) {
		t.Errorf("ListGroups 返回 %d 组，want %d", len(first), len(DefaultParamGroupDefs()))
	}

	if err := SeedParamGroups(ctx, repository.NewConfigParamRepository(gdb)); err != nil {
		t.Fatalf("第二次 SeedParamGroups: %v", err)
	}
	second, err := repo.ListGroups(ctx)
	if err != nil {
		t.Fatalf("第二次 ListGroups: %v", err)
	}
	if len(second) != len(first) {
		t.Errorf("第二次 seed 后组数从 %d 变成 %d——UpsertGroups 整表重建了", len(first), len(second))
	}
}

func TestSeedParamGroupsRejectsNilDB(t *testing.T) {
	if err := SeedParamGroups(context.Background(), nil); !errors.Is(err, repository.ErrConfigParamStoreUnavailable) {
		t.Errorf("SeedParamGroups(nil) err=%v，want ErrConfigParamStoreUnavailable", err)
	}
}

func TestRiskValuesAreFromTheKnownSet(t *testing.T) {
	allowed := map[string]bool{"": true, "warning": true, "danger": true}
	for _, d := range DefaultParamDefs() {
		if !allowed[d.Risk] {
			t.Errorf("%s.%s 的 Risk=%q 不在 {\"\", \"warning\", \"danger\"} 里——"+
				"前端认不出来，等于没标", d.Group, d.Key, d.Risk)
		}
	}
}

func TestDangerParamsHaveUnitOrDescription(t *testing.T) {
	for _, d := range DefaultParamDefs() {
		if d.Risk != "danger" {
			continue
		}
		if strings.TrimSpace(d.Unit) == "" && len([]rune(strings.TrimSpace(d.Description))) < 15 {
			t.Errorf("%s.%s 标了 danger，却没有单位也没有像样的说明——"+
				"用户面对一个会出事的数字却读不出它的量纲", d.Group, d.Key)
		}
	}
}

func TestUnitIsNotFilledForDurationOrBool(t *testing.T) {
	for _, d := range DefaultParamDefs() {
		if (d.ValueType == "duration" || d.ValueType == "bool") && strings.TrimSpace(d.Unit) != "" {
			t.Errorf("%s.%s 的 ValueType=%s 却不该有 Unit=%q",
				d.Group, d.Key, d.ValueType, d.Unit)
		}
	}
}
