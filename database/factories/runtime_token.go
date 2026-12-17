package factories

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sync/atomic"

	"app/models"

	"go.laravel.com/factory"
)

var tokenCounter atomic.Int64

var RuntimeToken = factory.New(func(_ *factory.Faker) models.RuntimeToken {
	n := tokenCounter.Add(1)
	h := sha256.Sum256([]byte(fmt.Sprintf("factory-token-%d", n)))
	return models.RuntimeToken{
		Name:        fmt.Sprintf("token-%d", n),
		TokenHash:   hex.EncodeToString(h[:]),
		TokenPrefix: fmt.Sprintf("rt_%d", n),
	}
})
