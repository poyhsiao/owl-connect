package finance

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const duneBaseURL = "https://api.dune.com/api/v1"

// DuneExecutor implements Dune query execution and result actions.
type DuneExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewDuneExecutor() *DuneExecutor { return &DuneExecutor{} }

func (e *DuneExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return duneBaseURL
}

func (e *DuneExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *DuneExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "dune.list_queries", "dune.get_query", "dune.execute_query",
		"dune.get_latest_query_result", "dune.get_execution_status", "dune.get_execution_result":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Dune", providers.APIKeyHeader("x-dune-api-key", ""))
	if err != nil {
		return nil, err
	}

	var path, method string
	var query url.Values
	var body any
	switch req.ActionID {
	case "dune.list_queries":
		path, method = "/queries", http.MethodGet
		query, err = duneIntQuery(req.Input, "limit", "offset")
		if err != nil {
			return nil, err
		}
	case "dune.get_query":
		id, err := dunePathInt(req.Input, "queryId")
		if err != nil {
			return nil, err
		}
		path, method = "/query/"+providers.JSEncode(id), http.MethodGet
	case "dune.execute_query":
		id, err := dunePathInt(req.Input, "queryId")
		if err != nil {
			return nil, err
		}
		path, method = "/query/"+providers.JSEncode(id)+"/execute", http.MethodPost
		payload := map[string]any{}
		if params, ok := req.Input["queryParameters"].(map[string]any); ok {
			payload["query_parameters"] = params
		} else if req.Input["queryParameters"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "queryParameters must be an object.")
		}
		if performance := providers.ProviderOptionalString(req.Input, "performance"); performance != "" {
			if performance != "small" && performance != "medium" && performance != "large" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "performance must be small, medium, or large.")
			}
			payload["performance"] = performance
		}
		if len(payload) > 0 {
			body = payload
		}
	case "dune.get_latest_query_result":
		id, err := dunePathInt(req.Input, "queryId")
		if err != nil {
			return nil, err
		}
		path, method = "/query/"+providers.JSEncode(id)+"/results", http.MethodGet
		query, err = duneResultQuery(req.Input)
		if err != nil {
			return nil, err
		}
	case "dune.get_execution_status":
		id, err := providers.ProviderInputString(req.Input, "executionId")
		if err != nil {
			return nil, err
		}
		path, method = "/execution/"+providers.JSEncode(id)+"/status", http.MethodGet
	default:
		id, err := providers.ProviderInputString(req.Input, "executionId")
		if err != nil {
			return nil, err
		}
		path, method = "/execution/"+providers.JSEncode(id)+"/results", http.MethodGet
		query, err = duneResultQuery(req.Input)
		if err != nil {
			return nil, err
		}
	}

	endpoint := e.baseURL() + path
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: method, URL: endpoint, Body: body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := duneErrorMessage(payload)
		if message == "" {
			message = fmt.Sprintf("Dune request failed with status %d", status)
		}

		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	return payload, nil
}

func dunePathInt(input map[string]any, name string) (string, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil || !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required and must be an integer.", name)
	}

	return strconv.Itoa(value), nil
}

func duneIntQuery(input map[string]any, names ...string) (url.Values, error) {
	query := url.Values{}
	for _, name := range names {
		value, ok, err := providers.ProviderOptionalInt(input, name)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", name)
		}
		if ok {
			query.Set(name, strconv.Itoa(value))
		}
	}

	return query, nil
}

func duneResultQuery(input map[string]any) (url.Values, error) {
	query, err := duneIntQuery(input, "limit", "offset", "sampleCount")
	if err != nil {
		return nil, err
	}
	for _, field := range []struct{ input, query string }{
		{"columns", "columns"}, {"filters", "filters"}, {"sortBy", "sort_by"},
	} {
		if text := providers.ProviderOptionalString(input, field.input); text != "" {
			query.Set(field.query, text)
		}
	}
	for _, name := range []string{"allowPartialResults", "ignoreMaxCreditsPerRequest"} {
		if value, ok := input[name].(bool); ok {
			target := "allow_partial_results"
			if name == "ignoreMaxCreditsPerRequest" {
				target = "ignore_max_credits_per_request"
			}
			query.Set(target, strconv.FormatBool(value))
		} else if input[name] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", name)
		}
	}

	return query, nil
}

func duneErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "error"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}

	return ""
}
