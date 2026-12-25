package auth

import (
	"crypto/sha256"
	"crypto/subtle"
	"log"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"recurringjob/internal/common/apperror"
)

// TenantHeader optionally names the tenant schema a request means. The key
// decides the tenant; a header that disagrees with it is refused.
const TenantHeader = "X-Tenant-Schema"

// keyContext is where RequireKey leaves the request's key for LogChanges.
const keyContext = "auth.key"

// RequireKey lets a request through only with one of keys in its
// "Authorization: Bearer" header, and stores the key's tenant schema in the
// request context for the repositories.
func RequireKey(keys []Key) gin.HandlerFunc {
	return func(c *gin.Context) {
		scheme, token, _ := strings.Cut(c.GetHeader("Authorization"), " ")
		sum := sha256.Sum256([]byte(token))
		var key *Key
		for i := range keys {
			if subtle.ConstantTimeCompare(sum[:], keys[i].Hash[:]) == 1 {
				key = &keys[i]
			}
		}
		if key == nil || !strings.EqualFold(scheme, "Bearer") {
			c.Header("WWW-Authenticate", "Bearer")
			refuse(c, apperror.Unauthorized("a valid API key is required"))
			return
		}
		c.Set(keyContext, *key)
		if h := c.GetHeader(TenantHeader); h != "" && h != key.Schema {
			refuse(c, apperror.Forbidden("this API key belongs to another business"))
			return
		}
		if key.Access != AccessFull && (c.Request.Method != http.MethodGet || c.FullPath() != "/visits") {
			refuse(c, apperror.Forbidden("this API key can only read /visits"))
			return
		}
		c.Request = c.Request.WithContext(WithTenantSchema(c.Request.Context(), key.Schema))
		c.Next()
	}
}

func refuse(c *gin.Context, err error) {
	_ = c.Error(err)
	c.Abort()
}

// LogChanges logs who made each request that is not a read, and every refused
// one: the key's name and tenant, method, path and status, never the query,
// body or key. It goes first, so it sees the final status.
func LogChanges() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Next()
		status := c.Writer.Status()
		if c.Request.Method == http.MethodGet && status != http.StatusUnauthorized && status != http.StatusForbidden {
			return
		}
		name, schema := "-", "-"
		if v, ok := c.Get(keyContext); ok {
			k := v.(Key)
			name, schema = k.Name, k.Schema
		}
		log.Printf("key=%s tenant=%s %s %q %d", name, schema, c.Request.Method, c.Request.URL.Path, status)
	}
}
