package knowledge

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

const energyPerformanceCertificatesAPIBaseURL = "https://api.get-energy-performance-data.communities.gov.uk"

type energyPerformanceCertificatesExecutor struct {
	client  *http.Client
	baseURL string
}

func NewEnergyPerformanceCertificatesExecutor() *energyPerformanceCertificatesExecutor {
	return &energyPerformanceCertificatesExecutor{
		client: http.DefaultClient, baseURL: energyPerformanceCertificatesAPIBaseURL,
	}
}

func (e *energyPerformanceCertificatesExecutor) request(ctx context.Context, apiKey, path string, query url.Values) ([]byte, int, error) {
	endpoint := e.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: endpoint,
		Headers: map[string]string{"authorization": "Bearer " + apiKey, "accept": "application/json"},
	})
	if err != nil {
		return nil, status, providers.ProviderRedactError(err, apiKey)
	}

	return raw, status, nil
}

func energyPerformanceCertificatesError(raw []byte, status int, apiKey string) error {
	message := providers.ProviderJSONErrorMessage(raw, "message", "error")
	if message == "" {
		message = strings.TrimSpace(string(raw))
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return providers.ProviderRedactError(&contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: message}, apiKey)
	}

	return providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
}

func energyPerformanceCertificatesRows(payload any) []any {
	if items, ok := payload.([]any); ok {
		return items
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return []any{}
	}
	for _, key := range []string{"rows", "data", "results"} {
		if items, ok := record[key].([]any); ok {
			return items
		}
	}
	return []any{}
}

func energyPerformanceCertificatesSearchQuery(input map[string]any) (url.Values, error) {
	filters := []string{"address", "postcode", "uprn", "councils", "constituencies", "energyRatings", "dateStart"}
	hasFilter := false
	for _, name := range filters {
		value := input[name]
		switch typed := value.(type) {
		case nil:
		case string:
			if strings.TrimSpace(typed) != "" {
				hasFilter = true
			}
		case float64, int:
			hasFilter = true
		case []any:
			if len(typed) > 0 {
				hasFilter = true
			}
		default:
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s has an invalid type.", name)
		}
	}
	if !hasFilter {
		return nil, contract.Errorf(contract.ErrInvalidInput, "search requires at least one search filter.")
	}

	query := url.Values{}
	for name, param := range map[string]string{"address": "address", "postcode": "postcode", "dateStart": "date_start", "dateEnd": "date_end"} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			query.Set(param, value)
		}
	}
	if value := input["uprn"]; value != nil {
		if text := strings.TrimSpace(fmt.Sprint(value)); text != "" {
			query.Set("uprn", text)
		}
	}
	for name, param := range map[string]string{"councils": "council[]", "constituencies": "constituency[]", "energyRatings": "efficiency_rating[]"} {
		items, _, err := providers.ProviderStringList(input, name)
		if err != nil {
			return nil, err
		}
		for _, item := range items {
			query.Add(param, item)
		}
	}
	for name, param := range map[string]string{"pageSize": "page_size", "currentPage": "current_page"} {
		if value, ok, err := providers.ProviderOptionalInt(input, name); err != nil {
			return nil, err
		} else if ok {
			if value < 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
			}
			query.Set(param, providers.JSEncode(providers.ProviderStringValue(float64(value))))
		}
	}

	return query, nil
}

func (e *energyPerformanceCertificatesExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "Energy Performance Certificates", providers.APIKeyHeader("authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input

	searchPaths := map[string]string{
		"energy_performance_certificates.search_domestic_certificates":     "/api/domestic/search",
		"energy_performance_certificates.search_non_domestic_certificates": "/api/non-domestic/search",
		"energy_performance_certificates.search_display_certificates":      "/api/display/search",
	}
	if path, ok := searchPaths[req.ActionID]; ok {
		query, err := energyPerformanceCertificatesSearchQuery(input)
		if err != nil {
			return nil, err
		}
		raw, status, err := e.request(ctx, apiKey, path, query)
		if err != nil {
			return nil, err
		}
		payload, _ := providers.ProviderJSONValue(raw)
		if status == http.StatusNotFound {
			return map[string]any{"rows": []any{}, "pagination": nil, "raw": payload}, nil
		}
		if status < 200 || status >= 300 {
			return nil, energyPerformanceCertificatesError(raw, status, apiKey)
		}
		rows := energyPerformanceCertificatesRows(payload)
		var pagination any
		if record, ok := payload.(map[string]any); ok {
			pagination = record["pagination"]
		}

		return map[string]any{"rows": rows, "pagination": pagination, "raw": payload}, nil
	}
	if req.ActionID == "energy_performance_certificates.get_certificate" {
		query := url.Values{}
		if number := providers.ProviderOptionalString(input, "certificateNumber"); number != "" {
			query.Set("certificate_number", number)
		}
		raw, status, err := e.request(ctx, apiKey, "/api/certificate", query)
		if err != nil {
			return nil, err
		}
		payload, _ := providers.ProviderJSONValue(raw)
		if status < 200 || status >= 300 {
			return nil, energyPerformanceCertificatesError(raw, status, apiKey)
		}
		rows := energyPerformanceCertificatesRows(payload)
		var certificate any
		if len(rows) > 0 {
			certificate = rows[0]
		} else if record, ok := payload.(map[string]any); ok {
			certificate = record
		}

		return map[string]any{"certificate": certificate, "raw": payload}, nil
	}

	return nil, contract.Errorf(contract.ErrActionNotFound, "Unknown Energy Performance Certificates action %q.", req.ActionID)
}

type energyPerformanceCertificatesProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewEnergyPerformanceCertificatesProxy() *energyPerformanceCertificatesProxy {
	return &energyPerformanceCertificatesProxy{
		forward: &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
		baseURL: energyPerformanceCertificatesAPIBaseURL,
	}
}

func (p *energyPerformanceCertificatesProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	_, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "Energy Performance Certificates", providers.APIKeyHeader("authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	forward := *p.forward
	forward.Authorize = nil
	forward.Headers = func(string) map[string]string {
		return map[string]string{"authorization": "Bearer " + apiKey, "accept": "application/json"}
	}
	raw, _ := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	req.Credentials = string(raw)
	response, err := forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	response.Body = []byte(providers.ProviderRedactKey(string(response.Body), apiKey))

	return response, nil
}
