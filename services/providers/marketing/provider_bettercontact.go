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

const bettercontactBaseURL = "https://app.bettercontact.rocks/api/v2"

type bettercontactCredential struct {
	AccountEmail string `json:"accountEmail"`
}

// bettercontactExecutor implements the BetterContact balance and enrichment
// actions.
type bettercontactExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBettercontactExecutor() *bettercontactExecutor {
	return &bettercontactExecutor{client: http.DefaultClient, baseURL: bettercontactBaseURL}
}

func (e *bettercontactExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "bettercontact.get_account_balance", "bettercontact.submit_enrichment", "bettercontact.get_enrichment_result":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "BetterContact", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "bettercontact.get_account_balance":
		email := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "email"))
		if email == "" {
			email = bettercontactAccountEmail(req.Credentials)
		}
		if email == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "accountEmail is required in the connection or action input.")
		}
		query := url.Values{}
		query.Set("email", email)
		query.Set("api_key", secret)
		payload, err := e.request(ctx, http.MethodGet, "/account", query, nil, auth, secret)
		if err != nil {
			return nil, err
		}
		credits, ok := bettercontactInteger(payload["credits_left"])
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "BetterContact returned invalid credits_left.")
		}
		accountEmail, ok := bettercontactNonEmptyString(payload["email"])
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "BetterContact returned invalid email.")
		}
		success := true
		if value, ok := payload["success"].(bool); ok {
			success = value
		}

		return map[string]any{"success": success, "creditsLeft": credits, "email": accountEmail, "raw": payload}, nil
	case "bettercontact.submit_enrichment":
		leads, err := bettercontactLeadPayload(req.Input["leads"])
		if err != nil {
			return nil, err
		}
		enrichEmail, err := bettercontactRequiredBool(req.Input, "enrichEmailAddress")
		if err != nil {
			return nil, err
		}
		enrichPhone, err := bettercontactRequiredBool(req.Input, "enrichPhoneNumber")
		if err != nil {
			return nil, err
		}
		body := map[string]any{
			"data":                 leads,
			"enrich_email_address": enrichEmail,
			"enrich_phone_number":  enrichPhone,
		}
		if value := providers.ProviderOptionalString(req.Input, "webhookUrl"); value != "" {
			parsed, err := url.Parse(value)
			if err != nil || parsed.Scheme != "https" || parsed.Host == "" || !parsed.IsAbs() {
				return nil, contract.Errorf(contract.ErrInvalidInput, "webhookUrl must be an absolute https URL.")
			}
			if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "webhookUrl must target a public host.")
			}
			body["webhook"] = value
		}
		if value := providers.ProviderOptionalString(req.Input, "processFlowId"); value != "" {
			body["process_flow"] = value
		}
		payload, err := e.request(ctx, http.MethodPost, "/async", nil, body, auth, secret)
		if err != nil {
			return nil, err
		}
		requestID, ok := bettercontactNonEmptyString(payload["id"])
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "BetterContact returned invalid id.")
		}
		message, ok := bettercontactNonEmptyString(payload["message"])
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "BetterContact returned invalid message.")
		}
		success := true
		if value, ok := payload["success"].(bool); ok {
			success = value
		}

		return map[string]any{"success": success, "requestId": requestID, "message": message}, nil
	default: // bettercontact.get_enrichment_result
		requestID, err := providers.ProviderInputString(req.Input, "requestId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, http.MethodGet, "/async/"+providers.JSEncode(requestID), nil, nil, auth, secret)
		if err != nil {
			return nil, err
		}
		id, ok := bettercontactNonEmptyString(payload["id"])
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "BetterContact returned invalid id.")
		}
		status, ok := bettercontactNonEmptyString(payload["status"])
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "BetterContact returned invalid status.")
		}
		var creditsConsumed, creditsLeft any
		if value, ok := bettercontactInteger(payload["credits_consumed"]); ok {
			creditsConsumed = value
		}
		if value, ok := bettercontactInteger(payload["credits_left"]); ok {
			creditsLeft = value
		}

		return map[string]any{
			"requestId":       id,
			"status":          status,
			"creditsConsumed": creditsConsumed,
			"creditsLeft":     creditsLeft,
			"summary":         bettercontactSummary(payload["summary"]),
			"results":         bettercontactResults(payload["data"]),
			"raw":             payload,
		}, nil
	}
}

func (e *bettercontactExecutor) request(ctx context.Context, method, path string, query url.Values, body any, auth providers.APIKeyAuth, secret string) (map[string]any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	var payload any
	if len(strings.TrimSpace(string(raw))) == 0 {
		payload = map[string]any{}
	} else if parsed, parseErr := providers.ProviderJSONValue(raw); parseErr != nil {
		payload = strings.TrimSpace(string(raw))
	} else {
		payload = parsed
	}
	if status < 200 || status >= 300 {
		return nil, bettercontactStatusError(status, providers.ProviderRedactKey(bettercontactErrorMessage(payload), secret))
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "BetterContact returned an invalid payload.")
	}

	return record, nil
}

