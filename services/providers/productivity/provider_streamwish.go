package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const streamwishAPIBaseURL = "https://api.streamwish.com/api"

type streamwishExecutor struct {
	client  *http.Client
	baseURL string
}

func NewStreamwishExecutor() *streamwishExecutor {
	return &streamwishExecutor{client: http.DefaultClient, baseURL: streamwishAPIBaseURL}
}

var streamwishPaths = map[string]string{
	"streamwish.get_account":       "/account/info",
	"streamwish.get_account_stats": "/account/stats",
	"streamwish.list_files":        "/file/list",
	"streamwish.get_file_info":     "/file/info",
	"streamwish.edit_file":         "/file/edit",
	"streamwish.clone_file":        "/file/clone",
	"streamwish.delete_file":       "/file/delete",
	"streamwish.get_direct_link":   "/file/direct_link",
	"streamwish.list_folders":      "/folder/list",
	"streamwish.create_folder":     "/folder/create",
	"streamwish.edit_folder":       "/folder/edit",
}

func (e *streamwishExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "StreamWish", providers.APIKeyQuery("key"))
	if err != nil {
		return nil, err
	}
	path, ok := streamwishPaths[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	query := url.Values{}
	keys := make([]string, 0, len(input))
	for key := range input {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if value := input[key]; value != nil {
			query.Set(key, providers.ProviderQueryString(value))
		}
	}
	query.Set(auth.QueryName, secret)
	callURL := e.baseURL + path
	if len(query) > 0 {
		callURL += "?" + query.Encode()
	}
	raw, _, err := providers.ProviderRESTCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     callURL,
		Headers: map[string]string{"accept": "application/json"},
	}, "StreamWish", secret, false)
	if err != nil {
		return nil, err
	}
	payload, err := providers.ProviderJSONObjectExact(raw, "StreamWish response")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	status, ok := streamwishInteger(payload["status"])
	if !ok || status != 200 {
		message := providers.ProviderStringOrEmpty(payload["msg"])
		if message == "" {
			message = "Invalid or unsuccessful response"
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "StreamWish (%s): %s", strconv.Itoa(status), message), secret)
	}
	return payload, nil
}

func streamwishInteger(value any) (int, bool) {
	if number, ok := value.(json.Number); ok {
		parsed, err := strconv.Atoi(number.String())
		return parsed, err == nil
	}
	return providers.ProviderInteger(value)
}
