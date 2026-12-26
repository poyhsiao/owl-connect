package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const peopledatalabsBaseURL = "https://api.peopledatalabs.com"

type peopledatalabsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPeopledatalabsExecutor() *peopledatalabsExecutor {
	return &peopledatalabsExecutor{client: http.DefaultClient, baseURL: peopledatalabsBaseURL}
}

type peopledatalabsRoute struct {
	method   string
	path     string
	validate func(map[string]any) error
}

var peopledatalabsRoutes = map[string]peopledatalabsRoute{
	"peopledatalabs.enrich_person": {
		method: http.MethodGet, path: "/v5/person/enrich", validate: pdlValidatePersonEnrich,
	},
	"peopledatalabs.enrich_company": {
		method: http.MethodGet, path: "/v5/company/enrich", validate: pdlValidateCompanyEnrich,
	},
	"peopledatalabs.search_people": {
		method: http.MethodPost, path: "/v5/person/search", validate: pdlValidateSearch,
	},
	"peopledatalabs.search_companies": {
		method: http.MethodPost, path: "/v5/company/search", validate: pdlValidateSearch,
	},
}

func (e *peopledatalabsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := peopledatalabsRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "People Data Labs", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	if err := route.validate(input); err != nil {
		return nil, err
	}
	target := e.baseURL + route.path
	call := providers.ProviderCall{
		Method:  route.method,
		URL:     target,
		Headers: map[string]string{"x-api-key": auth.HeaderValue},
	}
	if route.method == http.MethodGet {
		query := url.Values{}
		for key, value := range input {
			switch typed := value.(type) {
			case nil:
				continue
			case bool:
				query.Set(key, strconv.FormatBool(typed))
			case string, int, int64, float64:
				query.Set(key, providers.ProviderStringValue(typed))
			}
		}
		if len(query) > 0 {
			call.URL += "?" + query.Encode()
		}
	} else {
		call.Body = input
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(pdlErrorMessage(payload, status), secret)
		if status == http.StatusPaymentRequired || status == http.StatusTooManyRequests {
			return nil, providers.ProviderStatusError(http.StatusTooManyRequests, message)
		}
		if status == http.StatusBadRequest || status == http.StatusUnauthorized || status == http.StatusForbidden ||
			status == http.StatusNotFound || status == http.StatusMethodNotAllowed || status == http.StatusUnprocessableEntity {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, providers.ProviderStatusError(status, message)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "People Data Labs response must be an object.")
	}
	if route.method == http.MethodGet {
		data, ok := record["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "People Data Labs enrichment response missing data.")
		}
		result := map[string]any{"data": data}
		if statusValue, ok := record["status"].(float64); ok {
			result["status"] = statusValue
		}
		if likelihood, ok := record["likelihood"].(float64); ok {
			result["likelihood"] = likelihood
		}
		if matched, ok := record["matched"].(map[string]any); ok {
			result["matched"] = matched
		}
		return result, nil
	}
	data, ok := record["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "People Data Labs search response data must be an array of objects.")
	}
	result := map[string]any{"data": data, "scroll_token": providers.ProviderNullableString(record["scroll_token"])}
	if statusValue, ok := record["status"].(float64); ok {
		result["status"] = statusValue
	}
	if total, ok := record["total"].(float64); ok {
		result["total"] = total
	}
	return result, nil
}

func pdlErrorMessage(payload any, status int) string {
	if message := providers.ProviderErrorMessage(payload); message != "" {
		return message
	}
	return "People Data Labs request failed with HTTP " + strconv.Itoa(status) + "."
}

func pdlHasString(input map[string]any, keys ...string) bool {
	for _, key := range keys {
		if text, ok := input[key].(string); ok && strings.TrimSpace(text) != "" {
			return true
		}
	}
	return false
}

func pdlValidatePersonEnrich(input map[string]any) error {
	if pdlHasString(input, "pdl_id", "profile", "email", "phone", "email_hash", "lid") {
		return nil
	}
	hasName := pdlHasString(input, "name") || (pdlHasString(input, "first_name") && pdlHasString(input, "last_name"))
	hasSecondary := pdlHasString(input, "locality", "region", "company", "school", "location", "postal_code")
	if !hasName || !hasSecondary {
		return contract.Errorf(contract.ErrInvalidInput, "Provide pdl_id, profile, email, phone, email_hash, lid, or a name plus locality, region, company, school, location, or postal_code.")
	}
	return nil
}

func pdlValidateCompanyEnrich(input map[string]any) error {
	if !pdlHasString(input, "pdl_id", "name", "profile", "ticker", "website") {
		return contract.Errorf(contract.ErrInvalidInput, "pdl_id, name, profile, ticker, or website is required.")
	}
	return nil
}

func pdlValidateSearch(input map[string]any) error {
	hasQuery := pdlHasString(input, "query")
	hasSQL := pdlHasString(input, "sql")
	if hasQuery == hasSQL {
		return contract.Errorf(contract.ErrInvalidInput, "Exactly one of query or sql is required.")
	}
	if _, isNumber := input["from"].(float64); isNumber && pdlHasString(input, "scroll_token") {
		return contract.Errorf(contract.ErrInvalidInput, "from and scroll_token cannot be used together.")
	}
	if _, isInt := input["from"].(int); isInt && pdlHasString(input, "scroll_token") {
		return contract.Errorf(contract.ErrInvalidInput, "from and scroll_token cannot be used together.")
	}
	return nil
}
