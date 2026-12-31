package commands

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"go.laravel.com/console"
	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/model"

	"app/models"
)

// RotateKeys re-encrypts credential values that were decrypted with a previous
// key (APP_PREVIOUS_KEYS) so they are stored under the current APP_KEY
// (ADR-0006). Run it after setting APP_KEY to the new key and APP_PREVIOUS_KEYS
// to the retired keys; once every value reports clean, remove the previous keys.
type RotateKeys struct{}

func (*RotateKeys) Name() string { return "credentials:rotate-keys" }
func (*RotateKeys) Description() string {
	return "Re-encrypt credentials stored under a previous APP_KEY"
}

func (*RotateKeys) Run(ctx context.Context, c *console.Console) error {
	rotated := 0

	encrypter, err := crypt.From(ctx)
	if err != nil {
		return err
	}

	connections, err := model.Query[models.Connection]().Get(ctx)
	if err != nil {
		return err
	}
	for i := range connections {
		conn := &connections[i]
		if conn.Credentials == nil || !conn.Credentials.UsesPreviousKey() {
			continue
		}

		plain := conn.Credentials.Value
		conn.Credentials = nil // let Update see the value as a change
		if err := model.Update(ctx, conn, db.Values{"credentials": plain}); err != nil {
			return err
		}
		conn.SetCredentials(plain)

		rotated++
		c.Line("re-encrypted connection " + itoa(conn.ID))
	}

	oauthApps, err := model.Query[models.OAuthApp]().Get(ctx)
	if err != nil {
		return err
	}
	for i := range oauthApps {
		app := &oauthApps[i]
		if app.ClientSecret == nil || !app.ClientSecret.UsesPreviousKey() {
			continue
		}

		plain := app.ClientSecret.Value
		app.ClientSecret = nil // let Update see the value as a change
		if err := model.Update(ctx, app, db.Values{"client_secret": plain}); err != nil {
			return err
		}
		app.SetSecret(plain)

		rotated++
		c.Line("re-encrypted oauth app " + itoa(app.ID))
	}

	type triggerSecretRow struct {
		ID           int64  `db:"id"`
		Subscription string `db:"subscription"`
	}
	triggers, err := db.From(ctx).Select[triggerSecretRow](ctx, `select id, subscription::text as subscription from triggers where subscription->>'secret' is not null`)
	if err != nil {
		return err
	}
	for _, trigger := range triggers {
		var subscription map[string]any
		if err := json.Unmarshal([]byte(trigger.Subscription), &subscription); err != nil {
			return err
		}
		stored, _ := subscription["secret"].(string)
		if stored == "" {
			continue
		}

		var secret crypt.Encrypted[string]
		if err := secret.Decrypt(encrypter, stored); err != nil {
			if errors.Is(err, crypt.ErrInvalidPayload) {
				continue // legacy plaintext; migrations encrypt it
			}
			return fmt.Errorf("trigger %d webhook secret: %w", trigger.ID, err)
		}
		if !secret.UsesPreviousKey() {
			continue
		}

		reencrypted, err := secret.Encrypt(encrypter)
		if err != nil {
			return err
		}
		subscription["secret"] = reencrypted
		raw, err := json.Marshal(subscription)
		if err != nil {
			return err
		}
		if _, err := db.Exec(ctx, `update triggers set subscription = ?::jsonb where id = ?`, string(raw), trigger.ID); err != nil {
			return err
		}

		rotated++
		c.Line("re-encrypted trigger " + itoa(trigger.ID))
	}

	c.Line("rotated " + itoa(int64(rotated)) + " credential value(s) to the current APP_KEY")

	return nil
}

func itoa(n int64) string {
	if n == 0 {
		return "0"
	}

	neg := n < 0
	if neg {
		n = -n
	}

	var digits []byte
	for n > 0 {
		digits = append([]byte{byte('0' + n%10)}, digits...)
		n /= 10
	}
	if neg {
		digits = append([]byte{'-'}, digits...)
	}

	return string(digits)
}
