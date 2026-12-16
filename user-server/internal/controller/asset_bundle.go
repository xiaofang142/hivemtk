// Package controller 提供 AssetBundle（资产包）的 HTTP 路由。
//
// 方向9：资产包模式
// 文档依据：docs/企业级架构优化/资产包模式.md
//
// 设计原则：
//  1. 严格按五层架构：Controller 仅做 HTTP 适配，业务放 Service
//  2. 入参绑定 DTO，出参 JSON
//  3. 不直接持有 db / repository（全部由 service 屏蔽）
package controller

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"hivemtk-user/internal/aiagent/llm"
	"hivemtk-user/internal/middleware"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/dto"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/errhttp"
	"hivemtk-user/internal/pkg/utils/logger"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/platform"
	"hivemtk-user/internal/service"
)

// AssetBundleController 资产包 HTTP 控制器
type AssetBundleController struct {
	svc *service.AssetBundleService
}

// NewAssetBundleController 构造控制器
func NewAssetBundleController(svc *service.AssetBundleService) *AssetBundleController {
	return &AssetBundleController{svc: svc}
}

// Register 注册路由
//
// 路由：
//
//	POST   /api/asset-bundle              创建
//	PUT    /api/asset-bundle/:id          更新
//	GET    /api/asset-bundle/:id          查询
//	GET    /api/asset-bundle/by-aid/:aid  按 AssetID 查询
//	POST   /api/asset-bundle/list         分页
//	POST   /api/asset-bundle/:id/publish  启用
//	POST   /api/asset-bundle/:id/archive  归档
//	DELETE /api/asset-bundle/:id          软删
//	POST   /api/asset-bundle/weave        Weave 织布
//	POST   /api/asset-bundle/merchant-save 商户表单保存
//	POST   /api/asset-bundle/merchant-parse/:aid 商户表单解析
//	POST   /api/asset-bundle/:id/enable   热启用（方向 D1，立即生效）
//	POST   /api/asset-bundle/:id/disable  热禁用（方向 D1，立即生效）
//	POST   /api/asset-bundle/enabled/list 查询已热启用的资产包列表
func (c *AssetBundleController) Register(rg *gin.RouterGroup) {
	// 读面（Get/List/weave 结果之外的 by-aid）只要求登录态：资产包与智能体一样
	// 是租户内共享资源（智能体编辑页需要下拉选包），owner 级隔离不在本期口径——
	// 写面已全部收口 admin，提示词 IP 的租户内可见性与智能体一致（审计二轮留档）。
	g := rg.Group("/asset-bundle")

	g.GET("/:id", c.Get)
	g.GET("/by-aid/:aid", c.GetByAssetID)
	g.POST("/list", c.List)
	g.POST("/enabled/list", c.GetEnabled)
	g.POST("/:id/rate", c.Rate)

	admin := rg.Group("/asset-bundle", middleware.AdminAuthMiddleware())
	{
		admin.POST("", c.Create)
		admin.PUT("/:id", c.Update)
		admin.DELETE("/:id", c.Delete)
		admin.POST("/:id/publish", c.Publish)
		admin.POST("/:id/archive", c.Archive)
		admin.POST("/:id/enable", c.Enable)
		admin.POST("/:id/disable", c.Disable)
		admin.POST("/:id/submit-platform", c.SubmitToPlatform)
		admin.POST("/:id/platform-status/refresh", c.PlatformStatusRefresh)
		admin.GET("/:id/versions", c.VersionLogs)
		admin.POST("/weave", c.Weave)
		admin.POST("/sandbox-chat", c.SandboxChat)
		admin.POST("/merchant-save", c.MerchantSave)
		admin.POST("/merchant-parse/:aid", c.MerchantParse)
	}
}

