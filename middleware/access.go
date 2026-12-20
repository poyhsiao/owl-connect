package middleware

import (
	"go.laravel.com/web"

	"app/services"
)

// AccessResolver gives each web request its own workspace access memo. The
// resolver lives only in that request's context, so memoized memberships never
// leak between requests or between users; nothing is stored in Services.
type AccessResolver struct{}

func (AccessResolver) Handle(r *web.Request, next web.Next) *web.Response {
	ctx := services.WithAccessResolver(r.Context(), services.NewAccessResolver(r.Context()))
	return next(r.WithContext(ctx))
}
