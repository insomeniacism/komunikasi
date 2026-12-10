// Package federation implements outgoing ActivityPub HTTP requests.
package federation

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/insomeniacism/komunikasi/internal/application/services"
)

const maxBodyBytes = 1 << 20

// ErrBlockedAddress is returned when a remote host resolves to a non-public IP.
var ErrBlockedAddress = errors.New("federation: refusing to connect to non-public address")

type Client struct {
	http      *http.Client
	userAgent string
}

// NewClient returns a fetcher that only talks HTTPS to public IP addresses.
// devInsecure (local testing only) allows private addresses and self-signed TLS.
func NewClient(userAgent string, devInsecure ...bool) *Client {
	insecure := len(devInsecure) > 0 && devInsecure[0]
	dialer := &net.Dialer{
		Timeout: 5 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			if ip := net.ParseIP(host); ip == nil || (!insecure && !isPublicIP(ip)) {
				return ErrBlockedAddress
			}
			return nil
		},
	}
	transport := &http.Transport{
		DialContext:           dialer.DialContext,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 8 * time.Second,
		MaxIdleConns:          10,
		IdleConnTimeout:       60 * time.Second,
	}
	if insecure {
		transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true} //nolint:gosec // dev-only flag
	}
	return &Client{
		userAgent: userAgent,
		http: &http.Client{
			Transport: transport,
			Timeout:   12 * time.Second,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 3 {
					return errors.New("federation: too many redirects")
				}
				if req.URL.Scheme != "https" {
					return errors.New("federation: redirect to non-https URL")
				}
				return nil
			},
		},
	}
}

func isPublicIP(ip net.IP) bool {
	return !(ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsLinkLocalUnicast() ||
		ip.IsLinkLocalMulticast() || ip.IsMulticast() || ip.IsInterfaceLocalMulticast() ||
		// 100.64.0.0/10 carrier-grade NAT
		(ip.To4() != nil && ip.To4()[0] == 100 && ip.To4()[1]&0xc0 == 64))
}

// errAuthRejected marks a 401/403 so a signed request can be retried unsigned.
var errAuthRejected = services.ErrRemoteRejected

// GetJSON tries a signed request first (needed by "authorized fetch" servers)
// and falls back to an unsigned one if the remote rejects our signature.
func (c *Client) GetJSON(ctx context.Context, rawURL, accept string, signer *services.Signer, out any) error {
	err := c.get(ctx, rawURL, accept, signer, out)
	if signer != nil && errors.Is(err, errAuthRejected) {
		err = c.get(ctx, rawURL, accept, nil, out)
	}
	return err
}

func (c *Client) get(ctx context.Context, rawURL, accept string, signer *services.Signer, out any) error {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return fmt.Errorf("federation: invalid URL %q", rawURL)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Date", time.Now().UTC().Format(http.TimeFormat))
	if signer != nil && signer.PrivateKeyPEM != "" {
		if err := SignRequest(req, signer); err != nil {
			return err
		}
	}

	res, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
		if res.StatusCode == http.StatusUnauthorized || res.StatusCode == http.StatusForbidden {
			return fmt.Errorf("%w: %s returned %d", errAuthRejected, u.Host, res.StatusCode)
		}
		return fmt.Errorf("federation: %s returned %d", u.Host, res.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(res.Body, maxBodyBytes)).Decode(out)
}

// SignRequest adds a draft-cavage HTTP Signature (rsa-sha256) over
// (request-target), host and date — plus digest when the request has one —
// as expected by Mastodon-compatible servers.
func SignRequest(req *http.Request, signer *services.Signer) error {
	key, err := parsePrivateKey(signer.PrivateKeyPEM)
	if err != nil {
		return err
	}
	if req.Header.Get("Date") == "" {
		req.Header.Set("Date", time.Now().UTC().Format(http.TimeFormat))
	}
	headers := []string{"(request-target)", "host", "date"}
	if req.Header.Get("Digest") != "" {
		headers = append(headers, "digest")
	}
	signingString := buildSigningString(req, headers)
	digest := sha256.Sum256([]byte(signingString))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		return err
	}
	req.Header.Set("Signature", fmt.Sprintf(
		`keyId="%s",algorithm="rsa-sha256",headers="%s",signature="%s"`,
		signer.KeyID, strings.Join(headers, " "), base64.StdEncoding.EncodeToString(sig),
	))
	return nil
}

func parsePrivateKey(pemStr string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(pemStr))
	if block == nil {
		return nil, errors.New("federation: invalid private key PEM")
	}
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("federation: parse private key: %w", err)
	}
	rk, ok := k.(*rsa.PrivateKey)
	if !ok {
		return nil, errors.New("federation: private key is not RSA")
	}
	return rk, nil
}

func buildSigningString(req *http.Request, headers []string) string {
	lines := make([]string, 0, len(headers))
	for _, h := range headers {
		switch h {
		case "(request-target)":
			lines = append(lines, "(request-target): "+strings.ToLower(req.Method)+" "+req.URL.RequestURI())
		case "host":
			host := req.Host
			if host == "" {
				host = req.URL.Host
			}
			lines = append(lines, "host: "+host)
		default:
			lines = append(lines, h+": "+strings.Join(req.Header.Values(h), ", "))
		}
	}
	return strings.Join(lines, "\n")
}

// PostActivity delivers an activity to an inbox. It returns the HTTP status
// (0 on transport errors) so callers can decide whether to retry.
func (c *Client) PostActivity(ctx context.Context, inbox string, body []byte, signer *services.Signer) (int, error) {
	u, err := url.Parse(inbox)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return 0, fmt.Errorf("federation: invalid inbox %q", inbox)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	sum := sha256.Sum256(body)
	req.Header.Set("Content-Type", "application/activity+json")
	req.Header.Set("User-Agent", c.userAgent)
	req.Header.Set("Date", time.Now().UTC().Format(http.TimeFormat))
	req.Header.Set("Digest", "SHA-256="+base64.StdEncoding.EncodeToString(sum[:]))
	if err := SignRequest(req, signer); err != nil {
		return 0, err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return 0, err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 4096))
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return res.StatusCode, fmt.Errorf("federation: %s returned %d", u.Host, res.StatusCode)
	}
	return res.StatusCode, nil
}
