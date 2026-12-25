package auth_test

import (
	"bytes"
	"crypto/sha256"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"recurringjob/internal/common/apperror"
	"recurringjob/internal/common/auth"
)

// engine serves /jobs and /visits behind two keys; seen is the schema the last handler ran with.
func engine(seen *string) *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(auth.LogChanges(), gin.Recovery(), apperror.ErrorHandler(), auth.RequireKey([]auth.Key{
		{Name: "anna", Schema: "tenant_a", Access: auth.AccessFull, Hash: sha256.Sum256([]byte("anna-secret"))},
		{Name: "portal", Schema: "tenant_b", Access: auth.AccessVisits, Hash: sha256.Sum256([]byte("portal-secret"))},
	}))
	handle := func(c *gin.Context) {
		*seen = auth.TenantSchemaFromContext(c.Request.Context())
		c.Status(http.StatusNoContent)
	}
	r.GET("/jobs", handle)
	r.POST("/jobs", handle)
	r.GET("/visits", handle)
	r.POST("/visits", handle)
	r.POST("/panic", func(*gin.Context) { panic("boom") })
	return r
}

func TestRequireKey(t *testing.T) {
	for _, tt := range []struct {
		name, method, path, authorization, tenant string
		want                                      int
		schema                                    string
	}{
		{"a full key", "POST", "/jobs", "Bearer anna-secret", "", 204, "tenant_a"},
		{"the scheme in lower case", "GET", "/jobs", "bearer anna-secret", "", 204, "tenant_a"},
		{"naming its own business", "GET", "/jobs", "Bearer anna-secret", "tenant_a", 204, "tenant_a"},
		{"naming another business", "GET", "/jobs", "Bearer anna-secret", "tenant_b", 403, ""},
		{"a visits key", "GET", "/visits", "Bearer portal-secret", "tenant_b", 204, "tenant_b"},
		{"a visits key elsewhere", "GET", "/jobs", "Bearer portal-secret", "", 403, ""},
		{"a visits key writing", "POST", "/visits", "Bearer portal-secret", "", 403, ""},
		{"no key", "GET", "/jobs", "", "", 401, ""},
		{"no key, naming a business", "GET", "/jobs", "", "tenant_a", 401, ""},
		{"an empty key", "GET", "/jobs", "Bearer ", "", 401, ""},
		{"a wrong key", "GET", "/jobs", "Bearer anna-secreT", "", 401, ""},
		{"another scheme", "GET", "/jobs", "Basic anna-secret", "", 401, ""},
		{"the key without a scheme", "GET", "/jobs", "anna-secret", "", 401, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var seen string
			req := httptest.NewRequest(tt.method, tt.path, nil)
			req.Header.Set("Authorization", tt.authorization)
			req.Header.Set(auth.TenantHeader, tt.tenant)
			w := httptest.NewRecorder()
			engine(&seen).ServeHTTP(w, req)
			if w.Code != tt.want || seen != tt.schema {
				t.Fatalf("status %d schema %q, want %d %q (%s)", w.Code, seen, tt.want, tt.schema, w.Body)
			}
			if got := w.Header().Get("WWW-Authenticate"); (got == "Bearer") != (tt.want == 401) {
				t.Fatalf("WWW-Authenticate %q on a %d", got, w.Code)
			}
		})
	}
}

func TestLogChanges(t *testing.T) {
	var out bytes.Buffer
	log.SetOutput(&out)
	defer log.SetOutput(os.Stderr)
	for _, tt := range []struct{ method, path, key, want string }{
		{"POST", "/jobs?name=private", "anna-secret", `key=anna tenant=tenant_a POST "/jobs" 204`},
		{"POST", "/panic", "anna-secret", `key=anna tenant=tenant_a POST "/panic" 500`},
		{"GET", "/jobs", "anna-secret", ""}, // reads are not logged
		{"GET", "/jobs", "wrong-secret", `key=- tenant=- GET "/jobs" 401`},
		{"GET", "/jobs", "portal-secret", `key=portal tenant=tenant_b GET "/jobs" 403`},
		{"POST", "/a%0Akey=boss", "wrong-secret", `POST "/a\nkey=boss" 401`}, // cannot fake a line
	} {
		out.Reset()
		var seen string
		req := httptest.NewRequest(tt.method, tt.path, strings.NewReader("private"))
		req.Header.Set("Authorization", "Bearer "+tt.key)
		engine(&seen).ServeHTTP(httptest.NewRecorder(), req)
		if got := out.String(); (tt.want == "") != (got == "") || !strings.Contains(got, tt.want) {
			t.Errorf("%s %s: logged %q, want %q", tt.method, tt.path, got, tt.want)
		}
		if got := out.String(); strings.Contains(got, "secret") || strings.Contains(got, "private") {
			t.Errorf("%s %s: leaked into the log: %q", tt.method, tt.path, got)
		}
	}
}
