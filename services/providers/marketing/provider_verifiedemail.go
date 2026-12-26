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

const verifiedemailAPIBaseURL = "https://api.verified.email"

type verifiedemailExecutor struct {
	client  *http.Client
	baseURL string
}

func NewVerifiedemailExecutor() *verifiedemailExecutor {
	return &verifiedemailExecutor{client: http.DefaultClient, baseURL: verifiedemailAPIBaseURL}
}

func (e *verifiedemailExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "VerifiedEmail", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	var path string
	query := url.Values{}
	switch strings.TrimPrefix(req.ActionID, "verifiedemail.") {
	case "get_entitlements":
		path = "/v1/entitlements"
	case "verify_emails":
		emails, err := providers.ProviderInputStrings(input, "emails")
		if err != nil {
			return nil, err
		}
		path = "/v1/verifications"
		query.Set("email", strings.Join(emails, ","))
	case "list_lists":
		path = "/v1/lists"
		verifiedemailPagination(query, input)
	case "get_list":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		path = "/v1/lists/" + providers.JSEncode(id)
	case "list_downloads":
		path = "/v1/downloads"
		verifiedemailPagination(query, input)
	case "get_download":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		path = "/v1/downloads/" + providers.JSEncode(id)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     providers.ProviderURL(e.baseURL, path, query),
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if decodeErr != nil && (status < 200 || status >= 300) {
		message := providers.ProviderRedactKey(providers.ProviderRESTMessage(raw), secret)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	if record, ok := payload.(map[string]any); ok {
		if errorRecord, ok := record["error"].(map[string]any); ok {
			message := providers.ProviderRedactKey(providers.ProviderErrorMessage(errorRecord), secret)
			if message == "" {
				message = "VerifiedEmail request failed"
			}
			code, _ := providers.ProviderInteger(errorRecord["code"])
			if code == 0 {
				code = status
			}
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(code, message), secret)
		}
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(providers.ProviderRESTMessage(raw), secret)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "VerifiedEmail returned a non-object JSON response.")
	}
	return record, nil
}

func verifiedemailPagination(query url.Values, input map[string]any) {
	for _, key := range []string{"offset", "limit"} {
		if value, ok, err := providers.ProviderOptionalInt(input, key); err == nil && ok {
			query.Set(key, strconv.Itoa(value))
		}
	}
	for _, key := range []string{"sortField", "sortOrder"} {
		if text := providers.ProviderOptionalString(input, key); text != "" {
			query.Set(key, text)
		}
	}
}
