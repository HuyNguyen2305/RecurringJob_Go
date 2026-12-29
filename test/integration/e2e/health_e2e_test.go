package e2e_test

import (
	"net/http/httptest"
	"testing"

	"recurringjob/test/helpers"
)

func TestE2EHealthNeedsNoKeyAndFollowsTheDatabase(t *testing.T) {
	db := helpers.Connect(t)
	h := newServer(db, "public")
	get := func(path string) int {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		return w.Code
	}
	if code := get("/healthz"); code != 200 {
		t.Fatalf("healthy: %d", code)
	}
	if code := get("/settings"); code != 401 {
		t.Fatalf("other routes still need a key: %d", code)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	if err := sqlDB.Close(); err != nil {
		t.Fatal(err)
	}
	if code := get("/healthz"); code != 503 {
		t.Fatalf("database gone: %d", code)
	}
}
