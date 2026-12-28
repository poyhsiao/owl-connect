package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const pointagramAPIBaseURL = "https://app.pointagram.com/api/20"

type pointagramExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPointagramExecutor() *pointagramExecutor {
	return &pointagramExecutor{client: http.DefaultClient, baseURL: pointagramAPIBaseURL}
}

type pointagramRoute struct {
	method   string
	path     string
	required []string
	anyOf    [][]string
}

var pointagramRoutes = map[string]pointagramRoute{
	"pointagram.list_players":       {http.MethodGet, "/players", nil, nil},
	"pointagram.get_player":         {http.MethodGet, "/players/{player_id}", []string{"player_id"}, nil},
	"pointagram.create_player":      {http.MethodPost, "/players", []string{"player_name"}, nil},
	"pointagram.update_player":      {http.MethodPost, "/players/{player_id}", []string{"player_id"}, nil},
	"pointagram.delete_player":      {http.MethodDelete, "/players/{player_id}", []string{"player_id"}, nil},
	"pointagram.list_teams":         {http.MethodGet, "/teams", nil, nil},
	"pointagram.get_team":           {http.MethodGet, "/teams/{team_id}", []string{"team_id"}, nil},
	"pointagram.create_team":        {http.MethodPost, "/teams", []string{"team_name", "icon"}, nil},
	"pointagram.update_team":        {http.MethodPost, "/teams/{team_id}", []string{"team_id", "team_name", "icon"}, nil},
	"pointagram.list_team_players":  {http.MethodGet, "/teams/{team_id}/players", []string{"team_id"}, nil},
	"pointagram.add_team_player":    {http.MethodPost, "/teams/{team_id}/players", []string{"team_id"}, [][]string{{"player_id"}, {"player_email"}, {"player_external_id"}}},
	"pointagram.remove_team_player": {http.MethodDelete, "/teams/{team_id}/{player_id}", []string{"team_id", "player_id"}, nil},
}

func (e *pointagramExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := pointagramRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Pointagram")
	if err != nil {
		return nil, err
	}
	var extra struct {
		APIUser string `json:"apiUser"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &extra); err != nil || strings.TrimSpace(extra.APIUser) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Pointagram Connection credential needs an apiUser.")
	}
	apiUser := strings.TrimSpace(extra.APIUser)

	for _, name := range route.required {
		if !pointagramPresent(req.Input, name) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	}
	if len(route.anyOf) > 0 {
		matched := false
		for _, group := range route.anyOf {
			all := true
			for _, name := range group {
				if !pointagramPresent(req.Input, name) {
					all = false
					break
				}
			}
			if all {
				matched = true
				break
			}
		}
		if !matched {
			return nil, contract.Errorf(contract.ErrInvalidInput, "One of player_id, player_email, or player_external_id is required.")
		}
	}

	path := route.path
	fields := make(map[string]any, len(req.Input))
	for key, value := range req.Input {
		fields[key] = value
	}
	for _, key := range []string{"team_id", "player_id"} {
		if strings.Contains(path, "{"+key+"}") {
			value := providers.ProviderQueryString(fields[key])
			path = strings.ReplaceAll(path, "{"+key+"}", providers.JSEncode(value))
			delete(fields, key)
		}
	}
	target := e.baseURL + path
	var body any
	if route.method == http.MethodGet {
		query := url.Values{}
		for key, value := range fields {
			if value != nil {
				query.Set(key, providers.ProviderQueryString(value))
			}
		}
		if len(query) > 0 {
			target += "?" + query.Encode()
		}
	} else if route.method == http.MethodPost || route.method == http.MethodPatch {
		if len(fields) > 0 {
			body = fields
		}
	}
	headers := map[string]string{
		"accept": "application/json", "content-type": "application/json",
		"Api-Key": apiKey, "Api-User": apiUser,
	}
	call := providers.ProviderCall{Method: route.method, URL: target, Headers: headers, Body: body}
	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "Pointagram", apiKey, false)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, apiKey, apiUser)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, apiKey, apiUser)
	}
	record, ok := value.(map[string]any)
	if !ok {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "Pointagram response must be an object")
	}
	if status, ok := record["status"].(string); ok && (strings.EqualFold(status, "error") || strings.EqualFold(status, "not found")) {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, providers.ProviderErrorMessage(record))
	}
	return record, nil
}

func pointagramPresent(input map[string]any, key string) bool {
	value, ok := input[key]
	if !ok || value == nil {
		return false
	}
	if text, ok := value.(string); ok {
		return strings.TrimSpace(text) != ""
	}
	return true
}
