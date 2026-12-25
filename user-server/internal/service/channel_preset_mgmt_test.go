package service

import (
	"context"
	"errors"
	"sort"
	"strconv"
	"strings"
	"testing"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/edition"
	"hivemtk-user/internal/repository"
)

func TestParseEnabledState(t *testing.T) {
	for _, c := range []struct {
		value string
		want  bool
	}{
		{"", true},
		{"1", true},
		{" true ", true},
		{"0", false},
		{"false", false},
		{"garbage", false},
	} {
		if got := parseEnabledState(c.value); got != c.want {
			t.Fatalf("parseEnabledState(%q) = %v，期望 %v", c.value, got, c.want)
		}
	}
}

type memChannelGroupRepo struct {
	repository.ChannelGroupRepository
	rows []model.ChannelGroup
}

func (m *memChannelGroupRepo) Available() bool { return true }

func (m *memChannelGroupRepo) GetByCode(_ context.Context, code string) (*model.ChannelGroup, error) {
	normalized := strings.ToLower(strings.TrimSpace(code))
	for i := range m.rows {
		if strings.ToLower(m.rows[i].Code) == normalized {
			row := m.rows[i]
			return &row, nil
		}
	}
	return nil, nil
}

func (m *memChannelGroupRepo) GetByID(_ context.Context, id uint) (*model.ChannelGroup, error) {
	for i := range m.rows {
		if m.rows[i].ID == id {
			row := m.rows[i]
			return &row, nil
		}
	}
	return nil, nil
}

func (m *memChannelGroupRepo) List(_ context.Context, opts repository.ChannelGroupListOptions) ([]model.ChannelGroup, error) {
	keyword := strings.ToLower(strings.TrimSpace(opts.Keyword))
	out := make([]model.ChannelGroup, 0, len(m.rows))
	for _, row := range m.rows {
		if opts.Enabled != nil && row.Enabled != *opts.Enabled {
			continue
		}
		if keyword != "" && !strings.Contains(strings.ToLower(row.Name), keyword) && !strings.Contains(strings.ToLower(row.Code), keyword) {
			continue
		}
		out = append(out, row)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].SortOrder != out[j].SortOrder {
			return out[i].SortOrder < out[j].SortOrder
		}
		return out[i].ID < out[j].ID
	})
	if opts.Offset > 0 {
		if opts.Offset >= len(out) {
			return []model.ChannelGroup{}, nil
		}
		out = out[opts.Offset:]
	}
	if opts.Limit > 0 && opts.Limit < len(out) {
		out = out[:opts.Limit]
	}
	return out, nil
}

type memChannelGroupState struct {
	repository.ChannelGroupStateRepository
	values map[string]string
	err    error
}

func newMemChannelGroupState() *memChannelGroupState {
	return &memChannelGroupState{values: map[string]string{}}
}

func (m *memChannelGroupState) Available() bool { return true }

func (m *memChannelGroupState) Get(_ context.Context, tid uint, code string) (string, error) {
	if m.err != nil {
		return "", m.err
	}
	return m.values[strconv.FormatUint(uint64(tid), 10)+":"+code], nil
}

func (m *memChannelGroupState) Set(_ context.Context, tid uint, code, value string) error {
	if m.err != nil {
		return m.err
	}
	m.values[strconv.FormatUint(uint64(tid), 10)+":"+code] = value
	return nil
}

func seedPresetGroups() *memChannelGroupRepo {
	return &memChannelGroupRepo{rows: []model.ChannelGroup{
		{ID: 1, Code: "telegram", Name: "Telegram", Enabled: true, SortOrder: 1},
		{ID: 2, Code: "sagex", Name: "SageX", Enabled: true, SortOrder: 2},
		{ID: 3, Code: "custom", Name: "Custom", Enabled: true, SortOrder: 3},
		{ID: 4, Code: "disabled_group", Name: "Disabled", Enabled: false, SortOrder: 4},
	}}
}

func customEditionTestCtx() context.Context {
	return edition.WithContext(context.Background(), edition.TypeCustom)
}

