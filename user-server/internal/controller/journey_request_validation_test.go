package controller

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"hivemtk-user/internal/service"
)

func requireJourneyRequestError(t *testing.T, router *gin.Engine, method, path, body string, wantStatus int) {
	t.Helper()
	request := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	request.Header.Set("Content-Type", "application/json")
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, request)
	var failure struct {
		Code    any    `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &failure); err != nil || recorder.Code != wantStatus || failure.Code == nil || failure.Code == float64(0) || failure.Message == "" {
		t.Fatalf("%s %s 期望 HTTP %d，实际 %d %s", method, path, wantStatus, recorder.Code, recorder.Body.String())
	}
}

func TestJourneyAgentsRejectInvalidIDsAndBlankNamesBeforeSaving(t *testing.T) {
	leads := NewLeadMiningAgentController(nil)
	profiles := NewCustomerProfileAgentController(nil)
	for _, agent := range []struct {
		name                string
		get, create, update gin.HandlerFunc
		remove              gin.HandlerFunc
	}{
		{"leads", leads.Get, leads.Create, leads.Update, leads.Delete},
		{"profiles", profiles.Get, profiles.Create, profiles.Update, profiles.Delete},
	} {
		t.Run(agent.name, func(t *testing.T) {
			router := gin.New()
			router.GET("/agents/:id", agent.get)
			router.POST("/agents", agent.create)
			router.PUT("/agents/:id", agent.update)
			router.DELETE("/agents/:id", agent.remove)
			for _, method := range []string{http.MethodGet, http.MethodPut, http.MethodDelete} {
				requireJourneyRequestError(t, router, method, "/agents/0", `{"name":"synthetic"}`, http.StatusBadRequest)
				requireJourneyRequestError(t, router, method, "/agents/bad", `{"name":"synthetic"}`, http.StatusBadRequest)
			}
			for _, body := range []string{`{"name":`, `{"name":"   "}`} {
				requireJourneyRequestError(t, router, http.MethodPost, "/agents", body, http.StatusBadRequest)
				requireJourneyRequestError(t, router, http.MethodPut, "/agents/1", body, http.StatusBadRequest)
			}
		})
	}
}

func TestSessionActionsRejectInvalidRequestsBeforeDispatch(t *testing.T) {
	controller := &CustomerSessionController{}
	router := gin.New()
	router.POST("/sessions/:id/takeover", controller.Takeover)
	router.POST("/sessions/:id/release", controller.Release)
	router.POST("/sessions/:id/switch", controller.SwitchHandler)
	router.POST("/sessions/:id/reply", controller.Reply)
	for _, action := range []string{"takeover", "release", "switch", "reply"} {
		requireJourneyRequestError(t, router, http.MethodPost, "/sessions/bad/"+action, `{}`, http.StatusBadRequest)
	}
	for _, action := range []string{"takeover", "release"} {
		requireJourneyRequestError(t, router, http.MethodPost, "/sessions/7/"+action, `{}`, http.StatusUnauthorized)
	}
	requireJourneyRequestError(t, router, http.MethodPost, "/sessions/7/switch", `{"handler_type":"other"}`, http.StatusBadRequest)
	requireJourneyRequestError(t, router, http.MethodPost, "/sessions/7/switch", `{"handler_type":"human"}`, http.StatusUnauthorized)
	for _, body := range []string{`{}`, `{"content":"  "}`, `{"content":"` + strings.Repeat("字", 5001) + `"}`} {
		requireJourneyRequestError(t, router, http.MethodPost, "/sessions/7/reply", body, http.StatusBadRequest)
	}
	requireJourneyRequestError(t, router, http.MethodPost, "/sessions/7/reply", `{"content":"`+strings.Repeat("字", 5000)+`"}`, http.StatusUnauthorized)
}

func TestLeadDeliveryQueryDistinguishesUnavailableServiceAndInvalidLimit(t *testing.T) {
	controller := &LeadMiningNotifyRouteController{}
	router := gin.New()
	router.GET("/deliveries", controller.ListDeliveries)
	router.GET("/summary", controller.SummarizeDeliveries)
	router.POST("/routes", controller.Create)
	requireJourneyRequestError(t, router, http.MethodPost, "/routes", `{`, http.StatusBadRequest)
	for _, path := range []string{"/deliveries", "/summary"} {
		requireJourneyRequestError(t, router, http.MethodGet, path, "", http.StatusServiceUnavailable)
	}
	controller.notify = service.NewLeadNotifyService()
	for _, path := range []string{"/deliveries?limit=-1", "/summary?limit=bad"} {
		requireJourneyRequestError(t, router, http.MethodGet, path, "", http.StatusBadRequest)
	}
}
