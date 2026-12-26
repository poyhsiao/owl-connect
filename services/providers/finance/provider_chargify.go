package finance

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

type chargifyCredential struct {
	SiteURL string `json:"siteUrl"`
}

// chargifyExecutor implements the Maxio Advanced Billing customer, product and
// subscription read actions plus the Maxio proxy.
type chargifyExecutor struct {
	client *http.Client
	// baseURL overrides the validated site URL in tests.
	baseURL string
}

func NewChargifyExecutor() *chargifyExecutor {
	return &chargifyExecutor{client: http.DefaultClient}
}

func (e *chargifyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, _, err := providers.ResolveAPIKeySecret(req.Credentials, "Maxio Advanced Billing", providers.APIKeyBasic(":x"))
	if err != nil {
		return nil, err
	}
	var credential chargifyCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Maxio Advanced Billing Connection credential must be JSON with an apiKey.")
	}
	siteURL, err := chargifySiteURL(credential.SiteURL)
	if err != nil {
		return nil, err
	}
	baseURL := siteURL
	if e.baseURL != "" {
		baseURL = strings.TrimRight(e.baseURL, "/")
	}

	switch req.ActionID {
	case "chargify.list_customers":
		query, err := chargifyQuery(req.Input, map[string]string{})
		if err != nil {
			return nil, err
		}
		return e.list(ctx, baseURL, auth, "customer", "customers", req.Input, query)
	case "chargify.get_customer":
		return e.get(ctx, baseURL, auth, "customer", "customer", req.Input, "customerId")
	case "chargify.list_products":
		query, err := chargifyQuery(req.Input, map[string]string{})
		if err != nil {
			return nil, err
		}
		return e.list(ctx, baseURL, auth, "product", "products", req.Input, query)
	case "chargify.get_product":
		return e.get(ctx, baseURL, auth, "product", "product", req.Input, "productId")
	case "chargify.list_subscriptions":
		query, err := chargifyQuery(req.Input, map[string]string{"productId": "product"})
		if err != nil {
			return nil, err
		}
		return e.list(ctx, baseURL, auth, "subscription", "subscriptions", req.Input, query)
	case "chargify.get_subscription":
		return e.get(ctx, baseURL, auth, "subscription", "subscription", req.Input, "subscriptionId")
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *chargifyExecutor) list(ctx context.Context, baseURL string, auth providers.APIKeyAuth, resource, outputKey string, input map[string]any, query url.Values) (any, error) {
	payload, err := chargifyRequest(ctx, e.client, baseURL, auth, "/"+resource+"s.json", query)
	if err != nil {
		return nil, err
	}
	// A 200 response that is not an array is treated as an empty page, matching
	// the upstream connector contract.
	items, ok := payload.([]any)
	normalized := make([]any, 0)
	if ok {
		normalized = make([]any, 0, len(items))
		for _, item := range items {
			normalized = append(normalized, chargifyNormalize(resource, chargifyUnwrap(item, resource)))
		}
	}
	page := 1
	if value, ok, err := providers.ProviderOptionalInt(input, "page"); err == nil && ok {
		page = value
	}
	perPage := 20
	if value, ok, err := providers.ProviderOptionalInt(input, "perPage"); err == nil && ok {
		perPage = value
	}

	return map[string]any{outputKey: normalized, "page": page, "hasMore": ok && len(items) == perPage}, nil
}

func (e *chargifyExecutor) get(ctx context.Context, baseURL string, auth providers.APIKeyAuth, resource, outputKey string, input map[string]any, idField string) (any, error) {
	id, err := chargifyRequiredID(input, idField)
	if err != nil {
		return nil, err
	}
	payload, err := chargifyRequest(ctx, e.client, baseURL, auth, fmt.Sprintf("/%ss/%d.json", resource, id), nil)
	if err != nil {
		return nil, err
	}

	return map[string]any{outputKey: chargifyNormalize(resource, chargifyUnwrap(payload, resource))}, nil
}

func chargifyRequest(ctx context.Context, client *http.Client, baseURL string, auth providers.APIKeyAuth, path string, query url.Values) (any, error) {
	target := baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, fmt.Sprintf("Maxio request failed with %d", status))
	}
	if parseErr != nil {
		return nil, parseErr
	}

	return payload, nil
}

