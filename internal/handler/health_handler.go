package handler

import (
	"context"
	"log"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// healthTimeout bounds the database ping of a health check.
const healthTimeout = 2 * time.Second

// Health answers 200 while the database can be reached and 503 when it cannot.
// It is open to anyone, so the cause goes to the log and never into the answer.
func Health(ping func(context.Context) error) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), healthTimeout)
		defer cancel()
		if err := ping(ctx); err != nil {
			log.Printf("health check: %v", err)
			c.JSON(http.StatusServiceUnavailable, gin.H{"success": false, "message": "database unavailable"})
			return
		}
		ok(c, "healthy", gin.H{"status": "ok"})
	}
}
