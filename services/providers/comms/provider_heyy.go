package comms

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const heyyDefaultBaseURL = "https://api.heyy.io/api/v2.0"

type heyyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHeyyExecutor() *heyyExecutor {
	return &heyyExecutor{client: http.DefaultClient, baseURL: heyyDefaultBaseURL}
}

func (e *heyyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action := strings.TrimPrefix(req.ActionID, "heyy.")
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Heyy", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	method := http.MethodGet
	var path string
	var body any
	query := url.Values{}
	switch action {
	case "list_contacts":
		path = "/contacts"
		for _, key := range []string{"page", "pageSize", "sortBy", "order", "search"} {
			value := req.Input[key]
			if value == nil {
				continue
			}
			text := providers.ProviderOptionalString(req.Input, key)
			if text == "" {
				switch typed := value.(type) {
				case int:
					text = strconv.Itoa(typed)
				case float64:
					text = providers.ProviderStringValue(typed)
				}
			}
			providers.SetQueryString(query, key, text)
		}
	case "get_contact":
		id, err := providers.ProviderInputString(req.Input, "contactId")
		if err != nil {
			return nil, err
		}
		path = "/contacts/" + providers.JSEncode(id)
	case "create_contact":
		method, path = http.MethodPost, "/contacts"
		if !heyyHasContactIdentity(req.Input) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "At least one of firstName, lastName, email, or phoneNumber is required.")
		}
		body = req.Input
	case "update_contact":
		method = http.MethodPut
		id, err := providers.ProviderInputString(req.Input, "contactId")
		if err != nil {
			return nil, err
		}
		path = "/contacts/" + providers.JSEncode(id)
		body = heyyBodyWithout(req.Input, "contactId")
	case "list_labels":
		path = "/labels"
	case "create_label":
		method, path = http.MethodPost, "/labels"
		if _, err := providers.ProviderInputString(req.Input, "name"); err != nil {
			return nil, err
		}
		body = req.Input
	case "list_attributes":
		path = "/attributes"
	case "create_attribute":
		method, path = http.MethodPost, "/attributes"
		if _, err := providers.ProviderInputString(req.Input, "name"); err != nil {
			return nil, err
		}
		if _, err := providers.ProviderInputString(req.Input, "externalId"); err != nil {
			return nil, err
		}
		body = req.Input
	case "list_channels":
		path = "/channels"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	payload, err := providers.APIKeyCall(ctx, e.client, "Heyy", auth, secret, providers.ProviderCall{
		Method: method,
		URL:    target,
		Body:   body,
	})
	if err != nil {
		return nil, err
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Heyy response must be an object.")
	}
	data, exists := object["data"]
	if !exists {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Heyy response missing data.")
	}

	switch action {
	case "list_contacts":
		contacts, ok := data.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Heyy contacts response missing data object.")
		}
		items, ok := contacts["contacts"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Heyy contacts response missing contacts array.")
		}
		return map[string]any{"contacts": items}, nil
	case "list_labels", "list_attributes", "list_channels":
		items, ok := data.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Heyy %s response data must be an array.", action)
		}
		key := strings.TrimPrefix(action, "list_")
		return map[string]any{key: items}, nil
	default:
		record, ok := data.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Heyy %s response data must be an object.", action)
		}
		key := map[string]string{
			"get_contact":      "contact",
			"create_contact":   "contact",
			"update_contact":   "contact",
			"create_label":     "label",
			"create_attribute": "attribute",
		}[action]
		return map[string]any{key: record}, nil
	}
}

func heyyHasContactIdentity(input map[string]any) bool {
	for _, key := range []string{"firstName", "lastName", "email", "phoneNumber"} {
		if strings.TrimSpace(providers.ProviderOptionalString(input, key)) != "" {
			return true
		}
	}

	return false
}

func heyyBodyWithout(input map[string]any, omit string) map[string]any {
	body := make(map[string]any, len(input))
	for key, value := range input {
		if key != omit && value != nil {
			body[key] = value
		}
	}

	return body
}
