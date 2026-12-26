package knowledge

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const ouraAPIBaseURL = "https://api.ouraring.com"

type OuraRoute struct {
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

var ouraRequiredFields = map[string][]string{
	"oura.get_daily_activity":            []string{"documentId"},
	"oura.get_daily_cardiovascular_age":  []string{"documentId"},
	"oura.get_daily_readiness":           []string{"documentId"},
	"oura.get_daily_resilience":          []string{"documentId"},
	"oura.get_daily_sleep":               []string{"documentId"},
	"oura.get_daily_spo2":                []string{"documentId"},
	"oura.get_daily_stress":              []string{"documentId"},
	"oura.get_enhanced_tag":              []string{"documentId"},
	"oura.get_personal_info":             nil,
	"oura.get_rest_mode_period":          []string{"documentId"},
	"oura.get_ring_configuration":        []string{"documentId"},
	"oura.get_session":                   []string{"documentId"},
	"oura.get_sleep":                     []string{"documentId"},
	"oura.get_sleep_time":                []string{"documentId"},
	"oura.get_tag":                       []string{"documentId"},
	"oura.get_vo2_max":                   []string{"documentId"},
	"oura.get_workout":                   []string{"documentId"},
	"oura.list_daily_activity":           nil,
	"oura.list_daily_cardiovascular_age": nil,
	"oura.list_daily_readiness":          nil,
	"oura.list_daily_resilience":         nil,
	"oura.list_daily_sleep":              nil,
	"oura.list_daily_spo2":               nil,
	"oura.list_daily_stress":             nil,
	"oura.list_enhanced_tag":             nil,
	"oura.list_heartrate":                nil,
	"oura.list_rest_mode_period":         nil,
	"oura.list_ring_battery_level":       nil,
	"oura.list_ring_configuration":       nil,
	"oura.list_session":                  nil,
	"oura.list_sleep":                    nil,
	"oura.list_sleep_time":               nil,
	"oura.list_tag":                      nil,
	"oura.list_vo2_max":                  nil,
	"oura.list_workout":                  nil,
}

var ouraRoutes = map[string]OuraRoute{
	"oura.get_daily_activity": {
		Method: "GET",
		Path:   "/v2/usercollection/daily_activity/{documentId}",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
	},
	"oura.get_daily_cardiovascular_age": {
		Method: "GET",
		Path:   "/v2/usercollection/daily_cardiovascular_age/{documentId}",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
	},
	"oura.get_daily_readiness": {
		Method: "GET",
		Path:   "/v2/usercollection/daily_readiness/{documentId}",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
	},
	"oura.get_daily_resilience": {
		Method: "GET",
		Path:   "/v2/usercollection/daily_resilience/{documentId}",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
	},
	"oura.get_daily_sleep": {
		Method: "GET",
		Path:   "/v2/usercollection/daily_sleep/{documentId}",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
	},
	"oura.get_daily_spo2": {
		Method: "GET",
		Path:   "/v2/usercollection/daily_spo2/{documentId}",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
	},
	"oura.get_daily_stress": {
		Method: "GET",
		Path:   "/v2/usercollection/daily_stress/{documentId}",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
	},
	"oura.get_enhanced_tag": {
		Method: "GET",
		Path:   "/v2/usercollection/enhanced_tag/{documentId}",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
	},
	"oura.get_personal_info": {
		Method: "GET",
		Path:   "/v2/usercollection/personal_info",
	},
	"oura.get_rest_mode_period": {
		Method: "GET",
		Path:   "/v2/usercollection/rest_mode_period/{documentId}",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
	},
	"oura.get_ring_configuration": {
		Method: "GET",
		Path:   "/v2/usercollection/ring_configuration/{documentId}",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
	},
	"oura.get_session": {
		Method: "GET",
		Path:   "/v2/usercollection/session/{documentId}",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
	},
	"oura.get_sleep": {
		Method: "GET",
		Path:   "/v2/usercollection/sleep/{documentId}",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
	},
	"oura.get_sleep_time": {
		Method: "GET",
		Path:   "/v2/usercollection/sleep_time/{documentId}",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
	},
	"oura.get_tag": {
		Method: "GET",
		Path:   "/v2/usercollection/tag/{documentId}",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
	},
	"oura.get_vo2_max": {
		Method: "GET",
		Path:   "/v2/usercollection/vO2_max/{documentId}",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
	},
	"oura.get_workout": {
		Method: "GET",
		Path:   "/v2/usercollection/workout/{documentId}",
		PathMap: map[string]string{
			"{documentId}": "documentId",
		},
	},
	"oura.list_daily_activity": {
		Method: "GET",
		Path:   "/v2/usercollection/daily_activity",
		Query:  []string{"next_token", "fields", "start_date", "end_date"},
	},
	"oura.list_daily_cardiovascular_age": {
		Method: "GET",
		Path:   "/v2/usercollection/daily_cardiovascular_age",
		Query:  []string{"next_token", "fields", "start_date", "end_date"},
	},
	"oura.list_daily_readiness": {
		Method: "GET",
		Path:   "/v2/usercollection/daily_readiness",
		Query:  []string{"next_token", "fields", "start_date", "end_date"},
	},
	"oura.list_daily_resilience": {
		Method: "GET",
		Path:   "/v2/usercollection/daily_resilience",
		Query:  []string{"next_token", "fields", "start_date", "end_date"},
	},
	"oura.list_daily_sleep": {
		Method: "GET",
		Path:   "/v2/usercollection/daily_sleep",
		Query:  []string{"next_token", "fields", "start_date", "end_date"},
	},
	"oura.list_daily_spo2": {
		Method: "GET",
		Path:   "/v2/usercollection/daily_spo2",
		Query:  []string{"next_token", "fields", "start_date", "end_date"},
	},
	"oura.list_daily_stress": {
		Method: "GET",
		Path:   "/v2/usercollection/daily_stress",
		Query:  []string{"next_token", "fields", "start_date", "end_date"},
	},
	"oura.list_enhanced_tag": {
		Method: "GET",
		Path:   "/v2/usercollection/enhanced_tag",
		Query:  []string{"next_token", "fields", "start_date", "end_date"},
	},
	"oura.list_heartrate": {
		Method: "GET",
		Path:   "/v2/usercollection/heartrate",
		Query:  []string{"next_token", "fields", "start_datetime", "end_datetime", "latest"},
	},
	"oura.list_rest_mode_period": {
		Method: "GET",
		Path:   "/v2/usercollection/rest_mode_period",
		Query:  []string{"next_token", "fields", "start_date", "end_date"},
	},
	"oura.list_ring_battery_level": {
		Method: "GET",
		Path:   "/v2/usercollection/ring_battery_level",
		Query:  []string{"next_token", "fields", "start_datetime", "end_datetime", "latest"},
	},
	"oura.list_ring_configuration": {
		Method: "GET",
		Path:   "/v2/usercollection/ring_configuration",
		Query:  []string{"next_token", "fields"},
	},
	"oura.list_session": {
		Method: "GET",
		Path:   "/v2/usercollection/session",
		Query:  []string{"next_token", "fields", "start_date", "end_date"},
	},
	"oura.list_sleep": {
		Method: "GET",
		Path:   "/v2/usercollection/sleep",
		Query:  []string{"next_token", "fields", "start_date", "end_date"},
	},
	"oura.list_sleep_time": {
		Method: "GET",
		Path:   "/v2/usercollection/sleep_time",
		Query:  []string{"next_token", "fields", "start_date", "end_date"},
	},
	"oura.list_tag": {
		Method: "GET",
		Path:   "/v2/usercollection/tag",
		Query:  []string{"next_token", "fields", "start_date", "end_date"},
	},
	"oura.list_vo2_max": {
		Method: "GET",
		Path:   "/v2/usercollection/vO2_max",
		Query:  []string{"next_token", "fields", "start_date", "end_date"},
	},
	"oura.list_workout": {
		Method: "GET",
		Path:   "/v2/usercollection/workout",
		Query:  []string{"next_token", "fields", "start_date", "end_date"},
	},
}

type OuraExecutor struct {
	client   *http.Client
	baseURL  string
	tokenURL string
}

func NewOuraExecutor() *OuraExecutor {
	return &OuraExecutor{client: http.DefaultClient, baseURL: ouraAPIBaseURL, tokenURL: "https://api.ouraring.com/oauth/token"}
}

func (e *OuraExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := ouraRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Oura")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := "https://api.ouraring.com/oauth/token"
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Oura", providers.OAuth2TokenExchange{
		URL:        tokenEndpoint,
		AuthMethod: "form",
		GrantType:  "authorization_code",
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range ouraRequiredFields[req.ActionID] {
		if err := ouraRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := ouraRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := ouraPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := ouraPathValue(input, key)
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

	body, err := ouraBuildBody(input, route)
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
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Oura"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Oura"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Oura"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func ouraBuildBody(input map[string]any, route OuraRoute) (any, error) {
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

func ouraRequireField(input map[string]any, name string) error {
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

func ouraPathValue(input map[string]any, name string) (string, error) {
	if err := ouraRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
