package comms

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const landbotAPIBaseURL = "https://api.landbot.io/v1/"

// landbotExecutor implements the Landbot channel, customer and messaging actions.
type landbotExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLandbotExecutor() *landbotExecutor {
	return &landbotExecutor{client: http.DefaultClient, baseURL: landbotAPIBaseURL}
}

func (e *landbotExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Landbot", providers.APIKeyHeader("Authorization", "Token "))
	if err != nil {
		return nil, err
	}

	var method, path string
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "landbot.list_channels":
		path = "channels/"
		landbotQuery(query, req.Input, []string{"offset", "limit", "type", "active"})
	case "landbot.list_customers":
		path = "customers/"
		landbotQuery(query, req.Input, []string{
			"offset", "limit", "channel_id", "agent_id", "archived", "opt_in", "search_by", "search",
		})
	case "landbot.get_customer_messages", "landbot.send_text", "landbot.set_customer_field":
		id, ok, idErr := providers.ProviderOptionalInt(req.Input, "customer_id")
		if idErr != nil {
			err = idErr
		} else if !ok {
			err = contract.Errorf(contract.ErrInvalidInput, "customer_id is required.")
		}
		prefix := fmt.Sprintf("customers/%d/", id)
		switch req.ActionID {
		case "landbot.get_customer_messages":
			path = prefix + "messages/"
		case "landbot.send_text":
			method, path = http.MethodPost, prefix+"send_text/"
			message, msgErr := providers.ProviderInputString(req.Input, "message")
			if msgErr != nil {
				err = msgErr
			}
			body = map[string]any{"message": message}
		case "landbot.set_customer_field":
			method = http.MethodPost
			fieldName, fieldErr := providers.ProviderInputString(req.Input, "field_name")
			if fieldErr != nil {
				err = fieldErr
			}
			path = prefix + "fields/" + url.PathEscape(fieldName) + "/"
			fieldType := providers.ProviderOptionalString(req.Input, "type")
			fieldValue, valueErr := landbotFieldValue(fieldType, req.Input["value"])
			if valueErr != nil {
				err = valueErr
			}
			fieldBody := map[string]any{"type": fieldType, "value": fieldValue}
			if extra, ok := req.Input["extra"].(map[string]any); ok {
				fieldBody["extra"] = extra
			}
			body = fieldBody
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if err != nil {
		return nil, err
	}

	target := strings.TrimRight(e.baseURL, "/") + "/" + strings.TrimLeft(path, "/")
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{
		auth.HeaderName: auth.HeaderValue,
		"content-type":  "application/json",
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Landbot")
	}

	return providers.ProviderJSONValue(raw)
}

func landbotQuery(query url.Values, input map[string]any, fields []string) {
	for _, field := range fields {
		switch typed := input[field].(type) {
		case string:
			if trimmed := strings.TrimSpace(typed); trimmed != "" {
				query.Set(field, trimmed)
			}
		case float64, int, bool:
			query.Set(field, fmt.Sprint(typed))
		}
	}
}

func landbotFieldValue(fieldType string, value any) (any, error) {
	switch fieldType {
	case "", "string", "date", "datetime":
		if _, ok := value.(string); !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Landbot %s field value must be a string.", fieldType)
		}
	case "integer":
		if _, ok, err := providers.ProviderOptionalInt(map[string]any{"value": value}, "value"); err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Landbot integer field value must be an integer.")
		}
	case "float":
		if _, ok, err := providers.ProviderOptionalNumber(map[string]any{"value": value}, "value"); err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Landbot float field value must be a number.")
		}
	case "boolean":
		if _, ok := value.(bool); !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Landbot boolean field value must be a boolean.")
		}
	}

	return value, nil
}
