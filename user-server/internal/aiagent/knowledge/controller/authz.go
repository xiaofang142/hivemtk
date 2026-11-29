package controller

import (
	"net/http"

	"hivemtk-user/internal/pkg/utils/response"

	"github.com/gin-gonic/gin"
)

// requireAdminAccess 要求当前登录角色为超管；不满足时直接写 403 并返回 false。
//
// 用在「会以服务端身份访问外部 URL」与「签发租户级写凭证」两类口上
// （F-S066-01 / F-S066-04）：这些能力不属于普通知识库使用者的日常操作，
// 不能只靠菜单授权放行。
func requireAdminAccess(c *gin.Context) bool {
	if c.GetString("role") == "admin" {
		return true
	}
	response.Error(c, http.StatusForbidden, "权限不足，需要超管权限")
	return false
}