func chargifyQuery(input map[string]any, renames map[string]string) (url.Values, error) {
	query := url.Values{}
	for inputName, queryName := range map[string]string{
		"page":            "page",
		"perPage":         "per_page",
		"query":           "q",
		"direction":       "direction",
		"state":           "state",
		"includeArchived": "include_archived",
		"productId":       "product",
	} {
		if renamed, ok := renames[inputName]; ok {
			queryName = renamed
		}
		if inputName == "includeArchived" {
			if value, ok := input[inputName].(bool); ok {
				query.Set(queryName, strconv.FormatBool(value))
			}
			continue
		}
		if inputName == "page" || inputName == "perPage" || inputName == "productId" {
			value, ok, err := providers.ProviderOptionalInt(input, inputName)
			if err != nil {
				return nil, err
			}
			if ok {
				query.Set(queryName, strconv.Itoa(value))
			}
			continue
		}
		if value := providers.ProviderOptionalString(input, inputName); value != "" {
			query.Set(queryName, value)
		}
	}

	return query, nil
}

func chargifyRequiredID(input map[string]any, name string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty integer.", name)
	}

	return value, nil
}

func chargifyUnwrap(value any, key string) any {
	if record, ok := value.(map[string]any); ok {
		return record[key]
	}

	return nil
}

func chargifyNormalize(resource string, value any) map[string]any {
	raw, _ := value.(map[string]any)
	if raw == nil {
		raw = map[string]any{}
	}
	switch resource {
	case "customer":
		return map[string]any{
			"id":           chargifyOrNil(raw["id"]),
			"firstName":    chargifyOrNil(raw["first_name"]),
			"lastName":     chargifyOrNil(raw["last_name"]),
			"email":        chargifyOrNil(raw["email"]),
			"organization": chargifyOrNil(raw["organization"]),
			"reference":    chargifyOrNil(raw["reference"]),
			"raw":          raw,
		}
	case "product":
		return map[string]any{
			"id":           chargifyOrNil(raw["id"]),
			"name":         chargifyOrNil(raw["name"]),
			"handle":       chargifyOrNil(raw["handle"]),
			"priceInCents": chargifyOrNil(raw["price_in_cents"]),
			"interval":     chargifyOrNil(raw["interval"]),
			"intervalUnit": chargifyOrNil(raw["interval_unit"]),
			"archivedAt":   chargifyOrNil(raw["archived_at"]),
			"raw":          raw,
		}
	default:
		customer, _ := raw["customer"].(map[string]any)
		product, _ := raw["product"].(map[string]any)

		return map[string]any{
			"id":                  chargifyOrNil(raw["id"]),
			"state":               chargifyOrNil(raw["state"]),
			"customerId":          chargifyOrNil(customer["id"]),
			"productId":           chargifyOrNil(product["id"]),
			"currentPeriodEndsAt": chargifyOrNil(raw["current_period_ends_at"]),
			"nextAssessmentAt":    chargifyOrNil(raw["next_assessment_at"]),
			"currency":            chargifyOrNil(raw["currency"]),
			"raw":                 raw,
		}
	}
}

func chargifyOrNil(value any) any {
	if value == nil {
		return nil
	}

	return value
}

func chargifySiteURL(value string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Maxio Advanced Billing Connection siteUrl is required.")
	}
	parsed, err := url.Parse(trimmed)
	if err != nil || parsed.Hostname() == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Maxio Advanced Billing Connection siteUrl must be an official Maxio site URL.")
	}
	labels := strings.Split(strings.ToLower(parsed.Hostname()), ".")
	official := (len(labels) == 3 && labels[1] == "chargify" && labels[2] == "com") ||
		(len(labels) == 4 && labels[1] == "ebilling" && labels[2] == "maxio" && labels[3] == "com")
	if parsed.Scheme != "https" || !official || parsed.User != nil || parsed.Port() != "" ||
		(parsed.Path != "/" && parsed.Path != "") || parsed.RawQuery != "" || parsed.Fragment != "" ||
		!chargifySiteLabel(labels[0]) {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Maxio Advanced Billing Connection siteUrl must be an official Maxio site URL.")
	}

	return "https://" + strings.ToLower(parsed.Hostname()), nil
}

func chargifySiteLabel(value string) bool {
	if value == "" || len(value) > 63 || strings.HasPrefix(value, "-") || strings.HasSuffix(value, "-") {
		return false
	}
	for _, character := range value {
		if (character < 'a' || character > 'z') && (character < '0' || character > '9') && character != '-' {
			return false
		}
	}

	return true
}

type chargifyProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewChargifyProxy() *chargifyProxy {
	return &chargifyProxy{
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "Authorization", "Basic " + apiKey
			},
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json"}
			},
		},
	}
}

func (p *chargifyProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Maxio Advanced Billing")
	if err != nil {
		return nil, err
	}
	var credential chargifyCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Maxio Advanced Billing Connection credential must be JSON with an apiKey.")
	}
	siteURL, err := chargifySiteURL(credential.SiteURL)
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{
		"baseUrl": siteURL,
		"apiKey":  base64.StdEncoding.EncodeToString([]byte(apiKey + ":x")),
	})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Maxio Advanced Billing Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
