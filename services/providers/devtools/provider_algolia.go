package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const algoliaProxyBaseTemplate = "https://%s.algolia.net"

type algoliaCredential struct {
	APIKey        string `json:"apiKey"`
	ApplicationID string `json:"applicationId"`
}

// algoliaExecutor implements the Algolia index, record, rule and synonym actions.
type algoliaExecutor struct {
	client *http.Client
	// baseURL overrides the application-specific API host in tests.
	baseURL string
}

func NewAlgoliaExecutor() *algoliaExecutor {
	return &algoliaExecutor{client: http.DefaultClient}
}

func (e *algoliaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "algolia.list_indices",
		"algolia.search_index",
		"algolia.browse_index",
		"algolia.get_record",
		"algolia.add_or_replace_record",
		"algolia.update_record_partially",
		"algolia.delete_records_by_filter",
		"algolia.save_rule",
		"algolia.save_synonym":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	credential, err := readAlgoliaCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "algolia.list_indices":
		query := url.Values{}
		algoliaSetQuery(query, req.Input, "page")
		algoliaSetQuery(query, req.Input, "hitsPerPage")

		return e.request(ctx, credential, http.MethodGet, "/1/indexes", query, nil, false)
	case "algolia.search_index":
		indexName, err := algoliaRequiredString(req.Input, "indexName")
		if err != nil {
			return nil, err
		}
		body := map[string]any{}
		for _, name := range []string{"query", "filters", "aroundLatLng"} {
			if value, ok := algoliaOptionalString(req.Input[name]); ok {
				body[name] = value
			}
		}
		for _, name := range []string{
			"facetFilters", "numericFilters", "tagFilters", "facets", "attributesToRetrieve",
			"attributesToHighlight", "attributesToSnippet", "aroundRadius", "insideBoundingBox",
			"insidePolygon",
		} {
			algoliaSetBody(body, req.Input, name)
		}
		for _, name := range []string{"page", "hitsPerPage"} {
			if value, ok, err := providers.ProviderOptionalInt(req.Input, name); err != nil {
				return nil, err
			} else if ok {
				body[name] = value
			}
		}
		for _, name := range []string{
			"clickAnalytics", "analytics", "getRankingInfo", "sumOrFiltersScores",
		} {
			if value, ok := req.Input[name].(bool); ok {
				body[name] = value
			}
		}

		return e.request(ctx, credential, http.MethodPost, "/1/indexes/"+providers.JSEncode(indexName)+"/query", nil, body, false)
	case "algolia.browse_index":
		indexName, err := algoliaRequiredString(req.Input, "indexName")
		if err != nil {
			return nil, err
		}
		body := map[string]any{}
		for _, name := range []string{"cursor", "query", "filters"} {
			if value, ok := algoliaOptionalString(req.Input[name]); ok {
				body[name] = value
			}
		}
		for _, name := range []string{"facetFilters", "numericFilters", "tagFilters", "attributesToRetrieve"} {
			algoliaSetBody(body, req.Input, name)
		}
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "hitsPerPage"); err != nil {
			return nil, err
		} else if ok {
			body["hitsPerPage"] = value
		}

		return e.request(ctx, credential, http.MethodPost, "/1/indexes/"+providers.JSEncode(indexName)+"/browse", nil, body, false)
	case "algolia.get_record":
		indexName, err := algoliaRequiredString(req.Input, "indexName")
		if err != nil {
			return nil, err
		}
		objectID, err := algoliaRequiredString(req.Input, "objectID")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if attributes := algoliaJoinedArray(req.Input["attributesToRetrieve"]); attributes != "" {
			query.Set("attributesToRetrieve", attributes)
		}

		return e.request(ctx, credential, http.MethodGet, "/1/indexes/"+providers.JSEncode(indexName)+"/"+providers.JSEncode(objectID), query, nil, true)
	case "algolia.add_or_replace_record":
		indexName, err := algoliaRequiredString(req.Input, "indexName")
		if err != nil {
			return nil, err
		}
		record, err := algoliaRequiredRecord(req.Input["record"], "record")
		if err != nil {
			return nil, err
		}
		objectID, err := algoliaRequiredString(record, "objectID")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		algoliaSetQuery(query, req.Input, "forwardToReplicas")

		return e.request(ctx, credential, http.MethodPut, "/1/indexes/"+providers.JSEncode(indexName)+"/"+providers.JSEncode(objectID), query, record, false)
	case "algolia.update_record_partially":
		indexName, err := algoliaRequiredString(req.Input, "indexName")
		if err != nil {
			return nil, err
		}
		objectID, err := algoliaRequiredString(req.Input, "objectID")
		if err != nil {
			return nil, err
		}
		attributes, err := algoliaRequiredRecord(req.Input["attributesToUpdate"], "attributesToUpdate")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		algoliaSetQuery(query, req.Input, "createIfNotExists")
		algoliaSetQuery(query, req.Input, "forwardToReplicas")

		return e.request(ctx, credential, http.MethodPost, "/1/indexes/"+providers.JSEncode(indexName)+"/"+providers.JSEncode(objectID)+"/partial", query, attributes, false)
	case "algolia.delete_records_by_filter":
		indexName, err := algoliaRequiredString(req.Input, "indexName")
		if err != nil {
			return nil, err
		}
		filters, err := algoliaRequiredString(req.Input, "filters")
		if err != nil {
			return nil, err
		}

		return e.request(ctx, credential, http.MethodPost, "/1/indexes/"+providers.JSEncode(indexName)+"/deleteByQuery", nil, map[string]any{"filters": filters}, false)
	case "algolia.save_rule":
		indexName, err := algoliaRequiredString(req.Input, "indexName")
		if err != nil {
			return nil, err
		}
		rule, err := algoliaRequiredRecord(req.Input["rule"], "rule")
		if err != nil {
			return nil, err
		}
		objectID, err := algoliaRequiredString(rule, "objectID")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		algoliaSetQuery(query, req.Input, "forwardToReplicas")

		return e.request(ctx, credential, http.MethodPut, "/1/indexes/"+providers.JSEncode(indexName)+"/rules/"+providers.JSEncode(objectID), query, rule, false)
	default:
		indexName, err := algoliaRequiredString(req.Input, "indexName")
		if err != nil {
			return nil, err
		}
		synonym, err := algoliaRequiredRecord(req.Input["synonym"], "synonym")
		if err != nil {
			return nil, err
		}
		objectID, err := algoliaRequiredString(synonym, "objectID")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		algoliaSetQuery(query, req.Input, "forwardToReplicas")

		return e.request(ctx, credential, http.MethodPut, "/1/indexes/"+providers.JSEncode(indexName)+"/synonyms/"+providers.JSEncode(objectID), query, synonym, false)
	}
}

