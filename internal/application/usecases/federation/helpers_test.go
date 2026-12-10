package federation

import (
	"encoding/json"
	"testing"
)

func TestParseAcct(t *testing.T) {
	u, d, ok := ParseAcct("@Alice@Mastodon.Example")
	if !ok || u != "Alice" || d != "mastodon.example" {
		t.Fatalf("got %q %q %v", u, d, ok)
	}
	if _, _, ok := ParseAcct("not a handle"); ok {
		t.Fatal("expected invalid")
	}
}

func TestHTMLToText(t *testing.T) {
	if got := HTMLToText("<p>Hello &amp; welcome</p><p>line2<br>line3</p>"); got != "Hello & welcome\n\nline2\nline3" {
		t.Fatalf("got %q", got)
	}
	if got := HTMLToText(`<p>first <script>x</script>post</p>`); got != "first xpost" {
		t.Fatalf("got %q", got)
	}
}

func TestCleanName(t *testing.T) {
	if got := CleanName(":blob: しゅいろ :blob:(本物)"); got != "しゅいろ (本物)" {
		t.Fatalf("got %q", got)
	}
}

func TestFirstURLRejectsNonHTTP(t *testing.T) {
	if got := FirstURL(json.RawMessage(`"javascript:alert(1)"`), "javascript:x"); got != "" {
		t.Fatalf("expected empty URL, got %q", got)
	}
	if got := FirstURL(json.RawMessage(`[{"type":"Link","href":"https://a.example/x"}]`), ""); got != "https://a.example/x" {
		t.Fatalf("expected link href, got %q", got)
	}
}
