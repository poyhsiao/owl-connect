package triggers

import (
	"errors"
	"io"
	"net/http"
	"strconv"

	"go.laravel.com/model"
	"go.laravel.com/web"

	"app/models"
	"app/services"
	"app/services/contract"
	triggersvc "app/services/triggers"
)

type subscribeRequest struct {
	TriggerID  string                  `json:"triggerId"`
	Operation  models.TriggerOperation `json:"operation"`
	Connection string                  `json:"connection"`
	Secret     string                  `json:"secret"`
	Config     map[string]any          `json:"config"`
}

type executeRequest struct {
	Operation models.TriggerOperation `json:"operation"`
	Input     map[string]any          `json:"input"`
}

// Subscribe handles POST /v1/triggers/{triggerId}/subscribe. The path
// segment is the catalog trigger ID; the runtime token carries the workspace.
func Subscribe(r *web.Request) *web.Response {
	token := r.User[models.RuntimeToken]()
	body, err := r.JSON[subscribeRequest]()
	if err != nil && r.ContentLength > 0 {
		return web.Fail(err)
	}
	id := r.PathValue("triggerId")
	if id == "" {
		id = body.TriggerID
	}
	trigger, err := services.From(r).Triggers.Subscribe(r, token, triggersvc.SubscribeTriggerInput{
		TriggerID:  id,
		Operation:  body.Operation,
		Connection: body.Connection,
		Secret:     body.Secret,
		Config:     body.Config,
	})
	if err != nil {
		return failTrigger(err)
	}
	return web.JSON(trigger)
}

// Execute handles POST /v1/triggers/{triggerId}/execute. The path segment
// is the persisted trigger ID, scoped to the token workspace.
func Execute(r *web.Request) *web.Response {
	token := r.User[models.RuntimeToken]()
	id, err := strconv.ParseInt(r.PathValue("triggerId"), 10, 64)
	if err != nil {
		return failTrigger(triggersvc.ErrTriggerNotFound)
	}
	trigger, err := model.Query[models.Trigger]().
		Scope(models.TriggerForWorkspace(token.WorkspaceID)).
		WhereEq("id", id).First(r)
	if err != nil {
		return failTrigger(triggersvc.ErrTriggerNotFound)
	}
	body, err := r.JSON[executeRequest]()
	if err != nil && r.ContentLength > 0 {
		return web.Fail(err)
	}
	op := trigger.Operation
	if body.Operation != "" {
		op = body.Operation
	}
	out, err := services.From(r).Triggers.Execute(r, &trigger, op, body.Input, token.ID)
	if err != nil {
		return failTrigger(err)
	}
	return web.JSON(out)
}

// ReceiveWebhook handles POST /v1/triggers/{triggerId}/webhook. There is no
// Runtime Token here: the HMAC signature bound to the trigger is the only
// credential, and the trigger decides its workspace and provider (ADR-0008).
func ReceiveWebhook(r *web.Request) *web.Response {
	id, err := strconv.ParseInt(r.PathValue("triggerId"), 10, 64)
	if err != nil {
		return failTrigger(triggersvc.ErrTriggerNotFound)
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return web.Fail(err)
	}
	signature := r.Header.Get("X-Owl-Signature")
	out, err := services.From(r).Triggers.ReceiveWebhook(r, id, body, signature)
	if err != nil {
		return failTrigger(err)
	}
	return web.JSON(out)
}

func failTrigger(err error) *web.Response {
	var re *contract.RuntimeError
	if errors.As(err, &re) {
		resp := web.JSON(map[string]any{
			"errorCode": re.Code,
			"error":     re.Message,
		})
		resp.Status = re.Status

		return resp
	}
	resp := web.JSON(map[string]any{
		"errorCode": "internal_error",
		"error":     err.Error(),
	})
	resp.Status = http.StatusInternalServerError

	return resp
}

