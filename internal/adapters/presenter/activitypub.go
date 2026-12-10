package presenter

import (
	"fmt"
)

type WebFingerLink struct {
	Rel  string `json:"rel"`
	Type string `json:"type,omitempty"`
	Href string `json:"href"`
}

type WebFingerResponse struct {
	Subject string          `json:"subject"`
	Aliases []string        `json:"aliases"`
	Links   []WebFingerLink `json:"links"`
}

func actorURL(hostDomain, username string) string {
	return fmt.Sprintf("https://%s/users/%s", hostDomain, username)
}

func profileURL(hostDomain, username string) string {
	return fmt.Sprintf("https://%s/@%s", hostDomain, username)
}

func BuildWebFinger(username, hostDomain, accountDomain string) WebFingerResponse {
	actor := actorURL(hostDomain, username)
	return WebFingerResponse{
		Subject: fmt.Sprintf("acct:%s@%s", username, accountDomain),
		Aliases: []string{actor, profileURL(hostDomain, username)},
		Links: []WebFingerLink{
			{
				Rel:  "http://webfinger.net/rel/profile-page",
				Type: "text/html",
				Href: profileURL(hostDomain, username),
			},
			{
				Rel:  "self",
				Type: "application/activity+json",
				Href: actor,
			},
		},
	}
}

// NodeInfo 2.1 (https://nodeinfo.diaspora.software/)
type NodeInfoLinks struct {
	Links []WebFingerLink `json:"links"`
}

type NodeInfo struct {
	Version           string         `json:"version"`
	Software          map[string]any `json:"software"`
	Protocols         []string       `json:"protocols"`
	Services          map[string]any `json:"services"`
	OpenRegistrations bool           `json:"openRegistrations"`
	Usage             map[string]any `json:"usage"`
	Metadata          map[string]any `json:"metadata"`
}

func BuildNodeInfoLinks(hostDomain string) NodeInfoLinks {
	return NodeInfoLinks{Links: []WebFingerLink{{
		Rel:  "http://nodeinfo.diaspora.software/ns/schema/2.1",
		Href: fmt.Sprintf("https://%s/nodeinfo/2.1", hostDomain),
	}}}
}

func BuildNodeInfo(version string, openRegistrations bool, users, posts int) NodeInfo {
	return NodeInfo{
		Version: "2.1",
		Software: map[string]any{
			"name":       "komunikasi",
			"version":    version,
			"repository": "https://github.com/insomeniacism/komunikasi",
		},
		Protocols:         []string{"activitypub"},
		Services:          map[string]any{"inbound": []string{}, "outbound": []string{}},
		OpenRegistrations: openRegistrations,
		Usage: map[string]any{
			"users":      map[string]int{"total": users},
			"localPosts": posts,
		},
		Metadata: map[string]any{},
	}
}
