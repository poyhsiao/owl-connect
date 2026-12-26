package security

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	ipdataCoDefaultBaseURL    = "https://api.ipdata.co"
	ipdataCoDefaultEuBaseURL  = "https://eu-api.ipdata.co"
)

var ipdataCoScalarFields = map[string]string{
	"get_ip": "ip", "get_is_eu": "is_eu", "get_city": "city", "get_region": "region",
	"get_region_code": "region_code", "get_country_name": "country_name",
	"get_country_code": "country_code", "get_continent_name": "continent_name",
	"get_continent_code": "continent_code", "get_latitude": "latitude", "get_longitude": "longitude",
	"get_postal": "postal", "get_calling_code": "calling_code", "get_flag": "flag",
	"get_emoji_flag": "emoji_flag", "get_emoji_unicode": "emoji_unicode", "get_count": "count",
}

var ipdataCoObjectFields = map[string]string{
	"get_company_by_ip": "company", "get_threat_by_ip": "threat",
	"get_carrier_by_ip": "carrier", "get_currency_by_ip": "currency",
	"get_time_zone_by_ip": "time_zone", "get_languages_by_ip": "languages",
}

type ipdataCoExecutor struct {
	client    *http.Client
	baseURL   string
	euBaseURL string
}

func NewIPDataCoExecutor() *ipdataCoExecutor {
	return &ipdataCoExecutor{
		client:    http.DefaultClient,
		baseURL:   ipdataCoDefaultBaseURL,
		euBaseURL: ipdataCoDefaultEuBaseURL,
	}
}

func (e *ipdataCoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "ipdata.co", providers.APIKeyQuery("api-key"))
	if err != nil {
		return nil, err
	}

	action := strings.TrimPrefix(req.ActionID, "ipdata_co.")
	objectField, objectOK := ipdataCoObjectFields[action]
	scalarField, scalarOK := ipdataCoScalarFields[action]
	base, method, path := e.baseURL, http.MethodGet, "/v1/"
	var body any
	switch {
	case action == "lookup_current_ip" || action == "lookup_ip" || action == "lookup_current_ip_eu" || action == "lookup_ip_eu":
		if strings.HasSuffix(action, "_eu") {
			base = e.euBaseURL
		}
		if action == "lookup_ip" || action == "lookup_ip_eu" {
			ip, err := providers.ProviderInputString(req.Input, "ip")
			if err != nil {
				return nil, err
			}
			path += providers.JSEncode(ip) + "/"
		}
	case action == "bulk_lookup":
		ips, err := ipdataCoStringArray(req.Input, "ips")
		if err != nil {
			return nil, err
		}
		path, method, body = "/v1/bulk", http.MethodPost, ips
	case action == "lookup_basic_asn_by_ip":
		if _, err := providers.ProviderInputString(req.Input, "ip"); err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, base, method, path+providers.JSEncode(providers.ProviderOptionalString(req.Input, "ip"))+"/", nil, auth.QueryName, apiKey)
		if err != nil {
			return nil, err
		}
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ipdata lookup did not include ASN data.")
		}
		asn, ok := record["asn"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ipdata lookup did not include ASN data.")
		}
		return asn, nil
	case action == "lookup_advanced_asn":
		asn, ok, err := providers.ProviderOptionalInt(req.Input, "asn")
		if err != nil || !ok || asn <= 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "asn must be a positive integer.")
		}
		path += "AS" + strconv.Itoa(asn) + "/"
	case objectOK:
		path = "/" + objectField
		if ip := providers.ProviderOptionalString(req.Input, "ip"); ip != "" {
			path = "/" + providers.JSEncode(ip) + path
		}
	case scalarOK:
		path = "/" + scalarField
		if ip := providers.ProviderOptionalString(req.Input, "ip"); ip != "" {
			path = "/" + providers.JSEncode(ip) + path
		}
		payload, err := e.call(ctx, base, method, path, nil, auth.QueryName, apiKey)
		if err != nil {
			return nil, err
		}
		value := payload
		if record, ok := payload.(map[string]any); ok {
			if fieldValue, exists := record[scalarField]; exists {
				value = fieldValue
			}
		}
		switch scalarField {
		case "is_eu":
			switch typed := value.(type) {
			case bool:
				return map[string]any{scalarField: typed}, nil
			case string:
				if typed == "true" || typed == "false" {
					return map[string]any{scalarField: typed == "true"}, nil
				}
			}
		case "latitude", "longitude", "count":
			switch typed := value.(type) {
			case float64:
				return map[string]any{scalarField: typed}, nil
			case string:
				if parsed, err := strconv.ParseFloat(typed, 64); err == nil {
					return map[string]any{scalarField: parsed}, nil
				}
			}
		default:
			switch typed := value.(type) {
			case string:
				return map[string]any{scalarField: typed}, nil
			case float64:
				return map[string]any{scalarField: providers.ProviderStringValue(typed)}, nil
			case bool:
				return map[string]any{scalarField: providers.ProviderStringValue(typed)}, nil
			}
		}
		return nil, contract.Errorf(contract.ErrProviderRequest, "ipdata scalar field did not return a valid %s value.", scalarField)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	return e.call(ctx, base, method, path, body, auth.QueryName, apiKey)
}

func (e *ipdataCoExecutor) call(ctx context.Context, base, method, path string, body any, queryKey, apiKey string) (any, error) {
	requestURL := strings.TrimRight(base, "/") + path + "?" + queryKey + "=" + providers.JSEncode(apiKey)
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: method, URL: requestURL, Body: body})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := ""
		if object, ok := payload.(map[string]any); ok {
			for _, key := range []string{"message", "error", "detail"} {
				if value := providers.ProviderStringOrEmpty(object[key]); value != "" {
					message = value
					break
				}
			}
		}
		if message == "" {
			if text, ok := payload.(string); ok {
				message = text
			}
		}
		if message == "" {
			message = http.StatusText(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	return payload, nil
}

func ipdataCoStringArray(input map[string]any, name string) ([]string, error) {
	items, ok := input[name].([]any)
	if !ok || len(items) == 0 || len(items) > 100 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of 1 to 100 IP addresses.", name)
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must contain non-empty strings.", name)
		}
		values = append(values, strings.TrimSpace(text))
	}
	return values, nil
}
