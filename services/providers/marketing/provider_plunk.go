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

const plunkAPIBaseURL = "https://next-api.useplunk.com"

type plunkExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPlunkExecutor() *plunkExecutor {
	return &plunkExecutor{client: http.DefaultClient, baseURL: plunkAPIBaseURL}
}

func (e *plunkExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Plunk", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	var method, path string
	var query url.Values
	var body any
	switch req.ActionID {
	case "plunk.send_email":
		to := req.Input["to"]
		if to == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "to is required.")
		}
		if text, ok := to.(string); ok && strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "to must be a non-empty string.")
		}
		subject := providers.ProviderOptionalString(req.Input, "subject")
		bodyText := providers.ProviderOptionalString(req.Input, "body")
		template := providers.ProviderOptionalString(req.Input, "template")
		if strings.TrimSpace(template) == "" && (strings.TrimSpace(subject) == "" || strings.TrimSpace(bodyText) == "") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "template or both subject and body are required.")
		}
		method, path = http.MethodPost, "/v1/send"
		body = providers.ProviderPickMap(req.Input, "to", "subject", "body", "template", "from",
			"subscribed", "data", "headers", "reply")
	case "plunk.track_event":
		if _, err := providers.ProviderInputString(req.Input, "email"); err != nil {
			return nil, err
		}
		if _, err := providers.ProviderInputString(req.Input, "event"); err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/v1/track"
		body = providers.ProviderPickMap(req.Input, "email", "event", "subscribed", "data")
	case "plunk.verify_email":
		method, path = http.MethodPost, "/v1/verify"
		body = providers.ProviderPickMap(req.Input, "email")
	case "plunk.create_contact":
		if _, err := providers.ProviderInputString(req.Input, "email"); err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/contacts"
		body = providers.ProviderPickMap(req.Input, "email", "subscribed", "data")
	case "plunk.list_contacts":
		method, path = http.MethodGet, "/contacts"
		query = url.Values{}
		for _, name := range []string{"cursor", "search"} {
			if value := providers.ProviderOptionalString(req.Input, name); value != "" {
				query.Set(name, value)
			}
		}
		if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			if limit <= 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be a positive integer.")
			}
			query.Set("limit", strconv.Itoa(limit))
		}
	case "plunk.get_contact", "plunk.update_contact", "plunk.delete_contact":
		contactID, err := providers.ProviderInputString(req.Input, "contactId")
		if err != nil {
			return nil, err
		}
		path = "/contacts/" + providers.JSEncode(contactID)
		switch req.ActionID {
		case "plunk.get_contact":
			method = http.MethodGet
		case "plunk.update_contact":
			method = http.MethodPatch
			body = providers.ProviderPickMap(req.Input, "email", "subscribed", "data")
		case "plunk.delete_contact":
			method = http.MethodDelete
		}
	default:
		return nil, contract.Errorf(contract.ErrInvalidInput, "Unknown plunk action: %s", req.ActionID)
	}

	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue},
		Body:    body,
	}
	raw, status, err := providers.ProviderRESTCall(ctx, e.client, call, "Plunk", secret, false)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNoContent || len(strings.TrimSpace(string(raw))) == 0 {
		if req.ActionID == "plunk.delete_contact" {
			return map[string]any{"deleted": true}, nil
		}
		return map[string]any{}, nil
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	return value, nil
}
