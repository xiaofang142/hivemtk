package middleware

import (
	"sync/atomic"
	"time"

	"hivemtk-user/internal/pkg/utils/logger"

	"github.com/gin-gonic/gin"
)

const (
	DeprecationHeader = "Deprecation"

	deprecationWarningGapSeconds int64 = 60
)

func DeprecatedRouteWithID(prefix, suffix string) gin.HandlerFunc {
	return DeprecatedRoute(func(c *gin.Context) string {
		return prefix + c.Param("id") + suffix
	})
}

func DeprecatedRoute(successor func(*gin.Context) string) gin.HandlerFunc {
	var lastWarningUnix atomic.Int64
	return func(c *gin.Context) {
		successorPath := successor(c)
		c.Header(DeprecationHeader, "true")
		c.Header("Link", "<"+successorPath+">; rel=\"successor-version\"")

		now := time.Now().Unix()
		previous := lastWarningUnix.Load()
		if now-previous >= deprecationWarningGapSeconds && lastWarningUnix.CompareAndSwap(previous, now) {
			logger.Warnf("[deprecated-route] %s %s from=%s ua=%q successor=%s",
				c.Request.Method, c.Request.URL.Path, c.ClientIP(), c.Request.UserAgent(), successorPath)
		}

		c.Next()
	}
}
