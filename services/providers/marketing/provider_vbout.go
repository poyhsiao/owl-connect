package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const vboutAPIBaseURL = "https://api.vbout.com/1"

type vboutActionSpec struct {
	method string
	path   string
}

var vboutActions = map[string]vboutActionSpec{
	"get_account":    {http.MethodGet, "/App/Me"},
	"list_lists":     {http.MethodGet, "/EmailMarketing/GetLists"},
	"get_list":       {http.MethodGet, "/EmailMarketing/GetList"},
	"list_contacts":  {http.MethodGet, "/EmailMarketing/GetContacts"},
	"get_contact":    {http.MethodGet, "/EmailMarketing/GetContact"},
	"create_contact": {http.MethodPost, "/EmailMarketing/AddContact"},
	"update_contact": {http.MethodPost, "/EmailMarketing/EditContact"},
	"delete_contact": {http.MethodDelete, "/EmailMarketing/DeleteContact"},
}

type vboutExecutor struct {
	client  *http.Client
	baseURL string
}

func NewVboutExecutor() *vboutExecutor {
	return &vboutExecutor{client: http.DefaultClient, baseURL: vboutAPIBaseURL}
}

func (e *vboutExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "VBOUT", providers.APIKeyQuery("key"))
	if err != nil {
		return nil, err
	}
	action := strings.TrimPrefix(req.ActionID, "vbout.")
	spec, ok := vboutActions[action]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	query := url.Values{}
	query.Set(auth.QueryName, auth.QueryValue)
	for key, value := range input {
		if value == nil || key == "listId" || key == "contactId" {
			continue
		}
		if key == "fields" {
			if fields, ok := value.(map[string]any); ok {
				for fieldID, fieldValue := range fields {
					query.Set("fields["+fieldID+"]", providers.ProviderStringValue(fieldValue))
				}
			}
			continue
		}
		if key == "ipAddress" {
			key = "ipaddress"
		}
		query.Set(key, providers.ProviderStringValue(value))
	}
	switch action {
	case "get_list":
		query.Set("id", providers.ProviderStringValue(input["listId"]))
	case "list_contacts":
		query.Set("listid", providers.ProviderStringValue(input["listId"]))
	case "get_contact":
		query.Set("id", providers.ProviderStringValue(input["contactId"]))
	case "create_contact":
		query.Set("listid", providers.ProviderStringValue(input["listId"]))
	case "update_contact":
		query.Set("id", providers.ProviderStringValue(input["contactId"]))
	case "delete_contact":
		query.Set("id", providers.ProviderStringValue(input["contactId"]))
		query.Set("listid", providers.ProviderStringValue(input["listId"]))
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: spec.method,
		URL:    providers.ProviderURL(e.baseURL, spec.path, query),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	record, ok := payload.(map[string]any)
	if status < 200 || status >= 300 || !ok {
		message := providers.ProviderRedactKey(providers.ProviderRESTMessage(raw), secret)
		if message == "" {
			message = "VBOUT request failed"
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	envelope, _ := record["response"].(map[string]any)
	header, _ := envelope["header"].(map[string]any)
	if !strings.EqualFold(providers.ProviderStringOrEmpty(header["status"]), "ok") {
		message := providers.ProviderErrorMessage(header)
		if message == "" {
			message = providers.ProviderRESTMessage(raw)
		}
		if message == "" {
			message = "VBOUT returned an unsuccessful response"
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrInvalidInput, "%s", providers.ProviderRedactKey(message, secret)), secret)
	}
	data := envelope["data"]
	if data == nil {
		data = map[string]any{}
	}
	rateLimit := record["rate-limit"]
	if rateLimit == nil {
		rateLimit = map[string]any{}
	}
	return map[string]any{"status": header["status"], "data": data, "rateLimit": rateLimit}, nil
}
