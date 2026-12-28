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

const waiverfileAPIBaseURL = "https://api.waiverfile.com/api/v1"

type WaiverfileRoute struct {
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

var waiverfileRequiredFields = map[string][]string{
	"waiverfile.get_site_details":          nil,
	"waiverfile.get_waiver":                nil,
	"waiverfile.list_upcoming_events":      nil,
	"waiverfile.list_waiver_forms":         nil,
	"waiverfile.list_waivers_by_reference": nil,
	"waiverfile.search_waivers":            nil,
}

var waiverfileRoutes = map[string]WaiverfileRoute{
	"waiverfile.get_site_details": {
		Method: "GET",
		Path:   "/GetSiteDetails",
	},
	"waiverfile.get_waiver": {
		Method: "GET",
		Path:   "/GetWaiver",
		QueryMap: map[string]string{
			"waiverID": "waiverId",
		},
		ExtraRequired: []string{"waiverId"},
	},
	"waiverfile.list_upcoming_events": {
		Method: "GET",
		Path:   "/GetUpcomingEvents",
		QueryMap: map[string]string{
			"endDateUTC":   "endDate",
			"startDateUTC": "startDate",
		},
	},
	"waiverfile.list_waiver_forms": {
		Method: "GET",
		Path:   "/GetActiveWaiverForms",
	},
	"waiverfile.list_waivers_by_reference": {
		Method: "GET",
		Path:   "/GetWaiversByReferenceID",
		QueryMap: map[string]string{
			"refID1":   "referenceId1",
			"refID2":   "referenceId2",
			"refID3":   "referenceId3",
			"refIDAny": "referenceIdAny",
		},
	},
	"waiverfile.search_waivers": {
		Method:        "GET",
		Path:          "/SearchWaivers",
		Query:         []string{"terms"},
		ExtraRequired: []string{"terms"},
	},
}

type WaiverfileExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWaiverfileExecutor() *WaiverfileExecutor {
	return &WaiverfileExecutor{client: http.DefaultClient, baseURL: waiverfileAPIBaseURL}
}

func (e *WaiverfileExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := waiverfileRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "waiverfile", true)
	if err != nil {
		return nil, err
	}

	var credential struct {
		SiteID string `json:"siteId"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The WaiverFile Connection credential must be JSON.")
	}
	credential.SiteID = strings.TrimSpace(credential.SiteID)
	if credential.SiteID == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "WaiverFile credential needs siteId.")
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range waiverfileRequiredFields[req.ActionID] {
		if err := waiverfileRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := waiverfileRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := waiverfilePathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := waiverfilePathValue(input, key)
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
	query.Set("siteID", credential.SiteID)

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
	query.Set("apiKey", secret)

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json"}

	body, err := waiverfileBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderJSONErrorMessage(raw, "message")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "waiverfile"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "waiverfile"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func waiverfileBuildBody(input map[string]any, route WaiverfileRoute, secret string) (any, error) {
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

func waiverfileRequireField(input map[string]any, name string) error {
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

func waiverfilePathValue(input map[string]any, name string) (string, error) {
	if err := waiverfileRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func waiverfileStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
