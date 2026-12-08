package controller

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"hivemtk-user/internal/service"

	"github.com/gin-gonic/gin"
)

func TestWriteServiceErrorMapsAccountFailuresTo4xx(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want int
	}{
		{"初始超管受保护", service.ErrInitialAdminProtected, http.StatusBadRequest},
		{"入参不合法", service.ErrInvalidInput, http.StatusBadRequest},
		{"包装后的入参不合法", fmt.Errorf("不能重置自己的密码: %w", service.ErrInvalidInput), http.StatusBadRequest},
		{"目标账号不存在", service.ErrUserNotFound, http.StatusNotFound},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gin.SetMode(gin.TestMode)
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPut, "/api/system/users/1/password", nil)

			writeServiceError(c, tc.err)

			if w.Code != tc.want {
				t.Fatalf("状态码 = %d，期望 %d，body: %s", w.Code, tc.want, w.Body.String())
			}
		})
	}
}
