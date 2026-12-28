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

const surveymonkeyAPIBaseURL = "https://api.surveymonkey.com"

type SurveyMonkeyRoute struct {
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

var surveymonkeyRequiredFields = map[string][]string{
	"survey_monkey.create_contact":               nil,
	"survey_monkey.create_contact_list":          nil,
	"survey_monkey.create_survey":                []string{"title"},
	"survey_monkey.create_weblink_collector":     []string{"surveyId"},
	"survey_monkey.get_current_user":             nil,
	"survey_monkey.get_survey_details":           nil,
	"survey_monkey.get_survey_response_details":  nil,
	"survey_monkey.get_survey_rollups":           []string{"surveyId"},
	"survey_monkey.list_collectors":              []string{"surveyId"},
	"survey_monkey.list_contact_lists":           nil,
	"survey_monkey.list_contacts":                nil,
	"survey_monkey.list_survey_response_details": []string{"surveyId"},
	"survey_monkey.list_survey_responses":        []string{"surveyId"},
	"survey_monkey.list_surveys":                 nil,
}

var surveymonkeyRoutes = map[string]SurveyMonkeyRoute{
	"survey_monkey.create_contact": {
		Method: "POST",
		Path:   "/v3/contacts",
	},
	"survey_monkey.create_contact_list": {
		Method: "POST",
		Path:   "/v3/contact_lists",
	},
	"survey_monkey.create_survey": {
		Method: "POST",
		Path:   "/v3/surveys",
	},
	"survey_monkey.create_weblink_collector": {
		Method: "POST",
		Path:   "/v3/surveys/{surveyId}/collectors",
		PathMap: map[string]string{
			"{surveyId}": "surveyId",
		},
	},
	"survey_monkey.get_current_user": {
		Method: "GET",
		Path:   "/get-current-user",
	},
	"survey_monkey.get_survey_details": {
		Method: "GET",
		Path:   "/v3/surveys/{surveyId}/details",
		PathMap: map[string]string{
			"{surveyId}": "surveyId",
		},
	},
	"survey_monkey.get_survey_response_details": {
		Method: "GET",
		Path:   "/v3/surveys/{surveyId}/responses/{responseId}/details",
		PathMap: map[string]string{
			"{responseId}": "responseId",
			"{surveyId}":   "surveyId",
		},
	},
	"survey_monkey.get_survey_rollups": {
		Method: "GET",
		Path:   "/v3/surveys/{surveyId}/rollups",
		PathMap: map[string]string{
			"{surveyId}": "surveyId",
		},
	},
	"survey_monkey.list_collectors": {
		Method: "GET",
		Path:   "/v3/surveys/{surveyId}/collectors",
		PathMap: map[string]string{
			"{surveyId}": "surveyId",
		},
	},
	"survey_monkey.list_contact_lists": {
		Method: "GET",
		Path:   "/v3/contact_lists",
	},
	"survey_monkey.list_contacts": {
		Method: "GET",
		Path:   "/v3/contacts",
	},
	"survey_monkey.list_survey_response_details": {
		Method: "GET",
		Path:   "/list-survey-response-details",
		Query:  []string{"surveyId", "page"},
	},
	"survey_monkey.list_survey_responses": {
		Method: "GET",
		Path:   "/list-survey-responses",
		Query:  []string{"surveyId", "page"},
	},
	"survey_monkey.list_surveys": {
		Method: "GET",
		Path:   "/v3/surveys",
	},
}

type SurveyMonkeyExecutor struct {
	client   *http.Client
	baseURL  string
	tokenURL string
}

func NewSurveyMonkeyExecutor() *SurveyMonkeyExecutor {
	return &SurveyMonkeyExecutor{client: http.DefaultClient, baseURL: surveymonkeyAPIBaseURL, tokenURL: "https://api.surveymonkey.com/oauth/token"}
}

func (e *SurveyMonkeyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := surveymonkeyRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "SurveyMonkey")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := "https://api.surveymonkey.com/oauth/token"
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "SurveyMonkey", providers.OAuth2TokenExchange{
		URL: tokenEndpoint,
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range surveymonkeyRequiredFields[req.ActionID] {
		if err := surveymonkeyRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := surveymonkeyRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := surveymonkeyPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := surveymonkeyPathValue(input, key)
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

	body, err := surveymonkeyBuildBody(input, route)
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
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "SurveyMonkey"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "SurveyMonkey"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "SurveyMonkey"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func surveymonkeyBuildBody(input map[string]any, route SurveyMonkeyRoute) (any, error) {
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

func surveymonkeyRequireField(input map[string]any, name string) error {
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

func surveymonkeyPathValue(input map[string]any, name string) (string, error) {
	if err := surveymonkeyRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
