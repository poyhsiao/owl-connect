package comms

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const dixaBaseURL = "https://dev.dixa.io"

type dixaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDixaExecutor() *dixaExecutor {
	return &dixaExecutor{}
}

func (e *dixaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Dixa", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	headers := providers.ProviderRequestHeaders(auth, map[string]string{"content-type": "application/json"})
	input := req.Input
	query := url.Values{}
	path := ""
	unwrapped := false

	switch req.ActionID {
	case "dixa.list_agents":
		path = "/v1/agents"
		dixaQuery(query, input, "pageLimit", "pageKey", "email", "phone")
	case "dixa.get_agent":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		path = "/v1/agents/" + providers.JSEncode(id)
	case "dixa.list_presence":
		path, unwrapped = "/v1/agents/presence", true
	case "dixa.list_end_users":
		path = "/v1/endusers"
		dixaQuery(query, input, "pageLimit", "pageKey", "email", "phone", "externalId")
	case "dixa.get_end_user":
		id, err := providers.ProviderInputString(input, "id")
		if err != nil {
			return nil, err
		}
		path = "/v1/endusers/" + providers.JSEncode(id)
	case "dixa.get_conversation", "dixa.list_conversation_messages":
		id, ok, err := providers.ProviderOptionalInt(input, "conversationId")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "conversationId must be an integer.")
		}
		path = "/v1/conversations/" + strconv.Itoa(id)
		if req.ActionID == "dixa.list_conversation_messages" {
			path += "/messages"
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	base := e.baseURL
	if base == "" {
		base = dixaBaseURL
	}
	payload, err := providers.ProviderCallJSON(ctx, client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     providers.ProviderURL(base, path, query),
		Headers: headers,
	}, "Dixa", secret)
	if err != nil {
		return nil, err
	}
	if unwrapped {
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Dixa presence response is invalid.")
		}
		return map[string]any{"data": items, "raw": map[string]any{"data": items}}, nil
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Dixa returned an invalid response.")
	}
	return map[string]any{"data": record["data"], "meta": record["meta"], "raw": record}, nil
}

func dixaQuery(query url.Values, input map[string]any, names ...string) {
	for _, name := range names {
		switch value := input[name].(type) {
		case string:
			if value != "" {
				query.Set(name, value)
			}
		case float64:
			query.Set(name, providers.ProviderStringValue(value))
		case int:
			query.Set(name, strconv.Itoa(value))
		}
	}
}

func NewDixaProxy() *providers.PinnedProxy {
	return providers.NewPinnedProxy("Dixa", dixaBaseURL, func(apiKey string) (string, string) {
		return "Authorization", "Bearer " + apiKey
	})
}
