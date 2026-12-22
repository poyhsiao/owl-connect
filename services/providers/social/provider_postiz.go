package social

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const postizBaseURL = "https://api.postiz.com/public/v1"

// PostizExecutor implements the Postiz integration, post and upload actions.
type PostizExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewPostizExecutor() *PostizExecutor {
	return &PostizExecutor{}
}

func (e *PostizExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return postizBaseURL
}

func (e *PostizExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *PostizExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "postiz.list_integrations", "postiz.list_posts", "postiz.upload_from_url", "postiz.create_post":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "Postiz", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "postiz.list_integrations":
		query := url.Values{}
		if group := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "group")); group != "" {
			query.Set("group", group)
		}
		payload, err := e.request(ctx, auth, http.MethodGet, "/integrations", query, nil)
		if err != nil {
			return nil, err
		}
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Postiz returned invalid integrations")
		}

		return items, nil
	case "postiz.list_posts":
		query := url.Values{}
		for _, name := range []string{"startDate", "endDate", "customer"} {
			if value := strings.TrimSpace(providers.ProviderOptionalString(req.Input, name)); value != "" {
				query.Set(name, value)
			}
		}
		payload, err := e.request(ctx, auth, http.MethodGet, "/posts", query, nil)
		if err != nil {
			return nil, err
		}

		return postizRecord(payload, "Postiz posts")
	case "postiz.upload_from_url":
		payload, err := e.request(ctx, auth, http.MethodPost, "/upload-from-url", nil, map[string]any{"url": req.Input["url"]})
		if err != nil {
			return nil, err
		}

		return postizRecord(payload, "Postiz uploaded media")
	default:
		payload, err := e.request(ctx, auth, http.MethodPost, "/posts", nil, req.Input)
		if err != nil {
			return nil, err
		}
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Postiz returned invalid created posts")
		}

		return items, nil
	}
}

func (e *PostizExecutor) request(ctx context.Context, auth providers.APIKeyAuth, method, path string, query url.Values, body any) (any, error) {
	endpoint := e.baseURL() + path
	if encoded := query.Encode(); encoded != "" {
		endpoint += "?" + encoded
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method:  method,
		URL:     endpoint,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, err
	}

	var payload any
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			if status >= 200 && status < 300 {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Postiz returned invalid JSON")
			}
			payload = string(raw)
		}
	}
	if status < 200 || status >= 300 {
		message := ""
		if record, ok := payload.(map[string]any); ok {
			for _, field := range []string{"message", "error"} {
				if text, ok := record[field].(string); ok && text != "" {
					message = text
					break
				}
			}
		}
		if message == "" {
			if text, ok := payload.(string); ok {
				message = strings.TrimSpace(text)
			}
		}
		if message == "" {
			message = fmt.Sprintf("Postiz request failed with HTTP %d", status)
		}

		return nil, providers.ProviderStatusError(status, message)
	}

	return payload, nil
}

func postizRecord(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s is not an object", label)
	}

	return record, nil
}