func bettercontactAccountEmail(credentials string) string {
	var credential bettercontactCredential
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return ""
	}

	return strings.TrimSpace(credential.AccountEmail)
}

func bettercontactLeadPayload(value any) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "leads must be an array.")
	}
	leads := make([]any, 0, len(items))
	for _, item := range items {
		lead, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "each lead must be an object.")
		}
		mapped := map[string]any{}
		for inputName, field := range map[string]string{
			"firstName": "first_name", "lastName": "last_name", "company": "company",
			"companyDomain": "company_domain", "linkedinUrl": "linkedin_url",
		} {
			if text, ok := bettercontactNonEmptyString(lead[inputName]); ok {
				mapped[field] = text
			}
		}
		if custom, ok := lead["customFields"].(map[string]any); ok {
			mapped["custom_fields"] = custom
		}
		leads = append(leads, mapped)
	}

	return leads, nil
}

func bettercontactRequiredBool(input map[string]any, name string) (bool, error) {
	value, ok := input[name].(bool)
	if !ok {
		return false, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", name)
	}

	return value, nil
}

func bettercontactSummary(value any) any {
	summary, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	out := map[string]any{}
	for field, source := range map[string]string{
		"total": "total", "valid": "valid", "catchAll": "catch_all",
		"catchAllSafe": "catch_all_safe", "catchAllNotSafe": "catch_all_not_safe",
		"undeliverable": "undeliverable", "notFound": "not_found",
	} {
		if number, ok := bettercontactInteger(summary[source]); ok {
			out[field] = number
		} else {
			out[field] = nil
		}
	}

	return out
}

func bettercontactResults(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	results := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			continue
		}
		var enriched any
		if value, ok := record["enriched"].(bool); ok {
			enriched = value
		}
		results = append(results, map[string]any{
			"enriched":                  enriched,
			"emailProvider":             bettercontactNullableString(record["email_provider"]),
			"contactFirstName":          bettercontactNullableString(record["contact_first_name"]),
			"contactLastName":           bettercontactNullableString(record["contact_last_name"]),
			"contactEmailAddress":       bettercontactNullableString(record["contact_email_address"]),
			"contactEmailAddressStatus": bettercontactNullableString(record["contact_email_address_status"]),
			"contactGender":             bettercontactNullableString(record["contact_gender"]),
			"contactJobTitle":           bettercontactNullableString(record["contact_job_title"]),
			"raw":                       record,
		})
	}

	return results
}

func bettercontactNullableString(value any) any {
	if value == nil {
		return nil
	}
	if text, ok := bettercontactNonEmptyString(value); ok {
		return text
	}

	return nil
}

func bettercontactInteger(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		if typed == float64(int(typed)) {
			return int(typed), true
		}
	case int:
		return typed, true
	case string:
		if strings.TrimSpace(typed) == "" {
			return 0, false
		}
		parsed, err := strconv.ParseFloat(strings.TrimSpace(typed), 64)
		if err == nil && parsed == float64(int(parsed)) {
			return int(parsed), true
		}
	}

	return 0, false
}

func bettercontactNonEmptyString(value any) (string, bool) {
	text, ok := value.(string)
	if !ok {
		return "", false
	}
	text = strings.TrimSpace(text)

	return text, text != ""
}

func bettercontactErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		if trimmed, ok := bettercontactNonEmptyString(text); ok {
			return trimmed
		}
	}
	record, _ := payload.(map[string]any)
	for _, name := range []string{"error", "message", "detail"} {
		if text, ok := bettercontactNonEmptyString(record[name]); ok {
			return text
		}
	}

	return ""
}

func bettercontactStatusError(status int, message string) error {
	if strings.TrimSpace(message) == "" {
		message = "BetterContact request failed with status " + strconv.Itoa(status)
	}
	switch status {
	case http.StatusBadRequest, http.StatusNotFound, http.StatusNotAcceptable, http.StatusUnprocessableEntity:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

// bettercontactProxy forwards caller requests to the BetterContact API with
// the connection's x-api-key.
type bettercontactProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewBettercontactProxy() *bettercontactProxy {
	return &bettercontactProxy{forward: &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Headers: func(apiKey string) map[string]string {
			return map[string]string{"x-api-key": apiKey, "accept": "application/json"}
		},
	}}
}

func (p *bettercontactProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "BetterContact")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": bettercontactBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The BetterContact Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
