package httpadapter

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/insomeniacism/komunikasi/internal/application/usecases/posts"
	"github.com/insomeniacism/komunikasi/internal/application/usecases/users"
)

type okHealthChecker struct{}

func (okHealthChecker) PingDB(context.Context) error    { return nil }
func (okHealthChecker) PingCache(context.Context) error { return nil }

func TestRouterHealthzAndMetrics(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	authUC := users.NewAuthUseCases(nil, nil, nil, nil, false)
	postUC := posts.NewPostUseCases(nil, nil, "komunikasi.insm.web.id")
	authCtrl := NewAuthController(authUC, false)

	handler := NewRouter(RouterDeps{
		Health:      NewHealthController(okHealthChecker{}),
		Auth:        authCtrl,
		Posts:       NewPostController(postUC, authUC, authCtrl),
		ActivityPub: NewActivityPubController(authUC, postUC, logger, "komunikasi.insm.web.id", "komunikasi.insm.web.id"),
		Logger:      logger,
	})

	req := httptest.NewRequest(http.MethodGet, "/healthz", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"status":"ok"`) {
		t.Fatalf("unexpected /healthz response: code=%d body=%s", rec.Code, rec.Body.String())
	}

	mReq := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	mRec := httptest.NewRecorder()
	handler.ServeHTTP(mRec, mReq)
	if mRec.Code != http.StatusOK || !strings.Contains(mRec.Body.String(), "komunikasi_http_requests_total") {
		t.Fatalf("expected prometheus metrics, code=%d", mRec.Code)
	}
}
