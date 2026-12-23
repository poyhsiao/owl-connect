package devtools

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const apifyBaseURL = "https://api.apify.com"

// apifyExecutor implements the Apify actor, run and dataset actions.
type apifyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewApifyExecutor() *apifyExecutor {
	return &apifyExecutor{client: http.DefaultClient, baseURL: apifyBaseURL}
}

func (e *apifyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "apify.get_current_user", "apify.get_actor", "apify.run_actor", "apify.get_run", "apify.get_dataset_items":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Apify", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "apify.get_current_user":
		return e.getCurrentUser(ctx, auth)
	case "apify.get_actor":
		return e.getActor(ctx, auth, req.Input)
	case "apify.run_actor":
		return e.runActor(ctx, auth, req.Input)
	case "apify.get_run":
		return e.getRun(ctx, auth, req.Input)
	default:
		return e.getDatasetItems(ctx, auth, req.Input)
	}
}

func (e *apifyExecutor) getCurrentUser(ctx context.Context, auth providers.APIKeyAuth) (any, error) {
	payload, err := e.request(ctx, auth, http.MethodGet, "/v2/users/me", nil, nil, 0, false)
	if err != nil {
		return nil, err
	}

	user, err := apifyUnwrapObject(payload, "Apify user")
	if err != nil {
		return nil, err
	}

	return map[string]any{"user": user}, nil
}

func (e *apifyExecutor) getActor(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	actorID, err := providers.ProviderInputString(input, "actorId")
	if err != nil {
		return nil, err
	}
	payload, err := e.request(ctx, auth, http.MethodGet, "/v2/acts/"+providers.JSEncode(actorID), nil, nil, 0, true)
	if err != nil {
		return nil, err
	}

	actor, err := apifyUnwrapObject(payload, "Apify actor")
	if err != nil {
		return nil, err
	}

	return map[string]any{"actor": actor}, nil
}

func (e *apifyExecutor) runActor(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	actorID, err := providers.ProviderInputString(input, "actorId")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	if value := providers.ProviderOptionalString(input, "build"); value != "" {
		query.Set("build", value)
	}
	for _, field := range []struct{ input, query string }{{"memoryMbytes", "memory"}, {"timeoutSecs", "timeout"}} {
		number, ok, err := providers.ProviderOptionalInt(input, field.input)
		if err != nil {
			return nil, err
		}
		if ok {
			query.Set(field.query, strconv.Itoa(number))
		}
	}
	body := map[string]any{}
	if value, ok := input["input"]; ok && value != nil {
		record, ok := value.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "input must be an object.")
		}
		body = record
	}
	payload, err := e.request(ctx, auth, http.MethodPost, "/v2/acts/"+providers.JSEncode(actorID)+"/runs", query, body, 0, true)
	if err != nil {
		return nil, err
	}

	run, err := apifyUnwrapObject(payload, "Apify run")
	if err != nil {
		return nil, err
	}

	return map[string]any{"run": run}, nil
}

func (e *apifyExecutor) getRun(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	runID, err := providers.ProviderInputString(input, "runId")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	waitForFinish, ok, err := providers.ProviderOptionalInt(input, "waitForFinishSeconds")
	if err != nil {
		return nil, err
	}
	var timeout time.Duration
	if ok {
		query.Set("waitForFinish", strconv.Itoa(waitForFinish))
		timeout = 70 * time.Second
	}
	payload, err := e.request(ctx, auth, http.MethodGet, "/v2/actor-runs/"+providers.JSEncode(runID), query, nil, timeout, true)
	if err != nil {
		return nil, err
	}

	run, err := apifyUnwrapObject(payload, "Apify run")
	if err != nil {
		return nil, err
	}

	return map[string]any{"run": run}, nil
}

func (e *apifyExecutor) getDatasetItems(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	datasetID, err := providers.ProviderInputString(input, "datasetId")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	for _, name := range []string{"limit", "offset"} {
		number, ok, err := providers.ProviderOptionalInt(input, name)
		if err != nil {
			return nil, err
		}
		if ok {
			query.Set(name, strconv.Itoa(number))
		}
	}
	for _, name := range []string{"clean", "skipHidden"} {
		if value, ok := input[name]; ok {
			flag, ok := value.(bool)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", name)
			}
			if flag {
				query.Set(name, "1")
			} else {
				query.Set(name, "0")
			}
		}
	}
	payload, err := e.request(ctx, auth, http.MethodGet, "/v2/datasets/"+providers.JSEncode(datasetID)+"/items", query, nil, 0, true)
	if err != nil {
		return nil, err
	}
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Apify dataset items response must be an array.")
	}

	return map[string]any{"items": items}, nil
}

func (e *apifyExecutor) request(ctx context.Context, auth providers.APIKeyAuth, method, path string, query url.Values, body any, timeout time.Duration, notFoundAsInvalidInput bool) (any, error) {
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
		Timeout: timeout,
	}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, apifyStatusError(status, payload, auth.HeaderValue, notFoundAsInvalidInput)
	}

	return payload, nil
}

func apifyStatusError(status int, payload any, secret string, notFoundAsInvalidInput bool) error {
	message := apifyErrorMessage(payload)
	if message == "" {
		message = fmt.Sprintf("Apify request failed with status %d.", status)
	}
	message = providers.ProviderRedactKey(message, secret)
	if status == http.StatusUnauthorized {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}
	if status == http.StatusNotFound && notFoundAsInvalidInput {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

func apifyErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if nested, ok := record["error"].(map[string]any); ok {
		for _, name := range []string{"message", "type"} {
			if text, ok := nested[name].(string); ok && text != "" {
				return text
			}
		}
	}
	if text, ok := record["message"].(string); ok {
		return text
	}

	return ""
}

func apifyUnwrapObject(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s response is not an object.", label)
	}
	if data, present := record["data"]; present {
		nested, ok := data.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s response data is not an object.", label)
		}

		return nested, nil
	}

	return record, nil
}
