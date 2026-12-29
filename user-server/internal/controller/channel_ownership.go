package controller

import (
	"github.com/gin-gonic/gin"
)

func currentStaffUserID(c *gin.Context) uint {
	v, exists := c.Get("user_id")
	if !exists {
		return 0
	}
	switch id := v.(type) {
	case uint:
		return id
	case int:
		if id < 0 {
			return 0
		}
		return uint(id)
	case int64:
		if id < 0 {
			return 0
		}
		return uint(id)
	case uint64:
		return uint(id)
	case float64:
		if id < 0 {
			return 0
		}
		return uint(id)
	default:
		return 0
	}
}

func currentUserIsAdmin(c *gin.Context) bool {
	role, _ := c.Get("role")
	admin, _ := role.(string)
	return role == "admin" || admin == "admin"
}
