// Package federation holds helpers for parsing untrusted ActivityStreams data.
package federation

import (
	"encoding/json"
	"html"
	"regexp"
	"strings"
)

var (
	acctRe   = regexp.MustCompile(`^@?([A-Za-z0-9_.\-]{1,64})@([A-Za-z0-9.\-]{1,253}(?::[0-9]{1,5})?)$`)
	tagRe    = regexp.MustCompile(`(?s)<[^>]*>`)
	breakRe  = regexp.MustCompile(`(?i)<br\s*/?>`)
	paraRe   = regexp.MustCompile(`(?i)</p>\s*<p[^>]*>`)
	blanksRe = regexp.MustCompile(`\n{3,}`)
	// Custom emoji shortcodes (:blobcat:) render as noise without their images.
	emojiRe  = regexp.MustCompile(`:[A-Za-z0-9_+\-]{1,64}:`)
	spacesRe = regexp.MustCompile(`\s{2,}`)
)

// ParseAcct normalises "@user@domain" / "user@domain" into (user, domain).
func ParseAcct(q string) (string, string, bool) {
	m := acctRe.FindStringSubmatch(strings.TrimSpace(q))
	if m == nil {
		return "", "", false
	}
	return m[1], strings.ToLower(m[2]), true
}

// IsObject reports whether raw JSON is an object (vs. a string reference).
func IsObject(raw json.RawMessage) bool {
	return strings.HasPrefix(strings.TrimSpace(string(raw)), "{")
}

// FirstURL extracts an http(s) URL from a string, Link object or array of either.
func FirstURL(raw json.RawMessage, fallback string) string {
	var s string
	if json.Unmarshal(raw, &s) == nil && isHTTP(s) {
		return s
	}
	var obj struct {
		Href string `json:"href"`
		ID   string `json:"id"`
	}
	if json.Unmarshal(raw, &obj) == nil {
		if isHTTP(obj.Href) {
			return obj.Href
		}
		if isHTTP(obj.ID) {
			return obj.ID
		}
	}
	var arr []json.RawMessage
	if json.Unmarshal(raw, &arr) == nil {
		for _, item := range arr {
			if u := FirstURL(item, ""); u != "" {
				return u
			}
		}
	}
	if isHTTP(fallback) {
		return fallback
	}
	return ""
}

func isHTTP(s string) bool {
	return strings.HasPrefix(s, "https://") || strings.HasPrefix(s, "http://")
}

// CleanName strips custom emoji shortcodes from display names.
func CleanName(s string) string {
	return strings.TrimSpace(spacesRe.ReplaceAllString(emojiRe.ReplaceAllString(s, " "), " "))
}

// HTMLToText turns remote HTML (untrusted) into plain text for safe display.
func HTMLToText(s string) string {
	s = breakRe.ReplaceAllString(s, "\n")
	s = paraRe.ReplaceAllString(s, "\n\n")
	s = tagRe.ReplaceAllString(s, "")
	s = html.UnescapeString(s)
	s = blanksRe.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}
