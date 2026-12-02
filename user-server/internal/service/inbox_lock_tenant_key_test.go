package service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"hivemtk-user/internal/cache"
	"hivemtk-user/internal/pkg/tenant"
)

// F-S086-02：session/conversation ID 只在租户内唯一，裸键在共用缓存里会跨租户串锁。
// 本组用内存缓存 + on 模式两个租户（7/8）钉住四类键的租户分域，off 模式保持裸键。

func TestInboxLock_TenantScopedKeysDoNotCollide(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOn)
	t.Cleanup(func() { tenant.SetMode(previous) })

	mem := cache.NewMemoryCache()
	t.Cleanup(func() { mem.Close() })
	svc := NewInboxIngressService()
	svc.cache = mem
	ctxA := tenant.WithTenantID(context.Background(), 7)
	ctxB := tenant.WithTenantID(context.Background(), 8)
	const sessionID = "shared-session-for-lock"
	const convID = "shared-conversation-for-lock"

	// 人工锁：A 写入后 B 必须读不到，A 释放后不得影响 B 自己的锁。
	if err := svc.LockSessionForHuman(ctxA, sessionID, "tenant-7"); err != nil {
		t.Fatalf("租户7 写人工锁失败: %v", err)
	}
	if locked, err := svc.IsSessionHumanLocked(ctxB, sessionID); err != nil || locked {
		t.Fatalf("租户8 不应看到租户7 的人工锁：locked=%v err=%v", locked, err)
	}
	if err := svc.LockSessionForHuman(ctxB, sessionID, "tenant-8"); err != nil {
		t.Fatalf("租户8 写自己的锁失败: %v", err)
	}
	for _, tc := range []struct {
		ctx      context.Context
		tenantID uint
		want     string
	}{
		{ctxA, 7, "tenant-7"},
		{ctxB, 8, "tenant-8"},
	} {
		reason, err := mem.Get(tc.ctx, tenant.RedisKey(tc.ctx, InboxHumanLockKey+"reason:"+sessionID))
		if err != nil || reason != tc.want {
			t.Fatalf("租户%d 的接管理由串锁：got=%q want=%q err=%v", tc.tenantID, reason, tc.want, err)
		}
	}
	if err := svc.UnlockSessionForHuman(ctxA, sessionID); err != nil {
		t.Fatalf("租户7 释放锁失败: %v", err)
	}
	if locked, _ := svc.IsSessionHumanLocked(ctxA, sessionID); locked {
		t.Fatal("租户7 锁应已释放")
	}
	if locked, err := svc.IsSessionHumanLocked(ctxB, sessionID); err != nil || !locked {
		t.Fatalf("租户7 释放不得连带释放租户8 的锁：locked=%v err=%v", locked, err)
	}
	// 续期也必须用同一把租户键，否则会凭空造出第二把锁。
	if err := svc.RenewSessionHumanLock(ctxB, sessionID, time.Minute); err != nil {
		t.Fatalf("租户8 续期失败: %v", err)
	}
	if exists, _ := mem.Exists(ctxA, tenant.RedisKey(ctxA, InboxHumanLockKey+sessionID)); exists {
		t.Fatal("租户8 续期不应让租户7 的锁键重新出现")
	}

	// AI 处理中标记：两租户应能同时排他，释放 A 不影响 B。
	if !svc.markAIProcessing(ctxA, convID) {
		t.Fatal("租户7 应能取得 AI 处理标记")
	}
	if !svc.markAIProcessing(ctxB, convID) {
		t.Fatal("租户8 应能独立取得 AI 处理标记，不得被租户7 串锁")
	}
	svc.ReleaseAIProcessingFlag(ctxA, convID)
	if exists, _ := mem.Exists(ctxA, tenant.RedisKey(ctxA, InboxAIProcessingKey+convID)); exists {
		t.Fatal("租户7 的 AI 标记应已释放")
	}
	if exists, _ := mem.Exists(ctxB, tenant.RedisKey(ctxB, InboxAIProcessingKey+convID)); !exists {
		t.Fatal("租户7 释放不得删掉租户8 的 AI 标记")
	}

	// 入库锁：在 A 持锁期间，B 对同一 conversationID 仍应立刻拿到自己的锁。
	okB := false
	okA, err := svc.withIngestLock(ctxA, convID, func() error {
		ok, ierr := svc.withIngestLock(ctxB, convID, func() error {
			okB = true
			return nil
		})
		if ierr != nil || !ok {
			return fmt.Errorf("另一租户必须独立获得入库锁：ok=%v err=%v", ok, ierr)
		}
		return nil
	})
	if err != nil || !okA {
		t.Fatalf("持锁期间另一租户被串锁阻塞：ok=%v err=%v", okA, err)
	}
	if !okB {
		t.Fatal("租户8 的入库锁回调未执行")
	}

	// 内容去重键：同 hash+会话在两个租户下必须各自成键。
	dedupBase := InboxSenderContentDedupKey + "same-hash:" + convID
	gotA, err := mem.SetNX(ctxA, tenant.RedisKey(ctxA, dedupBase), "1", time.Minute)
	if err != nil || !gotA {
		t.Fatalf("租户7 内容去重键占位失败：ok=%v err=%v", gotA, err)
	}
	gotB, err := mem.SetNX(ctxB, tenant.RedisKey(ctxB, dedupBase), "1", time.Minute)
	if err != nil || !gotB {
		t.Fatalf("租户8 内容去重键被租户7 串占：ok=%v err=%v", gotB, err)
	}
}