// @Summary      已提交平台审核
// @Tags      asset-bundle
// @Router    /api/asset-bundle/{id}/submit-platform [post]
// SubmitToPlatform 将本地资产包提交平台审核上架（开发者上架链路）
//
// 路由参数 :id 的语义与兄弟路由（publish/archive/enable/disable）保持一致：资产包主键 id。
// 前端 Playground 传的是 bundle.id（数字主键），而 SubmitToPlatform 需要的是 asset_id
// （业务 slug），历史上这里直接把 :id 当 asset_id 用，导致数字主键永远查不到资产包、
// 上架链路 100% 报 "record not found"。这里显式做一次主键→asset_id 归一化。
func (c *AssetBundleController) SubmitToPlatform(ctx *gin.Context) {
	if rejectPlatformDisabled(ctx) {
		return
	}

	rawID := ctx.Param("id")
	if rawID == "" {
		response.Error(ctx, http.StatusBadRequest, "invalid asset id")
		return
	}
	assetID, err := c.resolveAssetID(ctx, rawID)
	if err != nil {
		response.ErrorFromDB(ctx, err, "提交平台失败，请稍后重试")
		return
	}
	platformAssetID, err := c.svc.SubmitToPlatform(ctx.Request.Context(), assetID)
	if err != nil {
		logger.Errorf("[asset-bundle] submit to platform failed: %v", err)
		respondSubmitPlatformError(ctx, err)
		return
	}
	response.Success(ctx, gin.H{"platform_asset_id": platformAssetID}, "已提交平台审核")
}

// PlatformStatusRefresh 拉取平台审核状态并落库（审核结果回程）
//
// 平台 approve/reject 不回调 user-server，本地以拉取方式闭环；
// 前端在列表/编辑页展示 platform_status 与驳回理由。
// 状态码口径：200 已刷新并返回最新视图；404 包不存在；409 未提交过平台；503/502 平台侧异常。
func (c *AssetBundleController) PlatformStatusRefresh(ctx *gin.Context) {
	if rejectPlatformDisabled(ctx) {
		return
	}
	rawID := ctx.Param("id")
	bundleID, err := strconv.ParseInt(rawID, 10, 64)
	if err != nil || bundleID <= 0 {
		response.Error(ctx, http.StatusBadRequest, "非法资产包 ID")
		return
	}
	bundle, err := c.svc.RefreshPlatformStatus(ctx.Request.Context(), bundleID)
	if err != nil {
		// FA-ASSET-SUBMIT-01：平台实态已获取但本地投影写失败——回 202 待对账，
		// 分别带上平台实态与本地投影，绝不报「已刷新」成功。
		if respondStalePlatformProjection(ctx, err, "平台状态已获取但本地同步失败，待对账，请重试") {
			return
		}
		if errhttp.IsNotFoundError(err) {
			response.NotFound(ctx, assetBundleNotFoundMsg(bundleID))
			return
		}
		if errors.Is(err, service.ErrBundleNotSubmitted) {
			response.Error(ctx, http.StatusConflict, "该资产包尚未提交平台审核")
			return
		}
		respondSubmitPlatformError(ctx, err)
		return
	}
	response.Success(ctx, service.FromAssetBundleModel(bundle), "已刷新平台审核状态")
}

// respondSubmitPlatformError 区分"平台侧没配好"和"我们自己的服务出错"。
//
// 贡献者身份依赖商户密钥 + platform.secret，缺任一项时 contributorIdentity 返回
// ErrPlatformNotConfigured。这条错误原先落到 ErrorFromDB 的兜底 500，把部署配置
// 缺失报成了服务端故障；对调用方而言重试无用，状态码应当明确是"暂时不可用"。
func respondSubmitPlatformError(ctx *gin.Context, err error) {
	// FA-ASSET-SUBMIT-01：平台动作已生效但本地投影未同步——走 202 待对账分支。
	if respondStalePlatformProjection(ctx, err, "平台操作已生效但本地状态同步失败，待对账，请刷新状态后重试") {
		return
	}
	switch {
	case errors.Is(err, platform.ErrPlatformNotConfigured):
		response.Error(ctx, http.StatusServiceUnavailable,
			"平台集成未配置，暂时无法提交上架，请联系平台管理员")
	case errors.Is(err, platform.ErrContributorUnauthorized):
		response.Error(ctx, http.StatusBadGateway,
			"平台贡献者认证失败，请检查平台集成配置")
	default:
		response.ErrorFromDB(ctx, err, "提交平台失败，请稍后重试")
	}
}

