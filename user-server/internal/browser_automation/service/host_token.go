package service

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"

	hrepo "hivemtk-user/internal/repository"
)

// Host 通道 token 机制（参照 BridgeIngressGuard：KV 存储 + fail-closed + _prev 轮换）。
// token 形如 "bh_<userID>_<rand>"——userID 内嵌使 WS 握手即完成 连接↔用户 绑定，
// 命令只路由到归属 Host，绝不跨用户投递（多租户边界，设计文档 §10）。

const (
	hostTokenKey     = "browser_host_token"
	hostTokenPrevKey = "browser_host_token_prev"
)

// GenerateHostToken admin 生成绑定用户的 Host token
func GenerateHostToken(userID uint) (string, error) {
	if userID == 0 {
		return "", ErrHostTokenOwnerRequired
	}
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return fmt.Sprintf("bh_%d_%s", userID, hex.EncodeToString(buf)), nil
}

// ErrHostTokenOwnerRequired 拒绝生成无归属的 token。
// 「默认 user=1」正是 F-S058-01 的入口：一个没有归属的 token 会把命令路由到一个
// 谁也没登录过的身份上，且拿 token 的人不知道自己拿到的是谁的通道。
var ErrHostTokenOwnerRequired = fmt.Errorf("host token 必须绑定明确的归属用户（user_id=0 拒绝生成）")

// HostTokenOwner 返回当前 Host token 的归属 userID；KV 中没有 token 时返回 (0, nil)。
//
// 只认当前值（hostTokenKey），不认 _prev：_prev 是轮换宽限期的兼容候选，不是「谁是主人」
// 的事实来源。当前值存在却解析不出归属时返回错误而不是 0——把不可解析当成「没有 token」
// 会让下一次重置悄悄回落到某个默认身份（F-S058-01 的同一形状）。
func HostTokenOwner(ctx context.Context, kvRepo hrepo.PlatformConfigKVRepository) (uint, error) {
	v, err := kvRepo.Get(ctx, hostTokenKey)
	if err != nil {
		return 0, err
	}
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, nil
	}
	id, ok := parseHostTokenUser(v)
	if !ok {
		return 0, fmt.Errorf("KV 中的 Host token 格式不可解析，无法判定归属（拒绝按默认用户重置）")
	}
	return id, nil
}

// RotateHostTokenFor 以 owner 为归属生成新 token：当前值滚入 _prev（保持旧 token 平滑过渡），
// 写入新值。_prev 没有时限——与全仓 bridge_ingest_token_prev / webhook *_prev 同一形状，
// 旧值一直可用到下一次轮换把它挤出。所以「撤销泄露的 token」要重置两次，
// controller 侧给运维的那句话必须与此一致（由 host_loopback_b19f_test.go 钉住）。
//
// F-S058-01：新 token 一律绑定**发起轮换的账号**，不再沿用旧 token 里内嵌的 userID。
// 旧实现把上一任的 userID 抄进新 token 并把它回给调用方，租户 admin 因此拿到一条
// 属于别人的 Host 通道。归属只能由调用方身份决定——这是「谁拿到 token 谁就是 Host」
// 这条协议事实唯一的合法来源。
func RotateHostTokenFor(ctx context.Context, kvRepo hrepo.PlatformConfigKVRepository, owner uint) (string, error) {
	if owner == 0 {
		return "", ErrHostTokenOwnerRequired
	}
	old, err := kvRepo.Get(ctx, hostTokenKey)
	if err != nil {
		return "", err
	}
	newToken, err := GenerateHostToken(owner)
	if err != nil {
		return "", err
	}
	old = strings.TrimSpace(old)
	if old != "" {
		if _, err := kvRepo.Upsert(ctx, hostTokenPrevKey, old); err != nil {
			return "", err
		}
	}
	if _, err := kvRepo.Upsert(ctx, hostTokenKey, newToken); err != nil {
		return "", err
	}
	return newToken, nil
}

// parseHostTokenUser 从 token 解出归属 userID
func parseHostTokenUser(token string) (uint, bool) {
	parts := strings.SplitN(token, "_", 3)
	if len(parts) != 3 || parts[0] != "bh" {
		return 0, false
	}
	id, err := strconv.ParseUint(parts[1], 10, 32)
	if err != nil || id == 0 {
		return 0, false
	}
	return uint(id), true
}

// ValidateHostToken 校验 token（常量时间比较，双 token 候选），返回归属 userID。
// fail-closed：KV 未配置任何 token 时拒绝。
func ValidateHostToken(ctx context.Context, kvRepo hrepo.PlatformConfigKVRepository, got string) (uint, bool) {
	candidates := make([]string, 0, 2)
	if v, err := kvRepo.Get(ctx, hostTokenKey); err == nil && strings.TrimSpace(v) != "" {
		candidates = append(candidates, strings.TrimSpace(v))
	}
	if v, err := kvRepo.Get(ctx, hostTokenPrevKey); err == nil && strings.TrimSpace(v) != "" {
		candidates = append(candidates, strings.TrimSpace(v))
	}
	if len(candidates) == 0 {
		return 0, false
	}
	for _, want := range candidates {
		if subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1 {
			id, ok := parseHostTokenUser(want)
			if !ok {
				return 0, false
			}
			return id, true
		}
	}
	return 0, false
}

// EnsureHostTokenExists 进程启动时若 KV 无 token 则自动为 admin 生成一个（避免首次部署 fail-closed 卡死）。
// 返回值仅记日志用。
func EnsureHostTokenExists(ctx context.Context, kvRepo hrepo.PlatformConfigKVRepository) {
	v, err := kvRepo.Get(ctx, hostTokenKey)
	if err == nil && strings.TrimSpace(v) != "" {
		return
	}
	tok, err := GenerateHostToken(1)
	if err != nil {
		return
	}
	if _, err := kvRepo.Upsert(ctx, hostTokenKey, tok); err != nil {
		return
	}
}
