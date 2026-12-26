package security

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const whoisfreaksDefaultBaseURL = "https://api.whoisfreaks.com"

type whoisfreaksExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWhoisfreaksExecutor() *whoisfreaksExecutor {
	return &whoisfreaksExecutor{client: http.DefaultClient, baseURL: whoisfreaksDefaultBaseURL}
}

func (e *whoisfreaksExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	return providers.ExecuteREST(ctx, e.client, providers.RESTSpec{
		Label:   "WhoisFreaks",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyQuery("apiKey"),
		ExtraQuery: func(_ string, input map[string]any) map[string]string {
			query := map[string]string{"format": "json"}
			if sug, ok, err := providers.OptionalBool(input, "sug"); err == nil && ok {
				query["sug"] = providers.ProviderQueryString(sug)
			}
			return query
		},
		Routes: map[string]providers.RESTRoute{
			"whoisfreaks.check_domain_availability": {
				Method: http.MethodGet,
				Path:   "/v1.0/domain/availability",
				Query:  []string{"domain", "count"},
			},
			"whoisfreaks.get_domain_whois": {
				Method: http.MethodGet,
				Path:   "/v2.0/whois/live",
				Query:  []string{"domainName"},
			},
			"whoisfreaks.list_subdomains": {
				Method: http.MethodGet,
				Path:   "/v1.0/subdomains",
				Query:  []string{"domain", "page", "status", "after", "before"},
			},
			"whoisfreaks.get_ip_whois": {
				Method: http.MethodGet,
				Path:   "/v1.0/ip-whois",
				Query:  []string{"ip"},
			},
			"whoisfreaks.get_asn_whois": {
				Method: http.MethodGet,
				Path:   "/v2.0/asn-whois",
				Query:  []string{"asn"},
			},
		},
		Message:   func(payload any, _ int) string { return providers.ProviderRESTPayloadMessage(payload) },
		Transform: whoisfreaksTransform,
	}, req)
}

func whoisfreaksNumber(value any, fallback float64) float64 {
	if number, ok, err := providers.ProviderOptionalNumber(map[string]any{"v": value}, "v"); err == nil && ok {
		return number
	}
	return fallback
}

func whoisfreaksTransform(action string, payload any, _ http.Header, input map[string]any) (any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "WhoisFreaks returned an invalid payload.")
	}
	switch action {
	case "whoisfreaks.check_domain_availability":
		availability, ok := record["domain_available_response"].([]any)
		if !ok {
			availability = []any{}
		}
		return map[string]any{"availability": availability}, nil
	case "whoisfreaks.get_domain_whois":
		return map[string]any{"whois": record}, nil
	case "whoisfreaks.list_subdomains":
		subdomains, ok := record["subdomains"].([]any)
		if !ok {
			subdomains = []any{}
		}
		domain := providers.ProviderOptionalString(record, "domain")
		if domain == "" {
			domain = providers.ProviderOptionalString(input, "domain")
		}
		return map[string]any{
			"domain":     domain,
			"subdomains": subdomains,
			"pagination": map[string]any{
				"currentPage":  whoisfreaksNumber(whoisfreaksFirstPresent(record, "current_page", "currentPage"), 1),
				"totalPages":   whoisfreaksNumber(whoisfreaksFirstPresent(record, "total_pages", "totalPages"), 1),
				"totalRecords": whoisfreaksNumber(whoisfreaksFirstPresent(record, "total_records", "totalRecords"), 0),
			},
		}, nil
	case "whoisfreaks.get_ip_whois":
		return map[string]any{"ipWhois": record}, nil
	default:
		return map[string]any{"asnWhois": record}, nil
	}
}

func whoisfreaksFirstPresent(record map[string]any, keys ...string) any {
	for _, key := range keys {
		if value, ok := record[key]; ok && value != nil {
			return value
		}
	}
	return nil
}
