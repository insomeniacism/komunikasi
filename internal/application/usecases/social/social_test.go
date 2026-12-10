package social

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

func TestNoteContentHTML(t *testing.T) {
	got := NoteContentHTML("hi @ra and @ra@other.example <b>\n\nsee https://x.example/a?b=1&c=2", []models.Mention{
		{Acct: "ra", URI: "https://me.example/users/ra", URL: "https://me.example/@ra", Local: "me.example"},
	})
	if !strings.Contains(got, `class="u-url mention">@<span>ra</span></a></span> and @ra@other.example`) {
		t.Fatalf("local mention must not match inside remote handle: %s", got)
	}
	if !strings.Contains(got, "&lt;b&gt;") || !strings.Contains(got, `href="https://x.example/a?b=1&amp;c=2"`) {
		t.Fatalf("expected escaped HTML and linkified URL: %s", got)
	}
	if strings.Count(got, "<p>") != 2 {
		t.Fatalf("expected two paragraphs: %s", got)
	}
}

func TestToRemoteNoteVisibility(t *testing.T) {
	base := `{"id":"https://r.example/n/1","type":"Note","attributedTo":"https://r.example/u/b","content":"<p>x</p>",`
	cases := map[string]string{
		`"to":["https://www.w3.org/ns/activitystreams#Public"]}`:                                          models.VisibilityPublic,
		`"to":["https://r.example/u/b/followers"],"cc":["https://www.w3.org/ns/activitystreams#Public"]}`: models.VisibilityUnlisted,
		`"to":["https://r.example/u/b/followers"]}`:                                                       models.VisibilityFollowers,
		`"to":["https://me.example/users/ra"]}`:                                                           models.VisibilityDirect,
		`"to":[]}`:                                                                                        "",
	}
	for tail, want := range cases {
		var doc noteDoc
		if err := json.Unmarshal([]byte(base+tail), &doc); err != nil {
			t.Fatal(err)
		}
		note, _ := doc.toRemoteNote()
		got := ""
		if note != nil {
			got = note.Visibility
		}
		if got != want {
			t.Errorf("%s: got %q want %q", tail, got, want)
		}
	}

	// Spoofed author on another host is rejected.
	var doc noteDoc
	_ = json.Unmarshal([]byte(`{"id":"https://r.example/n/2","type":"Note","attributedTo":"https://evil.example/u/x","to":["https://www.w3.org/ns/activitystreams#Public"]}`), &doc)
	if note, _ := doc.toRemoteNote(); note != nil {
		t.Fatal("cross-host attributedTo accepted")
	}
}

func TestInboxRejectsActorMismatch(t *testing.T) {
	s := NewService(Deps{HostDomain: "me.example"})
	err := s.HandleInbox(context.Background(), "https://r.example/u/b",
		[]byte(`{"type":"Delete","actor":"https://r.example/u/other","object":"https://r.example/n/1"}`))
	if !errors.Is(err, domerrors.ErrUnauthorized) {
		t.Fatalf("expected ErrUnauthorized, got %v", err)
	}
}

func TestLocalUsername(t *testing.T) {
	s := NewService(Deps{HostDomain: "me.example"})
	if name, ok := s.LocalUsername("https://me.example/users/ra"); !ok || name != "ra" {
		t.Fatalf("got %q %v", name, ok)
	}
	for _, bad := range []string{"https://me.example/users/ra/followers", "https://other.example/users/ra", "https://me.example/users/"} {
		if _, ok := s.LocalUsername(bad); ok {
			t.Errorf("%s should not be local", bad)
		}
	}
}

func TestExtractTags(t *testing.T) {
	got := ExtractTags("Hello #Golang and #golang, #日本語 #123 see https://x.example/#frag a&#39;b #fedi_verse")
	want := []string{"golang", "日本語", "fedi_verse"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestLinkTags(t *testing.T) {
	s := NewService(Deps{HostDomain: "me.example"})
	got := s.linkTags(NoteContentHTML("tag #Go and https://x.example/#anchor", nil))
	if !strings.Contains(got, `<a href="https://me.example/tags/go" class="mention hashtag" rel="tag">#<span>Go</span></a>`) {
		t.Fatalf("hashtag not linked: %s", got)
	}
	if strings.Contains(got, "tags/anchor") {
		t.Fatalf("URL fragment linked as tag: %s", got)
	}
}
