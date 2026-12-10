// Package federation implements outgoing ActivityPub HTTP requests.
package federation

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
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
func NewClient(userAgent string) *Client {
	dialer := &net.Dialer{
		Timeout: 5 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			if ip := net.ParseIP(host); ip == nil || !isPublicIP(ip) {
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
// (request-target), host and date, as expected by Mastodon-compatible servers.
func SignRequest(req *http.Request, signer *services.Signer) error {
	block, _ := pem.Decode([]byte(signer.PrivateKeyPEM))
	if block == nil {
		return errors.New("federation: invalid private key PEM")
	}
	var key *rsa.PrivateKey
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		key = k
	} else if k, err := x509.ParsePKCS8PrivateKey(block.Bytes); err == nil {
		rk, ok := k.(*rsa.PrivateKey)
		if !ok {
			return errors.New("federation: private key is not RSA")
		}
		key = rk
	} else {
		return fmt.Errorf("federation: parse private key: %w", err)
	}

	if req.Header.Get("Date") == "" {
		req.Header.Set("Date", time.Now().UTC().Format(http.TimeFormat))
	}
	target := strings.ToLower(req.Method) + " " + req.URL.RequestURI()
	signingString := "(request-target): " + target + "\nhost: " + req.URL.Host + "\ndate: " + req.Header.Get("Date")
	digest := sha256.Sum256([]byte(signingString))
	sig, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
	if err != nil {
		return err
	}
	req.Header.Set("Signature", fmt.Sprintf(
		`keyId="%s",algorithm="rsa-sha256",headers="(request-target) host date",signature="%s"`,
		signer.KeyID, base64.StdEncoding.EncodeToString(sig),
	))
	return nil
}
