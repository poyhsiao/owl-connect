package marketing

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	crustdataDefaultBaseURL = "https://api.crustdata.com"
	crustdataAPIVersion     = "2025-11-01"
)

type crustdataExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCrustdataExecutor() *crustdataExecutor {
	return &crustdataExecutor{client: http.DefaultClient, baseURL: crustdataDefaultBaseURL}
}

func (e *crustdataExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var path string
	var body map[string]any
	switch req.ActionID {
	case "crustdata.identify_companies", "crustdata.enrich_companies":
		path = "/company/identify"
		if req.ActionID == "crustdata.enrich_companies" {
			path = "/company/enrich"
		}
		identifierKeys := []string{"domains", "professionalNetworkProfileUrls", "names", "crustdataCompanyIds"}
		count := 0
		for _, key := range identifierKeys {
			if req.Input[key] != nil {
				count++
			}
		}
		if count != 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "exactly one identifier array must be provided")
		}
		body = crustdataIdentifierBody(req.Input)
	case "crustdata.search_companies":
		path = "/company/search"
		body = map[string]any{}
		if filters, ok := req.Input["filters"].(map[string]any); ok {
			body["filters"] = filters
		}
		if value, ok := req.Input["fields"].([]any); ok {
			body["fields"] = value
		}
		if value, ok := req.Input["sorts"].([]any); ok {
			body["sorts"] = value
		}
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			body["limit"] = value
		}
		if cursor, ok := req.Input["cursor"].(string); ok && cursor != "" {
			body["cursor"] = cursor
		}
	case "crustdata.autocomplete_companies":
		path = "/company/search/autocomplete"
		field, err := providers.ProviderInputString(req.Input, "field")
		if err != nil {
			return nil, err
		}
		query, ok := req.Input["query"].(string)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "query must be a string")
		}
		body = map[string]any{"field": field, "query": query}
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			body["limit"] = value
		}
		if filters, ok := req.Input["filters"].(map[string]any); ok {
			body["filters"] = filters
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Crustdata", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    strings.TrimRight(e.baseURL, "/") + path,
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
			"X-API-Version": crustdataAPIVersion,
		},
		Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderStatusError(http.StatusBadGateway, "crustdata request failed")
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(crustdataErrorMessage(payload, status), secret))
	}

	switch req.ActionID {
	case "crustdata.identify_companies", "crustdata.enrich_companies":
		items, ok := payload.([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "crustdata response must be an array")
		}
		results := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, providers.ProviderStatusError(http.StatusBadGateway, "crustdata result must be an object")
			}
			matches, ok := record["matches"].([]any)
			if !ok {
				return nil, providers.ProviderStatusError(http.StatusBadGateway, "crustdata matches must be an array")
			}
			normalized := make([]any, 0, len(matches))
			for _, match := range matches {
				entry, ok := match.(map[string]any)
				if !ok {
					return nil, providers.ProviderStatusError(http.StatusBadGateway, "crustdata match must be an object")
				}
				score, ok := entry["confidence_score"].(float64)
				if !ok {
					return nil, providers.ProviderStatusError(http.StatusBadGateway, "confidence_score must be a number")
				}
				company, ok := entry["company_data"].(map[string]any)
				if !ok {
					return nil, providers.ProviderStatusError(http.StatusBadGateway, "company_data must be an object")
				}
				normalized = append(normalized, map[string]any{"confidenceScore": score, "companyData": company})
			}
			matchedOn := providers.ProviderStringValue(record["matched_on"])
			if matchedOn == "" {
				return nil, providers.ProviderStatusError(http.StatusBadGateway, "matched_on must be a string-compatible value")
			}
			matchType, ok := record["match_type"].(string)
			if !ok || matchType == "" {
				return nil, providers.ProviderStatusError(http.StatusBadGateway, "match_type must be a string")
			}
			results = append(results, map[string]any{"matchedOn": matchedOn, "matchType": matchType, "matches": normalized})
		}
		return map[string]any{"results": results}, nil
	case "crustdata.search_companies":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "crustdata search response must be an object")
		}
		companies, ok := record["companies"].([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "crustdata companies must be an array")
		}
		result := map[string]any{"companies": companies, "nextCursor": nil, "totalCount": nil}
		if cursor, ok := record["next_cursor"].(string); ok && cursor != "" {
			result["nextCursor"] = cursor
		}
		if total, ok := record["total_count"].(float64); ok && total == float64(int(total)) {
			result["totalCount"] = total
		}
		return result, nil
	default:
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "crustdata autocomplete response must be an object")
		}
		suggestions, ok := record["suggestions"].([]any)
		if !ok {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, "crustdata suggestions must be an array")
		}
		values := make([]any, 0, len(suggestions))
		for _, suggestion := range suggestions {
			entry, ok := suggestion.(map[string]any)
			if !ok {
				return nil, providers.ProviderStatusError(http.StatusBadGateway, "crustdata suggestion must be an object")
			}
			value, ok := entry["value"].(string)
			if !ok || value == "" {
				return nil, providers.ProviderStatusError(http.StatusBadGateway, "suggestion value must be a string")
			}
			values = append(values, map[string]any{"value": value})
		}
		return map[string]any{"suggestions": values}, nil
	}
}

func crustdataIdentifierBody(input map[string]any) map[string]any {
	body := map[string]any{}
	for from, to := range map[string]string{
		"domains": "domains", "professionalNetworkProfileUrls": "professional_network_profile_urls",
		"names": "names", "crustdataCompanyIds": "crustdata_company_ids", "fields": "fields",
	} {
		if items, ok := input[from].([]any); ok {
			body[to] = items
		}
	}
	if exactMatch, ok := input["exactMatch"].(bool); ok {
		body["exact_match"] = exactMatch
	}
	return body
}

func crustdataErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"reason", "error", "message"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	return fmt.Sprintf("crustdata request failed with %d", status)
}
