package httpadapter

import (
	"net/http"

	"github.com/insomeniacism/komunikasi/internal/application/usecases/users"
)

// InstanceController exposes public node metadata for the web client.
type InstanceController struct {
	users         *users.AuthUseCases
	hostDomain    string
	accountDomain string
	version       string
}

func NewInstanceController(users *users.AuthUseCases, hostDomain, accountDomain, version string) *InstanceController {
	return &InstanceController{users: users, hostDomain: hostDomain, accountDomain: accountDomain, version: version}
}

func (c *InstanceController) Info(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "public, max-age=60")
	writeJSON(w, http.StatusOK, map[string]any{
		"domain":         c.hostDomain,
		"account_domain": c.accountDomain,
		"version":        c.version,
		"registrations":  c.users.RegistrationOpen(),
		"max_note_chars": 500,
	})
}
