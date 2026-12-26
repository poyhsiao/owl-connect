package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const axiomBaseURL = "https://api.axiom.co"

// axiomExecutor implements the Axiom dataset and APL query actions.
type axiomExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAxiomExecutor() *axiomExecutor {
	return &axiomExecutor{client: http.DefaultClient, baseURL: axiomBaseURL}
}

func (e *axiomExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "axiom.list_datasets", "axiom.get_dataset", "axiom.create_dataset", "axiom.delete_dataset", "axiom.run_apl_query":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Axiom", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "axiom.list_datasets":
		payload, err := e.request(ctx, auth, http.MethodGet, "/v2/datasets", nil, nil)
		if err != nil {
			return nil, err
		}
		return map[string]any{"datasets": payload}, nil
	case "axiom.get_dataset":
		datasetID, err := providers.ProviderInputString(req.Input, "dataset_id")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, http.MethodGet, "/v2/datasets/"+url.PathEscape(datasetID), nil, nil)
		if err != nil {
			return nil, err
		}
		dataset, err := axiomRecord(payload, "Axiom dataset response")
		if err != nil {
			return nil, err
		}
		return map[string]any{"dataset": dataset}, nil
	case "axiom.create_dataset":
		return e.createDataset(ctx, auth, req.Input)
	case "axiom.delete_dataset":
		datasetID, err := providers.ProviderInputString(req.Input, "dataset_id")
		if err != nil {
			return nil, err
		}
		if _, err := e.request(ctx, auth, http.MethodDelete, "/v2/datasets/"+url.PathEscape(datasetID), nil, nil); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": true}, nil
	default:
		return e.runAPLQuery(ctx, auth, req.Input)
	}
}

func (e *axiomExecutor) createDataset(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	name, err := providers.ProviderInputString(input, "name")
	if err != nil {
		return nil, err
	}
	body := map[string]any{"name": name}
	for _, field := range []string{"description", "edgeDeployment", "kind"} {
		if value := providers.ProviderOptionalString(input, field); value != "" {
			body[field] = value
		}
	}
	for _, field := range []string{"retentionDays", "useRetentionPeriod"} {
		if value, ok := input[field]; ok && value != nil {
			body[field] = value
		}
	}
	query := url.Values{}
	if referrer := providers.ProviderOptionalString(input, "referrer"); referrer != "" {
		query.Set("referrer", referrer)
	}
	payload, err := e.request(ctx, auth, http.MethodPost, "/v2/datasets", query, body)
	if err != nil {
		return nil, err
	}
	dataset, err := axiomRecord(payload, "Axiom create dataset response")
	if err != nil {
		return nil, err
	}

	return map[string]any{"dataset": dataset}, nil
}

func (e *axiomExecutor) runAPLQuery(ctx context.Context, auth providers.APIKeyAuth, input map[string]any) (any, error) {
	apl, err := providers.ProviderInputString(input, "apl")
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	format := providers.ProviderOptionalString(input, "format")
	if format == "" {
		format = "tabular"
	}
	query.Set("format", format)
	if nocache, ok := input["nocache"].(bool); ok {
		query.Set("nocache", strconv.FormatBool(nocache))
	}
	for _, field := range []string{"saveAsKind", "dataset_name"} {
		if value := providers.ProviderOptionalString(input, field); value != "" {
			query.Set(field, value)
		}
	}
	body := map[string]any{"apl": apl}
	for _, field := range []string{"cursor", "endTime", "startTime"} {
		if value := providers.ProviderOptionalString(input, field); value != "" {
			body[field] = value
		}
	}
	for _, field := range []string{"includeCursor", "queryOptions", "variables"} {
		if value, ok := input[field]; ok && value != nil {
			body[field] = value
		}
	}
	payload, err := e.request(ctx, auth, http.MethodPost, "/v1/datasets/_apl", query, body)
	if err != nil {
		return nil, err
	}
	result, err := axiomRecord(payload, "Axiom APL query response")
	if err != nil {
		return nil, err
	}
	datasetNames, err := axiomStringArray(result["datasetNames"])
	if err != nil {
		return nil, err
	}
	status, err := axiomRecord(result["status"], "Axiom query status")
	if err != nil {
		return nil, err
	}
	formatValue := ""
	if text, ok := result["format"].(string); ok {
		formatValue = text
	}

	return map[string]any{
		"result":       result,
		"datasetNames": datasetNames,
		"format":       formatValue,
		"status":       status,
	}, nil
}

func (e *axiomExecutor) request(ctx context.Context, auth providers.APIKeyAuth, method, path string, query url.Values, body map[string]any) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}

	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := axiomErrorMessage(payload, raw, status)
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, auth.HeaderValue))
	}
	if decodeErr != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Axiom returned invalid JSON")
	}

	return payload, nil
}

func axiomRecord(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s was not an object", label)
	}

	return record, nil
}

func axiomStringArray(value any) ([]string, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Axiom query datasetNames must be an array")
	}
	result := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Axiom query datasetNames must be an array of strings")
		}
		result = append(result, text)
	}

	return result, nil
}

func axiomErrorMessage(payload any, raw []byte, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "error"} {
			if text, ok := record[key].(string); ok && text != "" {
				return text
			}
		}
		if code, ok := record["code"].(string); ok && code != "" {
			return "Axiom error: " + code
		}
	}
	if text := strings.TrimSpace(string(raw)); text != "" {
		return text
	}

	return "Axiom request failed with status " + strconv.Itoa(status)
}

// axiomProxy forwards caller requests to the Axiom API with the connection's
// Bearer token.
type axiomProxy struct{}

func NewAxiomProxy() *axiomProxy {
	return &axiomProxy{}
}

func (p *axiomProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Axiom")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": axiomBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Axiom Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	if req.Headers == nil {
		req.Headers = map[string][]string{}
	}
	if len(req.Headers["accept"]) == 0 {
		req.Headers["accept"] = []string{"application/json"}
	}
	forward := &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Authorize: func(apiKey string) (string, string) {
			return "Authorization", "Bearer " + apiKey
		},
	}

	return forward.Proxy(ctx, req)
}
