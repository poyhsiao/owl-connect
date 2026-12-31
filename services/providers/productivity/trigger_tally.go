package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

// TallyTriggerExecutor handles tally.on_form_response operations.
type TallyTriggerExecutor struct {
	client  *http.Client
	baseURL string
	trigger *providers.TriggerExecutor
}

func NewTallyTriggerExecutor() *TallyTriggerExecutor {
	executor := &TallyTriggerExecutor{client: http.DefaultClient, baseURL: tallyBaseURL}
	executor.trigger = &providers.TriggerExecutor{
		Service:   "tally",
		TriggerID: "tally.on_form_response",
		Options:   executor.options,
		Reconcile: executor.reconcile,
		Receive:   executor.receive,
	}
	return executor
}

func (e *TallyTriggerExecutor) Execute(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	return e.trigger.Execute(ctx, req)
}

func (e *TallyTriggerExecutor) options(ctx context.Context, req contract.TriggerExecuteRequest) (any, error) {
	if req.Input["field"] != "formId" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Unknown Tally configuration field.")
	}
	options := make([]map[string]any, 0)
	for page := 1; page <= 100; page++ {
		data, _, err := e.call(ctx, req, http.MethodGet, "/forms", url.Values{"page": {strconv.Itoa(page)}, "limit": {"100"}}, nil)
		if err != nil {
			return nil, err
		}
		items, hasMore, err := tallyPage(data, "items", page)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			form, ok := providers.TriggerMap(item)
			id, _ := form["id"].(string)
			name, nameOK := form["name"].(string)
			if !ok || id == "" || !nameOK {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Tally returned an invalid form.")
			}
			label := name
			if label == "" {
				label = id
			}
			options = append(options, map[string]any{"value": id, "label": label})
		}
		if !hasMore {
			return options, nil
		}
	}
	return nil, contract.Errorf(contract.ErrInvalidInput, "The Tally form list exceeds 10000 entries.")
}

func tallyPage(data any, field string, page int) ([]any, bool, error) {
	record, ok := providers.TriggerMap(data)
	items, itemsOK := record[field].([]any)
	hasMore, moreOK := record["hasMore"].(bool)
	if !ok || !itemsOK || !moreOK || record["page"] != float64(page) || (hasMore && len(items) == 0) {
		return nil, false, contract.Errorf(contract.ErrProviderRequest, "Tally returned an invalid page.")
	}
	return items, hasMore, nil
}

func (e *TallyTriggerExecutor) reconcile(ctx context.Context, req contract.TriggerExecuteRequest, state *contract.TriggerState) (any, error) {
	if state == nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Tally subscription state is missing.")
	}
	formID, _ := providers.TriggerInputConfig(req)["formId"].(string)
	if formID == "" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "Choose a Tally form.")
	}
	endpointURL, _ := req.Input["endpointUrl"].(string)
	callbackSecret, _ := req.Input["callbackSecret"].(string)
	now := providers.TriggerNow(req)
	saved := map[string]any{}
	if state.Subscription != nil {
		saved = providers.TriggerCloneMap(state.Subscription)
	}
	save := func(value map[string]any, at time.Time) error {
		if state.SaveSubscription != nil {
			return state.SaveSubscription(value, at)
		}
		return nil
	}
	hookID, _ := saved["hookId"].(string)
	if hookID == "" {
		found, err := e.findByURL(ctx, req, formID, endpointURL)
		if err != nil {
			return nil, err
		}
		if len(found) > 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Multiple Tally webhooks match this subscription. Remove duplicates before retrying.")
		}
		if len(found) == 1 {
			hookID = found[0]
		}
	}
	if !providers.TriggerReconcileActive(req) {
		if hookID != "" {
			_, status, err := e.call(ctx, req, http.MethodDelete, "/webhooks/"+url.PathEscape(hookID), nil, nil)
			if err != nil && status != http.StatusNotFound {
				return nil, err
			}
		} else if saved["creating"] == true {
			return nil, contract.Errorf(contract.ErrTriggerSubscriptionUncertain, "Tally webhook creation has an uncertain outcome. Verify the remote subscription before cleanup.")
		}
		if err := save(map[string]any{}, now.Add(24*time.Hour)); err != nil {
			return nil, err
		}
		return map[string]any{"outcome": "ready"}, nil
	}
	if hookID == "" {
		if saved["creating"] == true {
			return nil, contract.Errorf(contract.ErrTriggerSubscriptionUncertain, "Tally webhook creation has an uncertain outcome. Retry after verifying the remote subscription.")
		}
		if err := save(map[string]any{"creating": true}, now); err != nil {
			return nil, err
		}
		data, _, err := e.call(ctx, req, http.MethodPost, "/webhooks", nil, map[string]any{
			"formId":        formID,
			"url":           endpointURL,
			"eventTypes":    []string{"FORM_RESPONSE"},
			"signingSecret": callbackSecret,
		})
		if err != nil {
			if providers.TriggerPermanentError(err) {
				_ = save(map[string]any{}, now)
			}
			return nil, err
		}
		record, ok := providers.TriggerMap(data)
		createdID, _ := record["id"].(string)
		if !ok || createdID == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Tally webhook creation returned no identity.")
		}
		hookID = createdID
	}
	if err := save(map[string]any{"hookId": hookID}, now); err != nil {
		return nil, err
	}
	_, status, err := e.call(ctx, req, http.MethodPatch, "/webhooks/"+url.PathEscape(hookID), nil, map[string]any{
		"url":           endpointURL,
		"eventTypes":    []string{"FORM_RESPONSE"},
		"signingSecret": callbackSecret,
		"isEnabled":     true,
	})
	if status == http.StatusNotFound {
		if err := save(map[string]any{}, now.Add(time.Minute)); err != nil {
			return nil, err
		}
		return map[string]any{"outcome": "pending"}, nil
	}
	if err != nil {
		return nil, err
	}
	if err := save(map[string]any{"hookId": hookID}, now.Add(24*time.Hour)); err != nil {
		return nil, err
	}
	return map[string]any{"outcome": "ready"}, nil
}

