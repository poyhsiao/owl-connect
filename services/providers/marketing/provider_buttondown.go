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

const buttondownBaseURL = "https://api.buttondown.com/v1"

// buttondownExecutor implements the Buttondown newsletter, subscriber and tag
// actions.
type buttondownExecutor struct {
	client  *http.Client
	baseURL string
}

func NewButtondownExecutor() *buttondownExecutor {
	return &buttondownExecutor{client: http.DefaultClient, baseURL: buttondownBaseURL}
}

func (e *buttondownExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "buttondown.get_account", "buttondown.list_newsletters", "buttondown.list_subscribers",
		"buttondown.get_subscriber", "buttondown.create_subscriber", "buttondown.update_subscriber",
		"buttondown.delete_subscriber", "buttondown.list_tags", "buttondown.create_tag",
		"buttondown.get_tag", "buttondown.update_tag", "buttondown.delete_tag":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Buttondown", providers.APIKeyHeader("Authorization", "Token "))
	if err != nil {
		return nil, err
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	input := req.Input

	switch req.ActionID {
	case "buttondown.get_account":
		payload, err := e.call(ctx, secret, http.MethodGet, "/accounts/me", nil, nil, headers)
		if err != nil {
			return nil, err
		}
		return buttondownObject(payload, "Buttondown account")

	case "buttondown.list_newsletters":
		query := url.Values{}
		if err := buttondownPagination(query, input); err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, secret, http.MethodGet, "/newsletters", query, nil, headers)
		if err != nil {
			return nil, err
		}
		return buttondownPageOutput(payload, "Buttondown newsletters page", "newsletters", buttondownNewsletter)

	case "buttondown.list_subscribers":
		query := url.Values{}
		if err := buttondownPagination(query, input); err != nil {
			return nil, err
		}
		for _, name := range []string{"email_address", "type", "date__start", "date__end"} {
			if value := providers.ProviderOptionalString(input, name); value != "" {
				query.Set(name, value)
			}
		}
		buttondownQueryList(query, "tag", input["tag"])
		payload, err := e.call(ctx, secret, http.MethodGet, "/subscribers", query, nil, headers)
		if err != nil {
			return nil, err
		}
		return buttondownPageOutput(payload, "Buttondown subscribers page", "subscribers", buttondownSubscriber)

	case "buttondown.get_subscriber":
		id, err := providers.ProviderInputString(input, "id_or_email")
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, secret, http.MethodGet, "/subscribers/"+providers.JSEncode(id), nil, nil, headers)
		if err != nil {
			return nil, err
		}
		subscriber, err := buttondownSubscriber(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"subscriber": subscriber}, nil

	case "buttondown.create_subscriber":
		body := map[string]any{}
		for _, name := range []string{"metadata", "tags", "type", "ip_address"} {
			if value, ok := input[name]; ok {
				body[name] = value
			}
		}
		for _, name := range []string{"email_address", "notes", "referrer_url", "utm_campaign", "utm_medium", "utm_source"} {
			if value, ok := input[name].(string); ok {
				body[name] = value
			}
		}
		if value, ok := input["collision_behavior"].(string); ok {
			headers["X-Buttondown-Collision-Behavior"] = value
		}
		if value, ok := input["bypass_firewall"].(bool); ok {
			headers["X-Buttondown-Bypass-Firewall"] = strconv.FormatBool(value)
		}
		payload, err := e.call(ctx, secret, http.MethodPost, "/subscribers", nil, body, headers)
		if err != nil {
			return nil, err
		}
		subscriber, err := buttondownSubscriber(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"subscriber": subscriber}, nil

	case "buttondown.update_subscriber":
		id, err := providers.ProviderInputString(input, "id_or_email")
		if err != nil {
			return nil, err
		}
		body := map[string]any{}
		for _, name := range []string{
			"commenting_disabled", "email_address", "notes", "metadata", "tags",
			"referrer_url", "type", "unsubscription_reason",
		} {
			if value, ok := input[name]; ok {
				body[name] = value
			}
		}
		payload, err := e.call(ctx, secret, http.MethodPatch, "/subscribers/"+providers.JSEncode(id), nil, body, headers)
		if err != nil {
			return nil, err
		}
		subscriber, err := buttondownSubscriber(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"subscriber": subscriber}, nil

	case "buttondown.delete_subscriber":
		id, err := providers.ProviderInputString(input, "id_or_email")
		if err != nil {
			return nil, err
		}
		if _, err := e.call(ctx, secret, http.MethodDelete, "/subscribers/"+providers.JSEncode(id), nil, nil, headers); err != nil {
			return nil, err
		}
		return map[string]any{"id_or_email": id, "deleted": true}, nil

	case "buttondown.list_tags":
		query := url.Values{}
		if err := buttondownPagination(query, input); err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, secret, http.MethodGet, "/tags", query, nil, headers)
		if err != nil {
			return nil, err
		}
		return buttondownPageOutput(payload, "Buttondown tags page", "tags", buttondownTag)

	case "buttondown.create_tag":
		body := map[string]any{}
		for _, name := range []string{"description", "public_description"} {
			if value, ok := input[name]; ok {
				body[name] = value
			}
		}
		for _, name := range []string{"name", "color"} {
			if value, ok := input[name].(string); ok {
				body[name] = value
			}
		}
		if value, ok := input["subscriber_editable"].(bool); ok {
			body["subscriber_editable"] = value
		}
		if value, ok := input["collision_behavior"].(string); ok {
			headers["X-Buttondown-Collision-Behavior"] = value
		}
		payload, err := e.call(ctx, secret, http.MethodPost, "/tags", nil, body, headers)
		if err != nil {
			return nil, err
		}
		tag, err := buttondownTag(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"tag": tag}, nil

	case "buttondown.get_tag":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		payload, err := e.call(ctx, secret, http.MethodGet, "/tags/"+providers.JSEncode(id), nil, nil, headers)
		if err != nil {
			return nil, err
		}
		tag, err := buttondownTag(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"tag": tag}, nil

	case "buttondown.update_tag":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		body := map[string]any{}
		for _, name := range []string{
			"name", "color", "description", "public_description", "secondary_id", "subscriber_editable",
		} {
			if value, ok := input[name]; ok {
				body[name] = value
			}
		}
		payload, err := e.call(ctx, secret, http.MethodPatch, "/tags/"+providers.JSEncode(id), nil, body, headers)
		if err != nil {
			return nil, err
		}
		tag, err := buttondownTag(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"tag": tag}, nil

	default: // buttondown.delete_tag
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		if _, err := e.call(ctx, secret, http.MethodDelete, "/tags/"+providers.JSEncode(id), nil, nil, headers); err != nil {
			return nil, err
		}
		return map[string]any{"id": id, "deleted": true}, nil
	}
}

