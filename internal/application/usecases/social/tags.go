package social

import (
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

const maxTags = 10

var (
	tagRe     = regexp.MustCompile(`(?:^|[^\p{L}\p{N}_&/#])#([\p{L}\p{N}_]{1,64})`)
	tagHTMLRe = regexp.MustCompile(`(^|[\s(>])#([\p{L}\p{N}_]{1,64})`)
)

// NormalizeTag lowercases a hashtag and strips "#"; it returns "" for invalid tags.
func NormalizeTag(s string) string {
	s = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(s), "#"))
	if s == "" || len([]rune(s)) > 64 {
		return ""
	}
	hasLetter := false
	for _, r := range s {
		switch {
		case unicode.IsLetter(r):
			hasLetter = true
		case unicode.IsDigit(r) || r == '_':
		default:
			return ""
		}
	}
	if !hasLetter {
		return "" // "#1" is not a tag
	}
	return s
}

// ExtractTags returns distinct normalized hashtags in content (max 10).
func ExtractTags(content string) []string {
	var out []string
	seen := make(map[string]bool)
	for _, m := range tagRe.FindAllStringSubmatch(content, -1) {
		t := NormalizeTag(m[1])
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
		if len(out) >= maxTags {
			break
		}
	}
	return out
}

func (s *Service) tagURL(tag string) string {
	return "https://" + s.HostDomain + "/tags/" + url.PathEscape(tag)
}

// linkTags turns #tags in rendered note HTML into hashtag links.
func (s *Service) linkTags(html string) string {
	return tagHTMLRe.ReplaceAllStringFunc(html, func(m string) string {
		sub := tagHTMLRe.FindStringSubmatch(m)
		t := NormalizeTag(sub[2])
		if t == "" {
			return m
		}
		return sub[1] + `<a href="` + s.tagURL(t) + `" class="mention hashtag" rel="tag">#<span>` + sub[2] + `</span></a>`
	})
}