func (e *TallyTriggerExecutor) findByURL(ctx context.Context, req contract.TriggerExecuteRequest, formID, endpointURL string) ([]string, error) {
	var matches []string
	for page := 1; page <= 100; page++ {
		data, _, err := e.call(ctx, req, http.MethodGet, "/webhooks", url.Values{"page": {strconv.Itoa(page)}, "limit": {"100"}}, nil)
		if err != nil {
			return nil, err
		}
		items, hasMore, err := tallyPage(data, "webhooks", page)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			hook, ok := providers.TriggerMap(item)
			id, _ := hook["id"].(string)
			hookForm, formOK := hook["formId"].(string)
			hookURL, urlOK := hook["url"].(string)
			if !ok || id == "" || !formOK || hookForm == "" || !urlOK {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Tally returned an invalid webhook.")
			}
			if hookForm == formID && hookURL == endpointURL {
				matches = append(matches, id)
			}
		}
		if !hasMore {
			return matches, nil
		}
	}
	return nil, contract.Errorf(contract.ErrInvalidInput, "The Tally webhook list exceeds 10000 entries.")
}

func (e *TallyTriggerExecutor) call(ctx context.Context, req contract.TriggerExecuteRequest, method, path string, query url.Values, body any) (any, int, error) {
	secret, err := providers.ProviderAPIKey(req.Credentials, "Tally", true)
	if err != nil {
		return nil, 0, err
	}
	if secret == "" {
		return nil, 0, contract.Errorf(contract.ErrCredentialInvalid, "The Tally Connection needs an apiKey.")
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + secret}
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
		return nil, status, providers.ProviderRedactAll(err, secret)
	}
	var data any
	if len(strings.TrimSpace(string(raw))) > 0 {
		parsed, parseErr := providers.ProviderJSONValue(raw)
		if parseErr != nil {
			if status >= 200 && status < 300 {
				return nil, status, providers.ProviderRedactAll(parseErr, secret)
			}
		} else {
			data = parsed
		}
	}
	if status >= 200 && status < 300 {
		return data, status, nil
	}
	message := "Tally rejected the subscription request (HTTP " + strconv.Itoa(status) + "). Check form access and API key permissions."
	if status >= 400 && status < 500 && status != http.StatusTooManyRequests {
		return nil, status, providers.ProviderRedactAll(contract.Errorf(contract.ErrInvalidInput, "%s", message), secret)
	}
	return nil, status, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Tally subscription request failed (HTTP %d).", status), secret)
}

func (e *TallyTriggerExecutor) receive(_ context.Context, req contract.TriggerExecuteRequest, _ *contract.TriggerState) (any, error) {
	callbackSecret, _ := req.Input["callbackSecret"].(string)
	// Tally signs JSON.stringify(parsedBody): key order is preserved, numbers
	// and string escapes are normalized, and HTML characters are not escaped.
	canonical, ok := providers.TriggerCanonicalJSON(providers.TriggerInputRawBody(req))
	if !ok || !providers.TriggerVerifyBase64HMAC(canonical, providers.TriggerInputHeader(req, "tally-signature"), callbackSecret) {
		return providers.TriggerReceiveRespond(http.StatusUnauthorized), nil
	}
	payload, ok := providers.TriggerMap(req.Input["payload"])
	if !ok || payload["eventType"] != "FORM_RESPONSE" {
		return providers.TriggerReceiveIgnored("Tally event is not a form response."), nil
	}
	data, dataOK := providers.TriggerMap(payload["data"])
	formID, _ := providers.TriggerInputConfig(req)["formId"].(string)
	if !dataOK || data["formId"] != formID {
		return providers.TriggerReceiveIgnored("Tally form does not match this subscription."), nil
	}
	eventID, eventOK := payload["eventId"].(string)
	createdAt, createdOK := payload["createdAt"].(string)
	submissionID, subOK := data["submissionId"].(string)
	responseID, resOK := data["responseId"].(string)
	fields, fieldsOK := data["fields"].([]any)
	if !eventOK || eventID == "" || !createdOK || createdAt == "" || !subOK || submissionID == "" ||
		!resOK || responseID == "" || !fieldsOK || !tallyValidFields(fields) {
		return providers.TriggerReceiveRespond(http.StatusBadRequest), nil
	}
	response := providers.TriggerCloneMap(data)
	response["eventId"] = eventID
	response["createdAt"] = createdAt
	return providers.TriggerReceiveEvent(eventID, map[string]any{"response": response}), nil
}

func tallyValidFields(fields []any) bool {
	for _, item := range fields {
		field, ok := providers.TriggerMap(item)
		key, keyOK := field["key"].(string)
		typ, typeOK := field["type"].(string)
		if !ok || key == "" || !keyOK || typ == "" || !typeOK {
			return false
		}
		label, hasLabel := field["label"]
		if !hasLabel {
			return false
		}
		if label != nil {
			if _, isString := label.(string); !isString {
				return false
			}
		}
		if _, hasValue := field["value"]; !hasValue {
			return false
		}
		if raw, hasOptions := field["options"]; hasOptions {
			options, isArray := raw.([]any)
			if !isArray {
				return false
			}
			for _, option := range options {
				if _, isObject := providers.TriggerMap(option); !isObject {
					return false
				}
			}
		}
	}
	return true
}