func TestInboxLock_OffModeKeepsBareKeys(t *testing.T) {
	previous := tenant.CurrentMode()
	tenant.SetMode(tenant.ModeOff)
	t.Cleanup(func() { tenant.SetMode(previous) })

	mem := cache.NewMemoryCache()
	t.Cleanup(func() { mem.Close() })
	ctxA := tenant.WithTenantID(context.Background(), 7)
	ctxB := tenant.WithTenantID(context.Background(), 8)
	const sessionID = "off-mode-session"
	const convID = "off-mode-conversation"
	dedupBase := InboxSenderContentDedupKey + "same-hash:" + convID
	for _, tc := range []struct {
		name string
		base string
	}{
		{"human", InboxHumanLockKey + sessionID},
		{"ai_processing", InboxAIProcessingKey + convID},
		{"ingest", IngestLockKey + convID},
		{"dedup", dedupBase},
	} {
		keyA := tenant.RedisKey(ctxA, tc.base)
		keyB := tenant.RedisKey(ctxB, tc.base)
		if keyA != tc.base || keyB != tc.base {
			t.Fatalf("off 模式 %s 键形必须逐字节不变：A=%q B=%q want=%q", tc.name, keyA, keyB, tc.base)
		}
		if err := mem.Set(ctxA, keyA, "tenant-7", 0); err != nil {
			t.Fatalf("off 模式写 %s 键失败: %v", tc.name, err)
		}
		v, err := mem.Get(ctxB, keyB)
		if err != nil || v != "tenant-7" {
			t.Fatalf("off 模式 %s 键应共享同一格：got=%q err=%v", tc.name, v, err)
		}
	}
}

// 静态判据：锁键必须在构造处经 tenant.RedisKey，避免有人把某一处改回裸拼接。
// 注释和常量定义允许裸出现（常量值本身必须是旧键形，off 模式键形铁律）。
var inboxRawKeyConcat = regexp.MustCompile(`(InboxHumanLockKey|InboxAIProcessingKey|IngestLockKey|InboxSenderContentDedupKey)\s*\+`)

func TestInboxLock_ProductionSourcesUseTenantRedisKey(t *testing.T) {
	for _, name := range []string{
		"inbox_ingress.go",
		"inbox_ingress_ingest.go",
		"inbox_human_lock_send.go",
	} {
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(filepath.Join(".", name))
			if err != nil {
				t.Fatalf("读取 %s 失败: %v", name, err)
			}
			seen := 0
			for i, line := range strings.Split(string(data), "\n") {
				trimmed := strings.TrimSpace(line)
				if strings.HasPrefix(trimmed, "//") || strings.HasPrefix(trimmed, "/*") || strings.HasPrefix(trimmed, "*") {
					continue
				}
				if !inboxRawKeyConcat.MatchString(line) {
					continue
				}
				seen++
				if !strings.Contains(line, "tenant.RedisKey(") && !strings.Contains(line, "inboxConversationKey(") {
					t.Errorf("%s:%d 锁键未走租户范围键构造：%s", name, i+1, trimmed)
				}
			}
			if seen == 0 {
				t.Fatalf("%s 未找到任何锁键构造，静态判据可能失效", name)
			}
		})
	}
}

// F-S086-04：包级 init 里的死 cron 必须彻底退场，只保留显式装配入口。
func TestSnoozeCron_NoAutoStartInit(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(".", "inbox_snooze_cron.go"))
	if err != nil {
		t.Fatalf("读取 inbox_snooze_cron.go 失败: %v", err)
	}
	source := string(data)
	for _, forbidden := range []string{"func init()", "Start(context.Background())", "InboxSnoozeCronForTest"} {
		if strings.Contains(source, forbidden) {
			t.Errorf("inbox_snooze_cron.go 不应再出现 %q", forbidden)
		}
	}
	for _, kept := range []string{"func NewInboxSnoozeCron(", "func (c *InboxSnoozeCron) RunOnce("} {
		if !strings.Contains(source, kept) {
			t.Errorf("inbox_snooze_cron.go 应保留显式装配/测试入口 %q", kept)
		}
	}
}
