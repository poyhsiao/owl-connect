package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const upsalesAPIBaseURL = "https://integration.upsales.com/api/v2"

var upsalesReservedFilters = map[string]bool{
	"token": true, "limit": true, "offset": true, "isExternal": true,
}

type upsalesExecutor struct {
	client  *http.Client
	baseURL string
}

func NewUpsalesExecutor() *upsalesExecutor {
	return &upsalesExecutor{client: http.DefaultClient, baseURL: upsalesAPIBaseURL}
}

func (e *upsalesExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Upsales", providers.APIKeyQuery("token"))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	method := http.MethodGet
	var path, entity, listKey string
	query := url.Values{}
	var body map[string]any

	switch strings.TrimPrefix(req.ActionID, "upsales.") {
	case "get_current_user":
		path, entity = "/self", "user"
	case "list_users":
		path, listKey = "/users", "users"
		if err := upsalesListQuery(query, input); err != nil {
			return nil, err
		}
	case "get_user":
		id, err := upsalesPathID(input, "id")
		if err != nil {
			return nil, err
		}
		path, entity = "/master/users/"+id, "user"
	case "list_companies":
		path, listKey = "/accounts/", "companies"
		if err := upsalesListQuery(query, input); err != nil {
			return nil, err
		}
		if input["includeExternal"] != true {
			query.Set("isExternal", "0")
		}
	case "get_company":
		id, err := upsalesPathID(input, "id")
		if err != nil {
			return nil, err
		}
		path, entity = "/accounts/"+id, "company"
	case "create_company":
		body, err = upsalesBodyObject(input, "company")
		if err != nil {
			return nil, err
		}
		path, entity, method = "/accounts/", "company", http.MethodPost
	case "update_company":
		id, err := upsalesPathID(input, "id")
		if err != nil {
			return nil, err
		}
		body, err = upsalesBodyObject(input, "company")
		if err != nil {
			return nil, err
		}
		path, entity, method = "/accounts/"+id+"/", "company", http.MethodPut
	case "delete_company":
		id, err := upsalesPathID(input, "id")
		if err != nil {
			return nil, err
		}
		path, method = "/accounts/"+id+"/", http.MethodDelete
	case "list_contacts":
		path, listKey = "/contacts/", "contacts"
		if err := upsalesListQuery(query, input); err != nil {
			return nil, err
		}
	case "get_contact":
		id, err := upsalesPathID(input, "id")
		if err != nil {
			return nil, err
		}
		path, entity = "/contacts/"+id, "contact"
	case "create_contact":
		body, err = upsalesBodyObject(input, "contact")
		if err != nil {
			return nil, err
		}
		upsalesContactQuery(query, input)
		path, entity, method = "/contacts/", "contact", http.MethodPost
	case "update_contact":
		id, err := upsalesPathID(input, "id")
		if err != nil {
			return nil, err
		}
		body, err = upsalesBodyObject(input, "contact")
		if err != nil {
			return nil, err
		}
		upsalesContactQuery(query, input)
		path, entity, method = "/contacts/"+id, "contact", http.MethodPut
	case "delete_contact":
		id, err := upsalesPathID(input, "id")
		if err != nil {
			return nil, err
		}
		path, method = "/contacts/"+id, http.MethodDelete
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	payload, err := providers.DoJSONAPIRequest(ctx, e.client, auth, secret, "Upsales", providers.JSONAPIRequest{
		Method:  method,
		BaseURL: e.baseURL,
		Path:    path,
		Query:   query,
		Body:    body,
	})
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Upsales returned a non-object JSON response.")
	}
	if method == http.MethodDelete {
		return map[string]any{"success": true, "raw": record}, nil
	}
	if entity != "" {
		value := record["data"]
		if value == nil {
			value = record[entity]
		}
		if value == nil {
			value = record
		}
		return map[string]any{entity: value, "raw": record}, nil
	}
	value := record["data"]
	if value == nil {
		value = record[listKey]
	}
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Upsales returned an invalid %s list response.", listKey)
	}
	return map[string]any{listKey: items, "raw": record}, nil
}

func upsalesPathID(input map[string]any, name string) (string, error) {
	value, err := providers.ProviderPositiveInt(input, name)
	if err != nil {
		return "", err
	}
	return strconv.Itoa(value), nil
}

func upsalesBodyObject(input map[string]any, name string) (map[string]any, error) {
	object, ok, err := providers.ProviderObject(input, name)
	if err != nil || !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", name)
	}
	return object, nil
}

func upsalesListQuery(query url.Values, input map[string]any) error {
	for _, name := range []string{"limit", "offset"} {
		if value, ok, err := providers.ProviderOptionalInt(input, name); err == nil && ok {
			query.Set(name, strconv.Itoa(value))
		}
	}
	filters, ok, err := providers.ProviderOptionalObject(input, "filters")
	if err != nil || !ok {
		return err
	}
	for key, value := range filters {
		if value == nil {
			continue
		}
		if upsalesReservedFilters[key] {
			return contract.Errorf(contract.ErrInvalidInput, "filters cannot set the reserved %q query parameter.", key)
		}
		switch value.(type) {
		case string, bool, int, float64:
			query.Set(key, providers.ProviderStringValue(value))
		default:
			return contract.Errorf(contract.ErrInvalidInput, "filters.%q must be a string, number, or boolean.", key)
		}
	}
	return nil
}

func upsalesContactQuery(query url.Values, input map[string]any) {
	if input["usingFirstnameLastname"] == true {
		query.Set("usingFirstnameLastname", "true")
	}
}
