package router

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestLegacyBrandCompatRoutesStayReachable(t *testing.T) {
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	auth := engine.Group("/api", func(c *gin.Context) {
		c.Set("role", "admin")
		c.Set("user_id", uint(1))
		c.Next()
	})
	setupWhatsappRoutes(auth, nil)
	setupCommunityRoutes(auth, nil)

	paths := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/whatsapp/accounts"},
		{http.MethodGet, "/api/whatsapp/drafts"},
		{http.MethodGet, "/api/whatsapp/jobs"},
		{http.MethodGet, "/api/whatsapp/templates"},
		{http.MethodGet, "/api/community/groups"},
		{http.MethodGet, "/api/community/members"},
		{http.MethodGet, "/api/community/messages"},
		{http.MethodGet, "/api/community/stats"},
		{http.MethodPost, "/api/whatsapp/bulk-send"},
		{http.MethodPost, "/api/community/import"},
	}
	for _, route := range paths {
		request := httptest.NewRequest(route.method, route.path, nil)
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, request)
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s %s status=%d body=%s, want generic 200 response", route.method, route.path, recorder.Code, recorder.Body.String())
		}
	}
}
