package runtime

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

// RuntimeTokenPrefix is the visible prefix of every Owl Connect runtime token.
// New tokens never collide with the legacy oct_ format, which the new system
// rejects per ADR-0009.
const RuntimeTokenPrefix = "owl_"

const runtimeTokenBytes = 32

// IssueRuntimeTokenInput describes the token to issue.
type IssueRuntimeTokenInput struct {
	Name               string
	AllowedActions     []string
	BlockedActions     []string
	AllowedProxies     []string
	AllowedTriggers    []string
	AllowedConnections []string
	ExpiresAt          *time.Time
}

// HashRuntimeToken returns the stored representation of a plaintext token.
func HashRuntimeToken(plaintext string) string {
	sum := sha256.Sum256([]byte(plaintext))

	return hex.EncodeToString(sum[:])
}

// TokenDisplayPrefix returns the prefix shown in the console (never the secret).
func TokenDisplayPrefix(plaintext string) string {
	if len(plaintext) > 12 {
		return plaintext[:12]
	}

	return plaintext
}

// IssueRuntimeToken creates a workspace-owned token. It returns the persisted
// token and the plaintext secret, which is shown exactly once (ADR-0005) and
// never stored.
func IssueRuntimeToken(ctx context.Context, workspaceID int64, input IssueRuntimeTokenInput) (*models.RuntimeToken, string, error) {
	raw := make([]byte, runtimeTokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return nil, "", err
	}

	plaintext := RuntimeTokenPrefix + encodeBase64URL(raw)
	token := &models.RuntimeToken{
		WorkspaceID:        workspaceID,
		Name:               input.Name,
		TokenHash:          HashRuntimeToken(plaintext),
		TokenPrefix:        TokenDisplayPrefix(plaintext),
		AllowedActions:     db.JSON[[]string]{V: normalizeList(input.AllowedActions)},
		BlockedActions:     db.JSON[[]string]{V: normalizeList(input.BlockedActions)},
		AllowedProxies:     db.JSON[[]string]{V: normalizeList(input.AllowedProxies)},
		AllowedTriggers:    db.JSON[[]string]{V: normalizeList(input.AllowedTriggers)},
		AllowedConnections: db.JSON[[]string]{V: normalizeList(input.AllowedConnections)},
		ExpiresAt:          input.ExpiresAt,
	}
	if err := model.Create(ctx, token); err != nil {
		return nil, "", err
	}

	return token, plaintext, nil
}

// AuthenticateRuntimeToken resolves a plaintext token to its workspace token.
// Revoked or expired tokens are rejected. A successful authentication stamps
// last_used_at (ADR-0005).
func AuthenticateRuntimeToken(ctx context.Context, plaintext string) (*models.RuntimeToken, error) {
	if strings.TrimSpace(plaintext) == "" || !strings.HasPrefix(plaintext, RuntimeTokenPrefix) {
		return nil, nil
	}

	token, err := model.Query[models.RuntimeToken]().WhereEq("token_hash", HashRuntimeToken(plaintext)).First(ctx)
	if err != nil {
		if isNotFound(err) {
			return nil, nil
		}

		return nil, err
	}
	if token.IsRevoked() || token.IsExpired() {
		return nil, nil
	}

	now := time.Now()
	if token.LastUsedAt == nil || now.Sub(*token.LastUsedAt) > time.Minute {
		// model.Update skips values equal to the struct field, so persist
		// first and only then reflect the new value on the struct.
		if err := model.Update(ctx, &token, db.Values{"last_used_at": now}); err != nil {
			return nil, err
		}
		token.LastUsedAt = &now
	}

	return &token, nil
}

// RevokeRuntimeToken marks a token revoked in the given workspace.
func RevokeRuntimeToken(ctx context.Context, workspaceID, tokenID int64) error {
	token, err := model.Query[models.RuntimeToken]().Scope(models.TokenForWorkspace(workspaceID)).WhereEq("id", tokenID).First(ctx)
	if err != nil {
		return err
	}

	now := time.Now()
	if err := model.Update(ctx, &token, db.Values{"revoked_at": now}); err != nil {
		return err
	}
	token.RevokedAt = &now

	return nil
}

// IsRuntimeTokenNotFound reports whether err is a token lookup miss.
func IsRuntimeTokenNotFound(err error) bool {
	var notFound *db.NotFoundError

	return errors.As(err, &notFound)
}

func normalizeList(values []string) []string {
	out := make([]string, 0, len(values))
	seen := make(map[string]bool, len(values))
	for _, v := range values {
		v = strings.TrimSpace(v)
		if v == "" || seen[v] {
			continue
		}

		seen[v] = true
		out = append(out, v)
	}

	return out
}

// encodeB64URL is a small URL-safe base64 without importing encoding/base64
// indirection at call sites; it mirrors base64.RawURLEncoding.
func encodeBase64URL(raw []byte) string {
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_"

	var b strings.Builder
	b.Grow((len(raw) + 2) / 3 * 4)
	for i := 0; i < len(raw); i += 3 {
		var n uint32
		n = uint32(raw[i]) << 16
		remaining := len(raw) - i
		if remaining > 1 {
			n |= uint32(raw[i+1]) << 8
		}
		if remaining > 2 {
			n |= uint32(raw[i+2])
		}

		b.WriteByte(alphabet[(n>>18)&63])
		b.WriteByte(alphabet[(n>>12)&63])
		if remaining > 1 {
			b.WriteByte(alphabet[(n>>6)&63])
		}
		if remaining > 2 {
			b.WriteByte(alphabet[n&63])
		}
	}

	return b.String()
}
