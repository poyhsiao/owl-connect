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
	route.JSON().Prefix("/v1").Post("/providers/slackbot/events/verify", runtime.VerifySlackEvent).
		Limits(web.Limits{Body: 64 << 10})
	route.JSON().Prefix("/v1").Post("/providers/microsoft_teams_bot/events/verify", runtime.VerifyTeamsEvent).
		Limits(web.Limits{Body: 64 << 10})
	route.JSON().Prefix("/v1").Middleware(runtime.Guard()).Group(func(route *routing.Router) {
		route.Get("/providers", runtime.ListProviders)
		route.Get("/providers/{service}", runtime.GetProvider)
		route.Get("/providers/{service}/setup", runtime.GetProviderSetup)
		route.Get("/providers/{service}/trigger-permissions", triggers.TriggerPermissions)
		route.Get("/actions", runtime.ListActions)
		route.Get("/actions/search", runtime.SearchActions)
		route.Get("/actions/{actionId}", runtime.GetAction)
		route.Post("/actions/{actionId}", runtime.ExecuteAction)
		route.Get("/apps", runtime.ListApps)
		route.Get("/apps/authenticated", runtime.ListAuthenticatedApps)
		route.Get("/apps/services/{service}", runtime.ListAppsByService)
		route.Get("/connections", runtime.ListConnections)
		route.Get("/connections/by-id/{appId}", runtime.GetConnectionByID)
		route.Post("/connections/{service}/connect/api-key", runtime.ConnectAPIKey)
		route.Post("/connections/{service}/connect/custom-credential", runtime.ConnectCustomCredential)
		route.Post("/connections/by-id/{appId}/connect/api-key", runtime.ConnectAPIKeyByID)
		route.Post("/connections/by-id/{appId}/connect/custom-credential", runtime.ConnectCustomCredentialByID)
		route.Get("/connection-requests/{connectionRequestId}", runtime.GetConnectionRequest)
		route.Post("/proxy/{service}", runtime.Proxy)
		route.Post("/triggers/{triggerId}/subscribe", triggers.Subscribe)
		route.Post("/triggers/{triggerId}/execute", triggers.Execute)
		route.Post("/providers/{service}/triggers/{triggerId}/execute", triggers.ExecuteProviderTrigger).Limits(web.Limits{Body: 160 << 10})
		route.Post("/files", files.Upload).Limits(web.Limits{Body: 16 << 20})
		route.Get("/files/{fileId}", files.Download)
		route.Delete("/files/{fileId}", files.Delete)
	})
}
