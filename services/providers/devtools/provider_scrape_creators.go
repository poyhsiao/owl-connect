package devtools

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	scrapeCreatorsAPIBase = "https://api.scrapecreators.com"
	scrapeCreatorsDocsURL = "https://docs.scrapecreators.com/openapi.json"
)

type scrapeCreatorsExecutor struct {
	client  *http.Client
	apiURL  string
	docsURL string
}

func NewScrapeCreatorsExecutor() *scrapeCreatorsExecutor {
	return &scrapeCreatorsExecutor{client: http.DefaultClient, apiURL: scrapeCreatorsAPIBase, docsURL: scrapeCreatorsDocsURL}
}

type scrapeCreatorsEndpoint struct {
	Method           string         `json:"method"`
	Path             string         `json:"path"`
	Category         string         `json:"category"`
	Title            string         `json:"title"`
	Description      string         `json:"description"`
	DocumentationURL string         `json:"documentationUrl"`
	RequestSchema    map[string]any `json:"requestSchema"`
}

type scrapeCreatorsCatalog struct {
	version   string
	endpoints []scrapeCreatorsEndpoint
}

func (e *scrapeCreatorsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var secret string
	if req.ActionID != "scrape_creators.discover_endpoints" {
		_, key, err := providers.ResolveAPIKeySecret(req.Credentials, "Scrape Creators", providers.APIKeyHeader("x-api-key", ""))
		if err != nil {
			return nil, err
		}
		secret = key
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	switch req.ActionID {
	case "scrape_creators.get_credit_balance":
		raw, status, err := e.call(ctx, http.MethodGet, "/v1/account/credit-balance", nil, secret)
		if err != nil {
			return nil, err
		}
		if status < 200 || status >= 300 {
			return nil, providers.ProviderRedactError(scrapeCreatorsUpstreamError(raw, status, secret), secret)
		}
		payload, err := providers.ProviderJSONObject(raw, "Scrape Creators")
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		var balance any
		for _, key := range []string{"creditCount", "credits_remaining", "credit_balance", "balance", "credits"} {
			if value, ok, err := providers.ProviderOptionalNumber(payload, key); err == nil && ok {
				balance = value
				break
			}
		}
		return map[string]any{"balance": balance, "raw": payload}, nil
	case "scrape_creators.discover_endpoints":
		catalog, err := e.loadCatalog(ctx)
		if err != nil {
			return nil, err
		}
		query := strings.ToLower(providers.ProviderOptionalString(input, "query"))
		category := providers.ProviderOptionalString(input, "category")
		offset, _, err := providers.ProviderOptionalInt(input, "offset")
		if err != nil || offset < 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "offset must be a non-negative integer.")
		}
		limit, hasLimit, err := providers.ProviderOptionalInt(input, "limit")
		if err != nil || (hasLimit && limit < 1) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be a positive integer.")
		}
		if !hasLimit {
			limit = 20
		}
		matching := make([]scrapeCreatorsEndpoint, 0)
		for _, endpoint := range catalog.endpoints {
			if category != "" && endpoint.Category != category {
				continue
			}
			if query != "" && !strings.Contains(strings.ToLower(endpoint.Category+endpoint.Title+endpoint.Description+endpoint.Path), query) {
				continue
			}
			matching = append(matching, endpoint)
		}
		end := offset + limit
		if end > len(matching) {
			end = len(matching)
		}
		page := matching[offset:end]
		if page == nil {
			page = []scrapeCreatorsEndpoint{}
		}
		var nextOffset any
		if end < len(matching) {
			nextOffset = end
		}
		return map[string]any{
			"catalogVersion": catalog.version, "endpoints": page,
			"total": len(matching), "nextOffset": nextOffset, "stale": false,
		}, nil
	case "scrape_creators.invoke_endpoint":
		method := providers.ProviderOptionalString(input, "method")
		path := providers.ProviderOptionalString(input, "path")
		if (method != http.MethodGet && method != http.MethodPost) || !scrapeCreatorsAllowedPath(path) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "method and path are required.")
		}
		catalog, err := e.loadCatalog(ctx)
		if err != nil {
			return nil, err
		}
		found := false
		for _, endpoint := range catalog.endpoints {
			if endpoint.Method == method && endpoint.Path == path {
				found = true
				break
			}
		}
		if !found {
			return nil, contract.Errorf(contract.ErrInvalidInput, "endpoint is not present in the current Scrape Creators OpenAPI document.")
		}
		request, _, err := providers.ProviderObject(input, "request")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if request != nil {
			if requestQuery, _, err := providers.ProviderObject(request, "query"); err != nil {
				return nil, err
			} else if requestQuery != nil {
				if len(requestQuery) > 128 {
					return nil, contract.Errorf(contract.ErrInvalidInput, "request.query cannot contain more than 128 keys.")
				}
				values := 0
				keys := make([]string, 0, len(requestQuery))
				for key := range requestQuery {
					keys = append(keys, key)
				}
				sort.Strings(keys)
				for _, key := range keys {
					items, isArray := requestQuery[key].([]any)
					if !isArray {
						items = []any{requestQuery[key]}
					}
					for _, item := range items {
						values++
						if values > 256 {
							return nil, contract.Errorf(contract.ErrInvalidInput, "request.query cannot contain more than 256 scalar values.")
						}
						text := providers.ProviderStringValue(item)
						if text == "" {
							return nil, contract.Errorf(contract.ErrInvalidInput, "request.query.%s must be a scalar or scalar array.", key)
						}
						query.Add(key, text)
					}
				}
			}
		}
		var body any
		if method == http.MethodPost && request != nil {
			body, _, err = providers.ProviderObject(request, "body")
			if err != nil {
				return nil, err
			}
			if raw, err := json.Marshal(body); err == nil && len(raw) > 1024*1024 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "request.body is too large.")
			}
		}
		raw, status, err := e.call(ctx, method, path, query, secret, body)
		if err != nil {
			return nil, err
		}
		if status < 200 || status >= 300 {
			return nil, providers.ProviderRedactError(scrapeCreatorsUpstreamError(raw, status, secret), secret)
		}
		payload, err := providers.ProviderJSONValue(raw)
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		return map[string]any{"method": method, "path": path, "status": status, "response": payload}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *scrapeCreatorsExecutor) call(ctx context.Context, method, path string, query url.Values, secret string, body ...any) ([]byte, int, error) {
	target := strings.TrimRight(e.apiURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"accept": "application/json"}
	if secret != "" {
		headers["x-api-key"] = secret
	}
	var payload any
	if len(body) > 0 && providers.ProviderBodyPresent(body[0]) {
		payload = body[0]
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: payload,
	})
	if err != nil {
		return nil, 0, providers.ProviderRedactError(err, secret)
	}
	return raw, status, nil
}

