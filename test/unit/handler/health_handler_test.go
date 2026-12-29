package handler_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"recurringjob/internal/handler"
)

func TestHealth(t *testing.T) {
	tests := []struct {
		name string
		err  error
		code int
		body string
	}{
		{"database answers", nil, http.StatusOK, `"success":true`},
		{"database down", errors.New("dial db.internal: refused"), http.StatusServiceUnavailable, `"message":"database unavailable"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := gin.New()
			r.GET("/healthz", handler.Health(func(ctx context.Context) error {
				if _, ok := ctx.Deadline(); !ok {
					t.Error("the ping has no time limit")
				}
				return tt.err
			}))
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/healthz", nil))
			if w.Code != tt.code || !strings.Contains(w.Body.String(), tt.body) {
				t.Fatalf("got %d %s", w.Code, w.Body)
			}
			if strings.Contains(w.Body.String(), "db.internal") {
				t.Fatalf("the cause leaked: %s", w.Body)
			}
		})
	}
}
