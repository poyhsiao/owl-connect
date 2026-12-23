package finance

import (
	"context"
	"encoding/json"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	adyenTestAPIBaseURL = "https://management-test.adyen.com/v3"
	adyenLiveAPIBaseURL = "https://management-live.adyen.com/v3"
)

type adyenCredential struct {
	Environment string `json:"environment"`
}

type adyenContext struct {
	apiKey      string
	environment string
}

// adyenExecutor implements the Adyen Management API account and merchant
// read actions.
type adyenExecutor struct {
	client  *http.Client
	testURL string
	liveURL string
}

func NewAdyenExecutor() *adyenExecutor {
	return &adyenExecutor{client: http.DefaultClient, testURL: adyenTestAPIBaseURL, liveURL: adyenLiveAPIBaseURL}
}

func (e *adyenExecutor) apiBaseURL(environment string) string {
	if environment == "live" {
		return e.liveURL
	}

	return e.testURL
}

func (e *adyenExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Adyen", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	credential, err := readAdyenCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	credential.apiKey = auth.HeaderValue

	switch req.ActionID {
	case "adyen.get_api_credential":
		payload, err := e.request(ctx, credential, "/me", nil, false)
		if err != nil {
			return nil, err
		}
		normalized, err := adyenAPICredential(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"credential": normalized}, nil
	case "adyen.list_companies":
		query, err := adyenPaginationQuery(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, "/companies", query, false)
		if err != nil {
			return nil, err
		}
		items, pagination, err := adyenListPayload(payload, "companies")
		if err != nil {
			return nil, err
		}
		companies := make([]any, 0, len(items))
		for _, item := range items {
			company, err := adyenCompany(item)
			if err != nil {
				return nil, err
			}
			companies = append(companies, company)
		}
		return map[string]any{"companies": companies, "pagination": pagination}, nil
	case "adyen.get_company":
		companyID, err := providers.ProviderInputString(req.Input, "companyId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, "/companies/"+providers.JSEncode(companyID), nil, true)
		if err != nil {
			return nil, err
		}
		company, err := adyenCompany(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"company": company}, nil
	case "adyen.list_company_merchants":
		companyID, err := providers.ProviderInputString(req.Input, "companyId")
		if err != nil {
			return nil, err
		}
		query, err := adyenPaginationQuery(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, "/companies/"+providers.JSEncode(companyID)+"/merchants", query, false)
		if err != nil {
			return nil, err
		}
		items, pagination, err := adyenListPayload(payload, "merchants")
		if err != nil {
			return nil, err
		}
		merchants := make([]any, 0, len(items))
		for _, item := range items {
			merchant, err := adyenMerchant(item)
			if err != nil {
				return nil, err
			}
			merchants = append(merchants, merchant)
		}
		return map[string]any{"merchants": merchants, "pagination": pagination}, nil
	case "adyen.list_merchants":
		query, err := adyenPaginationQuery(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, "/merchants", query, false)
		if err != nil {
			return nil, err
		}
		items, pagination, err := adyenListPayload(payload, "merchants")
		if err != nil {
			return nil, err
		}
		merchants := make([]any, 0, len(items))
		for _, item := range items {
			merchant, err := adyenMerchant(item)
			if err != nil {
				return nil, err
			}
			merchants = append(merchants, merchant)
		}
		return map[string]any{"merchants": merchants, "pagination": pagination}, nil
	case "adyen.get_merchant":
		merchantID, err := providers.ProviderInputString(req.Input, "merchantId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, credential, "/merchants/"+providers.JSEncode(merchantID), nil, true)
		if err != nil {
			return nil, err
		}
		merchant, err := adyenMerchant(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"merchant": merchant}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func readAdyenCredential(credentials string) (adyenContext, error) {
	if strings.TrimSpace(credentials) == "" {
		return adyenContext{}, contract.Errorf(contract.ErrCredentialInvalid, "The Adyen Connection credential is required.")
	}
	var credential adyenCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return adyenContext{}, contract.Errorf(contract.ErrCredentialInvalid, "The Adyen Connection credential must be a JSON object.")
	}
	environment, err := adyenEnvironment(credential.Environment)
	if err != nil {
		return adyenContext{}, err
	}

	return adyenContext{environment: environment}, nil
}

func adyenEnvironment(value string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "", "test":
		return "test", nil
	case "live":
		return "live", nil
	default:
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The Adyen Connection environment must be test or live.")
	}
}

func adyenPaginationQuery(input map[string]any) (url.Values, error) {
	values := url.Values{}
	if value, ok, err := providers.ProviderOptionalInt(input, "pageNumber"); err != nil {
		return nil, err
	} else if ok {
		values.Set("pageNumber", strconv.Itoa(value))
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err != nil {
		return nil, err
	} else if ok {
		values.Set("pageSize", strconv.Itoa(value))
	}

	return values, nil
}

func (e *adyenExecutor) request(ctx context.Context, credential adyenContext, path string, query url.Values, notFoundAsInvalidInput bool) (any, error) {
	target := strings.TrimRight(e.apiBaseURL(credential.environment), "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    target,
		Headers: map[string]string{
			"x-api-key": credential.apiKey,
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.apiKey)
	}

	payload, jsonErr := providers.ProviderJSONValue(raw)
	if jsonErr != nil {
		return nil, jsonErr
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(adyenStatus(status, notFoundAsInvalidInput), adyenErrorMessage(payload, status))
	}

	return payload, nil
}

func adyenStatus(status int, notFoundAsInvalidInput bool) int {
	switch {
	case status == http.StatusTooManyRequests:
		return status
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return status
	case notFoundAsInvalidInput && status == http.StatusNotFound:
		return http.StatusBadRequest
	case status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity:
		return http.StatusBadRequest
	default:
		return status
	}
}

func adyenErrorMessage(payload any, status int) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return text
	}
	if record, ok := payload.(map[string]any); ok {
		for _, name := range []string{"detail", "title", "message", "errorCode"} {
			if text, ok := record[name].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}
	if text := strings.TrimSpace(http.StatusText(status)); text != "" {
		return text
	}

	return "Adyen request failed"
}

func adyenListPayload(payload any, name string) ([]any, map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, nil, contract.Errorf(contract.ErrProviderRequest, "Adyen returned an invalid %s response.", name)
	}
	items, ok := record["data"].([]any)
	if !ok {
		return nil, nil, contract.Errorf(contract.ErrProviderRequest, "Adyen returned an invalid %s response.", name)
	}

	return items, map[string]any{
		"itemsTotal": adyenNullableInt(record["itemsTotal"]),
		"pagesTotal": adyenNullableInt(record["pagesTotal"]),
		"links":      adyenNullableObject(record["_links"]),
	}, nil
}

func adyenAPICredential(payload any) (map[string]any, error) {
	record, err := adyenResponseObject(payload, "API credential")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"id":          adyenNullableString(record["id"]),
		"username":    adyenNullableString(record["username"]),
		"active":      adyenNullableBool(record["active"]),
		"companyName": adyenNullableString(record["companyName"]),
		"description": adyenNullableString(record["description"]),
		"roles":       adyenStringArray(record["roles"]),
		"raw":         record,
	}, nil
}

