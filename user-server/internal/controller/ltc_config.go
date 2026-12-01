package controller

import (
	"errors"
	"io"
	"net/http"
	"time"

	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

type LTCConfigController struct{}

func NewLTCConfigController() *LTCConfigController {
	return &LTCConfigController{}
}

func ltcConfigView(cfg *service.LTCConfig, guarded map[service.LTCStage]int) gin.H {
	stages := make(map[string]bool, len(service.LTCKnownStages))
	stageStatus := make([]gin.H, 0, len(service.LTCKnownStages))
	guardedRoutes := make(map[string]int, len(service.LTCKnownStages))
	guardedTotal := 0
	for _, st := range service.LTCKnownStages {
		on, _ := cfg.StagesEnabled.Get(st)
		stages[string(st)] = on
		active, reason := cfg.StageActive(st)
		stageStatus = append(stageStatus, gin.H{"stage": string(st), "active": active, "reason": reason})
		n := guarded[st]
		guardedRoutes[string(st)] = n
		guardedTotal += n
	}

	view := gin.H{
		"enabled":        cfg.Enabled,
		"stages_enabled": stages,
		"stage_status":   stageStatus,
		"thresholds":     cfg.Thresholds,
		"reach_rollout": gin.H{
			"mode":              cfg.ReachRollout.Mode,
			"whitelist":         cfg.ReachRollout.Whitelist,
			"whitelist_entries": len(cfg.ReachRollout.Whitelist),
		},
		"source":            cfg.Source,
		"degraded":          cfg.Degraded,
		"guarded_routes":    guardedRoutes,
		"guarded_total":     guardedTotal,
		"reading_hints":     cfg.ReadingHints(guarded),
		"cache_ttl_seconds": int(service.LTCConfigCacheTTL / time.Second),
		"kv_key":            service.LTCConfigKVKey,
		"max_bytes":         service.LTCConfigMaxBytes,
		"threshold_ranges": gin.H{
			"lead_score":       "1~100（0 等于拆掉这道闸门，C5 要求它与 confidence 各自独立）",
			"confidence":       "0.001~1",
			"discount_percent": "0~100（0 是合法的，含义是「任何折扣都要审批」）",
			"win_probability":  "0.001~1",
		},
		"threshold_bounds": service.LTCKnownThresholdBounds(),
	}
	if cfg.Degraded {
		view["degrade_reason"] = "配置读取异常，当前按默认关闭策略处理，请联系管理员查看服务日志"
	}
	return view
}

func (c *LTCConfigController) Get(ctx *gin.Context) {
	svc := service.GlobalLTCConfig()
	response.Success(ctx, ltcConfigView(svc.Config(ctx.Request.Context()), middleware.LTCGuardedRoutes()), "ok")
}

func (c *LTCConfigController) Put(ctx *gin.Context) {
	body, err := io.ReadAll(io.LimitReader(ctx.Request.Body, service.LTCConfigMaxBytes+1))
	if err != nil {
		logger.Warnf("ltc.config 读取请求体失败: %v", err)
		response.Error(ctx, http.StatusBadRequest, "读取请求体失败")
		return
	}
	if len(body) > service.LTCConfigMaxBytes {
		response.Error(ctx, http.StatusRequestEntityTooLarge,
			"ltc.config 超过 8KB 上限：整份策略是一个原子文档，不该被拆着写")
		return
	}

	cfg, perr := service.ParseLTCConfig(body)
	if perr != nil {
		response.Error(ctx, http.StatusBadRequest, "ltc.config 未保存："+perr.Error())
		return
	}

	svc := service.GlobalLTCConfig()
	res, serr := svc.Save(ctx.Request.Context(), cfg, ctx.GetUint("user_id"))
	if serr != nil {
		if errors.Is(serr, service.ErrLTCStoreUnavailable) {
			logger.Errorf("ltc.config 存储不可用: %v", serr)
			response.Error(ctx, http.StatusServiceUnavailable,
				"ltc.config 未写入（存储不可用）；当前生效的仍是改动前那一份，闸门不会因此放行任何路由")
			return
		}
		response.Error(ctx, http.StatusBadRequest, "ltc.config 未保存："+serr.Error())
		return
	}

	out := gin.H{
		"persisted":     res.Persisted,
		"audit_written": res.AuditWritten,
		"stored_bytes":  res.StoredBytes,
		"stages_on":     res.StagesOn,
		"effective":     ltcConfigView(svc.Config(ctx.Request.Context()), middleware.LTCGuardedRoutes()),
	}
	if res.AuditError != "" {
		out["audit_error"] = "配置已生效，但审计记录写入失败，请联系管理员查看服务日志"
	}
	response.Success(ctx, out, "ltc.config 已更新")
}
