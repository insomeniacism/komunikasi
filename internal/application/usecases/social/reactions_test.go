package social

import (
	"encoding/json"
	"testing"
)

func TestNormalizeEmoji(t *testing.T) {
	ok := []string{"👍", "❤️", "🎉", "👩‍💻", "👍🏽", ":blobcat:", "🇮🇩"}
	bad := []string{"", "hello", "👍 x", ":bad code:", "<b>", ":a:b", "a👍"}
	for _, e := range ok {
		if NormalizeEmoji(e) == "" {
			t.Errorf("%q should be accepted", e)
		}
	}
	for _, e := range bad {
		if NormalizeEmoji(e) != "" {
			t.Errorf("%q should be rejected", e)
		}
	}
}

func TestParseQuestion(t *testing.T) {
	raw := `{"type":"Question","oneOf":[{"name":"Yes","replies":{"totalItems":3}},{"name":"No","replies":{"totalItems":1}}],
		"endTime":"2030-01-01T00:00:00Z"}`
	var n noteDoc
	if err := json.Unmarshal([]byte(raw), &n); err != nil {
		t.Fatal(err)
	}
	p := parseQuestion(&n)
	if p == nil || len(p.Options) != 2 || p.Multiple || p.Options[0].Votes != 3 || p.VotersCount != 4 || p.ExpiresAt == nil {
		t.Fatalf("unexpected poll: %+v", p)
	}
	n = noteDoc{AnyOf: json.RawMessage(`[{"name":"A"},{"name":"B"}]`), VotersCount: 2}
	if p := parseQuestion(&n); p == nil || !p.Multiple || p.VotersCount != 2 {
		t.Fatalf("anyOf poll: %+v", p)
	}
}
