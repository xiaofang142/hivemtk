package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"hivemtk-user/internal/pkg/tenant"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

const supplyChainLeadMarkMessageIDsQueryLengthLimit = 8192

type SupplyChainLeadMarkController struct {
	leadMarkService service.SupplyChainLeadMarkService
}

func NewSupplyChainLeadMarkController(leadMarkService service.SupplyChainLeadMarkService) *SupplyChainLeadMarkController {
	return &SupplyChainLeadMarkController{leadMarkService: leadMarkService}
}

type supplyChainLeadMarkResponse struct {
	MessageHubID      int64    `json:"message_hub_id"`
	IsSupplyChainLead bool     `json:"is_supply_chain_lead"`
	Roles             []string `json:"roles"`
	ItemCount         int64    `json:"item_count"`
}

func (controller *SupplyChainLeadMarkController) List(ctx *gin.Context) {
	tenantID, ok := channelTenantID(ctx)
	if !ok {
		return
	}
	if tenant.IsSystemScope(ctx.Request.Context()) {
		response.Error(ctx, http.StatusForbidden, "无权限")
		return
	}
	userID := utils.GetUID(ctx)
	if userID == 0 {
		response.Error(ctx, http.StatusUnauthorized, "缺少认证用户")
		return
	}
	messageHubIDs, valid := parseSupplyChainLeadMarkMessageIDs(ctx.Query("message_ids"))
	if !valid {
		response.Error(ctx, http.StatusBadRequest, "无效的消息 ID 参数")
		return
	}
	if len(messageHubIDs) == 0 {
		response.Success(ctx, gin.H{"items": []supplyChainLeadMarkResponse{}}, "查询成功")
		return
	}
	if controller == nil || controller.leadMarkService == nil {
		response.Error(ctx, http.StatusInternalServerError, "供应链查询失败")
		return
	}
	marks, err := controller.leadMarkService.ListSupplyChainLeadMarks(ctx.Request.Context(), service.SupplyChainLeadMarkRequest{
		TenantID:      tenantID,
		ViewerUserID:  userID,
		MessageHubIDs: messageHubIDs,
	})
	if err != nil {
		respondSupplyChainLeadMarkError(ctx, err)
		return
	}
	items := make([]supplyChainLeadMarkResponse, 0, len(marks))
	for _, mark := range marks {
		roles := append([]string{}, mark.Roles...)
		if roles == nil {
			roles = []string{}
		}
		items = append(items, supplyChainLeadMarkResponse{
			MessageHubID:      mark.MessageHubID,
			IsSupplyChainLead: mark.IsLead,
			Roles:             roles,
			ItemCount:         mark.ItemCount,
		})
	}
	response.Success(ctx, gin.H{"items": items}, "查询成功")
}

func parseSupplyChainLeadMarkMessageIDs(raw string) ([]int64, bool) {
	if len(raw) > supplyChainLeadMarkMessageIDsQueryLengthLimit {
		return nil, false
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return []int64{}, true
	}
	parts := strings.Split(trimmed, ",")
	if len(parts) > service.SupplyChainLeadMarkMessageIDLimit {
		return nil, false
	}
	messageHubIDs := make([]int64, 0, len(parts))
	seen := make(map[int64]struct{}, len(parts))
	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			return nil, false
		}
		for _, char := range part {
			if char < '0' || char > '9' {
				return nil, false
			}
		}
		parsed, err := strconv.ParseInt(part, 10, 64)
		if err != nil || parsed <= 0 || strconv.FormatInt(parsed, 10) != part {
			return nil, false
		}
		if _, exists := seen[parsed]; exists {
			continue
		}
		seen[parsed] = struct{}{}
		messageHubIDs = append(messageHubIDs, parsed)
	}
	return messageHubIDs, true
}

func respondSupplyChainLeadMarkError(ctx *gin.Context, err error) {
	switch {
	case errors.Is(err, service.ErrSupplyChainLeadMarkScopeInvalid):
		response.Error(ctx, http.StatusForbidden, "无权限")
	case errors.Is(err, service.ErrSupplyChainLeadMarkInputInvalid):
		response.Error(ctx, http.StatusBadRequest, "无效的消息 ID 参数")
	default:
		response.Error(ctx, http.StatusInternalServerError, "供应链查询失败")
	}
}
