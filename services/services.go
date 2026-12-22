package services

import (
	"context"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/services/catalog"
	"app/services/connections"
	"app/services/credentials"
	"app/services/files"
	"app/services/runs"
	"app/services/saas"
)

type Services struct {
	Runtime *Runtime
	Catalog *catalog.Catalog
	Files   *files.FileService
	// Connections owns Connection identity, requests and retirement.
	Connections *connections.ConnectionService
	// Saas owns the hosted OAuth flow and remote cleanup.
	Saas *saas.SaasService
	// Runs decides how long Run audit rows are kept.
	Runs runs.RunRetention
}

func New(env *config.Env, app *laravel.App) Services {
	cat := catalog.DefaultCatalog()
	fileService := files.NewFileService(nil)
	if env != nil {
		if hours := env.Int("OWL_TRANSIT_FILE_RETENTION_HOURS", 0); hours > 0 {
			fileService.TransitRetention = time.Duration(hours) * time.Hour
		}
	}

	return Services{
		Runtime:     NewRuntime(cat),
		Catalog:     cat,
		Files:       fileService,
		Connections: connections.NewConnectionService(credentials.NewCatalogCredentialValidator(cat)),
		Saas:        saas.NewSaasService(),
		Runs:        runs.RunRetentionFromEnv(env),
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