func (e *algoliaExecutor) request(ctx context.Context, credential algoliaCredential, method, path string, query url.Values, body any, notFoundAsInvalidInput bool) (map[string]any, error) {
	target := e.baseURL
	if target == "" {
		target = fmt.Sprintf(algoliaProxyBaseTemplate, credential.ApplicationID)
	}
	requestURL := target + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method: method,
		URL:    requestURL,
		Headers: map[string]string{
			"x-algolia-application-id": credential.ApplicationID,
			"x-algolia-api-key":        credential.APIKey,
		},
	}
	if body != nil {
		call.Body = body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	payload := algoliaPayload(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(algoliaErrorMessage(payload, status), credential.APIKey)
		if status == http.StatusBadRequest || (status == http.StatusNotFound && notFoundAsInvalidInput) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}

		return nil, providers.ProviderStatusError(status, message)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Algolia returned a non-object response.")
	}

	return record, nil
}

func readAlgoliaCredential(credentials string) (algoliaCredential, error) {
	if strings.TrimSpace(credentials) == "" {
		return algoliaCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Algolia Connection has no api_key credential.")
	}
	var credential algoliaCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return algoliaCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Algolia Connection credential must be JSON with an apiKey and applicationId.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	if credential.APIKey == "" {
		return algoliaCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Algolia Connection credential needs an apiKey.")
	}
	credential.ApplicationID = strings.TrimSpace(credential.ApplicationID)
	if credential.ApplicationID == "" {
		return algoliaCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Algolia Connection credential needs an applicationId.")
	}
	for _, char := range credential.ApplicationID {
		if char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' || char == '-' || char == '_' {
			continue
		}

		return algoliaCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Algolia applicationId is invalid.")
	}

	return credential, nil
}

func algoliaPayload(raw []byte) any {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return map[string]any{}
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return map[string]any{"message": text}
	}

	return payload
}

func algoliaErrorMessage(payload any, status int) string {
	record, _ := payload.(map[string]any)
	if message, ok := record["message"].(string); ok && message != "" {
		return message
	}
	if message, ok := record["error"].(string); ok && message != "" {
		return message
	}

	return fmt.Sprintf("algolia request failed with %d", status)
}

func algoliaRequiredString(input map[string]any, name string) (string, error) {
	value, ok := input[name].(string)
	if !ok || value == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required", name)
	}

	return value, nil
}

func algoliaRequiredRecord(value any, name string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object", name)
	}

	return record, nil
}

func algoliaOptionalString(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		return typed, typed != ""
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), true
	case int:
		return strconv.Itoa(typed), true
	case bool:
		return strconv.FormatBool(typed), true
	default:
		return "", false
	}
}

func algoliaSetQuery(query url.Values, input map[string]any, name string) {
	if value, ok := algoliaOptionalString(input[name]); ok {
		query.Set(name, value)
	}
}

func algoliaSetBody(body map[string]any, input map[string]any, name string) {
	if value, ok := input[name]; ok && value != nil {
		body[name] = value
	}
}

func algoliaJoinedArray(value any) string {
	items, ok := value.([]any)
	if !ok {
		if values, ok := value.([]string); ok {
			return strings.Join(values, ",")
		}

		return ""
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			parts = append(parts, text)
		}
	}

	return strings.Join(parts, ",")
}

// algoliaProxy forwards caller requests to the application-specific Algolia
// host with the connection's key, reusing the bounded generic proxy.
type algoliaProxy struct{}

func NewAlgoliaProxy() *algoliaProxy {
	return &algoliaProxy{}
}

func (p *algoliaProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	credential, err := readAlgoliaCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{
		"baseUrl": fmt.Sprintf(algoliaProxyBaseTemplate, credential.ApplicationID),
		"apiKey":  credential.APIKey,
	})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Algolia Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	forward := &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Headers: func(apiKey string) map[string]string {
			return map[string]string{
				"x-algolia-application-id": credential.ApplicationID,
				"x-algolia-api-key":        apiKey,
			}
		},
	}

	return forward.Proxy(ctx, req)
}