func (e *scrapeCreatorsExecutor) loadCatalog(ctx context.Context) (*scrapeCreatorsCatalog, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: e.docsURL, Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, "")
	}
	if status < 200 || status >= 300 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Scrape Creators OpenAPI returned HTTP %d.", status)
	}
	var document struct {
		Paths map[string]map[string]struct {
			Tags        []string `json:"tags"`
			Summary     string   `json:"summary"`
			Description string   `json:"description"`
			Parameters  []struct {
				Name        string         `json:"name"`
				In          string         `json:"in"`
				Required    bool           `json:"required"`
				Description string         `json:"description"`
				Schema      map[string]any `json:"schema"`
			} `json:"parameters"`
			RequestBody map[string]any `json:"requestBody"`
		} `json:"paths"`
	}
	if err := json.Unmarshal(raw, &document); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Scrape Creators OpenAPI is invalid JSON.")
	}
	endpoints := make([]scrapeCreatorsEndpoint, 0)
	for path, item := range document.Paths {
		if !scrapeCreatorsAllowedPath(path) {
			continue
		}
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			operation, ok := item[strings.ToLower(method)]
			if !ok {
				continue
			}
			category := "Other"
			if len(operation.Tags) > 0 && operation.Tags[0] != "" {
				category = operation.Tags[0]
			}
			title := operation.Summary
			if title == "" {
				title = method + " " + path
			}
			querySchema := map[string]any{}
			for _, parameter := range operation.Parameters {
				if parameter.In == "query" && parameter.Name != "" {
					querySchema[parameter.Name] = map[string]any{
						"required": parameter.Required, "description": parameter.Description, "schema": parameter.Schema,
					}
				}
			}
			var bodySchema any
			if content, ok := operation.RequestBody["content"].(map[string]any); ok {
				if jsonContent, ok := content["application/json"].(map[string]any); ok {
					bodySchema = jsonContent["schema"]
				}
			}
			endpoints = append(endpoints, scrapeCreatorsEndpoint{
				Method: method, Path: path, Category: category, Title: title,
				Description:      operation.Description,
				DocumentationURL: "https://docs.scrapecreators.com" + path,
				RequestSchema:    map[string]any{"query": querySchema, "body": bodySchema},
			})
		}
	}
	if len(endpoints) == 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Scrape Creators OpenAPI has no endpoints.")
	}
	sort.Slice(endpoints, func(i, j int) bool {
		if endpoints[i].Path != endpoints[j].Path {
			return endpoints[i].Path < endpoints[j].Path
		}
		return endpoints[i].Method < endpoints[j].Method
	})
	sum := sha256.Sum256(raw)
	return &scrapeCreatorsCatalog{version: hex.EncodeToString(sum[:]), endpoints: endpoints}, nil
}

func scrapeCreatorsAllowedPath(path string) bool {
	return strings.HasPrefix(path, "/") && !strings.HasPrefix(path, "//") &&
		!strings.Contains(path, "://") && !strings.Contains(path, "?") &&
		!strings.Contains(path, "#") && !strings.Contains(path, "\\")
}

func scrapeCreatorsUpstreamError(raw []byte, status int, secret string) error {
	message := providers.ProviderExtractErrorMessage(raw)
	if message == "" {
		message = "Scrape Creators request failed"
	}
	return providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
}
