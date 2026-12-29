package runtime

import (
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"go.laravel.com/web"

	runtimesvc "app/services/runtime"
)

func authorizeEventVerification(r *web.Request) *web.Response {
	expected := strings.TrimSpace(os.Getenv(runtimesvc.EnvEventVerifyToken))
	if expected == "" {
		return failRuntime(&runtimesvc.EventVerificationError{
			Code: "event_verification_disabled", Status: http.StatusNotFound,
			Message: "Event verification is disabled.",
		})
	}
	auth := r.Header.Get("Authorization")
	provided := ""
	if strings.HasPrefix(auth, "Bearer ") {
		provided = strings.TrimSpace(strings.TrimPrefix(auth, "Bearer "))
	}
	if !runtimesvc.VerifyEventToken(provided, expected) {
		return failRuntime(&runtimesvc.EventVerificationError{
			Code: "unauthorized", Status: http.StatusUnauthorized,
			Message: "A valid event verification token is required.",
		})
	}

	return nil
}

func readEventBody(r *web.Request) ([]byte, *web.Response) {
	// io.LimitReader avoids http.MaxBytesReader's ResponseWriter dependency:
	// passing a nil writer panics once the limit is exceeded.
	const limit = 64 << 10
	body, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	if err != nil || len(body) > limit {
		return nil, failRuntime(&runtimesvc.EventVerificationError{
			Code: "webhook_request_too_large", Status: http.StatusRequestEntityTooLarge,
			Message: "Event request body exceeds 64 KiB.",
		})
	}

	return body, nil
}

// VerifySlackEvent handles POST /v1/providers/slackbot/events/verify.
func VerifySlackEvent(r *web.Request) *web.Response {
	if denied := authorizeEventVerification(r); denied != nil {
		return denied
	}
	appID := strings.TrimSpace(os.Getenv(runtimesvc.EnvSlackAppID))
	signingSecret := strings.TrimSpace(os.Getenv(runtimesvc.EnvSlackSigningSecret))
	if appID == "" || signingSecret == "" {
		return failRuntime(&runtimesvc.EventVerificationError{
			Code: "event_verification_not_configured", Status: http.StatusConflict,
			Message: "Configure the default Slack App ID and Signing Secret.",
		})
	}
	body, denied := readEventBody(r)
	if denied != nil {
		return denied
	}
	result, err := runtimesvc.VerifySlackEvent(
		r.Header.Get("x-slack-request-timestamp"),
		r.Header.Get("x-slack-signature"),
		body, appID, signingSecret, r.Header.Get("Content-Type"), time.Now(),
	)
	if err != nil {
		return failRuntime(err)
	}

	return web.JSON(result)
}

// VerifyTeamsEvent handles POST /v1/providers/microsoft_teams_bot/events/verify.
func VerifyTeamsEvent(r *web.Request) *web.Response {
	if denied := authorizeEventVerification(r); denied != nil {
		return denied
	}
	workspaceID, err := strconv.ParseInt(strings.TrimSpace(r.Header.Get("x-oo-workspace-id")), 10, 64)
	if err != nil || workspaceID <= 0 {
		return failRuntime(&runtimesvc.EventVerificationError{
			Code: "invalid_input", Status: http.StatusBadRequest,
			Message: "A valid x-oo-workspace-id header is required.",
		})
	}
	body, denied := readEventBody(r)
	if denied != nil {
		return denied
	}
	keys := runtimesvc.NewBotFrameworkKeys(os.Getenv(runtimesvc.EnvBotFrameworkIssuer), os.Getenv(runtimesvc.EnvBotFrameworkKeysURI))
	result, err := runtimesvc.VerifyTeamsEventForConfiguredBots(
		r, workspaceID, r.Header.Get("x-botframework-authorization"), body, keys, time.Now(),
	)
	if err != nil {
		return failRuntime(err)
	}

	return web.JSON(result)
}
