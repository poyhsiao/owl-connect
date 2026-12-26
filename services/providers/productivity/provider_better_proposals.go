package productivity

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

const betterProposalsBaseURL = "https://api.betterproposals.io"

// betterProposalsExecutor implements the Better Proposals read actions.
type betterProposalsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBetterProposalsExecutor() *betterProposalsExecutor {
	return &betterProposalsExecutor{client: http.DefaultClient, baseURL: betterProposalsBaseURL}
}

var betterProposalsListPaths = map[string]string{
	"better_proposals.list_proposals":        "/proposal",
	"better_proposals.list_new_proposals":    "/proposal/new",
	"better_proposals.list_sent_proposals":   "/proposal/sent",
	"better_proposals.list_opened_proposals": "/proposal/opened",
	"better_proposals.list_signed_proposals": "/proposal/signed",
	"better_proposals.list_paid_proposals":   "/proposal/paid",
	"better_proposals.list_templates":        "/template",
	"better_proposals.list_document_types":   "/doctype",
	"better_proposals.list_quotes":           "/quote",
	"better_proposals.list_companies":        "/company",
	"better_proposals.list_currencies":       "/currency",
	"better_proposals.list_merge_tags":       "/settings/merge_tag",
}

var betterProposalsResourcePaths = map[string]string{
	"better_proposals.get_settings":       "/settings",
	"better_proposals.get_brand_settings": "/settings/brand",
	"better_proposals.get_proposal":       "/proposal/",
	"better_proposals.get_template":       "/template/",
	"better_proposals.get_quote":          "/quote/",
	"better_proposals.get_company":        "/company/",
	"better_proposals.get_currency":       "/currency/",
}

func (e *betterProposalsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Better Proposals", providers.APIKeyHeader("Bptoken", ""))
	if err != nil {
		return nil, err
	}

	if path, ok := betterProposalsListPaths[req.ActionID]; ok {
		return e.list(ctx, auth.HeaderValue, secret, path, req.Input)
	}
	if path, ok := betterProposalsResourcePaths[req.ActionID]; ok {
		if strings.HasSuffix(path, "/") {
			id, err := providers.ProviderInputString(req.Input, "id")
			if err != nil {
				return nil, err
			}
			path += url.PathEscape(id)
		}
		return e.resource(ctx, auth.HeaderValue, secret, path)
	}
	switch req.ActionID {
	case "better_proposals.get_proposal_count":
		payload, err := e.request(ctx, auth.HeaderValue, secret, "/proposal/count", nil, false)
		if err != nil {
			return nil, err
		}
		record, err := betterProposalsObject(payload)
		if err != nil {
			return nil, err
		}
		count := betterProposalsCount(record["data"])
		if count == nil {
			count = betterProposalsCount(record)
		}
		out := betterProposalsStatusFields(record)
		out["count"] = count
		out["raw"] = record
		return out, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

// QueryIdentity reads account settings to prove the API key works.
func (e *betterProposalsExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(credential, "Better Proposals", providers.APIKeyHeader("Bptoken", ""))
	if err != nil {
		return "", err
	}
	if _, err := e.request(ctx, auth.HeaderValue, secret, "/settings", nil, true); err != nil {
		return "", err
	}

	return "better-proposals-api-key", nil
}

func (e *betterProposalsExecutor) list(ctx context.Context, token, secret, path string, input map[string]any) (any, error) {
	query := url.Values{}
	for _, name := range []string{"page", "per_page"} {
		if value, ok, err := providers.ProviderOptionalInt(input, name); err != nil {
			return nil, err
		} else if ok {
			if value < 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
			}
			query.Set(name, strconv.Itoa(value))
		}
	}
	if value := strings.TrimSpace(providers.ProviderOptionalString(input, "document_type_id")); value != "" {
		query.Set("document_type_id", value)
	}
	payload, err := e.request(ctx, token, secret, path, query, false)
	if err != nil {
		return nil, err
	}
	record, err := betterProposalsObject(payload)
	if err != nil {
		return nil, err
	}
	out := betterProposalsStatusFields(record)
	out["items"] = betterProposalsItems(record["data"])
	out["raw"] = record
	return out, nil
}

func (e *betterProposalsExecutor) resource(ctx context.Context, token, secret, path string) (any, error) {
	payload, err := e.request(ctx, token, secret, path, nil, false)
	if err != nil {
		return nil, err
	}
	record, err := betterProposalsObject(payload)
	if err != nil {
		return nil, err
	}
	out := betterProposalsStatusFields(record)
	if resource, ok := record["data"].(map[string]any); ok {
		out["resource"] = resource
	} else {
		out["resource"] = nil
	}
	out["raw"] = record

	return out, nil
}

func (e *betterProposalsExecutor) request(ctx context.Context, token, secret, path string, query url.Values, validate bool) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Bptoken": token},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	var payload any
	if text := strings.TrimSpace(string(raw)); text != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "better_proposals returned invalid JSON")
		}
	} else {
		payload = map[string]any{}
	}
	if status < 200 || status >= 300 {
		return nil, betterProposalsStatusError(status, payload, validate, secret)
	}

	return payload, nil
}

func betterProposalsStatusError(status int, payload any, validate bool, secret string) error {
	message := providers.ProviderRedactKey(betterProposalsErrorMessage(payload), secret)
	if message == "" {
		message = "better_proposals request failed with status " + strconv.Itoa(status)
	}
	switch {
	case status == http.StatusTooManyRequests:
		return providers.ProviderStatusError(status, message)
	case validate && (status == http.StatusUnauthorized || status == http.StatusForbidden):
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	case status == http.StatusUnauthorized || status == http.StatusForbidden:
		return providers.ProviderStatusError(status, message)
	case status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func betterProposalsErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return strings.TrimSpace(text)
	}
	record, _ := payload.(map[string]any)
	data, _ := record["data"].(map[string]any)
	for _, key := range []string{"message", "error"} {
		if message, ok := record[key].(string); ok && message != "" {
			return message
		}
	}
	for _, key := range []string{"message", "error"} {
		if message, ok := data[key].(string); ok && message != "" {
			return message
		}
	}

	return ""
}

func betterProposalsObject(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "better_proposals returned invalid JSON")
	}

	return record, nil
}

func betterProposalsItems(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	objects := make([]any, 0, len(items))
	for _, item := range items {
		if object, ok := item.(map[string]any); ok {
			objects = append(objects, object)
		}
	}

	return objects
}

func betterProposalsCount(value any) any {
	if number, ok := value.(float64); ok && number == float64(int(number)) {
		return number
	}
	record, _ := value.(map[string]any)
	for _, key := range []string{"count", "total", "proposals"} {
		if number, ok := record[key].(float64); ok && number == float64(int(number)) {
			return number
		}
	}

	return nil
}

func betterProposalsStatusFields(record map[string]any) map[string]any {
	status, _ := record["status"].(string)
	message, _ := record["message"].(string)
	out := map[string]any{"status": nil, "message": nil}
	if status != "" {
		out["status"] = status
	}
	if message != "" {
		out["message"] = message
	}

	return out
}

type betterProposalsProxy struct {
	baseURL string
	forward *providers.HTTPProxyExecutor
}

func NewBetterProposalsProxy() *betterProposalsProxy {
	return &betterProposalsProxy{
		baseURL: betterProposalsBaseURL,
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize:        func(apiKey string) (string, string) { return "Bptoken", apiKey },
			Headers: func(string) map[string]string {
				return map[string]string{"accept": "application/json"}
			},
		},
	}
}

func (p *betterProposalsProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Better Proposals")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Better Proposals Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	response, err := p.forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}

	return response, nil
}
