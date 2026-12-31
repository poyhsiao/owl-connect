package productivity

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

// marshalTriggerValue encodes value as JSON without HTML escaping, matching
// JavaScript JSON.stringify for the small values used in dedupe keys.
func marshalTriggerValue(value any) string {
	var buffer bytes.Buffer
	encoder := json.NewEncoder(&buffer)
	encoder.SetEscapeHTML(false)
	if err := encoder.Encode(value); err != nil {
		return ""
	}
	return strings.TrimRight(buffer.String(), "\n")
}

// ClickupTriggerExecutor handles clickup.on_task_event operations.
type ClickupTriggerExecutor struct {
	client  *http.Client
	baseURL string
	trigger *providers.TriggerExecutor
}

func NewClickupTriggerExecutor() *ClickupTriggerExecutor {
	executor := &ClickupTriggerExecutor{client: http.DefaultClient, baseURL: clickupAPIBaseURL}
	executor.trigger = &providers.TriggerExecutor{
		Service:   "clickup",
		TriggerID: "clickup.on_task_event",
		Reconcile: executor.reconcile,
		Receive:   executor.receive,
	}
	return executor
}

func (e *ClickupTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}

func clickupTransient(message string) error {
	return contract.Errorf(contract.ErrProviderRequest, "%s", message)
}

// triggerStringValue stringifies a config or API id the way JS String()
// does for the scalar shapes these triggers receive.
func triggerStringValue(value any) string {
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int64:
		return strconv.FormatInt(typed, 10)
	case int:
		return strconv.Itoa(typed)
	case json.Number:
		return typed.String()
	}
	return ""
}

func clickupListNumber(value any) (float64, bool) {
	switch typed := value.(type) {
	case float64:
		return typed, true
	case int64:
		return float64(typed), true
	case int:
		return float64(typed), true
	case string:
		number, err := strconv.ParseFloat(typed, 64)
		return number, err == nil
	case json.Number:
		number, err := typed.Float64()
		return number, err == nil
	}
	return 0, false
}

func clickupWebhook(value any) (providers.TriggerManagedWebhook, error) {
	record, ok := providers.TriggerMap(value)
	id, idOK := record["id"].(string)
	secret, secretOK := record["secret"].(string)
	if !ok || !idOK || id == "" || !secretOK || secret == "" {
		return providers.TriggerManagedWebhook{}, clickupTransient("ClickUp returned an invalid webhook identity or secret.")
	}
	return providers.TriggerManagedWebhook{ID: id, Secret: secret}, nil
}

func (e *ClickupTriggerExecutor) reconcile(ctx context.Context, req contract.TriggerExecuteRequest, _ *contract.TriggerState) (any, error) {
	config := providers.TriggerInputConfig(req)
	workspaceID := triggerStringValue(config["workspaceId"])
	endpoint := "/team/" + url.PathEscape(workspaceID) + "/webhook"
	endpointURL, _ := req.Input["endpointUrl"].(string)
	events, _ := providers.TriggerStringList(config["eventTypes"])
	listIDPresent := config["listId"] != nil
	return providers.ReconcileTriggerWebhook(ctx, req, providers.TriggerWebhookOperations{
		Find: func() ([]providers.TriggerManagedWebhook, error) {
			response, err := e.call(ctx, req, http.MethodGet, endpoint, nil, nil)
			if err != nil {
				return nil, err
			}
			page, ok := providers.TriggerMap(response)
			items, itemsOK := page["webhooks"].([]any)
			if !ok || !itemsOK {
				return nil, clickupTransient("ClickUp returned an invalid webhook list.")
			}
			found := make([]providers.TriggerManagedWebhook, 0, len(items))
			for _, item := range items {
				record, recordOK := providers.TriggerMap(item)
				hookURL, urlOK := record["endpoint"].(string)
				if !recordOK || !urlOK {
					return nil, clickupTransient("ClickUp returned an invalid webhook.")
				}
				if hookURL != endpointURL {
					continue
				}
				if providers.TriggerReconcileActive(req) && triggerStringValue(record["list_id"]) != triggerStringValue(config["listId"]) {
					return nil, contract.Errorf(contract.ErrInvalidInput, "The ClickUp webhook no longer matches the configured List. Remove the subscription before recreating it.")
				}
				hook, err := clickupWebhook(item)
				if err != nil {
					return nil, err
				}
				found = append(found, hook)
			}
			return found, nil
		},
		Create: func() (providers.TriggerManagedWebhook, error) {
			body := map[string]any{"endpoint": endpointURL, "events": events}
			if listIDPresent {
				number, _ := clickupListNumber(config["listId"])
				body["list_id"] = number
			}
			response, err := e.call(ctx, req, http.MethodPost, endpoint, nil, body)
			if err != nil {
				return providers.TriggerManagedWebhook{}, err
			}
			page, ok := providers.TriggerMap(response)
			if !ok {
				return providers.TriggerManagedWebhook{}, clickupTransient("ClickUp webhook creation returned no webhook.")
			}
			return clickupWebhook(page["webhook"])
		},
		Align: func(id string) error {
			body := map[string]any{"endpoint": endpointURL, "events": events, "status": "active"}
			if listIDPresent {
				number, _ := clickupListNumber(config["listId"])
				body["list_id"] = number
			}
			_, err := e.call(ctx, req, http.MethodPut, "/webhook/"+url.PathEscape(id), nil, body)
			return err
		},
		Remove: func(id string) error {
			_, err := e.call(ctx, req, http.MethodDelete, "/webhook/"+url.PathEscape(id), nil, nil)
			return err
		},
	})
}

