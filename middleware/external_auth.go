package middleware

import (
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

func ExternalAPIAuth() func(c *gin.Context) {
	return func(c *gin.Context) {
		// Get configured external API token from system options
		externalToken := model.GetExternalAPIToken()
		if externalToken == "" {
			c.JSON(http.StatusServiceUnavailable, gin.H{
				"success": false,
				"message": "External API is not configured",
			})
			c.Abort()
			return
		}

		// Extract Bearer token from Authorization header
		authHeader := c.GetHeader("Authorization")
		if authHeader == "" {
			c.JSON(http.StatusUnauthorized, gin.H{
				"success": false,
				"message": "No Authorization header provided",
			})
			c.Abort()
			return
		}

		parts := strings.SplitN(authHeader, " ", 2)
		if len(parts) != 2 || strings.ToLower(parts[0]) != "bearer" {
			c.JSON(http.StatusUnauthorized, gin.H{
				"success": false,
				"message": "Invalid Authorization header format, expected: Bearer <token>",
			})
			c.Abort()
			return
		}

		if parts[1] != externalToken {
			c.JSON(http.StatusForbidden, gin.H{
				"success": false,
				"message": "Invalid external API token",
			})
			c.Abort()
			return
		}

		c.Next()
	}
}