func adyenCompany(payload any) (map[string]any, error) {
	record, err := adyenResponseObject(payload, "company")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"id":          adyenNullableString(record["id"]),
		"name":        adyenNullableString(record["name"]),
		"status":      adyenNullableString(record["status"]),
		"reference":   adyenNullableString(record["reference"]),
		"description": adyenNullableString(record["description"]),
		"raw":         record,
	}, nil
}

func adyenMerchant(payload any) (map[string]any, error) {
	record, err := adyenResponseObject(payload, "merchant")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"id":        adyenNullableString(record["id"]),
		"name":      adyenNullableString(record["name"]),
		"status":    adyenNullableString(record["status"]),
		"reference": adyenNullableString(record["reference"]),
		"companyId": adyenNullableString(record["companyId"]),
		"raw":       record,
	}, nil
}

func adyenResponseObject(payload any, name string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Adyen returned an invalid %s response.", name)
	}

	return record, nil
}

func adyenNullableString(value any) any {
	if text, ok := value.(string); ok {
		if trimmed := strings.TrimSpace(text); trimmed != "" {
			return trimmed
		}
	}

	return nil
}

func adyenNullableInt(value any) any {
	switch typed := value.(type) {
	case int:
		return typed
	case float64:
		if typed == math.Trunc(typed) {
			return int(typed)
		}
	}

	return nil
}

func adyenNullableBool(value any) any {
	if boolean, ok := value.(bool); ok {
		return boolean
	}

	return nil
}

func adyenNullableObject(value any) any {
	if record, ok := value.(map[string]any); ok {
		return record
	}

	return nil
}

func adyenStringArray(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return []string{}
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			values = append(values, text)
		}
	}

	return values
}
