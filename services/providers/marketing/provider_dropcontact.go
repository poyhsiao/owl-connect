package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const dropcontactBaseURL = "https://api.dropcontact.com"

var dropcontactTextFields = []string{
	"email", "first_name", "last_name", "full_name", "phone", "company", "website",
	"num_siren", "linkedin", "siret", "country", "job", "company_linkedin",
}

// dropcontactExecutor implements the Dropcontact enrichment lifecycle actions.
type dropcontactExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDropcontactExecutor() *dropcontactExecutor {
	return &dropcontactExecutor{client: http.DefaultClient, baseURL: dropcontactBaseURL}
}

func (e *dropcontactExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "dropcontact.submit_enrichment":
		return e.submitEnrichment(ctx, req)
	case "dropcontact.get_enrichment_result":
		return e.getEnrichmentResult(ctx, req)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *dropcontactExecutor) submitEnrichment(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	contacts, err := dropcontactContacts(req.Input["data"])
	if err != nil {
		return nil, err
	}
	body := map[string]any{"data": contacts}
	if siren, ok := req.Input["siren"].(bool); ok {
		body["siren"] = siren
	}
	if language := providers.ProviderOptionalString(req.Input, "language"); language != "" {
		body["language"] = language
	}

	payload, err := e.request(ctx, req, http.MethodPost, "/v1/enrich/all", nil, body)
	if err != nil {
		return nil, err
	}

	return dropcontactNormalizeSubmission(payload)
}

func (e *dropcontactExecutor) getEnrichmentResult(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	requestID, err := providers.ProviderInputString(req.Input, "request_id")
	if err != nil {
		return nil, err
	}
	var query url.Values
	if force, ok := req.Input["forceResults"].(bool); ok && force {
		query = url.Values{"forceResults": {"true"}}
	}

	payload, err := e.request(ctx, req, http.MethodGet, "/v1/enrich/all/"+url.PathEscape(requestID), query, nil)
	if err != nil {
		return nil, err
	}

	return dropcontactNormalizeResult(payload)
}

func (e *dropcontactExecutor) request(
	ctx context.Context,
	req contract.ExecuteRequest,
	method, path string,
	query url.Values,
	body map[string]any,
) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Dropcontact", providers.APIKeyHeader("x-access-token", ""))
	if err != nil {
		return nil, err
	}
	endpoint := e.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	call := providers.ProviderCall{Method: method, URL: endpoint, Headers: map[string]string{auth.HeaderName: auth.HeaderValue}}
	if body != nil {
		call.Body = body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}
	if status < 200 || status >= 300 {
		return nil, dropcontactStatusError(status, providers.ProviderRedactKey(dropcontactErrorMessage(dropcontactPayload(raw)), auth.HeaderValue))
	}
	if strings.TrimSpace(string(raw)) == "" {
		return map[string]any{}, nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Dropcontact returned invalid JSON.")
	}

	return payload, nil
}

func dropcontactPayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return string(raw)
	}

	return payload
}

func dropcontactStatusError(status int, message string) error {
	switch {
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(status, message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return providers.ProviderStatusError(http.StatusBadGateway, message)
	case status >= 400 && status < 500:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func dropcontactErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if record, ok := payload.(map[string]any); ok {
		for _, name := range []string{"message", "reason", "error"} {
			if text, ok := record[name].(string); ok && strings.TrimSpace(text) != "" {
				return strings.TrimSpace(text)
			}
		}
	}

	return ""
}

func dropcontactContacts(value any) ([]any, error) {
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "data must be an array.")
	}
	contacts := make([]any, 0, len(items))
	for index, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "data.%d must be an object.", index)
		}
		contact := make(map[string]any, len(record))
		for name, field := range record {
			contact[name] = field
		}
		for _, field := range dropcontactTextFields {
			if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
				contact[field] = strings.TrimSpace(text)
			}
		}
		hasText := func(name string) bool {
			text, ok := contact[name].(string)

			return ok && text != ""
		}
		hasPersonAndCompany := (hasText("company") || hasText("website")) &&
			((hasText("first_name") && hasText("last_name")) || hasText("full_name"))
		if !hasText("email") && !hasText("linkedin") && !hasPersonAndCompany {
			return nil, contract.Errorf(contract.ErrInvalidInput, "email, linkedin, or a name with company or website is required.")
		}
		contacts = append(contacts, contact)
	}

	return contacts, nil
}

func dropcontactResponseObject(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s was not a JSON object.", label)
	}

	return record, nil
}

func dropcontactNormalizeSubmission(payload any) (map[string]any, error) {
	raw, err := dropcontactResponseObject(payload, "Dropcontact enrichment submission response")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"error":        raw["error"] == true,
		"request_id":   dropcontactStringOrNull(raw["request_id"]),
		"success":      raw["success"] == true,
		"credits_left": dropcontactIntegerOrNull(raw["credits_left"]),
		"raw":          raw,
	}, nil
}

func dropcontactNormalizeResult(payload any) (map[string]any, error) {
	raw, err := dropcontactResponseObject(payload, "Dropcontact enrichment result response")
	if err != nil {
		return nil, err
	}
	errorFlag := raw["error"] == true
	success := raw["success"] == true
	status := "running"
	if errorFlag {
		status = "failed"
	} else if success {
		status = "succeeded"
	}
	data := []any{}
	if items, ok := raw["data"].([]any); ok {
		for _, item := range items {
			if record, ok := item.(map[string]any); ok {
				data = append(data, record)
			}
		}
	}

	return map[string]any{
		"error":        errorFlag,
		"success":      success,
		"status":       status,
		"reason":       dropcontactStringOrNull(raw["reason"]),
		"credits_left": dropcontactIntegerOrNull(raw["credits_left"]),
		"data":         data,
		"raw":          raw,
	}, nil
}

func dropcontactStringOrNull(value any) any {
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}

	return nil
}

func dropcontactIntegerOrNull(value any) any {
	if number, ok := value.(float64); ok && number == float64(int(number)) {
		return int(number)
	}

	return nil
}