func (e *buttondownExecutor) call(
	ctx context.Context, secret, method, path string, query url.Values, body any, headers map[string]string,
) (any, error) {
	target := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, buttondownStatusError(status, providers.ProviderRedactKey(buttondownErrorMessage(payload, raw), secret))
	}
	if parseErr != nil {
		return nil, parseErr
	}

	return payload, nil
}

func buttondownPagination(query url.Values, input map[string]any) error {
	for _, name := range []string{"page", "page_size"} {
		value, ok, err := providers.ProviderOptionalInt(input, name)
		if err != nil {
			return err
		}
		if ok {
			query.Set(name, strconv.Itoa(value))
		}
	}

	return nil
}

func buttondownQueryList(query url.Values, name string, value any) {
	switch items := value.(type) {
	case []any:
		for _, item := range items {
			query.Add(name, providers.ProviderStringValue(item))
		}
	case []string:
		for _, item := range items {
			query.Add(name, item)
		}
	case nil:
	default:
		query.Set(name, providers.ProviderStringValue(items))
	}
}

func buttondownPageOutput(
	payload any, label, key string, normalize func(any) (map[string]any, error),
) (map[string]any, error) {
	record, err := buttondownObject(payload, label)
	if err != nil {
		return nil, err
	}
	results := make([]map[string]any, 0)
	if items, ok := record["results"].([]any); ok {
		results = make([]map[string]any, 0, len(items))
		for _, item := range items {
			object, err := buttondownObject(item, label)
			if err != nil {
				return nil, err
			}
			results = append(results, object)
		}
	}
	info := map[string]any{"count": len(results)}
	if count, ok := record["count"].(float64); ok {
		info["count"] = count
	}
	for _, name := range []string{"next", "previous"} {
		if value, ok := record[name]; ok {
			if value == nil {
				info[name] = nil
			} else if text, ok := value.(string); ok {
				info[name] = text
			}
		}
	}
	items := make([]any, 0, len(results))
	for _, result := range results {
		normalized, err := normalize(result)
		if err != nil {
			return nil, err
		}
		items = append(items, normalized)
	}

	return map[string]any{key: items, "page": info}, nil
}

