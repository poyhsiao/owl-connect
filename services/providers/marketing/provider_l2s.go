package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const l2sAPIBaseURL = "https://api.l2s.is"

// l2sExecutor implements the L2S URL shortening and detail actions.
type l2sExecutor struct {
	client  *http.Client
	baseURL string
}

func NewL2SExecutor() *l2sExecutor {
	return &l2sExecutor{client: http.DefaultClient, baseURL: l2sAPIBaseURL}
}

func (e *l2sExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "L2S", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var method, path string
	var body any
	switch req.ActionID {
	case "l2s.shorten_url":
		method, path = http.MethodPost, "/url"
		body, err = l2sURLBody(req.Input)
	case "l2s.get_url_details":
		var id string
		id, err = providers.ProviderInputString(req.Input, "id")
		method, path = http.MethodGet, "/url/"+url.PathEscape(id)
	case "l2s.update_url_details":
		var id string
		id, err = providers.ProviderInputString(req.Input, "id")
		if err == nil {
			if _, urlErr := providers.ProviderInputString(req.Input, "url"); urlErr != nil {
				err = urlErr
			}
		}
		method, path = http.MethodPut, "/url/"+url.PathEscape(id)
		if err == nil {
			body, err = l2sURLBody(req.Input)
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if err != nil {
		return nil, err
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "L2S")
	}

	return providers.ProviderJSONValue(raw)
}

func l2sURLBody(input map[string]any) (map[string]any, error) {
	if _, err := providers.ProviderInputString(input, "url"); err != nil {
		return nil, err
	}
	body := map[string]any{"url": input["url"]}
	for _, key := range []string{"customKey", "utmSource", "utmMedium", "utmCampaign", "utmTerm", "utmContent", "title"} {
		if value := strings.TrimSpace(providers.ProviderOptionalString(input, key)); value != "" {
			body[key] = value
		}
	}
	if rawTags, ok := input["tags"].([]any); ok {
		tags := make([]string, 0, len(rawTags))
		for _, item := range rawTags {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				tags = append(tags, strings.TrimSpace(text))
			}
		}
		if len(tags) > 0 {
			body["tags"] = tags
		}
	}

	return body, nil
}
