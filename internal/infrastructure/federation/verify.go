package federation

import (
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
)

const maxClockSkew = 12 * time.Hour

// SignatureParams are the fields of a draft-cavage Signature header.
type SignatureParams struct {
	KeyID     string
	Algorithm string
	Headers   []string
	Signature []byte
}

// ParseSignature parses the Signature header of an incoming request.
func ParseSignature(r *http.Request) (*SignatureParams, error) {
	raw := r.Header.Get("Signature")
	if raw == "" {
		if auth := r.Header.Get("Authorization"); strings.HasPrefix(auth, "Signature ") {
			raw = strings.TrimPrefix(auth, "Signature ")
		}
	}
	if raw == "" {
		return nil, errors.New("missing signature")
	}
	p := &SignatureParams{Headers: []string{"date"}}
	for _, part := range splitParams(raw) {
		k, v, ok := strings.Cut(part, "=")
		if !ok {
			continue
		}
		v = strings.Trim(strings.TrimSpace(v), `"`)
		switch strings.TrimSpace(k) {
		case "keyId":
			p.KeyID = v
		case "algorithm":
			p.Algorithm = v
		case "headers":
			p.Headers = strings.Fields(strings.ToLower(v))
		case "signature":
			sig, err := base64.StdEncoding.DecodeString(v)
			if err != nil {
				return nil, fmt.Errorf("bad signature encoding: %w", err)
			}
			p.Signature = sig
		}
	}
	if p.KeyID == "" || len(p.Signature) == 0 {
		return nil, errors.New("incomplete signature")
	}
	if p.Algorithm != "" && p.Algorithm != "rsa-sha256" && p.Algorithm != "hs2019" {
		return nil, fmt.Errorf("unsupported algorithm %q", p.Algorithm)
	}
	return p, nil
}

// splitParams splits on commas that are not inside quotes.
func splitParams(s string) []string {
	var out []string
	inQuote := false
	start := 0
	for i, c := range s {
		switch c {
		case '"':
			inQuote = !inQuote
		case ',':
			if !inQuote {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	return append(out, s[start:])
}

// VerifyRequest checks the signature against publicKeyPEM. For requests with a
// body, the Digest header must be signed and match the body.
func VerifyRequest(r *http.Request, body []byte, p *SignatureParams, publicKeyPEM string) error {
	has := func(h string) bool {
		for _, x := range p.Headers {
			if x == h {
				return true
			}
		}
		return false
	}
	if r.Method == http.MethodPost {
		if !has("digest") || !has("(request-target)") {
			return errors.New("signature must cover (request-target) and digest")
		}
		sum := sha256.Sum256(body)
		want := "SHA-256=" + base64.StdEncoding.EncodeToString(sum[:])
		found := false
		for _, d := range strings.Split(r.Header.Get("Digest"), ",") {
			if strings.TrimSpace(d) == want {
				found = true
			}
		}
		if !found {
			return errors.New("digest mismatch")
		}
	}
	if has("date") {
		t, err := http.ParseTime(r.Header.Get("Date"))
		if err != nil {
			return errors.New("invalid date header")
		}
		if d := time.Since(t); d > maxClockSkew || d < -maxClockSkew {
			return errors.New("date outside allowed window")
		}
	}

	block, _ := pem.Decode([]byte(publicKeyPEM))
	if block == nil {
		return errors.New("invalid public key")
	}
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		if k, err2 := x509.ParsePKCS1PublicKey(block.Bytes); err2 == nil {
			pub = k
		} else {
			return fmt.Errorf("parse public key: %w", err)
		}
	}
	rsaKey, ok := pub.(*rsa.PublicKey)
	if !ok {
		return errors.New("public key is not RSA")
	}
	digest := sha256.Sum256([]byte(buildSigningString(r, p.Headers)))
	return rsa.VerifyPKCS1v15(rsaKey, crypto.SHA256, digest[:], p.Signature)
}
