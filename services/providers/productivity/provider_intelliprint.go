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

const intelliprintDefaultBaseURL = "https://api.intelliprint.net/v1"

type intelliprintExecutor struct {
	client  *http.Client
	baseURL string
}

func NewIntelliprintExecutor() *intelliprintExecutor {
	return &intelliprintExecutor{client: http.DefaultClient, baseURL: intelliprintDefaultBaseURL}
}

func (e *intelliprintExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "Intelliprint", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}

	action := strings.TrimPrefix(req.ActionID, "intelliprint.")
	path, outputKey := "", ""
	query := url.Values{}
	switch action {
	case "list_prints":
		path = "/prints"
		intelliprintBaseQuery(query, req.Input)
		intelliprintAppendString(query, "sort_field", req.Input["sortField"])
		intelliprintAppendBool(query, "testmode", req.Input["testmode"])
		intelliprintAppendBool(query, "confirmed", req.Input["confirmed"])
		intelliprintAppendString(query, "type", req.Input["type"])
		intelliprintAppendString(query, "reference", req.Input["reference"])
		intelliprintAppendString(query, "letters.status", req.Input["letterStatus"])
		intelliprintAppendBool(query, "letters.returned.acknowledged", req.Input["returnedAcknowledged"])
	case "list_backgrounds":
		path = "/backgrounds"
		intelliprintBaseQuery(query, req.Input)
		intelliprintAppendString(query, "sort_field", req.Input["sortField"])
		intelliprintAppendString(query, "team", req.Input["team"])
	case "list_mailing_lists":
		path = "/mailing_lists"
		intelliprintBaseQuery(query, req.Input)
		intelliprintAppendString(query, "sort_field", req.Input["sortField"])
	case "get_print", "get_background", "get_mailing_list":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		switch action {
		case "get_print":
			path, outputKey = "/prints/"+providers.JSEncode(id), "print"
		case "get_background":
			path, outputKey = "/backgrounds/"+providers.JSEncode(id), "background"
		case "get_mailing_list":
			path, outputKey = "/mailing_lists/"+providers.JSEncode(id), "mailingList"
		}
	case "list_mailing_list_recipients":
		listID, err := providers.ProviderInputString(req.Input, "mailingListId")
		if err != nil {
			return nil, err
		}
		path = "/mailing_lists/" + providers.JSEncode(listID) + "/recipients"
		intelliprintBaseQuery(query, req.Input)
		intelliprintAppendString(query, "sort_field", req.Input["sortField"])
	case "get_mailing_list_recipient":
		listID, err := providers.ProviderInputString(req.Input, "mailingListId")
		if err != nil {
			return nil, err
		}
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path, outputKey = "/mailing_lists/"+providers.JSEncode(listID)+"/recipients/"+providers.JSEncode(id), "recipient"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	requestURL := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet, URL: requestURL, Headers: map[string]string{"Authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	record, err := providers.ProviderJSONObject(raw, "Intelliprint")
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := intelliprintErrorMessage(record)
		if message == "" {
			message = http.StatusText(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	if outputKey != "" {
		return map[string]any{outputKey: record, "raw": record}, nil
	}
	data, ok := record["data"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Intelliprint data must be an array.")
	}
	total, ok := record["total_available"].(float64)
	if !ok || total != float64(int(total)) {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Intelliprint total_available must be an integer.")
	}
	hasMore, ok := record["has_more"].(bool)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Intelliprint has_more must be a boolean.")
	}
	return map[string]any{"data": data, "totalAvailable": total, "hasMore": hasMore, "raw": record}, nil
}

func intelliprintBaseQuery(query url.Values, input map[string]any) {
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err == nil && ok {
		query.Set("limit", strconv.Itoa(limit))
	}
	if skip, ok, err := providers.ProviderOptionalInt(input, "skip"); err == nil && ok {
		query.Set("skip", strconv.Itoa(skip))
	}
	intelliprintAppendString(query, "sort_order", input["sortOrder"])
	if fields, ok := input["fields"].([]any); ok {
		for _, field := range fields {
			intelliprintAppendString(query, "fields", field)
		}
	}
}

func intelliprintAppendString(query url.Values, key string, value any) {
	if text, ok := value.(string); ok && text != "" {
		query.Add(key, text)
	}
}

func intelliprintAppendBool(query url.Values, key string, value any) {
	if flag, ok := value.(bool); ok {
		query.Add(key, strconv.FormatBool(flag))
	}
}

func intelliprintErrorMessage(record map[string]any) string {
	if nested, ok := record["error"].(map[string]any); ok {
		if message := providers.ProviderStringOrEmpty(nested["message"]); message != "" {
			return message
		}
	}
	if message := providers.ProviderStringOrEmpty(record["message"]); message != "" {
		return message
	}
	return providers.ProviderStringOrEmpty(record["error"])
}
