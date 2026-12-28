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

const workdayAPIBaseURL = "https://api.workday.com"

type WorkdayRoute struct {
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

var workdayRequiredFields = map[string][]string{
	"workday.get_current_user":  nil,
	"workday.get_job":           []string{"jobId"},
	"workday.get_job_posting":   []string{"jobPostingId"},
	"workday.get_worker":        []string{"workerId"},
	"workday.list_job_postings": nil,
	"workday.list_jobs":         nil,
	"workday.list_workers":      nil,
}

var workdayRoutes = map[string]WorkdayRoute{
	"workday.get_current_user": {
		Method: "GET",
		Path:   "/workers/me",
	},
	"workday.get_job": {
		Method: "GET",
		Path:   "/jobs/{jobId}",
		PathMap: map[string]string{
			"{jobId}": "jobId",
		},
		ExtraRequired: []string{"jobId"},
	},
	"workday.get_job_posting": {
		Method: "GET",
		Path:   "/jobPostings/{jobPostingId}",
		PathMap: map[string]string{
			"{jobPostingId}": "jobPostingId",
		},
		ExtraRequired: []string{"jobPostingId"},
	},
	"workday.get_worker": {
		Method: "GET",
		Path:   "/workers/{workerId}",
		PathMap: map[string]string{
			"{workerId}": "workerId",
		},
		ExtraRequired: []string{"workerId"},
	},
	"workday.list_job_postings": {
		Method: "GET",
		Path:   "/jobPostings",
		Query:  []string{"limit", "offset", "jobSite", "category", "jobPosting", "jobRequisition"},
	},
	"workday.list_jobs": {
		Method: "GET",
		Path:   "/jobs",
		Query:  []string{"limit", "offset"},
	},
	"workday.list_workers": {
		Method: "GET",
		Path:   "/workers",
		Query:  []string{"limit", "offset", "search", "includeTerminatedWorkers"},
	},
}

type WorkdayExecutor struct {
	client   *http.Client
	baseURL  string
	tokenURL string
}

func NewWorkdayExecutor() *WorkdayExecutor {
	return &WorkdayExecutor{client: http.DefaultClient, baseURL: workdayAPIBaseURL, tokenURL: "https://api.workday.com/oauth2/token"}
}

func (e *WorkdayExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := workdayRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Workday")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := "https://api.workday.com/oauth2/token"
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Workday", providers.OAuth2TokenExchange{
		URL:        tokenEndpoint,
		AuthMethod: "form",
		GrantType:  "client_credentials",
	}, credential)
	if err != nil {
		return nil, err
	}

	oauthValues := map[string]string{}
	for k, v := range credential.Extra {
		if text, ok := v.(string); ok {
			oauthValues[k] = text
		}
	}
	for _, key := range []string{"values", "metadata"} {
		if nested, ok := credential.Extra[key].(map[string]any); ok {
			for k, v := range nested {
				if text, ok := v.(string); ok {
					oauthValues[k] = text
				}
			}
		}
	}
	workdayBase, workdayTenant := workdayBaseURL(oauthValues, e.baseURL)

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range workdayRequiredFields[req.ActionID] {
		if err := workdayRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := workdayRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := workdayPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := workdayPathValue(input, key)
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
	target := strings.TrimRight(workdayBase+"/ccx/api/v1/"+providers.JSEncode(workdayTenant), "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + token}

	body, err := workdayBuildBody(input, route)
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
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Workday"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Workday"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Workday"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func workdayBuildBody(input map[string]any, route WorkdayRoute) (any, error) {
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

func workdayRequireField(input map[string]any, name string) error {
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

func workdayPathValue(input map[string]any, name string) (string, error) {
	if err := workdayRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func workdayBaseURL(values map[string]string, fallback string) (string, string) {
	base := strings.TrimSpace(values["baseUrl"])
	if base == "" {
		base = fallback
	}
	tenant := strings.TrimSpace(values["tenant"])
	return strings.TrimRight(base, "/"), tenant
}
