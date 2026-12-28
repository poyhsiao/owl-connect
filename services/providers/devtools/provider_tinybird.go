package devtools

import (
	"context"
	"errors"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const tinybirdBaseURL = "https://api.tinybird.co"

type tinybirdExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTinybirdExecutor() *tinybirdExecutor {
	return &tinybirdExecutor{client: http.DefaultClient, baseURL: tinybirdBaseURL}
}

func (e *tinybirdExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Tinybird", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var method, path string
	var body any
	var query url.Values
	notFoundAsInvalidInput := false
	switch req.ActionID {
	case "tinybird.run_sql_query":
		statement, err := providers.ProviderInputString(input, "q")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/v0/sql"
		payload := map[string]any{"q": statement}
		if parameters, _, err := providers.ProviderOptionalObject(input, "parameters"); err != nil {
			return nil, err
		} else {
			for key, value := range parameters {
				payload[key] = value
			}
		}
		if value, ok := input["pipeline"]; ok {
			payload["pipeline"] = value
		}
		if value, ok, err := providers.ProviderOptionalBool(input, "explain"); err != nil {
			return nil, err
		} else if ok {
			payload["explain"] = value
		}
		body = payload
	case "tinybird.run_pipe_endpoint":
		pipeName, err := providers.ProviderInputString(input, "pipeName")
		if err != nil {
			return nil, err
		}
		method, path, notFoundAsInvalidInput = http.MethodGet, "/v0/pipes/"+providers.JSEncode(pipeName)+".json", true
		query = url.Values{}
		if parameters, _, err := providers.ProviderOptionalObject(input, "parameters"); err != nil {
			return nil, err
		} else {
			for key, value := range parameters {
				switch typed := value.(type) {
				case string, float64, int, bool:
					query.Set(key, providers.ProviderQueryString(typed))
				}
			}
		}
	case "tinybird.list_data_sources":
		path = "/v0/datasources"
		query = url.Values{}
		if attrs := providers.ProviderOptionalString(input, "attrs"); attrs != "" {
			query.Set("attrs", attrs)
		}
	case "tinybird.get_data_source":
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, err
		}
		path, notFoundAsInvalidInput = "/v0/datasources/"+providers.JSEncode(name), true
		query = url.Values{}
		if attrs := providers.ProviderOptionalString(input, "attrs"); attrs != "" {
			query.Set("attrs", attrs)
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	call := providers.ProviderCall{Method: method, URL: providers.ProviderURL(e.baseURL, path, query), Body: body}
	if body != nil {
		call.Headers = map[string]string{"content-type": "application/json"}
	}
	payload, err := providers.APIKeyCall(ctx, e.client, "Tinybird", auth, secret, call)
	if err != nil {
		if notFoundAsInvalidInput {
			var runtimeErr *contract.RuntimeError
			if errors.As(err, &runtimeErr) && runtimeErr.Status == http.StatusNotFound {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s", runtimeErr.Message)
			}
		}
		return nil, err
	}
	if req.ActionID == "tinybird.run_sql_query" || req.ActionID == "tinybird.run_pipe_endpoint" {
		return map[string]any{"payload": payload}, nil
	}
	if req.ActionID == "tinybird.get_data_source" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Tinybird dataSource must be an object.")
		}
		return map[string]any{"dataSource": record}, nil
	}
	items := []any{}
	if list, ok := payload.([]any); ok {
		items = list
	} else if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"datasources", "data_sources", "dataSources"} {
			if list, ok := record[key].([]any); ok {
				items = list
				break
			}
		}
	}

	return map[string]any{"dataSources": items, "payload": payload}, nil
}