// respondStalePlatformProjection 若 err 是「平台实态已获取但本地投影写失败」，
// 返回 202 Accepted + 结构化的待对账数据，并告知调用方已处理（返回 true）。
// 平台实态（platform_status）与本地投影（local_status）分别呈现，前端据此提示重试。
func respondStalePlatformProjection(ctx *gin.Context, err error, message string) bool {
	var stale *service.PlatformProjectionStaleError
	if !errors.As(err, &stale) {
		return false
	}
	response.Accepted(ctx, gin.H{
		"synced":               false,
		"platform_asset_id":    stale.PlatformAssetID,
		"platform_status":      stale.PlatformStatus,
		"platform_review_note": stale.PlatformReviewNote,
		"local_status":         stale.LocalStatus,
	}, message)
	return true
}

// assetBundleWriteError 统一资产包写操作的错误出口：
// 记录不存在 → 404 + 具体对象文案（仓储只回 gorm.ErrRecordNotFound 的英文原文，
// 直接透出会变成「record not found」）；其余交给 ErrorFromDB 按错误类型分派。
func assetBundleWriteError(ctx *gin.Context, err error, notFoundMsg, op string) {
	if errhttp.IsNotFoundError(err) {
		response.NotFound(ctx, notFoundMsg)
		return
	}
	response.ErrorFromDB(ctx, err, op)
}

func assetBundleNotFoundMsg(id int64) string {
	return "资产包不存在（id=" + strconv.FormatInt(id, 10) + "）"
}

// resolveAssetID 把路由参数归一化成 asset_id：
//   - 数字主键（前端 bundle.id）→ 查库取该资产包的 asset_id
//   - 非数字（历史调用方直接传 asset_id slug）→ 原样返回
func (c *AssetBundleController) resolveAssetID(ctx *gin.Context, rawID string) (string, error) {
	bundleID, parseErr := strconv.ParseInt(rawID, 10, 64)
	if parseErr != nil {
		// 非数字：按 asset_id slug 兼容处理。
		return rawID, nil
	}
	bundle, err := c.svc.GetBundle(ctx.Request.Context(), bundleID)
	if err != nil {
		return "", err
	}
	if bundle == nil {
		return "", fmt.Errorf("资产包不存在: %d", bundleID)
	}
	return bundle.AssetID, nil
}

// @Summary      创建资产包
// @Tags      asset-bundle
// @Router    /api/asset-bundle [post]
// Create 创建
func (c *AssetBundleController) Create(ctx *gin.Context) {
	var req dto.AssetBundleCreateRequest
	if !response.BindJSON(ctx, &req) {
		return
	}
	bundle := &model.AssetBundle{
		AssetID:     req.AssetID,
		Title:       req.Title,
		Description: req.Description,
		Author:      req.Author,
		Version:     req.Version,
		Scope:       model.AssetBundleScope(req.Scope),
		Industry:    req.Industry,
		Language:    req.Language,
		Tags:        req.Tags,
		Messages:    service.AssetBundleMessagesFromDTO(req.Messages),
	}
	if err := c.svc.CreateBundle(ctx.Request.Context(), bundle); err != nil {
		logger.Errorf("[asset-bundle] create failed: %v", err)
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}
	response.Success(ctx, bundle, "ok")
}

