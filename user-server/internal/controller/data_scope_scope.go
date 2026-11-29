// data_scope_scope.go 按行级隔离口径给"参数不在路径里"的接口补同一道裁决。
//
// 背景：central 的 middleware.DataScopeGuard 只能从 URL 路径参数取定位值（登记表
// 的键是 "METHOD /ginFullPath"）。S028 里几条接口把 customer_id / session_id 放在
// query 或 JSON body 里，登记表挂不上，于是绕开了 /api/customer/:id 已有的归属判定。
//
// 本文件不新增策略：行归属判定（超管全放 / 未分配按 AllowUnowned / 其余比对
// user_id 或 username）只有 middleware.RowScopeAllows 一处实现，这里只负责
// 取登记表行、组装拒绝响应。会话类接口另有既有的 service.SessionScope 执行点
// （GetSessionByIDStringScoped），不在这里重复。
package controller

import (
	"errors"
	"net/http"
	"strconv"

	"hivemtk-user/internal/middleware"
	"hivemtk-user/internal/model"
	"hivemtk-user/internal/pkg/utils"
	"hivemtk-user/internal/pkg/utils/response"
	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

// errCustomerRowScopeMissing 登记表里找不到 customers 行：装配被改坏的硬错误。
var errCustomerRowScopeMissing = errors.New("行级隔离登记表缺少 customers/id/owner_agent_id")

// customerRowScope 客户档案的行级隔离登记行（customers.id → owner_agent_id）。
//
// 用 DataScopeRowByID 反查而不是在本地再写一份三元组：登记表是这条路唯一的事实源，
// 哪天归属列改名，这里跟着坏在编译/门测试上，而不是悄悄按旧列判。
func customerRowScope() (model.DataScopeRow, bool) {
	return model.DataScopeRowByID("customers", "id", "owner_agent_id")
}

// requireCustomerRowScope 校验 customerID 指向的客户对当前请求者可见。
//
// 可见返回 true；不可见时已写好响应（404 客户不存在 / 403 无权访问 / 500 校验失败）
// 并返回 false，调用方直接 return。判据与 /api/customer/:id 完全一致。
func requireCustomerRowScope(ctx *gin.Context, customerID string) bool {
	row, ok := customerRowScope()
	if !ok {
		// 登记表被改坏时向拒的方向收：宁可全部 403，也不能静默放行。
		response.Error(ctx, http.StatusForbidden, middleware.DataScopeDeniedMessage)
		return false
	}
	status, message := middleware.CheckRowScope(ctx, row, customerID)
	switch status {
	case 0:
		return true
	case http.StatusNotFound:
		response.NotFound(ctx, "客户不存在")
	default:
		response.Error(ctx, status, message)
	}
	return false
}

// filterCustomerIDsByRowScope 按同一口径过滤一批客户 ID（列表读口用）。
//
// 一次批量查归属，再逐条交给 middleware.RowScopeAllows 裁决：超管不过滤、不查库；
// 非超管只保留自己名下与未分配（AllowUnowned）的客户。行不存在（含软删除）按不可见丢弃。
// 与逐个调 CheckRowScope 的区别只有往返次数，判据是同一处。
func filterCustomerIDsByRowScope(ctx *gin.Context, customerIDs []string) ([]string, error) {
	row, ok := customerRowScope()
	if !ok {
		return nil, errCustomerRowScopeMissing
	}
	// 超管不需要逐行判定（与 RowScopeAllows 的第一条同判据）。
	if utils.IsAdmin(ctx) {
		return customerIDs, nil
	}
	owners, err := service.NewDataScopeService().LookupOwners(
		ctx.Request.Context(), row.Table, row.IDColumn, row.OwnerColumn, customerIDs)
	if err != nil {
		return nil, err
	}
	allowed := make([]string, 0, len(customerIDs))
	for _, id := range customerIDs {
		owner, exists := owners[id]
		if !exists {
			continue
		}
		if status, _ := middleware.RowScopeAllows(ctx, row, owner); status == 0 {
			allowed = append(allowed, id)
		}
	}
	return allowed, nil
}

// filterVisibleCustomers 用同一口径过滤已经取回的客户对象（按标识反查的读口用）。
//
// 例如 OneID /resolve 按手机号/邮箱匹配客户：过滤前它对任何登录用户都是
// "手机号 → 完整客户档案"的反查口，无论客户归谁。判据仍是 RowScopeAllows，
// 归属值直接取模型列，避免再查一次库。
func filterVisibleCustomers(ctx *gin.Context, customers []*model.Customer) []*model.Customer {
	row, ok := customerRowScope()
	if !ok {
		return nil
	}
	out := make([]*model.Customer, 0, len(customers))
	for _, customer := range customers {
		if customer == nil {
			continue
		}
		if status, _ := middleware.RowScopeAllows(ctx, row, customerOwnerValue(customer)); status == 0 {
			out = append(out, customer)
		}
	}
	return out
}

// customerOwnerValue 把 customers.owner_agent_id 归一成登记表判据要的字符串形态：
// NULL / 0 表示未分配（空串），其余是 system_users.id。
func customerOwnerValue(customer *model.Customer) string {
	if customer == nil || customer.OwnerAgentID == nil || *customer.OwnerAgentID == 0 {
		return ""
	}
	return strconv.FormatUint(uint64(*customer.OwnerAgentID), 10)
}
