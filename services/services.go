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
	Files   *files.Service
	// Connections owns Connection identity, requests and retirement.
	Connections *connections.Service
	// Saas owns the hosted OAuth flow, remote execution and remote cleanup.
	Saas *saas.Service
	// Marketplace owns the validated Marketplace configuration and snapshot.
	Marketplace *catalog.Marketplace
	// Runs decides how long Run audit rows are kept.
	Runs runs.Retention
	// Triggers owns trigger subscription, execution, polling and webhooks.
	Triggers *triggers.Service
}

func New(env *config.Env, app *laravel.App) Services {
	fileService := files.NewFileService(nil)
	fileService.TransitRetention = files.TransitRetentionFromEnv(env)

	// The catalog's providers store artifacts and mail attachments through the
	// same file service, so transit retention applies to every uploader.
	cat := catalog.NewDefaultCatalog(fileService.UploadTransit, fileService.Download)

	connectionsService := connections.NewConnectionService(credentials.NewCatalogCredentialValidator(cat), cat)
	retention := runs.RunRetentionFromEnv(env)
	runRecorder := runs.NewRunRecorder(runs.NewRetentionPruner(retention), connectionsService)
	saasService := saas.NewSaasService(cat)
	marketplace := catalog.NewMarketplace(cat)
	runtimeService := runtime.NewRuntime(cat, fileService, runRecorder, connectionsService)
	runtimeService.SaaS = saasService
	runtimeService.Marketplace = marketplace

	return Services{
		Runtime:     runtimeService,
		Catalog:     cat,
		Files:       fileService,
		Connections: connectionsService,
		Saas:        saasService,
		Marketplace: marketplace,
		Runs:        retention,
		Triggers:    triggers.NewTriggerService(cat, runRecorder, connectionsService),
	}
}

func From(ctx context.Context) *Services {
	return laravel.ServicesOf[*Services](ctx)
}
