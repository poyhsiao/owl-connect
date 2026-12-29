package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"app/handlers/files"
	"app/handlers/runtime"
	"app/handlers/triggers"
)

// Runtime registers the /v1 runtime API as bare routes (no web/API
// middleware groups): Bearer runtime-token auth only, per ADR-0004.
func Runtime(route *routing.Router, _ *config.Config) {
	route.JSON().Prefix("/v1").Post("/triggers/{triggerId}/webhook", triggers.ReceiveWebhook).
		Limits(web.Limits{Body: 160 << 10})
	route.JSON().Prefix("/v1").Middleware(runtime.Guard()).Group(func(route *routing.Router) {
		route.Get("/providers", runtime.ListProviders)
		route.Get("/providers/{service}", runtime.GetProvider)
		route.Get("/providers/{service}/trigger-permissions", triggers.TriggerPermissions)
		route.Get("/actions", runtime.ListActions)
		route.Post("/actions/{actionId}", runtime.ExecuteAction)
		route.Post("/proxy/{service}", runtime.Proxy)
		route.Post("/triggers/{triggerId}/subscribe", triggers.Subscribe)
		route.Post("/triggers/{triggerId}/execute", triggers.Execute)
		route.Post("/providers/{service}/triggers/{triggerId}/execute", triggers.ExecuteProviderTrigger).Limits(web.Limits{Body: 160 << 10})
		route.Post("/files", files.Upload).Limits(web.Limits{Body: 16 << 20})
		route.Get("/files/{fileId}", files.Download)
		route.Delete("/files/{fileId}", files.Delete)
	})
}
