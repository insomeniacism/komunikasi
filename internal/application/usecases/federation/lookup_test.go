package federation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/insomeniacism/komunikasi/internal/application/services"
	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
)

type fakeFetcher struct {
	docs  map[string]string
	calls []string
}

func (f *fakeFetcher) GetJSON(_ context.Context, rawURL, _ string, _ *services.Signer, out any) error {
	f.calls = append(f.calls, rawURL)
	body, ok := f.docs[rawURL]
	if !ok {
		return fmt.Errorf("404 %s", rawURL)
	}
	return json.Unmarshal([]byte(body), out)
}

type memCache map[string]string

func (m memCache) Get(_ context.Context, k string) (string, error) {
	if v, ok := m[k]; ok {
		return v, nil
	}
	return "", domerrors.ErrNotFound
}
func (m memCache) Set(_ context.Context, k, v string, _ time.Duration) error { m[k] = v; return nil }
func (m memCache) Delete(_ context.Context, k string) error                  { delete(m, k); return nil }
func (m memCache) Ping(context.Context) error                                { return nil }

func mastodonFixture() *fakeFetcher {
	return &fakeFetcher{docs: map[string]string{
		"https://mastodon.example/.well-known/webfinger?resource=acct%3Aalice%40mastodon.example": `{
			"subject":"acct:alice@mastodon.example",
			"links":[{"rel":"http://webfinger.net/rel/profile-page","type":"text/html","href":"https://mastodon.example/@alice"},
			         {"rel":"self","type":"application/activity+json","href":"https://mastodon.example/users/alice"}]}`,
		"https://mastodon.example/users/alice": `{
			"id":"https://mastodon.example/users/alice","type":"Person","preferredUsername":"alice",
			"name":"Alice","summary":"<p>Hello &amp; welcome</p><p>line2<br>line3</p>",
			"url":"https://mastodon.example/@alice","outbox":"https://mastodon.example/users/alice/outbox",
			"published":"2020-01-02T00:00:00Z"}`,
		"https://mastodon.example/users/alice/outbox": `{
			"type":"OrderedCollection","totalItems":3,"first":"https://mastodon.example/users/alice/outbox?page=true"}`,
		"https://mastodon.example/users/alice/outbox?page=true": `{"type":"OrderedCollectionPage","orderedItems":[
			{"type":"Create","object":{"id":"https://mastodon.example/users/alice/statuses/1","type":"Note",
			 "url":"https://mastodon.example/@alice/1","content":"<p>first <script>x</script>post</p>",
			 "published":"2024-05-01T10:00:00Z","inReplyTo":null}},
			{"type":"Announce","object":"https://other.example/notes/9"},
			{"type":"Create","object":{"id":"https://mastodon.example/users/alice/statuses/2","type":"Note",
			 "content":"<p>reply</p>","summary":"cw","published":"2024-05-02T10:00:00Z",
			 "inReplyTo":"https://x.example/1"}}]}`,
	}}
}

func TestLookupMastodonAccount(t *testing.T) {
	f := mastodonFixture()
	cache := memCache{}
	uc := NewLookupUseCases(f, cache, "social.insm.web.id", "insm.web.id")

	res, err := uc.Lookup(context.Background(), "@alice@Mastodon.Example", nil)
	if err != nil {
		t.Fatalf("lookup: %v", err)
	}
	a := res.Account
	if a.Acct != "alice@mastodon.example" || a.DisplayName != "Alice" || a.URL != "https://mastodon.example/@alice" {
		t.Fatalf("unexpected account: %+v", a)
	}
	if a.Bio != "Hello & welcome\n\nline2\nline3" {
		t.Fatalf("unexpected bio: %q", a.Bio)
	}
	if len(res.Posts) != 2 {
		t.Fatalf("expected 2 posts (boost skipped), got %d", len(res.Posts))
	}
	if res.Posts[0].Content != "first xpost" || res.Posts[0].URL != "https://mastodon.example/@alice/1" || res.Posts[0].IsReply {
		t.Fatalf("unexpected first post: %+v", res.Posts[0])
	}
	if !res.Posts[1].IsReply || res.Posts[1].ContentWarning != "cw" || res.Posts[1].URL != res.Posts[1].ID {
		t.Fatalf("unexpected second post: %+v", res.Posts[1])
	}

	// Second lookup is served from cache.
	n := len(f.calls)
	if _, err := uc.Lookup(context.Background(), "alice@mastodon.example", nil); err != nil || len(f.calls) != n {
		t.Fatalf("expected cache hit, err=%v calls=%d->%d", err, n, len(f.calls))
	}
}

func TestLookupLocalAndInvalid(t *testing.T) {
	uc := NewLookupUseCases(&fakeFetcher{}, nil, "social.insm.web.id", "insm.web.id")
	res, err := uc.Lookup(context.Background(), "@RA@insm.web.id", nil)
	if err != nil || res.LocalUsername != "ra" {
		t.Fatalf("expected local short-circuit, got %+v %v", res, err)
	}
	if _, err := uc.Lookup(context.Background(), "not a handle", nil); !errors.Is(err, domerrors.ErrValidation) {
		t.Fatalf("expected ErrValidation, got %v", err)
	}
	if _, err := uc.Lookup(context.Background(), "bob@missing.example", nil); !errors.Is(err, domerrors.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestCleanName(t *testing.T) {
	if got := cleanName(":blob: しゅいろ :blob:(本物)"); got != "しゅいろ (本物)" {
		t.Fatalf("got %q", got)
	}
}

func TestFirstURLRejectsNonHTTP(t *testing.T) {
	if got := firstURL(json.RawMessage(`"javascript:alert(1)"`), "javascript:x"); got != "" {
		t.Fatalf("expected empty URL, got %q", got)
	}
	if got := firstURL(json.RawMessage(`[{"type":"Link","href":"https://a.example/x"}]`), ""); got != "https://a.example/x" {
		t.Fatalf("expected link href, got %q", got)
	}
}

type rejectingFetcher struct{ fakeFetcher }

func (f *rejectingFetcher) GetJSON(ctx context.Context, rawURL, accept string, s *services.Signer, out any) error {
	if rawURL == "https://mastodon.example/users/alice" {
		return fmt.Errorf("%w: 401", services.ErrRemoteRejected)
	}
	return f.fakeFetcher.GetJSON(ctx, rawURL, accept, s, out)
}

func TestLookupAuthorizedFetchRejected(t *testing.T) {
	f := &rejectingFetcher{*mastodonFixture()}
	uc := NewLookupUseCases(f, nil, "social.insm.web.id")
	if _, err := uc.Lookup(context.Background(), "alice@mastodon.example", nil); !errors.Is(err, domerrors.ErrForbidden) {
		t.Fatalf("expected ErrForbidden, got %v", err)
	}
}
