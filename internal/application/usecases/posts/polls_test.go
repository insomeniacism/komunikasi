package posts

import (
	"testing"
	"time"
)

func TestBuildPoll(t *testing.T) {
	now := time.Now()
	if _, err := BuildPoll([]string{"a", "b"}, 3600, false, now); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		opts []string
		secs int
	}{
		{[]string{"a"}, 3600},
		{[]string{"a", "b", "c", "d", "e"}, 3600},
		{[]string{"a", "A"}, 3600},
		{[]string{"a", " "}, 3600},
		{[]string{"a", "b"}, 60},
		{[]string{"a", "b"}, 8 * 24 * 3600},
	}
	for _, c := range cases {
		if _, err := BuildPoll(c.opts, c.secs, false, now); err == nil {
			t.Errorf("expected error for %v/%d", c.opts, c.secs)
		}
	}
}
