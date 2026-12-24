package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const anydbAPIBaseURL = "https://app.anydb.com/api"

type anydbCredential struct {
	APIKey    string `json:"apiKey"`
	UserEmail string `json:"userEmail"`
}

// anydbExecutor implements the AnyDB team, database and record actions.
type anydbExecutor struct {
	client *http.Client
	// baseURL overrides the API host in tests.
	baseURL string
}

func NewAnydbExecutor() *anydbExecutor {
	return &anydbExecutor{client: http.DefaultClient}
}

func (e *anydbExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "anydb.list_teams",
		"anydb.list_databases",
		"anydb.list_records",
		"anydb.get_record",
		"anydb.search_records",
		"anydb.create_record",
		"anydb.update_record":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	credential, err := readAnydbCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "anydb.list_teams":
		data, err := e.request(ctx, credential, http.MethodGet, "/integrations/ext/listteams", nil, nil)
		if err != nil {
			return nil, err
		}

		return map[string]any{"teams": data}, nil
	case "anydb.list_databases":
		data, err := e.request(ctx, credential, http.MethodGet, "/integrations/ext/listdbsforteam", anydbPickQuery(req.Input, "teamid"), nil)
		if err != nil {
			return nil, err
		}

		return map[string]any{"databases": data}, nil
	case "anydb.list_records":
		data, err := e.request(ctx, credential, http.MethodGet, "/integrations/ext/list", anydbPickQuery(req.Input,
			"teamid", "adbid", "parentid", "templateid", "templatename", "pagesize", "lastmarker"), nil)
		if err != nil {
			return nil, err
		}
		page, ok := data.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "AnyDB returned an invalid record page.")
		}
		items, _ := page["items"].([]any)
		if items == nil {
			items = []any{}
		}
		out := map[string]any{"items": items}
		if marker := anydbFirstString(page, "lastmarker", "lastMarker", "nextCursor"); marker != "" {
			out["lastmarker"] = marker
		}
		if hasMore, ok := anydbFirstBool(page, "hasmore", "hasMore"); ok {
			out["hasmore"] = hasMore
		}
		if total, ok := page["total"].(float64); ok {
			out["total"] = total
		}

		return out, nil
	case "anydb.get_record":
		data, err := e.request(ctx, credential, http.MethodGet, "/integrations/ext/record", anydbPickQuery(req.Input, "teamid", "adbid", "adoid"), nil)
		if err != nil {
			return nil, err
		}

		return map[string]any{"record": data}, nil
	case "anydb.search_records":
		data, err := e.request(ctx, credential, http.MethodGet, "/integrations/ext/search", anydbPickQuery(req.Input,
			"teamid", "adbid", "search", "limit"), nil)
		if err != nil {
			return nil, err
		}

		return map[string]any{"records": data}, nil
	case "anydb.create_record":
		data, err := e.request(ctx, credential, http.MethodPost, "/integrations/ext/createrecord", nil, req.Input)
		if err != nil {
			return nil, err
		}

		return map[string]any{"record": data}, nil
	default:
		data, err := e.request(ctx, credential, http.MethodPut, "/integrations/ext/updaterecord", nil, req.Input)
		if err != nil {
			return nil, err
		}

		return map[string]any{"record": data}, nil
	}
}

func (e *anydbExecutor) request(ctx context.Context, credential anydbCredential, method, path string, query url.Values, body any) (any, error) {
	target := e.baseURL
	if target == "" {
		target = anydbAPIBaseURL
	}
	target += path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method: method,
		URL:    target,
		Headers: map[string]string{
			"x-anydb-api-key": credential.APIKey,
			"x-anydb-email":   credential.UserEmail,
			"content-type":    "application/json",
		},
	}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}

	var payload any
	if text := strings.TrimSpace(string(raw)); text != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "AnyDB returned invalid JSON.")
		}
	}
	record, _ := payload.(map[string]any)
	message := "AnyDB request failed"
	if text, ok := record["message"].(string); ok && text != "" {
		message = text
	} else if text, ok := record["error"].(string); ok && text != "" {
		message = text
	}
	message = providers.ProviderRedactKey(message, credential.APIKey)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, message)
	}
	if record == nil || record["status"] != "success" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s", message)
	}

	return record["data"], nil
}

func readAnydbCredential(credentials string) (anydbCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return anydbCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The AnyDB Connection has no api_key credential.")
	}
	var credential anydbCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return anydbCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The AnyDB Connection credential must be JSON with an apiKey and userEmail.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	if credential.APIKey == "" {
		return anydbCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The AnyDB Connection credential needs an apiKey.")
	}
	credential.UserEmail = strings.TrimSpace(credential.UserEmail)
	if credential.UserEmail == "" {
		return anydbCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The AnyDB Connection credential needs a userEmail.")
	}

	return credential, nil
}

func anydbPickQuery(input map[string]any, names ...string) url.Values {
	query := url.Values{}
	for _, name := range names {
		switch value := input[name].(type) {
		case string:
			if value != "" {
				query.Set(name, value)
			}
		case float64:
			query.Set(name, fmt.Sprint(value))
		case int:
			query.Set(name, fmt.Sprint(value))
		}
	}

	return query
}

func anydbFirstString(record map[string]any, names ...string) string {
	for _, name := range names {
		if value, ok := record[name].(string); ok && value != "" {
			return value
		}
	}

	return ""
}

func anydbFirstBool(record map[string]any, names ...string) (bool, bool) {
	for _, name := range names {
		if value, ok := record[name].(bool); ok {
			return value, true
		}
	}

	return false, false
}

// anydbProxy forwards caller requests to the AnyDB API with the connection's
// key and account email, reusing the bounded generic proxy.
type anydbProxy struct{}

func NewAnydbProxy() *anydbProxy {
	return &anydbProxy{}
}

func (p *anydbProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readAnydbCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": anydbAPIBaseURL, "apiKey": credential.APIKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The AnyDB Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	headers := map[string]string{
		"x-anydb-api-key": credential.APIKey,
		"x-anydb-email":   credential.UserEmail,
	}
	if len(req.Headers["accept"]) == 0 {
		headers["accept"] = "application/json"
	}
	if len(req.Headers["content-type"]) == 0 {
		headers["content-type"] = "application/json"
	}
	if len(req.Headers["user-agent"]) == 0 {
		headers["user-agent"] = providers.ProviderUserAgent
	}
	forward := &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Headers: func(string) map[string]string {
			return headers
		},
	}

	return forward.Proxy(ctx, req)
}
