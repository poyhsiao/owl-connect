package routes

import (
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	markethandler "app/handlers/marketplace"
	runtimehandler "app/handlers/runtime"
	"app/handlers/runtimepolicy"
	"app/handlers/triggers"
)

func API(route *routing.Router, cfg *config.Config) {
	route.Get("/version", version)
	route.Middleware(runtimehandler.Guard()).Group(func(route *routing.Router) {
		route.Get("/actions/search", runtimehandler.SearchActions)
		route.Get("/actions/{actionId}", runtimehandler.GetAction)
		route.Get("/actions/{actionId}/agent.md", runtimehandler.AgentMarkdown)
		route.Get("/runtime-policy", runtimepolicy.ReadAPI)
		route.Get("/provider-preferences", markethandler.Preferences)
		route.Patch("/provider-preferences/{service}", markethandler.UpdatePreference)
		route.Get("/runs", runtimehandler.ListRuns)
		route.Get("/runs/{id}", runtimehandler.GetRun)
		route.Get("/trigger-subscriptions", triggers.ListSubscriptions)
		route.Post("/trigger-subscriptions/{id}/cancel", triggers.CancelSubscription)
		route.Post("/trigger-subscriptions/{id}/abandon", triggers.AbandonSubscription)
	})
}

func version(*web.Request) *web.Response {
	return web.JSON(map[string]string{"laravel": laravel.Version})
}
