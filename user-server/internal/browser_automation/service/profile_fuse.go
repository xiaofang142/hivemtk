package service

import (
	"context"

	"hivemtk-user/internal/browser_automation/model"
	"hivemtk-user/internal/pkg/utils/logger"
)

// profile_fuse.go — Chunk2 单主 Profile 健康监护：封号熔断写入。
//
// 本项目风控特色是复用主 Profile（不做多账号矩阵），熔断对象是
// 「平台 × 主 Profile 登录态」而非某个子账号。熔断状态必须落库——
// Executor 是进程级单例，内存计数会跨 session 串包，重启即丢。

// recordProfileBlocked 封号熔断写入：MarkBlocked 落库 + block_fused 审计帧。
// profileHealthRepo==nil（未接线）时跳过写入——熔断是增强不是硬闸，执行不受影响。
// 返回库错误（调用方决定是否中止）；审计帧失败仅告警（appendCommandLog 自带 nil-safe）。
//
// F-S060-04：写库必须脱离执行 ctx 的取消链。熔断是在「执行超时/用户中止/风控页终止」
// 这些 ctx 已经 Done 的路径上命中的——用 execCtx 写就是必然失败，而调用方把错误丢掉，
// 于是「检测到封号」这件事只剩一行日志，下一次 RunTask 读闸照样放行。预算用
// ledgerWriteBudget（单行 UPDATE，与 submit_state 同口径），不继承执行期取消。
func (e *Executor) recordProfileBlocked(ctx context.Context, task *model.BrowserTask, session *model.BrowserSession, reason string) error {
	platform := taskPlatformID(task)
	seq := 0
	if e.profileHealthRepo == nil {
		return nil
	}
	writeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), ledgerWriteBudget)
	defer cancel()
	if err := e.profileHealthRepo.MarkBlocked(writeCtx, platform, reason); err != nil {
		logger.Errorf("[BrowserFuse] 熔断落库失败 platform=%s: %v", platform, err)
		return err
	}
	e.appendCommandLog(writeCtx, session.ID, task.ID, 0, seq, "event", "block_fused",
		map[string]any{"platform": platform, "reason": truncateRunes(reason, 200, "…")}, 0, verdict(false))
	return nil
}
