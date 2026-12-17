package factories

import (
	"fmt"
	"sync/atomic"

	"app/models"

	"go.laravel.com/factory"
)

var roleCounter atomic.Int64

var Role = factory.New(func(_ *factory.Faker) models.Role {
	n := roleCounter.Add(1)
	return models.Role{
		Name: fmt.Sprintf("Role %d", n),
	}
})