// @Summary      更新资产包
// @Tags      asset-bundle
// @Router    /api/asset-bundle/{id} [put]
// Update 更新
func (c *AssetBundleController) Update(ctx *gin.Context) {
	id, err := strconv.ParseInt(ctx.Param("id"), 10, 64)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "invalid id")
		return
	}
	var req dto.AssetBundleUpdateRequest
	if !response.BindJSON(ctx, &req) {
		return
	}
	req.ID = id
	bundle := &model.AssetBundle{
		ID:          req.ID,
		Title:       req.Title,
		Description: req.Description,
		Author:      req.Author,
		Version:     req.Version,
		Scope:       model.AssetBundleScope(req.Scope),
		Industry:    req.Industry,
		Language:    req.Language,
		Tags:        req.Tags,
		Messages:    service.AssetBundleMessagesFromDTO(req.Messages),
		Status:      model.AssetBundleStatus(req.Status),
		CoverImage:  req.CoverImage,
	}
	if err := c.svc.UpdateBundle(ctx.Request.Context(), bundle, service.BundleUpdateMeta{
		ChangeNote: req.ChangeNote,
		Operator:   ctx.GetString("username"),
	}); err != nil {
		logger.Errorf("[asset-bundle] update failed: %v", err)
		assetBundleWriteError(ctx, err, assetBundleNotFoundMsg(id), "更新资产包失败")
		return
	}
	// W-5：Update 只回写 DTO 携带的列（tenant_id 等身份列不在更新白名单内），
	// 直接回显请求 DTO 构造的模型会让 tenant_id 恒为 0。更新成功后按主键回读，
	// 让响应反映库内真相；回读失败不推翻已成功的更新，降级回显原模型并告警。
	if updated, getErr := c.svc.GetBundle(ctx.Request.Context(), id); getErr != nil || updated == nil {
		logger.Warnf("[asset-bundle] update succeeded but re-read failed: id=%d err=%v", id, getErr)
	} else {
		bundle = updated
	}
	response.Success(ctx, bundle, "ok")
}

// @Summary      按 ID 查
// @Tags      asset-bundle
// @Router    /api/asset-bundle/{id} [get]
// Get 按 ID 查
func (c *AssetBundleController) Get(ctx *gin.Context) {
	id, err := strconv.ParseInt(ctx.Param("id"), 10, 64)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "invalid id")
		return
	}
	bundle, err := c.svc.GetBundle(ctx.Request.Context(), id)
	if err != nil {
		if errhttp.IsNotFoundError(err) {
			response.NotFound(ctx, "资产包不存在（id="+strconv.FormatInt(id, 10)+"）")
			return
		}
		response.ErrorFromDB(ctx, err, "查询资产包失败")
		return
	}
	response.Success(ctx, bundle, "ok")
}

// @Summary      按业务键查
// @Tags      asset-bundle
// @Router    /api/asset-bundle/by-aid/{aid} [get]
// GetByAssetID 按业务键查
func (c *AssetBundleController) GetByAssetID(ctx *gin.Context) {
	aid := ctx.Param("aid")
	bundle, err := c.svc.GetBundleByAssetID(ctx.Request.Context(), aid)
	if err != nil {
		if errhttp.IsNotFoundError(err) {
			response.NotFound(ctx, "资产包不存在（asset_id="+aid+"）")
			return
		}
		response.ErrorFromDB(ctx, err, "查询资产包失败")
		return
	}
	response.Success(ctx, bundle, "ok")
}

// @Summary      分页
// @Tags      asset-bundle
// @Router    /api/asset-bundle/list [post]
// List 分页
func (c *AssetBundleController) List(ctx *gin.Context) {
	var req dto.AssetBundleListRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		if err2 := ctx.ShouldBindQuery(&req); err2 != nil {
			response.Error(ctx, http.StatusBadRequest, err.Error())
			return
		}
	}
	// 仓储会静默归一化分页（page<=0→1、size<=0→20、size>200→200）。
	// 原样回显请求值会出现「size:0 却返回 20 条」，前端分页器据此算错页数，
	// 因此这里用同一规则归一化后再回显。
	page, size := req.Page, req.Size
	if page <= 0 {
		page = 1
	}
	if size <= 0 {
		size = 20
	}
	if size > 200 {
		size = 200
	}
	list, total, err := c.svc.ListBundlesWithParams(ctx.Request.Context(),
		req.Keyword, req.Author, req.Industry, req.Language, req.Scope, assetBundleStatusToInt(model.AssetBundleStatus(req.Status)), strings.Join(req.Tags, ","), page, size)
	if err != nil {
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}
	response.Success(ctx, dto.AssetBundleListResponse{
		List: service.FromAssetBundleModelList(list), Total: total, Page: page, Size: size,
	}, "ok")
}

