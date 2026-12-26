package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const emailableAPIBaseURL = "https://api.emailable.com"

type emailableExecutor struct {
	client  *http.Client
	baseURL string
}

func NewEmailableExecutor() *emailableExecutor {
	return &emailableExecutor{client: http.DefaultClient, baseURL: emailableAPIBaseURL}
}

func (e *emailableExecutor) request(ctx context.Context, apiKey, secret, method, path string, query url.Values, body any) (map[string]any, error) {
	endpoint := e.baseURL + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: endpoint, Body: body,
		Headers: map[string]string{"authorization": apiKey},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(err, apiKey), secret)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "error", "status")
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		if status == 402 || status == 429 || status == 249 {
			return nil, providers.ProviderRedactError(providers.ProviderRedactError(&contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}, apiKey), secret)
		}
		return nil, providers.ProviderRedactError(providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey), secret)
	}
	record, err := providers.ProviderJSONObject(raw, "Emailable")
	if err != nil {
		return nil, err
	}

	return record, nil
}

func (e *emailableExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Emailable", providers.APIKeyHeader("authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	apiKey := auth.HeaderValue
	_ = secret
	input := req.Input

	switch req.ActionID {
	case "emailable.get_account_info":
		record, err := e.request(ctx, apiKey, secret, http.MethodGet, "/v1/account", nil, nil)
		if err != nil {
			return nil, err
		}
		owner, _ := record["owner_email"].(string)
		credits, ok := record["available_credits"].(float64)
		if owner == "" || !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Emailable account response did not include owner_email and available_credits.")
		}

		return map[string]any{"owner_email": owner, "available_credits": credits}, nil
	case "emailable.verify_email":
		email, err := providers.ProviderInputString(input, "email")
		if err != nil {
			return nil, err
		}
		record, err := e.request(ctx, apiKey, secret, http.MethodGet, "/v1/verify", url.Values{"email": {email}}, nil)
		if err != nil {
			return nil, err
		}

		return emailableNormalizeVerification(record)
	case "emailable.verify_batch_emails":
		emails, ok, err := providers.ProviderStringList(input, "emails")
		if err != nil || !ok || len(emails) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "emails must be an array of strings.")
		}
		record, err := e.request(ctx, apiKey, secret, http.MethodPost, "/v1/batch", nil, map[string]any{"emails": strings.Join(emails, ",")})
		if err != nil {
			return nil, err
		}
		id, _ := record["id"].(string)
		message, _ := record["message"].(string)
		if id == "" || message == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Emailable batch response did not include id and message.")
		}

		return map[string]any{"id": id, "message": message}, nil
	case "emailable.get_batch_status":
		batchID, err := providers.ProviderInputString(input, "batch_id")
		if err != nil {
			return nil, err
		}
		record, err := e.request(ctx, apiKey, secret, http.MethodGet, "/v1/batch", url.Values{"id": {batchID}}, nil)
		if err != nil {
			return nil, err
		}
		id, _ := record["id"].(string)
		message, _ := record["message"].(string)
		if id == "" || message == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Emailable batch response did not include id and message.")
		}
		result := map[string]any{"id": id, "message": message}
		for field, key := range map[string]string{"processed": "processed", "total": "total", "download_file": "download_file"} {
			if value, ok := record[key]; ok {
				result[field] = value
			}
		}
		for field, key := range map[string]string{"total_counts": "total_counts", "reason_counts": "reason_counts"} {
			if value, ok := record[key].(map[string]any); ok {
				result[field] = value
			}
		}
		if items, ok := record["emails"].([]any); ok {
			normalized := make([]map[string]any, 0, len(items))
			for _, item := range items {
				object, ok := item.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Emailable batch email is not an object.")
				}
				verification, err := emailableNormalizeVerification(object)
				if err != nil {
					return nil, err
				}
				normalized = append(normalized, verification)
			}
			result["emails"] = normalized
		}

		return result, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Unknown Emailable action %q.", req.ActionID)
	}
}

func emailableNormalizeVerification(record map[string]any) (map[string]any, error) {
	email, _ := record["email"].(string)
	state, _ := record["state"].(string)
	reason, _ := record["reason"].(string)
	if email == "" || state == "" || reason == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Emailable response did not include email, state, and reason.")
	}
	result := map[string]any{"email": email, "state": state, "reason": reason}
	for _, key := range []string{"score", "user", "domain", "free", "role", "accept_all", "disposable", "did_you_mean", "mx_record", "smtp_provider", "no_reply", "mailbox_full", "first_name", "last_name", "full_name", "gender", "tag", "duration"} {
		if value, ok := record[key]; ok {
			result[key] = value
		}
	}

	return result, nil
}

type emailableProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewEmailableProxy() *emailableProxy {
	return &emailableProxy{
		forward: &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
		baseURL: emailableAPIBaseURL,
	}
}

func (p *emailableProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Emailable", providers.APIKeyHeader("authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	apiKey := auth.HeaderValue
	forward := *p.forward
	forward.Authorize = nil
	forward.Headers = func(string) map[string]string { return map[string]string{"authorization": apiKey} }
	raw, _ := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": secret})
	req.Credentials = string(raw)
	response, err := forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	response.Body = []byte(providers.ProviderRedactKey(string(response.Body), secret))

	return response, nil
}
