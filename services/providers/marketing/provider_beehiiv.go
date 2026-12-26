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

const beehiivBaseURL = "https://api.beehiiv.com/v2"

// beehiivExecutor implements the Beehiiv publication, post and subscription
// read actions.
type beehiivExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBeehiivExecutor() *beehiivExecutor {
	return &beehiivExecutor{client: http.DefaultClient, baseURL: beehiivBaseURL}
}

func (e *beehiivExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "beehiiv.list_publications", "beehiiv.get_publication", "beehiiv.list_posts",
		"beehiiv.get_post", "beehiiv.list_subscriptions", "beehiiv.get_subscription":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Beehiiv", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	path := ""
	query := url.Values{}
	switch req.ActionID {
	case "beehiiv.list_publications":
		path = "/publications"
		err = beehiivCommonQuery(query, req.Input)
		beehiivArrayQuery(query, "expand", req.Input["expand"])
		beehiivMappedQuery(query, req.Input, map[string]string{"orderBy": "order_by"})
	case "beehiiv.get_publication":
		path, err = beehiivResourcePath(req.Input, "publicationId")
		beehiivArrayQuery(query, "expand", req.Input["expand"])
	case "beehiiv.list_posts":
		path, err = beehiivResourcePath(req.Input, "publicationId")
		path += "/posts"
		if err == nil {
			err = beehiivCommonQuery(query, req.Input)
		}
		beehiivArrayQuery(query, "expand", req.Input["expand"])
		beehiivArrayQuery(query, "content_tags[]", req.Input["contentTags"])
		beehiivArrayQuery(query, "slugs[]", req.Input["slugs"])
		beehiivArrayQuery(query, "authors[]", req.Input["authors"])
		beehiivArrayQuery(query, "premium_tiers", req.Input["premiumTiers"])
		beehiivMappedQuery(query, req.Input, map[string]string{
			"audience": "audience", "platform": "platform", "status": "status",
			"orderBy": "order_by", "hiddenFromFeed": "hidden_from_feed",
		})
	case "beehiiv.get_post":
		path, err = beehiivResourcePath(req.Input, "publicationId")
		if err == nil {
			var postID string
			postID, err = providers.ProviderInputString(req.Input, "postId")
			path += "/posts/" + providers.JSEncode(postID)
		}
		beehiivArrayQuery(query, "expand", req.Input["expand"])
		beehiivArrayQuery(query, "premium_tiers", req.Input["premiumTiers"])
	case "beehiiv.list_subscriptions":
		path, err = beehiivResourcePath(req.Input, "publicationId")
		path += "/subscriptions"
		if err == nil {
			err = beehiivCommonQuery(query, req.Input)
		}
		beehiivArrayQuery(query, "expand[]", req.Input["expand"])
		beehiivArrayQuery(query, "premium_tiers[]", req.Input["premiumTiers"])
		beehiivArrayQuery(query, "premium_tier_ids[]", req.Input["premiumTierIds"])
		beehiivMappedQuery(query, req.Input, map[string]string{
			"status": "status", "tier": "tier", "cursor": "cursor", "email": "email",
			"orderBy": "order_by", "creationDate": "creation_date",
		})
	default: // beehiiv.get_subscription
		path, err = beehiivResourcePath(req.Input, "publicationId")
		if err == nil {
			var subscriptionID string
			subscriptionID, err = providers.ProviderInputString(req.Input, "subscriptionId")
			path += "/subscriptions/" + providers.JSEncode(subscriptionID)
		}
		beehiivArrayQuery(query, "expand[]", req.Input["expand"])
	}
	if err != nil {
		return nil, err
	}

	target := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, beehiivStatusError(status, providers.ProviderRedactKey(beehiivErrorMessage(payload, raw), secret))
	}
	if parseErr != nil {
		return nil, parseErr
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Beehiiv returned a non-object JSON response.")
	}

	return record, nil
}

func beehiivResourcePath(input map[string]any, field string) (string, error) {
	id, err := providers.ProviderInputString(input, field)
	if err != nil {
		return "", err
	}

	return "/publications/" + providers.JSEncode(id), nil
}

func beehiivCommonQuery(query url.Values, input map[string]any) error {
	for _, name := range []string{"limit", "page"} {
		value, ok, err := providers.ProviderOptionalInt(input, name)
		if err != nil {
			return err
		}
		if ok {
			query.Set(name, strconv.Itoa(value))
		}
	}
	if direction := providers.ProviderOptionalString(input, "direction"); direction != "" {
		query.Set("direction", direction)
	}

	return nil
}

func beehiivMappedQuery(query url.Values, input map[string]any, mapping map[string]string) {
	for inputName, queryName := range mapping {
		if value := providers.ProviderOptionalString(input, inputName); value != "" {
			query.Set(queryName, value)
		}
	}
}

func beehiivArrayQuery(query url.Values, name string, value any) {
	for _, item := range beehiivArray(value) {
		query.Add(name, item)
	}
}

func beehiivArray(value any) []string {
	switch items := value.(type) {
	case []any:
		out := make([]string, 0, len(items))
		for _, item := range items {
			out = append(out, providers.ProviderStringValue(item))
		}
		return out
	case []string:
		return items
	default:
		return nil
	}
}

func beehiivErrorMessage(payload any, raw []byte) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, _ := payload.(map[string]any)
	for _, name := range []string{"message", "error"} {
		if text, ok := record[name].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	errors := record["errors"]
	if errors == nil {
		errors = record["detail"]
	}
	if items, ok := errors.([]any); ok {
		messages := make([]string, 0, len(items))
		for _, item := range items {
			switch typed := item.(type) {
			case string:
				if strings.TrimSpace(typed) != "" {
					messages = append(messages, strings.TrimSpace(typed))
				}
			case map[string]any:
				if text, ok := typed["message"].(string); ok && strings.TrimSpace(text) != "" {
					messages = append(messages, strings.TrimSpace(text))
				}
			}
		}
		if len(messages) > 0 {
			return strings.Join(messages, "; ")
		}
	}
	if text := strings.TrimSpace(string(raw)); text != "" {
		return text
	}

	return ""
}

func beehiivStatusError(status int, message string) error {
	if strings.TrimSpace(message) == "" {
		message = "Beehiiv request failed with status " + strconv.Itoa(status)
	}
	switch status {
	case http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

// beehiivProxy forwards caller requests to the Beehiiv API with the
// connection's API key.
type beehiivProxy struct {
	forward *providers.HTTPProxyExecutor
}

func NewBeehiivProxy() *beehiivProxy {
	return &beehiivProxy{forward: &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
	}}
}

func (p *beehiivProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Beehiiv")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": beehiivBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Beehiiv Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}
