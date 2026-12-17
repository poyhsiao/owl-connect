package factories

import (
	"fmt"
	"sync/atomic"

	"app/models"

	"go.laravel.com/factory"
)

var connectionCounter atomic.Int64

var Connection = factory.New(func(_ *factory.Faker) models.Connection {
	n := connectionCounter.Add(1)
	return models.Connection{
		Provider: fmt.Sprintf("provider-%d", n),
		Name:     "default",
		AuthType: models.AuthAPIKey,
		Status:   models.ConnectionActive,
	}
})
