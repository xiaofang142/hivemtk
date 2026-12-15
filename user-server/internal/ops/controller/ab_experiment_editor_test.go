package controller

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"hivemtk-user/internal/ops/model"
	"hivemtk-user/internal/pkg/timeutil"

	"github.com/stretchr/testify/require"
)

func TestABExperimentEditorRoundTrip(t *testing.T) {
	controller, router := setupABExperimentController(t)
	router.POST("/experiments", controller.CreateExperiment)
	router.GET("/experiments/:id", controller.GetExperiment)
	router.PUT("/experiments/:id", controller.UpdateExperiment)
	type experimentDetail struct {
		model.ABExperiment
		Variants []model.ABVariant `json:"variants"`
	}
	request := func(method, path, body string, status int) experimentDetail {
		t.Helper()
		response := httptest.NewRecorder()
		router.ServeHTTP(response, httptest.NewRequest(method, path, strings.NewReader(body)))
		require.Equal(t, status, response.Code, response.Body.String())
		var envelope struct {
			Experiment experimentDetail `json:"data"`
		}
		if status == http.StatusOK {
			require.NoError(t, json.Unmarshal(response.Body.Bytes(), &envelope))
		}
		return envelope.Experiment
	}
	const draft = `{"name":"landing","source_type":"page","source_id":"home","traffic_split":0,"start_date":"2026-12-20","end_date":"2026-12-22","variants":[{"name":"A","weight":40,"is_control":true},{"name":"B","weight":60,"config":{"layout":"wide"}}]}`
	created := request(http.MethodPost, "/experiments", draft, http.StatusOK)
	require.NotZero(t, created.ID)
	path := fmt.Sprintf("/experiments/%d", created.ID)
	saved := request(http.MethodGet, path, "", http.StatusOK)
	require.NotNil(t, saved.StartDate)
	require.NotNil(t, saved.EndDate)
	require.Equal(t, "2026-12-20", timeutil.BusinessDate(*saved.StartDate))
	require.Equal(t, "2026-12-22", timeutil.BusinessDate(*saved.EndDate))
	require.Zero(t, saved.TrafficSplit)
	require.Len(t, saved.Variants, 2)
	require.True(t, saved.Variants[0].IsControl)
	require.Equal(t, 60, saved.Variants[1].Weight)
	require.JSONEq(t, `{"layout":"wide"}`, saved.Variants[1].Config)
	request(http.MethodPut, path, strings.Replace(draft, "2026-12-22", "2026-12-19", 1), http.StatusBadRequest)
	request(http.MethodPost, "/experiments", strings.Replace(draft, "2026-12-20", "2026-02-30", 1), http.StatusBadRequest)
	unchanged := request(http.MethodGet, path, "", http.StatusOK)
	require.Equal(t, saved.Variants, unchanged.Variants)
	edited := strings.Replace(draft, `"2026-12-22"`, `null`, 1)
	request(http.MethodPut, path, strings.Replace(edited, "2026-12-20", "2027-01-01", 1), http.StatusOK)
	updated := request(http.MethodGet, path, "", http.StatusOK)
	require.NotNil(t, updated.StartDate)
	require.Equal(t, "2027-01-01", timeutil.BusinessDate(*updated.StartDate))
	require.Nil(t, updated.EndDate)
	require.Len(t, updated.Variants, 2)
	require.JSONEq(t, `{"layout":"wide"}`, updated.Variants[1].Config)
	defaultSplit := request(http.MethodPost, "/experiments", strings.Replace(draft, `"traffic_split":0,`, "", 1), http.StatusOK)
	require.Equal(t, 50, defaultSplit.TrafficSplit)
}
