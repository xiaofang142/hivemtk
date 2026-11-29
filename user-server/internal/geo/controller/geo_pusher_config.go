package controller

import (
	"encoding/json"
	"net/http"
	"sort"
	"strconv"
	"time"

	geomodel "hivemtk-user/internal/geo/model"
	"hivemtk-user/internal/geo/service"
	"hivemtk-user/internal/pkg/errhttp"
	"hivemtk-user/internal/pkg/utils/response"

	"github.com/gin-gonic/gin"
)

// GeoPusherConfigController 蜘蛛平台配置 CRUD
type GeoPusherConfigController struct {
	svc *service.PusherConfigService
}

func NewGeoPusherConfigController(svc *service.PusherConfigService) *GeoPusherConfigController {
	return &GeoPusherConfigController{svc: svc}
}

// pusherConfigView 推送凭据的对外视图。
//
// config_json 存的是百度 token / Google Service Account 私钥 / IndexNow key。
// 仓储读取时会解密还原成明文，因此任何 HTTP 响应都不得直接回显模型（明文/密文
// 都不回显）：这里只给 has_key 与顶层键名，供管理端渲染「已配置哪些字段」。
// 编辑时客户端重新提交 config_json 即可；省略该字段表示保持原值（见 service.Update）。
type pusherConfigView struct {
	ID          string     `json:"id"`
	Platform    string     `json:"platform"`
	DailyLimit  int        `json:"daily_limit"`
	UsedToday   int        `json:"used_today"`
	LastResetAt *time.Time `json:"last_reset_at"`
	Active      bool       `json:"active"`
	HasKey      bool       `json:"has_key"`
	KeyNames    []string   `json:"key_names,omitempty"`
	CreatedAt   time.Time  `json:"created_at"`
	UpdatedAt   time.Time  `json:"updated_at"`
}

// newPusherConfigView 生成脱敏视图（永不携带 config_json 的值）。
func newPusherConfigView(cfg *geomodel.GeoPusherConfig) pusherConfigView {
	v := pusherConfigView{
		ID:          cfg.ID,
		Platform:    cfg.Platform,
		DailyLimit:  cfg.DailyLimit,
		UsedToday:   cfg.UsedToday,
		LastResetAt: cfg.LastResetAt,
		Active:      cfg.Active,
		HasKey:      len(cfg.ConfigJSON) > 0,
		CreatedAt:   cfg.CreatedAt,
		UpdatedAt:   cfg.UpdatedAt,
	}
	// 只取顶层键名（不含值/嵌套内容），前端据此提示哪些凭据字段已配置。
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(cfg.ConfigJSON, &fields); err == nil && len(fields) > 0 {
		names := make([]string, 0, len(fields))
		for k := range fields {
			names = append(names, k)
		}
		sort.Strings(names)
		v.KeyNames = names
	}
	return v
}

func newPusherConfigViews(list []*geomodel.GeoPusherConfig) []pusherConfigView {
	out := make([]pusherConfigView, 0, len(list))
	for _, cfg := range list {
		out = append(out, newPusherConfigView(cfg))
	}
	return out
}

// pusherConfigRequest 只含可编辑字段；id/tenant_id/used_today/last_reset_at 由系统维护。
type pusherConfigRequest struct {
	Platform   *string         `json:"platform"`
	ConfigJSON json.RawMessage `json:"config_json"`
	DailyLimit *int            `json:"daily_limit"`
	Active     *bool           `json:"active"`
}

func (r pusherConfigRequest) toInput() service.PusherConfigInput {
	return service.PusherConfigInput{
		Platform:   r.Platform,
		ConfigJSON: r.ConfigJSON,
		DailyLimit: r.DailyLimit,
		Active:     r.Active,
	}
}

// @Summary      查询 GEO 推送平台配置列表
// @Tags      geo-pusher-config
// @Router    /api/geo/pushers [get]
func (c *GeoPusherConfigController) List(ctx *gin.Context) {
	page, _ := strconv.Atoi(ctx.DefaultQuery("page", "1"))
	limit, _ := strconv.Atoi(ctx.DefaultQuery("limit", "20"))
	list, total, err := c.svc.List(ctx.Request.Context(), page, limit)
	if err != nil {
		response.Error(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	response.Success(ctx, gin.H{"list": newPusherConfigViews(list), "total": total}, "ok")
}

// @Summary GET /api/geo/pushers/{id}
// @Tags      geo-pusher-config
// @Router    /api/geo/pushers/{id} [get]
func (c *GeoPusherConfigController) Get(ctx *gin.Context) {
	item, err := c.svc.Get(ctx.Request.Context(), ctx.Param("id"))
	if err != nil {
		if errhttp.IsNotFoundError(err) {
			response.Error(ctx, http.StatusNotFound, "推送平台配置不存在")
			return
		}
		response.Error(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	response.Success(ctx, newPusherConfigView(item), "ok")
}

// @Summary      新增 GEO 推送平台配置
// @Tags      geo-pusher-config
// @Router    /api/geo/pushers [post]
func (c *GeoPusherConfigController) Create(ctx *gin.Context) {
	var req pusherConfigRequest
	if !response.BindJSON(ctx, &req) {
		return
	}
	item, err := c.svc.Create(ctx.Request.Context(), req.toInput())
	if err != nil {
		response.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}
	response.Success(ctx, newPusherConfigView(item), "created")
}

// @Summary PUT /api/geo/pushers/{id}
// @Tags      geo-pusher-config
// @Router    /api/geo/pushers/{id} [put]
func (c *GeoPusherConfigController) Update(ctx *gin.Context) {
	var req pusherConfigRequest
	if !response.BindJSON(ctx, &req) {
		return
	}
	item, err := c.svc.Update(ctx.Request.Context(), ctx.Param("id"), req.toInput())
	if err != nil {
		if errhttp.IsNotFoundError(err) {
			response.Error(ctx, http.StatusNotFound, "推送平台配置不存在")
			return
		}
		response.Error(ctx, http.StatusBadRequest, err.Error())
		return
	}
	response.Success(ctx, newPusherConfigView(item), "updated")
}

// @Summary DELETE /api/geo/pushers/{id}
// @Tags      geo-pusher-config
// @Router    /api/geo/pushers/{id} [delete]
func (c *GeoPusherConfigController) Delete(ctx *gin.Context) {
	if err := c.svc.Delete(ctx.Request.Context(), ctx.Param("id")); err != nil {
		if errhttp.IsNotFoundError(err) {
			response.Error(ctx, http.StatusNotFound, "推送平台配置不存在")
			return
		}
		response.Error(ctx, http.StatusInternalServerError, err.Error())
		return
	}
	response.Success(ctx, nil, "deleted")
}
