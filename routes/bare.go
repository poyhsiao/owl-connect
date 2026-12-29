package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"

	"app/handlers/runtime"
)

// Bare registers the runtime API and MCP endpoints without web middleware.
func Bare(route *routing.Router, cfg *config.Config) {
	Runtime(route, cfg)
	MCP(route, cfg)
	route.Middleware(runtime.Guard()).Group(func(route *routing.Router) {
		route.Get("/openapi.json", runtime.OpenAPI)
		route.Get("/docs", runtime.Docs)
	})
}
