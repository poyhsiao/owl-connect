package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const bitlyBaseURL = "https://api-ssl.bitly.com/v4"

// bitlyExecutor implements the Bitly user, group and Bitlink actions.
type bitlyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBitlyExecutor() *bitlyExecutor {
	return &bitlyExecutor{client: http.DefaultClient, baseURL: bitlyBaseURL}
}

func (e *bitlyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "bitly.get_user", "bitly.list_groups", "bitly.get_group", "bitly.shorten_link", "bitly.get_bitlink", "bitly.update_bitlink":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Bitly", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	path := ""
	output := ""
	var query url.Values
	var body any
	switch req.ActionID {
	case "bitly.get_user":
		path, output = "/user", "user"
	case "bitly.list_groups":
		path, output = "/groups", "groups"
		if organization := providers.ProviderOptionalString(req.Input, "organizationGuid"); organization != "" {
			query = url.Values{"organization_guid": {organization}}
		}
	case "bitly.get_group":
		groupGuid, err := providers.ProviderInputString(req.Input, "groupGuid")
		if err != nil {
			return nil, err
		}
		path, output = "/groups/"+providers.JSEncode(groupGuid), "group"
	case "bitly.shorten_link":
		longURL, err := providers.ProviderInputString(req.Input, "longUrl")
		if err != nil {
			return nil, err
		}
		payload := map[string]any{"long_url": longURL}
		if domain := providers.ProviderOptionalString(req.Input, "domain"); domain != "" {
			payload["domain"] = domain
		}
		if group := providers.ProviderOptionalString(req.Input, "groupGuid"); group != "" {
			payload["group_guid"] = group
		}
		if force, ok := req.Input["forceNewLink"].(bool); ok {
			payload["force_new_link"] = force
		}
		method, path, body, output = http.MethodPost, "/shorten", payload, "bitlink"
	case "bitly.get_bitlink":
		bitlink, err := providers.ProviderInputString(req.Input, "bitlink")
		if err != nil {
			return nil, err
		}
		path, output = "/bitlinks/"+bitlyEncodeBitlink(bitlink), "bitlink"
	case "bitly.update_bitlink":
		bitlink, err := providers.ProviderInputString(req.Input, "bitlink")
		if err != nil {
			return nil, err
		}
		payload := map[string]any{}
		if title := providers.ProviderOptionalString(req.Input, "title"); title != "" {
			payload["title"] = title
		}
		if archived, ok := req.Input["archived"].(bool); ok {
			payload["archived"] = archived
		}
		if tags, ok := req.Input["tags"].([]any); ok {
			payload["tags"] = tags
		}
		if longURL := providers.ProviderOptionalString(req.Input, "longUrl"); longURL != "" {
			payload["long_url"] = longURL
		}
		if expiration := providers.ProviderOptionalString(req.Input, "expirationAt"); expiration != "" {
			payload["expiration_at"] = expiration
		}
		if len(payload) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "At least one of title, archived, tags, longUrl, or expirationAt is required.")
		}
		method, path, body, output = http.MethodPatch, "/bitlinks/"+bitlyEncodeBitlink(bitlink), payload, "bitlink"
	}

	target := e.baseURL + path
	if query != nil {
		target += "?" + query.Encode()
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

	payload, parseErr := bitlyPayload(raw, status)
	if parseErr != nil {
		return nil, parseErr
	}
	if status < 200 || status >= 300 {
		return nil, bitlyStatusError(status, providers.ProviderRedactKey(bitlyErrorMessage(payload), secret))
	}

	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "bitly %s returned no object", output)
	}
	if output == "groups" {
		if _, ok := record["groups"].([]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "bitly returned invalid groups payload")
		}

		return map[string]any{"groups": record["groups"]}, nil
	}

	return map[string]any{output: record}, nil
}

func bitlyEncodeBitlink(value string) string {
	segments := strings.Split(value, "/")
	for index, segment := range segments {
		segments[index] = providers.JSEncode(segment)
	}

	return strings.Join(segments, "/")
}

func bitlyPayload(raw []byte, status int) (any, error) {
	if strings.TrimSpace(string(raw)) == "" {
		return nil, nil
	}

	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		if status == http.StatusTooManyRequests {
			return nil, providers.ProviderStatusError(status, "bitly returned invalid JSON")
		}
		message := strings.TrimSpace(string(raw))
		if len(message) > 200 {
			message = message[:200]
		}

		return nil, contract.Errorf(contract.ErrProviderRequest, "bitly returned invalid JSON: %s", message)
	}

	return value, nil
}

func bitlyStatusError(status int, message string) error {
	if strings.TrimSpace(message) == "" {
		message = http.StatusText(status)
	}
	switch status {
	case http.StatusTooManyRequests:
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	case http.StatusBadRequest, http.StatusPaymentRequired, http.StatusNotFound, http.StatusConflict,
		http.StatusGone, http.StatusExpectationFailed, http.StatusUnprocessableEntity:
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func bitlyErrorMessage(payload any) string {
	if text, ok := payload.(string); ok {
		return text
	}

	body, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if errors, ok := body["errors"].([]any); ok && len(errors) > 0 {
		if first, ok := errors[0].(map[string]any); ok {
			for _, field := range []string{"message", "error_code"} {
				if text, ok := first[field].(string); ok && text != "" {
					return text
				}
			}
		}
	}
	for _, field := range []string{"description", "message", "resource"} {
		if text, ok := body[field].(string); ok && text != "" {
			return text
		}
	}

	return ""
}
