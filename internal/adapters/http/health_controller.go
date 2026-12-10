package httpadapter

import (
	"context"
	"net/http"
	"time"
)

type HealthChecker interface {
	PingDB(ctx context.Context) error
	PingCache(ctx context.Context) error
}

type HealthController struct {
	checker HealthChecker
}

func NewHealthController(checker HealthChecker) *HealthController {
	return &HealthController{checker: checker}
}

func (c *HealthController) Healthz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	dbStatus := "up"
	cacheStatus := "up"
	status := http.StatusOK
	overall := "ok"

	if c.checker == nil {
		writeJSON(w, status, map[string]string{"status": overall})
		return
	}

	if err := c.checker.PingDB(ctx); err != nil {
		dbStatus = "down"
		overall = "degraded"
		status = http.StatusServiceUnavailable
	}
	if err := c.checker.PingCache(ctx); err != nil {
		cacheStatus = "down"
		overall = "degraded"
		status = http.StatusServiceUnavailable
	}

	writeJSON(w, status, map[string]string{
		"status":  overall,
		"mariadb": dbStatus,
		"redis":   cacheStatus,
	})
}