type operationBody struct {
	Operation      string            `json:"operation"`
	Config         map[string]any    `json:"config"`
	Field          string            `json:"field"`
	Checkpoint     any               `json:"checkpoint"`
	Request        map[string]any    `json:"request"`
	RequestKey     string            `json:"requestKey"`
	EndpointURL    string            `json:"endpointUrl"`
	Active         *bool             `json:"active"`
	SubscriptionID any               `json:"subscriptionId"`
	Method         string            `json:"method"`
	Headers        map[string]string `json:"headers"`
	Query          map[string]string `json:"query"`
	RawBody        string            `json:"rawBody"`
	Admit          *bool             `json:"admit"`
	Current        *bool             `json:"current"`
	EventSourceID  string            `json:"eventSourceId"`
	Payload        map[string]any    `json:"payload"`
	Connection     string            `json:"connection"`
	ConnectionID   int64             `json:"connectionId"`
}

// ExecuteProviderTrigger handles POST
// /v1/providers/{service}/triggers/{triggerId}/execute.
func ExecuteProviderTrigger(r *web.Request) *web.Response {
	token := r.User[models.RuntimeToken]()
	body, err := r.JSON[operationBody]()
	if err != nil {
		return failTrigger(contract.Errorf(contract.ErrInvalidInput, "Invalid Trigger operation input."))
	}
	admit := true
	if body.Admit != nil {
		admit = *body.Admit
	}
	current := true
	if body.Current != nil {
		current = *body.Current
	}
	connection := body.Connection
	if connection == "" {
		connection = r.URL.Query().Get("connection")
	}
	if connection == "" {
		connection = r.URL.Query().Get("alias")
	}
	connectionID := body.ConnectionID
	if connectionID == 0 {
		if raw := r.Header.Get("x-oo-connector-app-id"); raw != "" {
			if parsed, err := strconv.ParseInt(raw, 10, 64); err == nil {
				connectionID = parsed
			}
		}
	}
	out, err := services.From(r).Triggers.ExecuteOperation(r, token, r.PathValue("service"), r.PathValue("triggerId"), triggersvc.OperationRequest{
		Operation:      body.Operation,
		Config:         body.Config,
		Field:          body.Field,
		Checkpoint:     body.Checkpoint,
		Request:        body.Request,
		RequestKey:     body.RequestKey,
		EndpointURL:    body.EndpointURL,
		Active:         body.Active,
		SubscriptionID: subscriptionIDText(body.SubscriptionID),
		Method:         body.Method,
		Headers:        body.Headers,
		Query:          body.Query,
		RawBody:        body.RawBody,
		Admit:          admit,
		Current:        current,
		EventSourceID:  body.EventSourceID,
		Payload:        body.Payload,
		Connection:     connection,
		ConnectionID:   connectionID,
	})
	if err != nil {
		return failTrigger(err)
	}
	return web.JSON(out)
}

func subscriptionIDText(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	default:
		return ""
	}
}

// ListSubscriptions handles GET /api/trigger-subscriptions.
func ListSubscriptions(r *web.Request) *web.Response {
	token := r.User[models.RuntimeToken]()
	items, err := services.From(r).Triggers.ListSubscriptions(r, token)
	if err != nil {
		return failTrigger(err)
	}
	return web.JSON(items)
}

// CancelSubscription handles POST /api/trigger-subscriptions/{id}/cancel.
func CancelSubscription(r *web.Request) *web.Response {
	token := r.User[models.RuntimeToken]()
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return failTrigger(triggersvc.ErrTriggerNotFound)
	}
	if err := services.From(r).Triggers.CancelSubscription(r, token, id); err != nil {
		return failTrigger(err)
	}
	return web.JSON(map[string]any{"ok": true})
}

// AbandonSubscription handles POST /api/trigger-subscriptions/{id}/abandon.
func AbandonSubscription(r *web.Request) *web.Response {
	token := r.User[models.RuntimeToken]()
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil {
		return failTrigger(triggersvc.ErrTriggerNotFound)
	}
	if err := services.From(r).Triggers.AbandonSubscription(r, token, id); err != nil {
		return failTrigger(err)
	}
	return web.JSON(map[string]any{"ok": true})
}
