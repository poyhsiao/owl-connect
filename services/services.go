package services

import (
	"context"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/services/credentials"
	"app/services/files"
	"app/services/runs"
)

type Services struct {
	Runtime *Runtime
	Catalog *Catalog
	Files   *files.FileService
	// Connections owns Connection identity, requests and retirement.
	Connections *ConnectionService
	// Saas owns the hosted OAuth flow and remote cleanup.
	Saas *SaasService
	// Runs decides how long Run audit rows are kept.
	Runs runs.RunRetention
}

func New(env *config.Env, app *laravel.App) Services {
	catalog := DefaultCatalog()
	fileService := files.NewFileService(nil)
	if env != nil {
		if hours := env.Int("OWL_TRANSIT_FILE_RETENTION_HOURS", 0); hours > 0 {
			fileService.TransitRetention = time.Duration(hours) * time.Hour
		}
	}

	return Services{
		Runtime:     NewRuntime(catalog),
		Catalog:     catalog,
		Files:       fileService,
		Connections: NewConnectionService(credentials.NewCatalogCredentialValidator(catalog)),
		Saas:        NewSaasService(),
		Runs:        runs.RunRetentionFromEnv(env),
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
