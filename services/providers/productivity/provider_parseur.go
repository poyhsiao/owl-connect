package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const parseurAPIBaseURL = "https://api.parseur.com"

type parseurExecutor struct {
	client  *http.Client
	baseURL string
}

func NewParseurExecutor() *parseurExecutor {
	return &parseurExecutor{client: http.DefaultClient, baseURL: parseurAPIBaseURL}
}

var parseurQueryKeys = []string{"page", "page_size", "search", "ordering", "received_after", "received_before", "status", "tz", "with_result"}

func (e *parseurExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Parseur", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := ""
	key := ""
	switch req.ActionID {
	case "parseur.list_mailboxes":
		path = "/parser"
	case "parseur.get_mailbox", "parseur.get_mailbox_schema", "parseur.list_mailbox_documents":
		id, err := providers.ProviderRequiredInt(input, "id")
		if err != nil {
			return nil, err
		}
		base := "/parser/" + strconv.Itoa(id)
		switch req.ActionID {
		case "parseur.get_mailbox":
			path, key = base, "mailbox"
		case "parseur.get_mailbox_schema":
			path, key = base+"/schema", "schema"
		default:
			path = base + "/document_set"
		}
	case "parseur.get_document":
		id, err := providers.ProviderRequiredInt(input, "id")
		if err != nil {
			return nil, err
		}
		path, key = "/document/"+strconv.Itoa(id), "document"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	query := url.Values{}
	for _, name := range parseurQueryKeys {
		if value, present := input[name]; present && value != nil {
			query.Set(name, providers.ProviderStringValue(value))
		}
	}
	target := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderErrorMessage(payload)), secret)
	}
	if key != "" {
		if record, ok := payload.(map[string]any); ok {
			return map[string]any{key: record}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Parseur returned an invalid %s response.", key), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Parseur returned an invalid list response."), secret)
	}
	return map[string]any{
		"results": providers.ProviderNullableArray(record["results"]),
		"count":   record["count"], "next": record["next"], "previous": record["previous"],
	}, nil
}
