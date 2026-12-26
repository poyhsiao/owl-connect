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

const yuanfenjuAPIBaseURL = "https://api.yuanfenju.com/index.php/v1"

type YuanfenjuRoute struct {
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

var yuanfenjuRequiredFields = map[string][]string{
	"yuanfenju.analyze_bazi_compatibility": []string{"firstPerson", "secondPerson"},
	"yuanfenju.convert_calendar":           []string{"direction", "year", "month", "day"},
	"yuanfenju.find_auspicious_dates":      []string{"activityId"},
	"yuanfenju.get_account":                nil,
	"yuanfenju.get_almanac":                []string{"date"},
	"yuanfenju.get_annual_usage":           nil,
	"yuanfenju.get_bazi_chart":             []string{"name", "sex", "year", "month", "day", "hour"},
	"yuanfenju.get_natal_chart":            []string{"year", "month", "day", "hour", "sex"},
	"yuanfenju.get_solar_terms":            []string{"year", "month", "day"},
	"yuanfenju.get_ziwei_chart":            []string{"name", "sex", "year", "month", "day", "hour"},
	"yuanfenju.interpret_bazi":             []string{"name", "sex", "year", "month", "day", "hour"},
	"yuanfenju.interpret_tarot":            []string{"spreadId", "topicId"},
}

var yuanfenjuRoutes = map[string]YuanfenjuRoute{
	"yuanfenju.analyze_bazi_compatibility": {
		Method: "POST",
		Path:   "/Bazi/hepan",
		Body:   []string{"firstPerson", "secondPerson", "scenario", "scoringMode", "language"},
	},
	"yuanfenju.convert_calendar": {
		Method: "POST",
		Path:   "/Gongju/solarlunartrans",
		Body:   []string{"year", "month", "day"},
		BodyMap: map[string]string{
			"hours":  "hour",
			"minute": "minute",
			"second": "second",
		},
	},
	"yuanfenju.find_auspicious_dates": {
		Method: "POST",
		Path:   "/Gongju/zeshi",
		BodyMap: map[string]string{
			"incident": "activityId",
			"lang":     "language",
		},
	},
	"yuanfenju.get_account": {
		Method: "POST",
		Path:   "/Free/querymerchant",
	},
	"yuanfenju.get_almanac": {
		Method: "POST",
		Path:   "/Gongju/laohuangli",
		BodyMap: map[string]string{
			"lang":             "language",
			"title_laohuangli": "date",
		},
	},
	"yuanfenju.get_annual_usage": {
		Method: "POST",
		Path:   "/Free/querytimes",
	},
	"yuanfenju.get_bazi_chart": {
		Method: "POST",
		Path:   "/Bazi/pan",
		Body:   []string{"name", "sex", "calendarType", "year", "month", "day", "hour", "minute", "sect", "trueSolarTime", "province", "city", "longitude", "latitude", "timezone", "language"},
	},
	"yuanfenju.get_natal_chart": {
		Method: "POST",
		Path:   "/Astrology/natal",
		Body:   []string{"year", "month", "day", "hour", "minute", "sex", "longitude", "latitude", "timezone", "houseSystem", "additionalObjects", "orbModel", "customOrbs", "language"},
	},
	"yuanfenju.get_solar_terms": {
		Method: "POST",
		Path:   "/Gongju/jieqi",
		Body:   []string{"year", "month", "day"},
		BodyMap: map[string]string{
			"jieqi": "includeAllTerms",
		},
	},
	"yuanfenju.get_ziwei_chart": {
		Method: "POST",
		Path:   "/Bazi/zwpan",
		Body:   []string{"name", "sex", "calendarType", "year", "month", "day", "hour", "minute", "sect", "trueSolarTime", "province", "city", "longitude", "latitude", "timezone", "language"},
	},
	"yuanfenju.interpret_bazi": {
		Method: "POST",
		Path:   "/Bazi/cesuan",
		Body:   []string{"name", "sex", "calendarType", "year", "month", "day", "hour", "minute", "sect", "trueSolarTime", "province", "city", "longitude", "latitude", "timezone", "language", "adjustInterpretations"},
	},
	"yuanfenju.interpret_tarot": {
		Method: "POST",
		Path:   "/Zhanbu/taluojiedu",
		BodyMap: map[string]string{
			"lang":      "language",
			"spread_id": "spreadId",
			"topic_id":  "topicId",
		},
	},
}

type YuanfenjuExecutor struct {
	client  *http.Client
	baseURL string
}

func NewYuanfenjuExecutor() *YuanfenjuExecutor {
	return &YuanfenjuExecutor{client: http.DefaultClient, baseURL: yuanfenjuAPIBaseURL}
}

func (e *YuanfenjuExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := yuanfenjuRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "yuanfenju", true)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range yuanfenjuRequiredFields[req.ActionID] {
		if err := yuanfenjuRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := yuanfenjuRequireField(input, field); err != nil {
			return nil, err
		}
	}

	if req.ActionID == "yuanfenju.convert_calendar" && input["direction"] != "solar_to_lunar" && input["direction"] != "lunar_to_solar" {
		return nil, contract.Errorf(contract.ErrInvalidInput, "direction must be solar_to_lunar or lunar_to_solar.")
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := yuanfenjuPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := yuanfenjuPathValue(input, key)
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
	query.Set("api_key", secret)

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json"}

	body, err := yuanfenjuBuildBody(input, route, secret)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderJSONErrorMessage(raw, "errmsg", "message")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "yuanfenju"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "yuanfenju"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func yuanfenjuBuildBody(input map[string]any, route YuanfenjuRoute, secret string) (any, error) {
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

func yuanfenjuRequireField(input map[string]any, name string) error {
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

func yuanfenjuPathValue(input map[string]any, name string) (string, error) {
	if err := yuanfenjuRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func yuanfenjuStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
