package devtools

import (
	"context"
	"encoding/base64"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const mailosaurBaseURL = "https://mailosaur.com"

type mailosaurExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMailosaurExecutor() *mailosaurExecutor {
	return &mailosaurExecutor{client: http.DefaultClient, baseURL: mailosaurBaseURL}
}

type mailosaurCredential struct {
	apiKey        string
	authorization string
}

func mailosaurResolveCredential(credentials string) (mailosaurCredential, error) {
	apiKey, err := providers.ParseAPIKeyCredential(credentials, "Mailosaur")
	if err != nil {
		return mailosaurCredential{}, err
	}

	return mailosaurCredential{
		apiKey:        apiKey,
		authorization: "Basic " + base64.StdEncoding.EncodeToString([]byte("api:"+apiKey)),
	}, nil
}

func (c mailosaurCredential) redactError(err error) error {
	for _, secret := range []string{c.authorization, "api:" + c.apiKey, c.apiKey} {
		err = providers.ProviderRedactError(err, secret)
	}

	return err
}

func (e *mailosaurExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := mailosaurResolveCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	call := providers.ProviderCall{
		Headers: map[string]string{"Authorization": credential.authorization},
		Method:  http.MethodGet,
	}
	var arrayKey string
	switch req.ActionID {
	case "mailosaur.list_servers":
		call.URL, arrayKey = e.baseURL+"/api/servers", "servers"
	case "mailosaur.get_server", "mailosaur.update_server", "mailosaur.delete_server":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		call.URL = e.baseURL + "/api/servers/" + providers.JSEncode(id)
		switch req.ActionID {
		case "mailosaur.get_server":
			return e.object(ctx, credential, call, "server")
		case "mailosaur.update_server":
			name, err := providers.ProviderInputString(req.Input, "name")
			if err != nil {
				return nil, err
			}
			call.Method, call.Body = http.MethodPut, map[string]any{"name": name}
			return e.object(ctx, credential, call, "server")
		case "mailosaur.delete_server":
			call.Method = http.MethodDelete
			if _, _, err := providers.ProviderRESTCall(ctx, e.client, call, "Mailosaur", credential.apiKey, false); err != nil {
				return nil, credential.redactError(err)
			}
			return map[string]any{"deleted": true, "id": id}, nil
		}
	case "mailosaur.create_server":
		name, err := providers.ProviderInputString(req.Input, "name")
		if err != nil {
			return nil, err
		}
		call.Method, call.URL, call.Body = http.MethodPost, e.baseURL+"/api/servers", map[string]any{"name": name}
		return e.object(ctx, credential, call, "server")
	case "mailosaur.list_messages", "mailosaur.search_messages":
		server, err := providers.ProviderInputString(req.Input, "server")
		if err != nil {
			return nil, err
		}
		query := url.Values{"server": {server}}
		for field, name := range map[string]string{
			"receivedAfter": "receivedAfter", "page": "page", "itemsPerPage": "itemsPerPage", "dir": "dir",
		} {
			if value := req.Input[field]; value != nil {
				query.Set(name, providers.ProviderQueryString(value))
			}
		}
		if req.ActionID == "mailosaur.search_messages" {
			call.Method, call.URL = http.MethodPost, e.baseURL+"/api/messages/search?"
			call.Body = providers.ProviderCompactMap(providers.ProviderPickMap(req.Input,
				"sentFrom", "sentTo", "subject", "body", "match"))
		} else {
			call.URL = e.baseURL + "/api/messages?"
		}
		call.URL += query.Encode()
		arrayKey = "messages"
	case "mailosaur.get_message", "mailosaur.delete_message":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		call.URL = e.baseURL + "/api/messages/" + providers.JSEncode(id)
		if req.ActionID == "mailosaur.get_message" {
			return e.object(ctx, credential, call, "message")
		}
		call.Method = http.MethodDelete
		if _, _, err := providers.ProviderRESTCall(ctx, e.client, call, "Mailosaur", credential.apiKey, false); err != nil {
			return nil, credential.redactError(err)
		}
		return map[string]any{"deleted": true, "id": id}, nil
	case "mailosaur.delete_all_messages":
		server, err := providers.ProviderInputString(req.Input, "server")
		if err != nil {
			return nil, err
		}
		call.Method, call.URL = http.MethodDelete, e.baseURL+"/api/messages?"+url.Values{"server": {server}}.Encode()
		if _, _, err := providers.ProviderRESTCall(ctx, e.client, call, "Mailosaur", credential.apiKey, false); err != nil {
			return nil, credential.redactError(err)
		}
		return map[string]any{"deleted": true, "server": server}, nil
	case "mailosaur.get_usage_limits":
		call.URL = e.baseURL + "/api/usage/limits"
		object, err := e.object(ctx, credential, call, "limits")
		if err != nil {
			return nil, err
		}
		return map[string]any{"limits": object}, nil
	case "mailosaur.list_usage_transactions":
		call.URL, arrayKey = e.baseURL+"/api/usage/transactions", "transactions"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "Mailosaur", credential.apiKey, false)
	if err != nil {
		return nil, credential.redactError(err)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, credential.redactError(err)
	}
	items := mailosaurArrayPayload(payload)
	if arrayKey == "transactions" {
		normalized := make([]any, 0, len(items))
		for _, item := range items {
			if record, ok := item.(map[string]any); ok {
				normalized = append(normalized, mailosaurNormalizeTransaction(record))
			}
		}
		items = normalized
	}

	return map[string]any{arrayKey: items}, nil
}

func (e *mailosaurExecutor) object(ctx context.Context, credential mailosaurCredential, call providers.ProviderCall, key string) (map[string]any, error) {
	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "Mailosaur", credential.apiKey, false)
	if err != nil {
		return nil, credential.redactError(err)
	}
	record, err := providers.ProviderJSONObject(raw, "Mailosaur response")
	if err != nil {
		return nil, credential.redactError(err)
	}

	return map[string]any{key: record}, nil
}

func mailosaurArrayPayload(payload any) []any {
	if items, ok := payload.([]any); ok {
		return items
	}
	if object, ok := payload.(map[string]any); ok {
		if items, ok := object["items"].([]any); ok {
			return items
		}
	}

	return []any{}
}

func mailosaurNormalizeTransaction(record map[string]any) map[string]any {
	return map[string]any{
		"id": record["id"], "type": record["type"], "amount": record["amount"],
		"created": record["created"], "server": record["server"],
	}
}
