package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGradingRoutes(t *testing.T) {
	handler := New(nil, "test", nil).Handler()
	for path, want := range map[string]int{"grade": http.StatusNotFound, "retry": http.StatusUnauthorized} {
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, httptest.NewRequest("POST", "/api/admin/submissions/1/"+path, nil))
		if rec.Code != want {
			t.Errorf("POST %s returned %d, want %d", path, rec.Code, want)
		}
	}
}
