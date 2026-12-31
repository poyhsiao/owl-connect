package migrations

import (
	"context"
	"encoding/json"
	"errors"

	"go.laravel.com/config"
	"go.laravel.com/crypt"
	"go.laravel.com/db"
)

// encryptWebhookSubscriptionSecrets encrypts managed webhook signing secrets
// that were persisted as plaintext before secrets were encrypted at rest, and
// drops the duplicate Pipedrive secret that is no longer stored in subscription
// state. Ciphertext already present is left for credentials:rotate-keys.
func encryptWebhookSubscriptionSecrets(ctx context.Context) error {
	if _, err := db.Exec(ctx, `update triggers set subscription = subscription - 'secret' where provider = 'pipedrive' and subscription->>'secret' is not null`); err != nil {
		return err
	}

	app := config.From(ctx).App
	encrypter, err := crypt.New(app.Key, app.Cipher, app.PreviousKeys...)
	if err != nil {
		return err
	}

	type row struct {
		ID           int64  `db:"id"`
		Subscription string `db:"subscription"`
	}
	rows, err := db.From(ctx).Select[row](ctx, `select id, subscription::text as subscription from triggers where provider <> 'pipedrive' and subscription->>'secret' is not null`)
	if err != nil {
		return err
	}
	for _, item := range rows {
		var subscription map[string]any
		if err := json.Unmarshal([]byte(item.Subscription), &subscription); err != nil {
			return err
		}
		stored, _ := subscription["secret"].(string)
		if stored == "" {
			continue
		}
		if _, err := encrypter.DecryptString(stored); err == nil || !errors.Is(err, crypt.ErrInvalidPayload) {
			continue // already ciphertext (current, previous, or unknown key)
		}

		subscription["secret"] = encrypter.EncryptString(stored)
		raw, err := json.Marshal(subscription)
		if err != nil {
			return err
		}
		if _, err := db.Exec(ctx, `update triggers set subscription = ?::jsonb where id = ?`, string(raw), item.ID); err != nil {
			return err
		}
	}

	return nil
}
