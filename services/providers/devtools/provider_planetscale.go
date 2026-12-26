package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const planetScaleDefaultBaseURL = "https://api.planetscale.com/v1"

type planetScaleExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPlanetScaleExecutor() *planetScaleExecutor {
	return &planetScaleExecutor{client: http.DefaultClient, baseURL: planetScaleDefaultBaseURL}
}

type planetScaleCredential struct {
	APIKey         string            `json:"apiKey"`
	ServiceTokenID string            `json:"serviceTokenId"`
	Values         map[string]string `json:"values"`
	Metadata       map[string]any    `json:"metadata"`
}

type planetScaleRoute struct {
	method string
	path   []string
	query  []string
	body   []string
}

var planetScaleRoutes = map[string]planetScaleRoute{
	"planetscale.list_organizations": {method: http.MethodGet, path: []string{"organizations"}, query: []string{"page", "perPage"}},
	"planetscale.get_organization":   {method: http.MethodGet, path: []string{"organizations", "organization"}},
	"planetscale.list_databases":     {method: http.MethodGet, path: []string{"organizations", "organization", "databases"}, query: []string{"query", "page", "perPage"}},
	"planetscale.get_database":       {method: http.MethodGet, path: []string{"organizations", "organization", "databases", "database"}},
	"planetscale.create_database":    {method: http.MethodPost, path: []string{"organizations", "organization", "databases"}, body: []string{"name", "kind", "region", "clusterSize", "replicas", "majorVersion"}},
	"planetscale.delete_database":    {method: http.MethodDelete, path: []string{"organizations", "organization", "databases", "database"}},
	"planetscale.list_branches":      {method: http.MethodGet, path: []string{"organizations", "organization", "databases", "database", "branches"}, query: []string{"query", "production", "safeMigrations", "order", "page", "perPage"}},
	"planetscale.get_branch":         {method: http.MethodGet, path: []string{"organizations", "organization", "databases", "database", "branches", "branch"}},
	"planetscale.create_branch":      {method: http.MethodPost, path: []string{"organizations", "organization", "databases", "database", "branches"}, body: []string{"name", "parentBranch", "region", "deletionProtected"}},
	"planetscale.delete_branch":      {method: http.MethodDelete, path: []string{"organizations", "organization", "databases", "database", "branches", "branch"}, query: []string{"deleteDescendants"}},
}

var planetScaleQueryNames = map[string]string{
	"query": "q", "perPage": "per_page",
}

var planetScaleBodyNames = map[string]string{
	"clusterSize": "cluster_size", "majorVersion": "major_version",
	"parentBranch": "parent_branch", "deletionProtected": "deletion_protected",
}

func (e *planetScaleExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential planetScaleCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The PlanetScale Connection credential must be JSON with an apiKey and serviceTokenId.")
	}
	apiKey := strings.TrimSpace(credential.APIKey)
	tokenID := strings.TrimSpace(credential.ServiceTokenID)
	if tokenID == "" {
		tokenID = strings.TrimSpace(credential.Values["serviceTokenId"])
	}
	if tokenID == "" {
		if stored, ok := credential.Metadata["serviceTokenId"].(string); ok {
			tokenID = strings.TrimSpace(stored)
		}
	}
	if apiKey == "" || tokenID == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The PlanetScale Connection credential needs an apiKey and serviceTokenId.")
	}
	secret := tokenID + ":" + apiKey
	route, ok := planetScaleRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	segments := make([]string, 0, len(route.path))
	for _, item := range route.path {
		if strings.HasPrefix(item, "organizations") || item == "databases" || item == "branches" {
			segments = append(segments, item)
			continue
		}
		value, err := providers.ProviderInputString(input, item)
		if err != nil {
			return nil, err
		}
		segments = append(segments, url.PathEscape(value))
	}
	query := url.Values{}
	for _, field := range route.query {
		value, exists := input[field]
		if !exists || value == nil {
			continue
		}
		name := field
		if mapped, ok := planetScaleQueryNames[field]; ok {
			name = mapped
		}
		query.Set(name, providers.ProviderStringValue(value))
	}
	var rawBody string
	headers := map[string]string{
		"accept": "application/json", "authorization": secret, "content-type": "application/json",
	}
	if len(route.body) > 0 {
		body := map[string]any{}
		for _, field := range route.body {
			if value, exists := input[field]; exists && value != nil {
				name := field
				if mapped, ok := planetScaleBodyNames[field]; ok {
					name = mapped
				}
				body[name] = value
			}
		}
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "PlanetScale request body is invalid.")
		}
		rawBody = string(encoded)
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  route.method,
		URL:     providers.ProviderURL(strings.TrimRight(e.baseURL, "/"), "/"+strings.Join(segments, "/"), query),
		Headers: headers,
		RawBody: rawBody,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret, apiKey)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderExtractErrorMessage(raw)
		if message == "" {
			message = "PlanetScale request failed"
		}
		return nil, providers.ProviderRedactAll(providers.ProviderStatusError(status, message), secret, apiKey)
	}
	if route.method == http.MethodDelete {
		return map[string]any{"deleted": true}, nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "PlanetScale returned an invalid JSON response.")
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "PlanetScale returned an invalid JSON response.")
	}
	return record, nil
}
