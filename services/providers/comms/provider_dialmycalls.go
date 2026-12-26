package comms

import (
	"context"
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const dialmycallsBaseURL = "https://api.dialmycalls.com/2.0"

type dialmycallsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewDialmycallsExecutor() *dialmycallsExecutor {
	return &dialmycallsExecutor{}
}

var dialmycallsActionPaths = map[string]struct {
	method string
	path   string
}{
	"dialmycalls.get_account":         {http.MethodGet, "/account"},
	"dialmycalls.create_contact":      {http.MethodPost, "/contact"},
	"dialmycalls.get_contact":         {http.MethodGet, "/contact/{contact_id}"},
	"dialmycalls.update_contact":      {http.MethodPut, "/contact/{contact_id}"},
	"dialmycalls.delete_contact":      {http.MethodDelete, "/contact/{contact_id}"},
	"dialmycalls.list_contacts":       {http.MethodGet, "/contacts"},
	"dialmycalls.list_group_contacts": {http.MethodGet, "/contacts/{group_id}"},
	"dialmycalls.create_group":        {http.MethodPost, "/group"},
	"dialmycalls.get_group":           {http.MethodGet, "/group/{group_id}"},
	"dialmycalls.update_group":        {http.MethodPut, "/group/{group_id}"},
	"dialmycalls.delete_group":        {http.MethodDelete, "/group/{group_id}"},
	"dialmycalls.list_groups":         {http.MethodGet, "/groups"},
}

func (e *dialmycallsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := dialmycallsActionPaths[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "DialMyCalls", providers.APIKeyBasic(":"))
	if err != nil {
		return nil, err
	}
	headers := providers.ProviderRequestHeaders(auth, nil)
	input := req.Input
	path := route.path
	var body any
	var rangeHeader string

	switch req.ActionID {
	case "dialmycalls.create_contact", "dialmycalls.update_contact":
		phone, err := providers.ProviderInputString(input, "phone")
		if err != nil {
			return nil, err
		}
		contact := map[string]any{"phone": phone}
		for _, field := range []string{"firstname", "lastname", "extension", "email", "extra1"} {
			if value := providers.ProviderOptionalString(input, field); value != "" {
				contact[field] = value
			}
		}
		if groups, ok, err := providers.ProviderOptionalStrings(input, "groups"); err != nil {
			return nil, err
		} else if ok {
			contact["groups"] = groups
		}
		body = contact
	case "dialmycalls.create_group", "dialmycalls.update_group":
		name, err := providers.ProviderInputString(input, "name")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"name": name}
	case "dialmycalls.list_contacts", "dialmycalls.list_group_contacts", "dialmycalls.list_groups":
		rangeHeader, err = dialmycallsRange(input)
		if err != nil {
			return nil, err
		}
		headers["range"] = rangeHeader
	}
	if strings.Contains(path, "{") {
		id, err := providers.ProviderInputString(input, "contact_id")
		if strings.Contains(path, "group_id") {
			id, err = providers.ProviderInputString(input, "group_id")
		}
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{contact_id}", providers.JSEncode(id))
		path = strings.ReplaceAll(path, "{group_id}", providers.JSEncode(id))
	}

	payload, err := e.call(ctx, route.method, path, headers, body, secret)
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok || record["results"] == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "DialMyCalls returned an invalid response envelope.")
	}
	return record, nil
}

func (e *dialmycallsExecutor) call(ctx context.Context, method, path string, headers map[string]string, body any, secret string) (any, error) {
	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	base := e.baseURL
	if base == "" {
		base = dialmycallsBaseURL
	}
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method:  method,
		URL:     base + path,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		if status < 200 || status >= 300 {
			return nil, providers.ProviderError("DialMyCalls", secret, status, string(raw))
		}
		return nil, providers.ProviderRedactError(err, secret)
	}
	upstreamStatus := status
	if record, ok := payload.(map[string]any); ok {
		if meta, ok := record["meta"].(map[string]any); ok {
			if code, ok, _ := providers.ProviderOptionalInt(meta, "status"); ok {
				upstreamStatus = code
			}
			if meta["result"] == "failure" || status < 200 || status >= 300 {
				return nil, providers.ProviderError("DialMyCalls", secret, upstreamStatus, payload)
			}
		}
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderError("DialMyCalls", secret, status, payload)
	}

	return payload, nil
}

func dialmycallsRange(input map[string]any) (string, error) {
	start, ok, err := providers.ProviderOptionalInt(input, "range_start")
	if err != nil || !ok {
		start = 1
	}
	end, ok, err := providers.ProviderOptionalInt(input, "range_end")
	if err != nil || !ok {
		end = 100
	}
	if end < start || end-start >= 100 {
		return "", contract.Errorf(contract.ErrInvalidInput, "range_end must be between range_start and range_start + 99.")
	}

	return "records=" + strconv.Itoa(start) + "-" + strconv.Itoa(end), nil
}

func NewDialmycallsProxy() *providers.PinnedProxy {
	return providers.NewPinnedProxy("DialMyCalls", dialmycallsBaseURL, func(apiKey string) (string, string) {
		return "Authorization", "Basic " + base64.StdEncoding.EncodeToString([]byte(apiKey+":"))
	})
}
