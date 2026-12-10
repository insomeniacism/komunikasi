package repositories

import (
	"context"
	"database/sql"
	"errors"
	"hash/fnv"
	"strconv"
	"strings"
	"time"

	"github.com/insomeniacism/komunikasi/internal/application/repositories"
	domerrors "github.com/insomeniacism/komunikasi/internal/entities/errors"
	"github.com/insomeniacism/komunikasi/internal/entities/models"
)

type MariaOAuthRepository struct{ db *sql.DB }

func NewMariaOAuthRepository(db *sql.DB) *MariaOAuthRepository { return &MariaOAuthRepository{db: db} }

func (r *MariaOAuthRepository) CreateApp(ctx context.Context, a *models.OAuthApp) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO oauth_apps (client_id, client_secret_hash, name, website, redirect_uris, scopes, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`, a.ClientID, a.SecretHash, a.Name, a.Website, strings.Join(a.RedirectURIs, "\n"), a.Scopes, a.CreatedAt)
	return err
}

func (r *MariaOAuthRepository) FindApp(ctx context.Context, clientID string) (*models.OAuthApp, error) {
	var a models.OAuthApp
	var uris string
	err := r.db.QueryRowContext(ctx, `SELECT client_id, client_secret_hash, name, website, redirect_uris, scopes, created_at
		FROM oauth_apps WHERE client_id = ?`, clientID).Scan(&a.ClientID, &a.SecretHash, &a.Name, &a.Website, &uris, &a.Scopes, &a.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domerrors.ErrNotFound
	} else if err != nil {
		return nil, err
	}
	a.RedirectURIs = strings.Split(uris, "\n")
	return &a, nil
}

func (r *MariaOAuthRepository) CreateCode(ctx context.Context, c *models.OAuthCode) error {
	_, _ = r.db.ExecContext(ctx, `DELETE FROM oauth_codes WHERE expires_at < ?`, time.Now().UTC())
	_, err := r.db.ExecContext(ctx, `INSERT INTO oauth_codes (code_hash, client_id, user_id, redirect_uri, scopes, code_challenge, challenge_method, expires_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, c.CodeHash, c.ClientID, c.UserID, c.RedirectURI, c.Scopes, c.CodeChallenge, c.ChallengeMethod, c.ExpiresAt)
	return err
}

func (r *MariaOAuthRepository) TakeCode(ctx context.Context, codeHash string) (*models.OAuthCode, error) {
	var c models.OAuthCode
	err := r.db.QueryRowContext(ctx, `SELECT code_hash, client_id, user_id, redirect_uri, scopes, code_challenge, challenge_method, expires_at
		FROM oauth_codes WHERE code_hash = ?`, codeHash).
		Scan(&c.CodeHash, &c.ClientID, &c.UserID, &c.RedirectURI, &c.Scopes, &c.CodeChallenge, &c.ChallengeMethod, &c.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domerrors.ErrNotFound
	} else if err != nil {
		return nil, err
	}
	res, err := r.db.ExecContext(ctx, `DELETE FROM oauth_codes WHERE code_hash = ?`, codeHash)
	if err != nil {
		return nil, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return nil, domerrors.ErrNotFound // used concurrently
	}
	return &c, nil
}

func (r *MariaOAuthRepository) CreateToken(ctx context.Context, t *models.OAuthToken) error {
	_, err := r.db.ExecContext(ctx, `INSERT INTO oauth_tokens (token_hash, client_id, user_id, scopes, created_at) VALUES (?, ?, ?, ?, ?)`,
		t.TokenHash, t.ClientID, t.UserID, t.Scopes, t.CreatedAt)
	return err
}

func (r *MariaOAuthRepository) FindToken(ctx context.Context, tokenHash string) (*models.OAuthToken, error) {
	var t models.OAuthToken
	err := r.db.QueryRowContext(ctx, `SELECT token_hash, client_id, user_id, scopes, created_at FROM oauth_tokens WHERE token_hash = ?`, tokenHash).
		Scan(&t.TokenHash, &t.ClientID, &t.UserID, &t.Scopes, &t.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domerrors.ErrNotFound
	}
	return &t, err
}

