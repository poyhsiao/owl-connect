package services

import (
	"errors"

	"go.laravel.com/db"
)

func isNotFound(err error) bool {
	var notFound *db.NotFoundError
	return errors.As(err, &notFound)
}
