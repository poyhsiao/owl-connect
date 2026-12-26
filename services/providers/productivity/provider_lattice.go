package productivity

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

const (
	latticeUSAPIURL  = "https://api.latticehq.com"
	latticeEMEAPIURL = "https://api.emea.latticehq.com"
)

// latticeExecutor implements the Lattice user, department, goal and tag actions.
type latticeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLatticeExecutor() *latticeExecutor {
	return &latticeExecutor{client: http.DefaultClient, baseURL: latticeUSAPIURL}
}

func (e *latticeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Lattice", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	var credential struct {
		DataResidency string `json:"dataResidency"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Lattice Connection credential must be JSON with an apiKey.")
	}
	residency := strings.ToLower(strings.TrimSpace(credential.DataResidency))
	if residency == "" {
		residency = "us"
	}
	if residency != "us" && residency != "emea" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "dataResidency must be us or emea.")
	}
	baseURL := e.baseURL
	if residency == "emea" {
		if baseURL == latticeUSAPIURL {
			baseURL = latticeEMEAPIURL
		}
	}

	var path, key string
	query := url.Values{}
	switch req.ActionID {
	case "lattice.get_current_user":
		path, key = "/v1/me", "user"
	case "lattice.list_users":
		path, key = "/v1/users", "users"
		latticeQuery(query, req.Input, []string{"limit", "startingAfter"})
		if status := providers.ProviderOptionalString(req.Input, "status"); status != "" {
			query.Set("status", status)
		}
	case "lattice.get_user":
		var id string
		id, err = providers.ProviderInputString(req.Input, "userId")
		path, key = "/v1/user/"+url.PathEscape(id), "user"
	case "lattice.list_departments":
		path, key = "/v1/departments", "departments"
		latticeQuery(query, req.Input, []string{"limit", "startingAfter"})
	case "lattice.get_department":
		var id string
		id, err = providers.ProviderInputString(req.Input, "departmentId")
		path, key = "/v1/department/"+url.PathEscape(id), "department"
	case "lattice.list_tags":
		path, key = "/v1/tags", "tags"
		latticeQuery(query, req.Input, []string{"limit", "startingAfter"})
	case "lattice.list_goals":
		path, key = "/v1/goals", "goals"
		latticeQuery(query, req.Input, []string{"limit", "startingAfter"})
		if state := providers.ProviderOptionalString(req.Input, "state"); state != "" {
			query.Set("state", state)
		}
	case "lattice.get_goal":
		var id string
		id, err = providers.ProviderInputString(req.Input, "goalId")
		path, key = "/v1/goal/"+url.PathEscape(id), "goal"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if err != nil {
		return nil, err
	}

	target := strings.TrimRight(baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target, Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Lattice")
	}
	payload, err := providers.ProviderJSONObject(raw, "Lattice")
	if err != nil {
		return nil, err
	}

	switch key {
	case "users", "departments", "tags", "goals":
		data, _ := payload["data"].([]any)
		if data == nil {
			data = []any{}
		}
		hasMore, _ := payload["hasMore"].(bool)
		return map[string]any{
			key: data,
			"meta": map[string]any{
				"hasMore":      hasMore,
				"endingCursor": providers.ProviderNullableString(payload["endingCursor"]),
			},
			"raw": payload,
		}, nil
	default:
		return map[string]any{key: payload, "raw": payload}, nil
	}
}

func latticeQuery(query url.Values, input map[string]any, fields []string) {
	for _, field := range fields {
		switch typed := input[field].(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				query.Set(field, typed)
			}
		case float64, int:
			query.Set(field, fmt.Sprint(typed))
		}
	}
}