func (r *MariaOAuthRepository) DeleteToken(ctx context.Context, tokenHash, clientID string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM oauth_tokens WHERE token_hash = ? AND client_id = ?`, tokenHash, clientID)
	return err
}

func (r *MariaOAuthRepository) DeleteTokensForUser(ctx context.Context, userID string) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM oauth_tokens WHERE user_id = ?`, userID)
	return err
}

// ---- client ids --------------------------------------------------------------

type MariaClientIDRepository struct{ db *sql.DB }

func NewMariaClientIDRepository(db *sql.DB) *MariaClientIDRepository {
	return &MariaClientIDRepository{db: db}
}

// clientID is milliseconds<<16 | 16-bit hash, so ids sort by time like Mastodon's.
func clientID(key string, at time.Time, bump uint64) uint64 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	ms := at.UnixMilli()
	if ms < 0 {
		ms = 0
	}
	return uint64(ms)<<16 | (uint64(h.Sum32())+bump)&0xffff
}

func (r *MariaClientIDRepository) IDs(ctx context.Context, items []repositories.IDItem) (map[string]string, error) {
	out := make(map[string]string, len(items))
	if len(items) == 0 {
		return out, nil
	}
	keys := make([]string, 0, len(items))
	seen := make(map[string]bool)
	for _, it := range items {
		if it.Key != "" && !seen[it.Key] {
			seen[it.Key] = true
			keys = append(keys, it.Key)
		}
	}
	if err := r.load(ctx, keys, out); err != nil {
		return nil, err
	}
	for _, it := range items {
		if it.Key == "" || out[it.Key] != "" {
			continue
		}
		for bump := uint64(0); bump < 8; bump++ {
			id := clientID(it.Key, it.At, bump)
			res, err := r.db.ExecContext(ctx, `INSERT IGNORE INTO client_ids (id, k, uri, booster) VALUES (?, ?, ?, ?)`, id, it.Key, it.URI, it.Booster)
			if err != nil {
				return nil, err
			}
			if n, _ := res.RowsAffected(); n == 1 {
				out[it.Key] = strconv.FormatUint(id, 10)
				break
			}
			// Either the key was inserted concurrently or the id collided.
			if got, err := r.ResolveKey(ctx, it.Key); err == nil {
				out[it.Key] = got
				break
			}
		}
	}
	return out, nil
}

func (r *MariaClientIDRepository) load(ctx context.Context, keys []string, out map[string]string) error {
	for start := 0; start < len(keys); start += 200 {
		end := min(start+200, len(keys))
		ph, args := placeholders(keys[start:end])
		rows, err := r.db.QueryContext(ctx, `SELECT k, id FROM client_ids WHERE k IN (`+ph+`)`, args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var k string
			var id uint64
			if err := rows.Scan(&k, &id); err != nil {
				rows.Close()
				return err
			}
			out[k] = strconv.FormatUint(id, 10)
		}
		rows.Close()
	}
	return nil
}

func (r *MariaClientIDRepository) Resolve(ctx context.Context, id string) (*models.ClientID, error) {
	n, err := strconv.ParseUint(id, 10, 64)
	if err != nil {
		return nil, domerrors.ErrNotFound
	}
	c := models.ClientID{ID: id}
	err = r.db.QueryRowContext(ctx, `SELECT k, uri, booster FROM client_ids WHERE id = ?`, n).Scan(&c.Key, &c.URI, &c.Booster)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, domerrors.ErrNotFound
	}
	return &c, err
}

func (r *MariaClientIDRepository) ResolveKey(ctx context.Context, key string) (string, error) {
	var id uint64
	err := r.db.QueryRowContext(ctx, `SELECT id FROM client_ids WHERE k = ?`, key).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", domerrors.ErrNotFound
	}
	return strconv.FormatUint(id, 10), err
}
