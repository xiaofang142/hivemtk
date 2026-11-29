package service

import (
	"context"
	"errors"
	"testing"

	hrepo "hivemtk-user/internal/repository"
)

func TestGenerateHostTokenFormat(t *testing.T) {
	tok, err := GenerateHostToken(42)
	if err != nil {
		t.Fatalf("GenerateHostToken err: %v", err)
	}
	userID, ok := parseHostTokenUser(tok)
	if !ok || userID != 42 {
		t.Errorf("parseHostTokenUser(%q) = %d, %v; want 42, true", tok, userID, ok)
	}
}

func TestParseHostTokenUser(t *testing.T) {
	valid := map[string]uint{"bh_1_abcdef": 1, "bh_999_x": 999}
	for tok, want := range valid {
		id, ok := parseHostTokenUser(tok)
		if !ok || id != want {
			t.Errorf("parseHostTokenUser(%q) = %d,%v want %d", tok, id, ok, want)
		}
	}
	invalid := []string{"", "bh_1", "xx_1_abc", "bh_0_abc", "bh_abc_def"}
	for _, tok := range invalid {
		if _, ok := parseHostTokenUser(tok); ok {
			t.Errorf("parseHostTokenUser(%q) should fail", tok)
		}
	}
}

// fakeKV 空候选 KV（Get 恒报错 ⇒ candidates 空 ⇒ fail-closed）
type errKV struct{}

func (errKV) Available() bool                                 { return false }
func (errKV) Get(_ context.Context, _ string) (string, error) { return "", errors.New("empty") }
func (errKV) Upsert(_ context.Context, _, _ string) (string, error) {
	return "", errors.New("empty")
}
func (errKV) EnsureTable(_ context.Context) error { return nil }

var _ hrepo.SystemConfigKVRepository = errKV{}

func TestValidateHostTokenFailClosed(t *testing.T) {
	// KV 无 token 时必须拒绝（fail-closed）
	userID, ok := ValidateHostToken(context.Background(), errKV{}, "bh_1_x")
	if ok || userID != 0 {
		t.Errorf("空候选应拒绝，got %d,%v", userID, ok)
	}
}

// okKV 返回固定 token 的 KV
type okKV struct{ token string }

func (k okKV) Available() bool { return true }
func (k okKV) Get(_ context.Context, key string) (string, error) {
	if key == hostTokenKey {
		return k.token, nil
	}
	return "", errors.New("empty")
}
func (k okKV) Upsert(_ context.Context, _, _ string) (string, error) { return "", nil }
func (k okKV) EnsureTable(_ context.Context) error                   { return nil }

func TestValidateHostTokenMatch(t *testing.T) {
	tok, _ := GenerateHostToken(7)
	kv := okKV{token: tok}
	userID, ok := ValidateHostToken(context.Background(), kv, tok)
	if !ok || userID != 7 {
		t.Errorf("合法 token 应通过且解出 user=7，got %d,%v", userID, ok)
	}
	_, ok = ValidateHostToken(context.Background(), kv, "bh_7_wrong")
	if ok {
		t.Error("错误 token 应拒绝")
	}
}

// memKV 可写内存 KV（轮换用例需要读回多个键）
type memKV struct{ m map[string]string }

func (k *memKV) Available() bool { return true }
func (k *memKV) Get(_ context.Context, key string) (string, error) {
	return k.m[key], nil
}
func (k *memKV) Upsert(_ context.Context, key, value string) (string, error) {
	k.m[key] = value
	return value, nil
}
func (k *memKV) EnsureTable(context.Context) error { return nil }

var _ hrepo.PlatformConfigKVRepository = (*memKV)(nil)

// TestHostTokenOwnerIsCurrentTokenOwner F-S058-01 的读侧事实源：归属只认当前 token，
// 且「没有 token」与「token 解析不出归属」必须分开（后者是错误，不是 0）。
func TestHostTokenOwnerIsCurrentTokenOwner(t *testing.T) {
	ctx := context.Background()
	kv := &memKV{m: map[string]string{}}
	if id, err := HostTokenOwner(ctx, kv); err != nil || id != 0 {
		t.Fatalf("空 KV → (%d,%v) want (0,nil)", id, err)
	}
	tok, _ := GenerateHostToken(42)
	kv.m[hostTokenKey] = tok
	if id, err := HostTokenOwner(ctx, kv); err != nil || id != 42 {
		t.Fatalf("当前 token 归属 → (%d,%v) want (42,nil)", id, err)
	}
	kv.m[hostTokenKey] = "broken-token"
	if _, err := HostTokenOwner(ctx, kv); err == nil {
		t.Fatal("不可解析的当前 token 必须报错：把它当 0 会让下一次重置回落到默认身份")
	}
}

// TestRotateHostTokenForRefusesZeroOwner 归属 0 必须拒绝生成：默认 user=1 正是 F-S058-01 的入口。
func TestRotateHostTokenForRefusesZeroOwner(t *testing.T) {
	if _, err := RotateHostTokenFor(context.Background(), &memKV{m: map[string]string{}}, 0); !errors.Is(err, ErrHostTokenOwnerRequired) {
		t.Fatalf("owner=0 轮换 err=%v want ErrHostTokenOwnerRequired", err)
	}
	if _, err := GenerateHostToken(0); !errors.Is(err, ErrHostTokenOwnerRequired) {
		t.Fatalf("GenerateHostToken(0) err=%v want ErrHostTokenOwnerRequired", err)
	}
}

// TestRotateHostTokenForBindsCaller 轮换后：新 token 归属=调用方，旧 token 滚入 _prev 并保留原归属。
func TestRotateHostTokenForBindsCaller(t *testing.T) {
	ctx := context.Background()
	kv := &memKV{m: map[string]string{}}
	old, _ := GenerateHostToken(7)
	kv.m[hostTokenKey] = old

	newTok, err := RotateHostTokenFor(ctx, kv, 99)
	if err != nil {
		t.Fatalf("轮换失败: %v", err)
	}
	if id, ok := parseHostTokenUser(newTok); !ok || id != 99 {
		t.Errorf("新 token 归属 (%d,%v) want (99,true)——不得沿用旧 token 的 userID", id, ok)
	}
	if kv.m[hostTokenPrevKey] != old {
		t.Errorf("旧 token 未滚入 _prev: %q", kv.m[hostTokenPrevKey])
	}
	if id, ok := ValidateHostToken(ctx, kv, old); !ok || id != 7 {
		t.Errorf("旧 token 在宽限期内应仍可用且归属 7，got %d/%v", id, ok)
	}
	if id, ok := ValidateHostToken(ctx, kv, newTok); !ok || id != 99 {
		t.Errorf("新 token 校验归属 (%d,%v) want (99,true)", id, ok)
	}
}
