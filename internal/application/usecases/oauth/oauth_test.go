package oauth

import "testing"

func TestNormalizeScopes(t *testing.T) {
	cases := map[string]string{"": "read", "read write": "read write", "read+write:statuses": "read write:statuses", "read read": "read"}
	for in, want := range cases {
		got, err := NormalizeScopes(in)
		if err != nil || got != want {
			t.Errorf("NormalizeScopes(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := NormalizeScopes("read sudo"); err == nil {
		t.Error("unknown scope should fail")
	}
}

func TestSubsetAndAllows(t *testing.T) {
	if !subset("read:statuses write", "read write follow") || subset("write", "read") || subset("admin:read", "read") {
		t.Error("subset")
	}
	if !Allows("read", false) || Allows("read", true) || !Allows("write:statuses", true) || !Allows("read:accounts", false) || !Allows("follow", true) {
		t.Error("Allows")
	}
}
