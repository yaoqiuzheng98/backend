package httpserver

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestMetaEnvelope(t *testing.T) {
	gin.SetMode(gin.TestMode)

	s := &Server{}
	router := gin.New()
	router.GET("/api/meta", s.meta)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/meta", nil)
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"code":0`) {
		t.Fatalf("body missing success code: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `"categories"`) {
		t.Fatalf("body missing categories: %s", rec.Body.String())
	}
}