// @Summary      资产包评分（1-5 分，一人一包一票）
// @Tags      asset-bundle
// @Router    /api/asset-bundle/{id}/rate [post]
// Rate 资产包评分（:id 支持数字主键或 asset_id slug，与 resolveAssetID 口径一致）
func (c *AssetBundleController) Rate(ctx *gin.Context) {
	assetID, err := c.resolveAssetID(ctx, ctx.Param("id"))
	if err != nil {
		if errhttp.IsNotFoundError(err) {
			response.NotFound(ctx, "资产包不存在")
			return
		}
		response.ErrorFromDB(ctx, err, "解析资产包失败")
		return
	}
	var req struct {
		Score int `json:"score" binding:"required"`
	}
	if !response.BindJSON(ctx, &req) {
		return
	}
	userID := ctx.GetUint("user_id")
	if userID == 0 {
		response.Error(ctx, http.StatusUnauthorized, "未登录或登录态无效")
		return
	}
	if err := c.svc.RateBundle(ctx.Request.Context(), assetID, userID, req.Score); err != nil {
		response.ErrorFromDB(ctx, err, "评分失败")
		return
	}
	response.Success(ctx, gin.H{"asset_id": assetID, "score": req.Score}, "评分成功")
}

// @Summary      版本轨迹
// @Tags      asset-bundle
// @Router    /api/asset-bundle/{id}/versions [get]
// VersionLogs 版本轨迹读取（此前日志表只写不读）
func (c *AssetBundleController) VersionLogs(ctx *gin.Context) {
	assetID, err := c.resolveAssetID(ctx, ctx.Param("id"))
	if err != nil {
		if errhttp.IsNotFoundError(err) {
			response.NotFound(ctx, "资产包不存在")
			return
		}
		response.ErrorFromDB(ctx, err, "解析资产包失败")
		return
	}
	limit := 50
	if l := ctx.Query("limit"); l != "" {
		if n, perr := strconv.Atoi(l); perr == nil && n > 0 {
			limit = n
		}
	}
	logs, err := c.svc.GetVersionLogs(ctx.Request.Context(), assetID, limit)
	if err != nil {
		response.ErrorFromDB(ctx, err, "版本轨迹查询失败")
		return
	}
	response.Success(ctx, gin.H{"asset_id": assetID, "list": logs}, "ok")
}

// @Summary      启用
// @Tags      asset-bundle
// @Router    /api/asset-bundle/{id}/publish [post]
// Publish 启用
func (c *AssetBundleController) Publish(ctx *gin.Context) {
	id, err := strconv.ParseInt(ctx.Param("id"), 10, 64)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "invalid id")
		return
	}
	if err := c.svc.PublishBundle(ctx.Request.Context(), id); err != nil {
		assetBundleWriteError(ctx, err, assetBundleNotFoundMsg(id), "启用资产包失败")
		return
	}
	response.Success(ctx, "ok", "ok")
}

// @Summary      归档
// @Tags      asset-bundle
// @Router    /api/asset-bundle/{id}/archive [post]
// Archive 归档
func (c *AssetBundleController) Archive(ctx *gin.Context) {
	id, err := strconv.ParseInt(ctx.Param("id"), 10, 64)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "invalid id")
		return
	}
	if err := c.svc.ArchiveBundle(ctx.Request.Context(), id); err != nil {
		assetBundleWriteError(ctx, err, assetBundleNotFoundMsg(id), "归档资产包失败")
		return
	}
	response.Success(ctx, "ok", "ok")
}

// @Summary      热启用资产包（方向 D1，立即生效，无需重启）
// @Tags      asset-bundle
// @Router    /api/asset-bundle/{id}/enable [post]
// Enable 热启用资产包（方向 D1，立即生效，无需重启）
func (c *AssetBundleController) Enable(ctx *gin.Context) {
	id, err := strconv.ParseInt(ctx.Param("id"), 10, 64)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "invalid id")
		return
	}
	bundle, err := c.svc.EnableBundle(ctx.Request.Context(), id)
	if err != nil {
		logger.Errorf("[asset-bundle] enable failed: %v", err)
		assetBundleWriteError(ctx, err, assetBundleNotFoundMsg(id), "热启用资产包失败")
		return
	}
	response.Success(ctx, bundle, "enabled")
}

