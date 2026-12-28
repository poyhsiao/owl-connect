package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const tombaBaseURL = "https://api.tomba.io/v1"

type tombaCredential struct {
	APIKey    string `json:"apiKey"`
	APISecret string `json:"apiSecret"`
}

type tombaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTombaExecutor() *tombaExecutor {
	return &tombaExecutor{client: http.DefaultClient, baseURL: tombaBaseURL}
}

func (e *tombaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential tombaCredential
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Tomba Connection credential must be JSON with an apiKey and apiSecret.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	credential.APISecret = strings.TrimSpace(credential.APISecret)
	if credential.APIKey == "" || credential.APISecret == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Tomba Connection credential requires both an apiKey and an apiSecret.")
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	method := http.MethodGet
	path := ""
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "tomba.get_account":
		path = "/me"
	case "tomba.domain_search":
		path = "/domain-search"
		if err := tombaSetRequiredString(query, input, "domain", "domain"); err != nil {
			return nil, err
		}
		tombaSetOptional(query, input, "page", "page")
		tombaSetOptional(query, input, "limit", "limit")
	case "tomba.email_finder":
		path = "/email-finder"
		if err := tombaSetRequiredString(query, input, "domain", "domain"); err != nil {
			return nil, err
		}
		tombaSetOptional(query, input, "firstName", "first_name")
		tombaSetOptional(query, input, "lastName", "last_name")
	case "tomba.email_verifier":
		path = "/email-verifier"
		if err := tombaSetRequiredString(query, input, "email", "email"); err != nil {
			return nil, err
		}
	case "tomba.email_sources":
		path = "/email-sources"
		if err := tombaSetRequiredString(query, input, "email", "email"); err != nil {
			return nil, err
		}
	case "tomba.email_count":
		path = "/email-count"
		if err := tombaSetRequiredString(query, input, "domain", "domain"); err != nil {
			return nil, err
		}
	case "tomba.technology":
		path = "/technology"
		if err := tombaSetRequiredString(query, input, "domain", "domain"); err != nil {
			return nil, err
		}
	case "tomba.linkedin":
		path = "/linkedin"
		if err := tombaSetRequiredString(query, input, "url", "url"); err != nil {
			return nil, err
		}
	case "tomba.enrich":
		path = "/enrich"
		if err := tombaSetRequiredString(query, input, "email", "email"); err != nil {
			return nil, err
		}
	case "tomba.search_companies":
		method = http.MethodPost
		path = "/reveal/search"
		queryText := providers.ProviderOptionalString(input, "query")
		filters, _, _ := providers.ProviderObject(input, "filters")
		if queryText == "" && len(filters) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "query or non-empty filters must be provided.")
		}
		bodyMap := map[string]any{}
		if queryText != "" {
			bodyMap["query"] = queryText
		}
		if len(filters) > 0 {
			bodyMap["filters"] = filters
		}
		if page, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
			return nil, err
		} else if ok {
			bodyMap["page"] = page
		}
		body = bodyMap
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"accept":         "application/json",
		"x-tomba-key":    credential.APIKey,
		"x-tomba-secret": credential.APISecret,
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Body: body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, credential.APIKey, credential.APISecret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(tombaStatusError(status, payload), credential.APIKey, credential.APISecret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactAll(
			contract.Errorf(contract.ErrProviderRequest, "Tomba returned invalid JSON."),
			credential.APIKey, credential.APISecret,
		)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Tomba returned an invalid payload.")
	}
	if req.ActionID == "tomba.get_account" {
		return tombaNormalizeAccount(record), nil
	}
	return map[string]any{"raw": record}, nil
}

func tombaStatusError(status int, payload any) error {
	message := "Tomba request failed with HTTP " + strconv.Itoa(status)
	if record, ok := payload.(map[string]any); ok {
		if errors, ok := record["errors"].(map[string]any); ok {
			if text, ok := errors["message"].(string); ok && text != "" {
				message = text
			}
		}
		for _, key := range []string{"message", "error"} {
			if text, ok := record[key].(string); ok && text != "" {
				message = text
			}
		}
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func tombaNormalizeAccount(payload map[string]any) map[string]any {
	data, _ := payload["data"].(map[string]any)
	if data == nil {
		data = map[string]any{}
	}
	email := any(nil)
	if text, ok := data["email"].(string); ok && text != "" {
		email = text
	}
	var userID any
	if id, ok := providers.ProviderInteger(data["user_id"]); ok {
		userID = id
	}
	var planName any
	if pricing, ok := data["pricing"].(map[string]any); ok {
		if name, ok := pricing["name"].(string); ok && name != "" {
			planName = name
		}
	}
	return map[string]any{"email": email, "userId": userID, "planName": planName, "raw": payload}
}

func tombaSetRequiredString(query url.Values, input map[string]any, inputKey, queryKey string) error {
	value, err := providers.ProviderInputString(input, inputKey)
	if err != nil {
		return err
	}
	query.Set(queryKey, value)
	return nil
}

func tombaSetOptional(query url.Values, input map[string]any, inputKey, queryKey string) {
	if value := input[inputKey]; value != nil {
		query.Set(queryKey, providers.ProviderQueryString(value))
	}
}
