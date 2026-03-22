package middleware

import (
	"fmt"
	"net/http"

	"db-flow-backend/internal/licensing"

	"github.com/gin-gonic/gin"
)

// RequireFeature returns middleware that checks if a feature is enabled
// under the current license plan. Returns 403 with upgrade info if not.
func RequireFeature(ls *licensing.LicenseService, feature licensing.Feature) gin.HandlerFunc {
	return func(c *gin.Context) {
		if err := ls.IsFeatureEnabled(feature); err != nil {
			c.JSON(http.StatusForbidden, gin.H{
				"error":            "Feature not available on current plan",
				"required_plan":    string(ls.MinimalPlanForFeature(feature)),
				"current_plan":     string(ls.GetEffectivePlan()),
				"feature":          string(feature),
				"upgrade_required": true,
				"upgrade_message":  fmt.Sprintf("Upgrade to %s to access this feature", ls.MinimalPlanForFeature(feature)),
			})
			c.Abort()
			return
		}
		c.Next()
	}
}