// @Summary      热禁用资产包（方向 D1，立即生效，无需重启）
// @Tags      asset-bundle
// @Router    /api/asset-bundle/{id}/disable [post]
// Disable 热禁用资产包（方向 D1，立即生效，无需重启）
func (c *AssetBundleController) Disable(ctx *gin.Context) {
	id, err := strconv.ParseInt(ctx.Param("id"), 10, 64)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "invalid id")
		return
	}
	bundle, err := c.svc.DisableBundle(ctx.Request.Context(), id)
	if err != nil {
		logger.Errorf("[asset-bundle] disable failed: %v", err)
		assetBundleWriteError(ctx, err, assetBundleNotFoundMsg(id), "热禁用资产包失败")
		return
	}
	response.Success(ctx, bundle, "disabled")
}

// @Summary      查询已热启用的资产包列表
// @Tags      asset-bundle
// @Router    /api/asset-bundle/enabled/list [post]
// GetEnabled 查询已热启用的资产包列表
func (c *AssetBundleController) GetEnabled(ctx *gin.Context) {
	list, err := c.svc.GetEnabledBundles(ctx.Request.Context())
	if err != nil {
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}
	response.Success(ctx, gin.H{"list": list, "total": len(list)}, "ok")
}

// @Summary      软删
// @Tags      asset-bundle
// @Router    /api/asset-bundle/{id} [delete]
// Delete 软删
func (c *AssetBundleController) Delete(ctx *gin.Context) {
	id, err := strconv.ParseInt(ctx.Param("id"), 10, 64)
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, "invalid id")
		return
	}
	if err := c.svc.DeleteBundle(ctx.Request.Context(), id); err != nil {
		assetBundleWriteError(ctx, err, assetBundleNotFoundMsg(id), "删除资产包失败")
		return
	}
	response.Success(ctx, "ok", "ok")
}

// @Summary      织布算法
// @Tags      asset-bundle
// @Router    /api/asset-bundle/weave [post]
// Weave 织布算法
func (c *AssetBundleController) Weave(ctx *gin.Context) {
	var req dto.WeaveRequest
	if !response.BindJSON(ctx, &req) {
		return
	}
	in := service.WeaveInput{
		UserQuery:    req.UserQuery,
		ChatHistory:  service.AssetBundleMessagesFromDTO(req.ChatHistory),
		MerchantVars: req.MerchantVars,
		Sandbox:      req.Sandbox,
		// sandbox 只对管理员生效：普通用户（若未来开放 weave）传 sandbox 不得绕过闸门
		AdminBypass: ctx.GetString("role") == "admin",
	}
	// stats 由 Weave 纯函数真实回填（此前 RAGMessages/StrippedFewShots 是恒 0/1 的假统计）
	weaveStats := &service.WeaveResultStats{}
	in.ResultStats = weaveStats
	for _, d := range req.RAGDocs {
		in.RAGDocs = append(in.RAGDocs, service.RAGDocument{
			ID: d.ID, Title: d.Title, Content: d.Content, Score: d.Score, Source: d.Source,
		})
	}
	if req.Options != nil {
		in.Options = service.WeaveOptions{
			RAGPosition:         service.RAGInsertPosition(req.Options.RAGPosition),
			MaxHistoryMessages:  req.Options.MaxHistoryMessages,
			StripFewShotJSON:    req.Options.StripFewShotJSON,
			IncludeMerchantVars: req.Options.IncludeMerchantVars,
		}
	}
	msgs, err := c.svc.WeaveForRequest(ctx.Request.Context(), req.AssetID, req.UserQuery, &in)
	if err != nil {
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}
	stats := dto.WeaveStats{
		AssetMessages:    len(in.Asset.Messages),
		RAGMessages:      weaveStats.RAGMessages,
		HistoryMessages:  len(in.ChatHistory),
		FinalTotal:       len(msgs),
		StrippedFewShots: weaveStats.StrippedFewShots,
	}
	response.Success(ctx, dto.WeaveResponse{
		Messages:     service.AssetBundleMessagesToDTO(msgs),
		ResultLength: len(msgs),
		Stats:        stats,
	}, "ok")
}

