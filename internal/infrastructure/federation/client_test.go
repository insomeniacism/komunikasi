package federation

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"

	"github.com/insomeniacism/komunikasi/internal/application/services"
	"github.com/insomeniacism/komunikasi/internal/infrastructure/security"
)

func TestSignRequestVerifies(t *testing.T) {
	pubPEM, privPEM, err := security.NewRSAKeyGenerator().GenerateRSAKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest(http.MethodGet, "https://remote.example/users/bob?x=1", nil)
	req.Header.Set("Date", "Thu, 10 Dec 2026 08:00:00 GMT")
	if err := SignRequest(req, &services.Signer{KeyID: "https://me.example/users/a#main-key", PrivateKeyPEM: privPEM}); err != nil {
		t.Fatal(err)
	}

	m := regexp.MustCompile(`signature="([^"]+)"`).FindStringSubmatch(req.Header.Get("Signature"))
	if m == nil {
		t.Fatalf("missing signature: %s", req.Header.Get("Signature"))
	}
	sig, _ := base64.StdEncoding.DecodeString(m[1])
	block, _ := pem.Decode([]byte(pubPEM))
	pub, _ := x509.ParsePKIXPublicKey(block.Bytes)
	signed := "(request-target): get /users/bob?x=1\nhost: remote.example\ndate: Thu, 10 Dec 2026 08:00:00 GMT"
	digest := sha256.Sum256([]byte(signed))
	if err := rsa.VerifyPKCS1v15(pub.(*rsa.PublicKey), crypto.SHA256, digest[:], sig); err != nil {
		t.Fatalf("signature does not verify: %v", err)
	}
}

func TestClientRefusesPrivateAndPlainHTTP(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()

	c := NewClient("test")
	var out map[string]any
	if err := c.GetJSON(context.Background(), srv.URL, "application/json", nil, &out); !errors.Is(err, ErrBlockedAddress) {
		t.Fatalf("expected loopback to be blocked, got %v", err)
	}
	if err := c.GetJSON(context.Background(), "http://example.com/", "application/json", nil, &out); err == nil {
		t.Fatalf("expected plain http to be rejected")
	}
	for _, ip := range []string{"10.0.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1", "::1", "fd00::1"} {
		if isPublicIP(net.ParseIP(ip)) {
			t.Errorf("%s should not be public", ip)
		}
	}
	if !isPublicIP(net.ParseIP("1.1.1.1")) {
		t.Errorf("1.1.1.1 should be public")
	}
}

func TestSignedPostVerifiesAndRejectsTampering(t *testing.T) {
	pubPEM, privPEM, err := security.NewRSAKeyGenerator().GenerateRSAKeyPair()
	if err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"type":"Follow"}`)
	req := httptest.NewRequest(http.MethodPost, "https://node.example/users/a/inbox", bytes.NewReader(body))
	sum := sha256.Sum256(body)
	req.Header.Set("Digest", "SHA-256="+base64.StdEncoding.EncodeToString(sum[:]))
	if err := SignRequest(req, &services.Signer{KeyID: "https://remote.example/users/b#main-key", PrivateKeyPEM: privPEM}); err != nil {
		t.Fatal(err)
	}
	sig, err := ParseSignature(req)
	if err != nil {
		t.Fatal(err)
	}
	if sig.KeyID != "https://remote.example/users/b#main-key" {
		t.Fatalf("keyId = %q", sig.KeyID)
	}
	if err := VerifyRequest(req, body, sig, pubPEM); err != nil {
		t.Fatalf("valid request rejected: %v", err)
	}
	if err := VerifyRequest(req, []byte(`{"type":"Delete"}`), sig, pubPEM); err == nil {
		t.Fatal("tampered body accepted")
	}
	otherPub, _, _ := security.NewRSAKeyGenerator().GenerateRSAKeyPair()
	if err := VerifyRequest(req, body, sig, otherPub); err == nil {
		t.Fatal("wrong key accepted")
	}
}
