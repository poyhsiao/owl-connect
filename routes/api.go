package routes

import (
	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	runtimehandler "app/handlers/runtime"
	"app/handlers/triggers"
)

func API(route *routing.Router, cfg *config.Config) {
	route.Get("/version", version)
	route.Middleware(runtimehandler.Guard()).Group(func(route *routing.Router) {
		route.Get("/trigger-subscriptions", triggers.ListSubscriptions)
		route.Post("/trigger-subscriptions/{id}/cancel", triggers.CancelSubscription)
		route.Post("/trigger-subscriptions/{id}/abandon", triggers.AbandonSubscription)
	})
}

func version(*web.Request) *web.Response {
	return web.JSON(map[string]string{"laravel": laravel.Version})
}
