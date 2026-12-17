package factories

import (
	"fmt"
	"sync/atomic"

	"app/models"

	"go.laravel.com/factory"
)

var userCounter atomic.Int64

var User = factory.New(func(fake *factory.Faker) models.User {
	n := userCounter.Add(1)
	now := fake.Now()
	return models.User{
		Name:            fmt.Sprintf("User %d", n),
		Email:           fmt.Sprintf("user%d@example.com", n),
		EmailVerifiedAt: &now,
		Password:        fake.Password(),
		Status:          models.UserStatusActive,
	}
})

// Unverified is a state that clears the email verification timestamp.
func Unverified(_ *factory.Faker, user *models.User) {
	user.EmailVerifiedAt = nil
}

// Pending is a state that marks the user as pending approval.
func Pending(_ *factory.Faker, user *models.User) {
	user.Status = models.UserStatusPending
}