func TestChannelGroupService_TenantStateIsolation(t *testing.T) {
	ctx := customEditionTestCtx()
	groups := seedPresetGroups()
	state := newMemChannelGroupState()
	svc := NewChannelGroupServiceWithDeps(groups, state)

	enabled := true
	rows, err := svc.List(ctx, 1, "", &enabled)
	if err != nil || len(rows) != 3 || rows[0].GroupCode != "telegram" {
		t.Fatalf("List default rows=%+v err=%v", rows, err)
	}
	if err := svc.SetTenantEnabled(ctx, 1, 2, false); err != nil {
		t.Fatalf("关闭租户 1 的 sagex 失败: %v", err)
	}
	ok1, err1 := svc.IsEnabledForTenant(ctx, 1, "sagex")
	ok2, err2 := svc.IsEnabledForTenant(ctx, 2, "sagex")
	if err1 != nil || err2 != nil || ok1 || !ok2 {
		t.Fatalf("两租户启停应互不影响，tenant1=%v/%v tenant2=%v/%v", ok1, err1, ok2, err2)
	}
	opts1, err := svc.ListOptions(ctx, 1, dto.ChannelListQuery{Enabled: &enabled})
	if err != nil {
		t.Fatalf("选项列表失败: %v", err)
	}
	opts2, err := svc.ListOptions(ctx, 2, dto.ChannelListQuery{Enabled: &enabled})
	if err != nil {
		t.Fatalf("选项列表失败: %v", err)
	}
	found1, found2 := false, false
	for _, o := range opts1 {
		found1 = found1 || o.Code == "sagex"
	}
	for _, o := range opts2 {
		found2 = found2 || o.Code == "sagex"
	}
	if found1 || !found2 {
		t.Fatalf("选项列表应反映租户启停，t1=%v t2=%v", found1, found2)
	}
	if err := svc.SetTenantEnabled(ctx, 1, 2, true); err != nil {
		t.Fatalf("恢复租户 1 的 sagex 失败: %v", err)
	}
	if ok, err := svc.IsEnabledForTenant(ctx, 1, "sagex"); err != nil || !ok {
		t.Fatalf("恢复后 sagex 应启用: ok=%v err=%v", ok, err)
	}
	if _, err := svc.ResolveAccountGroup(ctx, 1, "disabled_group", 0); !errors.Is(err, ErrChannelGroupNotFound) {
		t.Fatalf("停用分组应拒绝解析: err=%v", err)
	}
}

func TestChannelGroupService_DirtyStateFailClosed(t *testing.T) {
	ctx := customEditionTestCtx()
	groups := seedPresetGroups()
	state := newMemChannelGroupState()
	svc := NewChannelGroupServiceWithDeps(groups, state)
	if err := state.Set(ctx, 1, "telegram", "garbage"); err != nil {
		t.Fatalf("写脏值失败: %v", err)
	}
	if ok, err := svc.IsEnabledForTenant(ctx, 1, "telegram"); err != nil || ok {
		t.Fatalf("脏值应视为停用: ok=%v err=%v", ok, err)
	}
	enabled := true
	rows, err := svc.List(ctx, 1, "", &enabled)
	if err != nil || len(rows) != 2 {
		t.Fatalf("脏值分组不得进入启用列表: rows=%+v err=%v", rows, err)
	}
	for _, row := range rows {
		if row.GroupCode == "telegram" {
			t.Fatalf("脏值分组不应启用: %+v", row)
		}
	}
}

func TestChannelGroupService_StateStoreFailureFailClosed(t *testing.T) {
	ctx := customEditionTestCtx()
	groups := seedPresetGroups()
	storeErr := errors.New("kv down")
	state := newMemChannelGroupState()
	svc := NewChannelGroupServiceWithDeps(groups, state)
	state.err = storeErr
	if ok, err := svc.IsEnabledForTenant(ctx, 1, "telegram"); !errors.Is(err, storeErr) || ok {
		t.Fatalf("状态仓储故障必须上抛: ok=%v err=%v", ok, err)
	}
	if _, err := svc.List(ctx, 1, "", nil); !errors.Is(err, storeErr) {
		t.Fatalf("List 必须上抛状态仓储故障: %v", err)
	}
	if _, err := svc.ListOptions(ctx, 1, dto.ChannelListQuery{}); !errors.Is(err, storeErr) {
		t.Fatalf("ListOptions 必须上抛状态仓储故障: %v", err)
	}
	if err := svc.SetTenantEnabled(ctx, 1, 1, false); !errors.Is(err, storeErr) {
		t.Fatalf("SetTenantEnabled 必须上抛状态仓储故障: %v", err)
	}
}
