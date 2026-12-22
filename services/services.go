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
	"app/services/runtime"
	"app/services/saas"
)

type Services struct {
	Runtime *runtime.Runtime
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

	connectionsService := connections.NewConnectionService(credentials.NewCatalogCredentialValidator(cat))
	retention := runs.RunRetentionFromEnv(env)

	return Services{
		Runtime:     runtime.NewRuntime(cat, fileService, runs.NewRunRecorder(runs.RetentionPruner{Retention: retention}, connectionsService)),
		Catalog:     cat,
		Files:       fileService,
		Connections: connectionsService,
		Saas:        saas.NewSaasService(),
		Runs:        retention,
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