func (c *AssetBundleController) SandboxChat(ctx *gin.Context) {
	var req dto.SandboxChatRequest
	if !response.BindJSON(ctx, &req) {
		return
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		response.Error(ctx, http.StatusBadRequest, "请选择模型")
		return
	}
	messages := make([]llm.ChatMessage, 0, len(req.Messages))
	hasContent := false
	for _, item := range req.Messages {
		role := strings.TrimSpace(item.Role)
		if role == "" {
			role = "user"
		}
		if item.Content != "" {
			hasContent = true
		}
		messages = append(messages, llm.ChatMessage{Role: role, Content: item.Content})
	}
	if !hasContent {
		response.Error(ctx, http.StatusBadRequest, "消息内容不能为空")
		return
	}
	result, err := c.svc.SandboxChat(ctx.Request.Context(), llm.DispatchRequest{
		Model:       model,
		Messages:    messages,
		Temperature: req.Temperature,
		MaxTokens:   req.MaxTokens,
	})
	if err != nil {
		if errors.Is(err, llm.ErrModelUnavailable) {
			response.Error(ctx, http.StatusBadRequest, "模型不可用，请在模型与推理配置中检查启用状态")
			return
		}
		response.ErrorFromDB(ctx, err, "模型调用失败，请稍后重试")
		return
	}
	response.Success(ctx, dto.SandboxChatResponse{
		Content:   result.Content,
		Provider:  result.Provider,
		Model:     result.Model,
		LatencyMs: result.LatencyMs,
	}, "ok")
}

// @Summary      商户低代码表单保存（把表单反向翻译成标准 messages 数组）
// @Tags      asset-bundle
// @Router    /api/asset-bundle/merchant-save [post]
// MerchantSave 商户低代码表单保存（把表单反向翻译成标准 messages 数组）
//
// 状态码口径：200 保存成功；400/409 参数或 asset_id 冲突；500 系统错误。
func (c *AssetBundleController) MerchantSave(ctx *gin.Context) {
	var req dto.MerchantFormSaveRequest
	if !response.BindJSON(ctx, &req) {
		return
	}
	bundle, err := service.BuildBundleFromMerchantForm(req)
	if err != nil {
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}
	// upsert 语义（版本保留/保存即生效/查询错误不吞）收口在 Service 层
	saved, err := c.svc.SaveMerchantBundle(ctx.Request.Context(), bundle)
	if err != nil {
		response.ErrorFromDB(ctx, err, "操作失败，请稍后重试")
		return
	}
	response.Success(ctx, saved, "ok")
}

// @Summary      解析 messages 数组为商户表单（前端回显用）
// @Tags      asset-bundle
// @Router    /api/asset-bundle/merchant-parse/{aid} [post]
// MerchantParse 解析 messages 数组为商户表单（前端回显用）
func (c *AssetBundleController) MerchantParse(ctx *gin.Context) {
	aid := ctx.Param("aid")
	bundle, err := c.svc.GetBundleByAssetID(ctx.Request.Context(), aid)
	if err != nil {
		if errhttp.IsNotFoundError(err) {
			response.NotFound(ctx, "资产包不存在（asset_id="+aid+"）")
			return
		}
		response.ErrorFromDB(ctx, err, "解析资产包失败")
		return
	}
	resp := service.ParseBundleToMerchantForm(bundle)
	response.Success(ctx, resp, "ok")
}

func assetBundleStatusToInt(s model.AssetBundleStatus) int {
	switch s {
	case model.AssetBundleStatusDraft:
		return 1
	case model.AssetBundleStatusActive:
		return 2
	case model.AssetBundleStatusInactive:
		return 3
	case model.AssetBundleStatusArchived:
		return 4
	default:
		return 0
	}
}
