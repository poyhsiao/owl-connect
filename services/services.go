package services

import (
	"context"

	laravel "go.laravel.com"
	"go.laravel.com/config"

	"app/services/catalog"
	"app/services/connections"
	"app/services/credentials"
	"app/services/files"
	"app/services/runs"
	"app/services/runtime"
	"app/services/saas"
	"app/services/triggers"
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
	// Triggers owns trigger subscription, execution, polling and webhooks.
	Triggers *triggers.TriggerService
}

func New(env *config.Env, app *laravel.App) Services {
	fileService := files.NewFileService(nil)
	fileService.TransitRetention = files.TransitRetentionFromEnv(env)

	// The catalog's providers store artifacts and mail attachments through the
	// same file service, so transit retention applies to every uploader.
	cat := catalog.NewDefaultCatalog(fileService.UploadTransit)

	connectionsService := connections.NewConnectionService(credentials.NewCatalogCredentialValidator(cat))
	retention := runs.RunRetentionFromEnv(env)
	runRecorder := runs.NewRunRecorder(runs.NewRetentionPruner(retention), connectionsService)

	return Services{
		Runtime:     runtime.NewRuntime(cat, fileService, runRecorder),
		Catalog:     cat,
		Files:       fileService,
		Connections: connectionsService,
		Saas:        saas.NewSaasService(),
		Runs:        retention,
		Triggers:    triggers.NewTriggerService(cat, runRecorder),
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