func buttondownObject(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s response must be an object.", label)
	}

	return record, nil
}

func buttondownNewsletter(value any) (map[string]any, error) {
	record, err := buttondownObject(value, "Buttondown newsletter")
	if err != nil {
		return nil, err
	}
	out := buttondownCopy(record)
	out["id"] = buttondownStringOr(record["id"])
	out["creation_date"] = buttondownStringOr(record["creation_date"])
	for _, name := range []string{"username", "name"} {
		if text, ok := record[name].(string); ok {
			out[name] = text
		} else {
			delete(out, name)
		}
	}
	if record["description"] == nil {
		delete(out, "description")
	}
	out["raw"] = record

	return out, nil
}

func buttondownSubscriber(value any) (map[string]any, error) {
	record, err := buttondownObject(value, "Buttondown subscriber")
	if err != nil {
		return nil, err
	}
	out := buttondownCopy(record)
	out["id"] = buttondownStringOr(record["id"])
	out["creation_date"] = buttondownStringOr(record["creation_date"])
	out["email_address"] = buttondownStringOr(record["email_address"])
	if metadata, ok := record["metadata"].(map[string]any); ok {
		out["metadata"] = metadata
	} else {
		out["metadata"] = map[string]any{}
	}
	out["tags"] = buttondownStringArray(record["tags"])
	out["raw"] = record

	return out, nil
}

func buttondownTag(value any) (map[string]any, error) {
	record, err := buttondownObject(value, "Buttondown tag")
	if err != nil {
		return nil, err
	}
	out := buttondownCopy(record)
	out["id"] = buttondownStringOr(record["id"])
	out["creation_date"] = buttondownStringOr(record["creation_date"])
	out["name"] = buttondownStringOr(record["name"])
	out["color"] = buttondownStringOr(record["color"])
	out["raw"] = record

	return out, nil
}

func buttondownCopy(record map[string]any) map[string]any {
	out := make(map[string]any, len(record)+4)
	for key, value := range record {
		out[key] = value
	}

	return out
}

func buttondownStringOr(value any) string {
	text, _ := value.(string)

	return text
}

func buttondownStringArray(value any) []string {
	switch items := value.(type) {
	case []any:
		out := make([]string, 0, len(items))
		for _, item := range items {
			if text, ok := item.(string); ok {
				out = append(out, text)
			}
		}
		return out
	case []string:
		return items
	default:
		return []string{}
	}
}

func buttondownErrorMessage(payload any, raw []byte) string {
	if text, ok := payload.(string); ok {
		return text
	}
	record, _ := payload.(map[string]any)
	for _, name := range []string{"detail", "error", "message"} {
		value, ok := record[name]
		if !ok || value == nil {
			continue
		}
		if text := buttondownDetail(value); text != "" {
			return text
		}
		break
	}
	if text := strings.TrimSpace(string(raw)); text != "" {
		return text
	}

	return ""
}

func buttondownDetail(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case []any:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			if text := buttondownDetail(item); text != "" {
				parts = append(parts, text)
			} else {
				parts = append(parts, providers.ProviderStringValue(item))
			}
		}
		return strings.Join(parts, "; ")
	case map[string]any:
		for _, name := range []string{"detail", "error", "message"} {
			if text, ok := typed[name].(string); ok && text != "" {
				return text
			}
		}
	}

	return ""
}

func buttondownStatusError(status int, message string) error {
	if strings.TrimSpace(message) == "" {
		message = "Buttondown request failed with status " + strconv.Itoa(status) + "."
	}
	switch status {
	case http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

// buttondownProxy forwards caller requests to the Buttondown API with the
// connection's API key.
type buttondownProxy struct {
	baseURL string
	forward *providers.HTTPProxyExecutor
}

func NewButtondownProxy() *buttondownProxy {
	return &buttondownProxy{
		baseURL: buttondownBaseURL,
		forward: &providers.HTTPProxyExecutor{
			MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
			Authorize: func(apiKey string) (string, string) {
				return "Authorization", "Token " + apiKey
			},
		},
	}
}

func (p *buttondownProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Buttondown")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Buttondown Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
