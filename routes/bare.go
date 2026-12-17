package routes

import (
	"go.laravel.com/config"
	"go.laravel.com/routing"
)

// Bare registers the runtime API and MCP endpoints without web middleware.
func Bare(route *routing.Router, cfg *config.Config) {
	Runtime(route, cfg)
	MCP(route, cfg)
}
