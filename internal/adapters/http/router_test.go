package httpadapter

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/insomeniacism/komunikasi/internal/application/usecases/posts"
	"github.com/insomeniacism/komunikasi/internal/application/usecases/social"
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
		ActivityPub: NewActivityPubController(authUC, postUC, social.NewService(social.Deps{HostDomain: "komunikasi.insm.web.id"}), logger, "komunikasi.insm.web.id", "komunikasi.insm.web.id", "test"),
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

func TestStaticSiteRoutes(t *testing.T) {
	dir := t.TempDir()
	write := func(rel, body string) {
		full := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("index.html", "home")
	write("login/index.html", "login")
	write("profile/index.html", "profile")
	write("note/index.html", "note")
	write("search/index.html", "search")
	write("404.html", "missing")
	write("_astro/app.abc.js", "js")

	site := newStaticSite(dir)
	cases := []struct {
		path, body string
		code       int
	}{
		{"/", "home", 200},
		{"/login/", "login", 200},
		{"/@alice", "profile", 200},
		{"/@gargron@mastodon.social", "profile", 200},
		{"/search/", "search", 200},
		{"/@alice/abc123", "note", 200},
		{"/notes/abc123", "note", 200},
		{"/_astro/app.abc.js", "js", 200},
		{"/_astro/", "missing", 404},
		{"/nope", "missing", 404},
		{"/login", "", 301},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		site.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rec.Code != tc.code || (tc.body != "" && rec.Body.String() != tc.body) {
			t.Errorf("%s: got code=%d body=%q, want code=%d body=%q", tc.path, rec.Code, rec.Body.String(), tc.code, tc.body)
		}
	}

	rec := httptest.NewRecorder()
	site.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/_astro/app.abc.js", nil))
	if !strings.Contains(rec.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("expected immutable cache header for hashed assets")
	}
}
