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

const sentryAPIBaseURL = "https://sentry.io/api/0"

type SentryRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var sentryRequiredFields = map[string][]string{
	"sentry.get_alert":                           []string{"organizationIdOrSlug", "alertId"},
	"sentry.get_issue":                           []string{"organizationIdOrSlug", "issueId"},
	"sentry.get_issue_event":                     []string{"organizationIdOrSlug", "issueId", "eventId"},
	"sentry.get_organization_integration":        []string{"organizationIdOrSlug", "integrationId"},
	"sentry.get_organization_integration_config": []string{"organizationIdOrSlug"},
	"sentry.get_organization_release":            []string{"organizationIdOrSlug", "version"},
	"sentry.get_project":                         []string{"organizationIdOrSlug", "projectIdOrSlug"},
	"sentry.get_release_health_stats":            []string{"organizationIdOrSlug", "version", "fields"},
	"sentry.get_replay":                          []string{"organizationIdOrSlug", "replayId"},
	"sentry.get_sentry_app":                      []string{"sentryAppIdOrSlug"},
	"sentry.list_alerts":                         []string{"organizationIdOrSlug"},
	"sentry.list_issue_events":                   []string{"organizationIdOrSlug", "issueId"},
	"sentry.list_organization_integrations":      []string{"organizationIdOrSlug"},
	"sentry.list_organization_issues":            []string{"organizationIdOrSlug"},
	"sentry.list_organization_projects":          []string{"organizationIdOrSlug"},
	"sentry.list_organization_releases":          []string{"organizationIdOrSlug"},
	"sentry.list_organization_replays":           []string{"organizationIdOrSlug"},
	"sentry.list_organization_sentry_apps":       []string{"organizationIdOrSlug"},
	"sentry.update_issue":                        []string{"organizationIdOrSlug", "issueId"},
}

var sentryRoutes = map[string]SentryRoute{
	"sentry.get_alert": {
		Method: "GET",
		Path:   "/get-alert",
		Query:  []string{"organizationIdOrSlug", "alertId"},
	},
	"sentry.get_issue": {
		Method: "GET",
		Path:   "/organizations/{organizationIdOrSlug}/issues/{issueId}",
		PathMap: map[string]string{
			"issueId":              "issueId",
			"organizationIdOrSlug": "organizationIdOrSlug",
		},
	},
	"sentry.get_issue_event": {
		Method: "GET",
		Path:   "/organizations/{organizationIdOrSlug}/issues/{issueId}/events/{eventId}",
		PathMap: map[string]string{
			"eventId":              "eventId",
			"issueId":              "issueId",
			"organizationIdOrSlug": "organizationIdOrSlug",
		},
	},
	"sentry.get_organization_integration": {
		Method: "GET",
		Path:   "/get-organization-integration",
		Query:  []string{"organizationIdOrSlug", "integrationId"},
	},
	"sentry.get_organization_integration_config": {
		Method: "GET",
		Path:   "/get-organization-integration-config",
		Query:  []string{"organizationIdOrSlug"},
	},
	"sentry.get_organization_release": {
		Method: "GET",
		Path:   "/get-organization-release",
		Query:  []string{"organizationIdOrSlug", "version", "query", "sort"},
	},
	"sentry.get_project": {
		Method: "GET",
		Path:   "/get-project",
		Query:  []string{"organizationIdOrSlug", "projectIdOrSlug"},
	},
	"sentry.get_release_health_stats": {
		Method: "GET",
		Path:   "/get-release-health-stats",
		Query:  []string{"organizationIdOrSlug", "version", "fields", "query"},
	},
	"sentry.get_replay": {
		Method: "GET",
		Path:   "/get-replay",
		Query:  []string{"organizationIdOrSlug", "replayId", "sort", "query", "cursor"},
	},
	"sentry.get_sentry_app": {
		Method: "GET",
		Path:   "/get-sentry-app",
		Query:  []string{"sentryAppIdOrSlug"},
	},
	"sentry.list_alerts": {
		Method: "GET",
		Path:   "/list-alerts",
		Query:  []string{"organizationIdOrSlug", "query"},
	},
	"sentry.list_issue_events": {
		Method: "GET",
		Path:   "/list-issue-events",
		Query:  []string{"organizationIdOrSlug", "issueId", "query"},
	},
	"sentry.list_organization_integrations": {
		Method: "GET",
		Path:   "/list-organization-integrations",
		Query:  []string{"organizationIdOrSlug"},
	},
	"sentry.list_organization_issues": {
		Method: "GET",
		Path:   "/list-organization-issues",
		Query:  []string{"organizationIdOrSlug", "query", "sort", "limit", "cursor"},
	},
	"sentry.list_organization_projects": {
		Method: "GET",
		Path:   "/list-organization-projects",
		Query:  []string{"organizationIdOrSlug", "cursor"},
	},
	"sentry.list_organization_releases": {
		Method: "GET",
		Path:   "/list-organization-releases",
		Query:  []string{"organizationIdOrSlug", "query"},
	},
	"sentry.list_organization_replays": {
		Method: "GET",
		Path:   "/list-organization-replays",
		Query:  []string{"organizationIdOrSlug", "sort", "query", "cursor"},
	},
	"sentry.list_organization_sentry_apps": {
		Method: "GET",
		Path:   "/list-organization-sentry-apps",
		Query:  []string{"organizationIdOrSlug"},
	},
	"sentry.update_issue": {
		Method: "PATCH",
		Path:   "/update-issue",
		Body:   []string{"organizationIdOrSlug", "issueId", "status", "hasSeen", "isPublic", "assignedTo", "isBookmarked", "isSubscribed", "statusDetails"},
	},
}

type SentryExecutor struct {
	client   *http.Client
	baseURL  string
	tokenURL string
}

func NewSentryExecutor() *SentryExecutor {
	return &SentryExecutor{client: http.DefaultClient, baseURL: sentryAPIBaseURL, tokenURL: "https://sentry.io/oauth/token/"}
}

func (e *SentryExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := sentryRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Sentry")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := "https://sentry.io/oauth/token/"
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Sentry", providers.OAuth2TokenExchange{
		URL: tokenEndpoint,
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range sentryRequiredFields[req.ActionID] {
		if err := sentryRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := sentryRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := sentryPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := sentryPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + token}

	body, err := sentryBuildBody(input, route)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Sentry"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Sentry"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Sentry"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func sentryBuildBody(input map[string]any, route SentryRoute) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}
	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func sentryRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func sentryPathValue(input map[string]any, name string) (string, error) {
	if err := sentryRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