// clickupAuthorizationHeader renders the documented ClickUp header value:
// personal API tokens (apiKey credentials) are sent bare, OAuth access
// tokens keep their token type prefix.
func clickupAuthorizationHeader(credentials, secret, tokenType string) string {
	var record struct {
		APIKey         string `json:"apiKey"`
		AccessToken    string `json:"accessToken"`
		AccessTokenAny string `json:"access_token"`
		OAuthToken     string `json:"oauth_token"`
	}
	if err := json.Unmarshal([]byte(credentials), &record); err == nil &&
		strings.TrimSpace(record.APIKey) != "" && strings.TrimSpace(record.AccessToken) == "" &&
		strings.TrimSpace(record.AccessTokenAny) == "" && strings.TrimSpace(record.OAuthToken) == "" {
		return secret
	}
	if strings.TrimSpace(tokenType) == "" {
		tokenType = "Bearer"
	}
	return tokenType + " " + secret
}

func (e *ClickupTriggerExecutor) call(ctx context.Context, req contract.TriggerExecuteRequest, method, path string, query url.Values, body any) (any, error) {
	secret, tokenType, _, err := providers.ProviderOAuthCredential(req.Credentials, "ClickUp")
	if err != nil {
		return nil, err
	}
	headers := map[string]string{"accept": "application/json", "authorization": clickupAuthorizationHeader(req.Credentials, secret, tokenType)}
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
		if len(strings.TrimSpace(string(raw))) == 0 {
			return nil, nil
		}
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

func (e *ClickupTriggerExecutor) receive(ctx context.Context, req contract.TriggerExecuteRequest, _ *contract.TriggerState) (any, error) {
	secret, err := providers.TriggerSubscriptionSecret(ctx, req)
	if err != nil {
		return nil, err
	}
	if secret == "" {
		return providers.TriggerReceiveRespond(http.StatusServiceUnavailable), nil
	}
	if !providers.TriggerVerifyHMAC(providers.TriggerInputRawBody(req), providers.TriggerInputHeader(req, "x-signature"), secret, false) {
		return providers.TriggerReceiveRespond(http.StatusUnauthorized), nil
	}
	payload, ok := providers.TriggerMap(req.Input["payload"])
	hookID := providers.TriggerSubscriptionString(req, "hookId")
	event, _ := payload["event"].(string)
	events, _ := providers.TriggerStringList(providers.TriggerInputConfig(req)["eventTypes"])
	if !ok || payload["webhook_id"] != hookID || event == "" || !providers.TriggerContainsString(events, event) {
		return providers.TriggerReceiveIgnored("ClickUp subscription or event does not match."), nil
	}
	taskID, taskOK := payload["task_id"].(string)
	if !taskOK || taskID == "" {
		return providers.TriggerReceiveRespond(http.StatusBadRequest), nil
	}
	historyIDs := []string{}
	if rawHistory, present := payload["history_items"]; present && rawHistory != nil {
		items, isArray := rawHistory.([]any)
		if !isArray {
			return providers.TriggerReceiveRespond(http.StatusBadRequest), nil
		}
		for _, item := range items {
			record, recordOK := providers.TriggerMap(item)
			id, idOK := record["id"].(string)
			if !recordOK || !idOK || id == "" {
				return providers.TriggerReceiveRespond(http.StatusBadRequest), nil
			}
			historyIDs = append(historyIDs, id)
		}
	}
	sorted := providers.TriggerSortedStrings(historyIDs)
	if len(sorted) == 0 && event != "taskCreated" {
		return providers.TriggerReceiveRespond(http.StatusBadRequest), nil
	}
	var dedupePart any = taskID
	if len(sorted) > 0 {
		dedupePart = sorted
	}
	dedupeKey := marshalTriggerValue([]any{payload["webhook_id"], event, dedupePart})
	return providers.TriggerReceiveEvent(dedupeKey, map[string]any{
		"event":  event,
		"taskId": taskID,
		"body":   payload,
	}), nil
}
