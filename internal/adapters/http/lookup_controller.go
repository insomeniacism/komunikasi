package httpadapter

import (
	"net/http"

	"github.com/insomeniacism/komunikasi/internal/application/services"
	"github.com/insomeniacism/komunikasi/internal/application/usecases/federation"
)

// LookupController resolves @user@domain handles for signed-in users.
type LookupController struct {
	lookup     *federation.LookupUseCases
	auth       *AuthController
	hostDomain string
}

func NewLookupController(lookup *federation.LookupUseCases, auth *AuthController, hostDomain string) *LookupController {
	return &LookupController{lookup: lookup, auth: auth, hostDomain: hostDomain}
}

func (c *LookupController) Lookup(w http.ResponseWriter, r *http.Request) {
	// Signed-in only: remote fetches are signed with the user's key and
	// anonymous access would let anyone use this node as a request proxy.
	user, err := c.auth.currentUser(r)
	if err != nil {
		writeError(w, err)
		return
	}

	signer := &services.Signer{
		KeyID:         "https://" + c.hostDomain + "/users/" + user.Username + "#main-key",
		PrivateKeyPEM: user.PrivateKeyPEM,
	}
	res, err := c.lookup.Lookup(r.Context(), r.URL.Query().Get("acct"), signer)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
