package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"reflect"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

// PipedriveTriggerExecutor handles pipedrive.on_crm_event operations.
type PipedriveTriggerExecutor struct {
	client  *http.Client
	baseURL string
	trigger *providers.TriggerExecutor
}

func NewPipedriveTriggerExecutor() *PipedriveTriggerExecutor {
	executor := &PipedriveTriggerExecutor{client: http.DefaultClient, baseURL: pipedriveDefaultBaseURL}
	executor.trigger = &providers.TriggerExecutor{
		Service:   "pipedrive",
		TriggerID: "pipedrive.on_crm_event",
		Reconcile: executor.reconcile,
		Receive:   executor.receive,
	}
	return executor
}

func (e *PipedriveTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}

func pipedriveEventShape(event string) (entity, action string) {
	entity = "deal"
	if event == "person.created" {
		entity = "person"
	}
	action = "change"
	if strings.HasSuffix(event, ".created") {
		action = "create"
	}
	return entity, action
}

func (e *PipedriveTriggerExecutor) reconcile(ctx context.Context, req contract.TriggerExecuteRequest, _ *contract.TriggerState) (any, error) {
	current, err := e.call(ctx, req, http.MethodGet, "/v1/users/me", nil, nil)
	if err != nil {
		return nil, err
	}
	identity, ok := providers.TriggerMap(current)
	data, dataOK := providers.TriggerMap(identity["data"])
	companyID, companyOK := pipedriveIDString(data["company_id"])
	if !ok || identity["success"] != true || !dataOK || !companyOK {
		return nil, pipedriveTransient("Pipedrive returned no account identity.")
	}
	event, _ := providers.TriggerInputConfig(req)["eventType"].(string)
	entity, action := pipedriveEventShape(event)
	endpointURL, _ := req.Input["endpointUrl"].(string)
	callbackSecret, _ := req.Input["callbackSecret"].(string)
	// Pipedrive authenticates callbacks with the trigger's callback secret,
	// which is already encrypted on the trigger row; don't duplicate it here.
	return providers.ReconcileTriggerWebhook(ctx, req, providers.TriggerWebhookOperations{
		Extras: map[string]any{"companyId": companyID},
		Find: func() ([]providers.TriggerManagedWebhook, error) {
			response, err := e.call(ctx, req, http.MethodGet, "/v1/webhooks", nil, nil)
			if err != nil {
				return nil, err
			}
			page, ok := providers.TriggerMap(response)
			items, itemsOK := page["data"].([]any)
			if !ok || page["success"] != true || !itemsOK {
				return nil, pipedriveTransient("Pipedrive returned an invalid webhook list.")
			}
			found := make([]providers.TriggerManagedWebhook, 0, len(items))
			for _, item := range items {
				record, ok := providers.TriggerMap(item)
				subscriptionURL, urlOK := record["subscription_url"].(string)
				if !ok || !urlOK {
					return nil, pipedriveTransient("Pipedrive returned an invalid webhook.")
				}
				if subscriptionURL != endpointURL {
					continue
				}
				id, idOK := pipedriveIDString(record["id"])
				if !idOK || record["event_object"] != entity || record["event_action"] != action || record["version"] != "2.0" {
					return nil, contract.Errorf(contract.ErrInvalidInput, "Pipedrive webhook event settings differ from this subscription.")
				}
				found = append(found, providers.TriggerManagedWebhook{ID: id})
			}
			return found, nil
		},
		Create: func() (providers.TriggerManagedWebhook, error) {
			response, err := e.call(ctx, req, http.MethodPost, "/v1/webhooks", nil, map[string]any{
				"subscription_url":   endpointURL,
				"event_action":       action,
				"event_object":       entity,
				"version":            "2.0",
				"http_auth_user":     "oomol",
				"http_auth_password": callbackSecret,
			})
			if err != nil {
				return providers.TriggerManagedWebhook{}, err
			}
			record, ok := providers.TriggerMap(response)
			created, createdOK := providers.TriggerMap(record["data"])
			id, idOK := pipedriveIDString(created["id"])
			if !ok || record["success"] != true || !createdOK || !idOK {
				return providers.TriggerManagedWebhook{}, pipedriveTransient("Pipedrive webhook creation returned no identity.")
			}
			return providers.TriggerManagedWebhook{ID: id}, nil
		},
		Remove: func(id string) error {
			_, err := e.call(ctx, req, http.MethodDelete, "/v1/webhooks/"+url.PathEscape(id), nil, nil)
			return err
		},
	})
}

