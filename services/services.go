package services

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/config"
)

type Services struct {
	Runtime *Runtime
	Catalog *Catalog
	Files   *FileService
}

func New(env *config.Env, app *laravel.App) Services {
	catalog := DefaultCatalog()

	return Services{Runtime: NewRuntime(catalog), Catalog: catalog, Files: DefaultFileService()}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