func (e *PipedriveTriggerExecutor) call(ctx context.Context, req contract.TriggerExecuteRequest, method, path string, query url.Values, body any) (any, error) {
	secret, err := providers.ProviderAPIKey(req.Credentials, "Pipedrive", true)
	if err != nil {
		return nil, err
	}
	headers := map[string]string{"accept": "application/json", "x-api-token": secret}
	call := providers.ProviderCall{
		Method:  method,
		URL:     providers.ProviderURL(strings.TrimRight(e.baseURL, "/"), path, query),
		Headers: headers,
	}
	if body != nil {
		headers["content-type"] = "application/json"
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	if status >= 200 && status < 300 {
		data, parseErr := providers.ProviderJSONValue(raw)
		if parseErr != nil {
			return nil, providers.ProviderRedactAll(parseErr, secret)
		}
		return data, nil
	}
	if method == http.MethodDelete && status == http.StatusNotFound {
		return nil, nil
	}
	return nil, providers.ProviderRedactAll(providers.TriggerWebhookRequestError(method, status), secret)
}

func pipedriveTransient(message string) error {
	return contract.Errorf(contract.ErrProviderRequest, "%s", message)
}

// pipedriveIDString stringifies a JSON number or string id the way JS String()
// does.
func pipedriveIDString(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		if typed == "" {
			return "", false
		}
		return typed, true
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), true
	case json.Number:
		return typed.String(), true
	case int64:
		return strconv.FormatInt(typed, 10), true
	case int:
		return strconv.Itoa(typed), true
	}
	return "", false
}

func (e *PipedriveTriggerExecutor) receive(_ context.Context, req contract.TriggerExecuteRequest, _ *contract.TriggerState) (any, error) {
	callbackSecret, _ := req.Input["callbackSecret"].(string)
	expected := "Basic " + base64.StdEncoding.EncodeToString([]byte("oomol:"+callbackSecret))
	if !providers.TriggerSameSecret(providers.TriggerInputHeader(req, "authorization"), expected) {
		return providers.TriggerReceiveRespond(http.StatusUnauthorized), nil
	}
	companyID := providers.TriggerSubscriptionString(req, "companyId")
	if companyID == "" {
		return providers.TriggerReceiveRespond(http.StatusServiceUnavailable), nil
	}
	payload, ok := providers.TriggerMap(req.Input["payload"])
	meta, metaOK := providers.TriggerMap(payload["meta"])
	data, dataOK := providers.TriggerMap(payload["data"])
	if !ok || !metaOK || !dataOK {
		return providers.TriggerReceiveRespond(http.StatusBadRequest), nil
	}
	webhookID := providers.TriggerSubscriptionString(req, "hookId")
	metaCompany, _ := pipedriveIDString(meta["company_id"])
	metaWebhook, _ := pipedriveIDString(meta["webhook_id"])
	if meta["version"] != "2.0" || metaCompany != companyID || metaWebhook != webhookID {
		return providers.TriggerReceiveIgnored("Pipedrive subscription or company does not match."), nil
	}
	event, _ := providers.TriggerInputConfig(req)["eventType"].(string)
	entity, action := pipedriveEventShape(event)
	if meta["entity"] != entity || meta["action"] != action {
		return providers.TriggerReceiveIgnored("Pipedrive event does not match."), nil
	}
	if !strings.HasSuffix(event, ".created") {
		field := "status"
		if event == "deal.stage_changed" {
			field = "stage_id"
		}
		previous, previousOK := providers.TriggerMap(payload["previous"])
		before, present := previous[field]
		if !previousOK || !present || reflect.DeepEqual(before, data[field]) {
			return providers.TriggerReceiveIgnored("The selected deal field did not change."), nil
		}
	}
	deliveryID, _ := meta["id"].(string)
	objectID, objectOK := pipedriveIDString(meta["entity_id"])
	if deliveryID == "" || !objectOK {
		return providers.TriggerReceiveRespond(http.StatusBadRequest), nil
	}
	return providers.TriggerReceiveEvent(deliveryID, map[string]any{
		"event":      event,
		"deliveryId": deliveryID,
		"objectId":   objectID,
		"body":       payload,
	}), nil
}
