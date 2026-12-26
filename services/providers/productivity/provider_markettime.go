package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const markettimeAPIBaseURL = "https://publicapi.markettime.com"

type markettimeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMarkettimeExecutor() *markettimeExecutor {
	return &markettimeExecutor{client: http.DefaultClient, baseURL: markettimeAPIBaseURL}
}

func (e *markettimeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "markettime.list_items", "markettime.list_manufacturers", "markettime.search_orders":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "MarketTime", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	accountID, err := markettimeAccountID(req.Credentials)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "markettime.list_items":
		query, err := markettimeListQuery(req.Input, map[string]string{
			"offset": "offset", "recordSize": "recordSize", "sort": "sort", "sortType": "sortType",
			"modifiedStartDate": "modifiedStartDate", "modifiedEndDate": "modifiedEndDate",
		})
		if err != nil {
			return nil, err
		}
		envelope, err := e.call(ctx, auth, secret, http.MethodGet,
			"/mtpublic/api/v1/"+providers.JSEncode(accountID)+"/items", query, nil)
		if err != nil {
			return nil, err
		}
		return markettimeListOutput(envelope, "MarketTime list response")

	case "markettime.list_manufacturers":
		query, err := markettimeListQuery(req.Input, map[string]string{
			"offset": "offset", "size": "size", "sort": "sort", "sortType": "sortType", "active": "active",
		})
		if err != nil {
			return nil, err
		}
		envelope, err := e.call(ctx, auth, secret, http.MethodGet,
			"/mtpublic/api/v1/"+providers.JSEncode(accountID)+"/manufacturers", query, nil)
		if err != nil {
			return nil, err
		}
		return markettimeListOutput(envelope, "MarketTime list response")

	default:
		includeTotal, hasIncludeTotal, err := markettimeOptionalBool(req.Input, "includeTotalCount")
		if err != nil {
			return nil, err
		}
		excludeDetails, hasExcludeDetails, err := markettimeOptionalBool(req.Input, "excludeOrderDetails")
		if err != nil {
			return nil, err
		}
		body := make(map[string]any)
		for name, value := range req.Input {
			if name == "includeTotalCount" || name == "excludeOrderDetails" {
				continue
			}
			body[name] = value
		}
		query := url.Values{}
		if hasIncludeTotal {
			query.Set("includeTotalCount", boolString(includeTotal))
		}
		if hasExcludeDetails {
			query.Set("excludeOrderDetails", boolString(excludeDetails))
		}
		envelope, err := e.call(ctx, auth, secret, http.MethodPost,
			"/mtpublic/api/v2/"+providers.JSEncode(accountID)+"/orders/search", query, body)
		if err != nil {
			return nil, err
		}
		page, err := markettimeObject(envelope["response"], "MarketTime order search page")
		if err != nil {
			return nil, err
		}
		records, err := markettimeArray(page["data"], "MarketTime order search records")
		if err != nil {
			return nil, err
		}
		currentPage, err := markettimeInteger(page["currentPage"], "MarketTime order search currentPage")
		if err != nil {
			return nil, err
		}
		pageSize, err := markettimeInteger(page["pageSize"], "MarketTime order search pageSize")
		if err != nil {
			return nil, err
		}
		timestamp, err := markettimeString(envelope["timeStamp"], "MarketTime order search timestamp")
		if err != nil {
			return nil, err
		}
		out := map[string]any{
			"records":     records,
			"currentPage": currentPage,
			"pageSize":    pageSize,
			"timestamp":   timestamp,
		}
		if includeTotal {
			pages, err := markettimeInteger(page["totalNumberOfPages"], "MarketTime order search totalNumberOfPages")
			if err != nil {
				return nil, err
			}
			total, err := markettimeInteger(page["totalNumberOfRecords"], "MarketTime order search totalNumberOfRecords")
			if err != nil {
				return nil, err
			}
			out["totalNumberOfPages"] = pages
			out["totalNumberOfRecords"] = total
		}
		return out, nil
	}
}

func (e *markettimeExecutor) call(ctx context.Context, auth providers.APIKeyAuth, secret, method, path string, query url.Values, body any) (map[string]any, error) {
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, err.Error()), secret)
	}
	envelope, ok := payload.(map[string]any)
	if !ok {
		envelope = map[string]any{}
	}
	if status < 200 || status >= 300 || envelope["success"] == false {
		message := markettimeErrorMessage(envelope)
		if message == "" {
			message = "MarketTime request failed."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	return envelope, nil
}

func markettimeErrorMessage(envelope map[string]any) string {
	if errObject, ok := envelope["error"].(map[string]any); ok {
		if message, ok := errObject["message"].(string); ok && strings.TrimSpace(message) != "" {
			return message
		}
	}
	if message, ok := envelope["message"].(string); ok && strings.TrimSpace(message) != "" {
		return message
	}
	return ""
}

func markettimeAccountID(credentials string) (string, error) {
	var credential struct {
		AccountID string `json:"accountId"`
	}
	if err := json.Unmarshal([]byte(credentials), &credential); err != nil {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The MarketTime Connection credential needs an accountId.")
	}
	accountID := strings.TrimSpace(credential.AccountID)
	if accountID == "" {
		return "", contract.Errorf(contract.ErrCredentialInvalid, "The MarketTime Connection credential needs an accountId.")
	}
	if strings.ContainsAny(accountID, "/\\?#") || strings.Contains(accountID, "..") {
		return "", contract.Errorf(contract.ErrInvalidInput, "accountId must be a MarketTime whoAmI path segment.")
	}
	return accountID, nil
}

func markettimeListQuery(input map[string]any, fields map[string]string) (url.Values, error) {
	query := url.Values{}
	for inputName, queryName := range fields {
		_, ok := input[inputName]
		if !ok || input[inputName] == nil {
			continue
		}
		switch value := input[inputName].(type) {
		case string:
			if strings.TrimSpace(value) != "" {
				query.Set(queryName, value)
			}
		case float64:
			query.Set(queryName, markettimeNumberString(value))
		case int:
			query.Set(queryName, markettimeNumberString(float64(value)))
		case bool:
			query.Set(queryName, boolString(value))
		default:
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a scalar.", inputName)
		}
	}
	if size := query.Get("recordSize"); size != "" {
		parsed, err := parseIntString(size)
		if err != nil || parsed < 1 || parsed > 250 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "recordSize must be between 1 and 250.")
		}
	}
	if size := query.Get("size"); size != "" {
		parsed, err := parseIntString(size)
		if err != nil || parsed < 1 || parsed > 250 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "size must be between 1 and 250.")
		}
	}
	if offset := query.Get("offset"); offset != "" {
		parsed, err := parseIntString(offset)
		if err != nil || parsed < 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "offset must be a non-negative integer.")
		}
	}
	return query, nil
}

func markettimeListOutput(envelope map[string]any, label string) (any, error) {
	records, err := markettimeArray(envelope["response"], label+" records")
	if err != nil {
		return nil, err
	}
	total, err := markettimeInteger(envelope["total"], label+" total")
	if err != nil {
		return nil, err
	}
	timestamp, err := markettimeString(envelope["timeStamp"], label+" timestamp")
	if err != nil {
		return nil, err
	}
	return map[string]any{"records": records, "total": total, "timestamp": timestamp}, nil
}

func markettimeObject(value any, label string) (map[string]any, error) {
	object, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s was not an object.", label)
	}
	return object, nil
}

func markettimeArray(value any, label string) ([]any, error) {
	array, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s was not an array.", label)
	}
	return array, nil
}

func markettimeInteger(value any, label string) (float64, error) {
	number, ok := value.(float64)
	if !ok || number != float64(int64(number)) {
		return 0, contract.Errorf(contract.ErrProviderRequest, "%s was not an integer.", label)
	}
	return number, nil
}

func markettimeString(value any, label string) (string, error) {
	text, ok := value.(string)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "%s was not a string.", label)
	}
	return text, nil
}

func markettimeOptionalBool(input map[string]any, name string) (bool, bool, error) {
	switch value := input[name].(type) {
	case nil:
		return false, false, nil
	case bool:
		return value, true, nil
	default:
		return false, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", name)
	}
}

func boolString(value bool) string {
	return strconv.FormatBool(value)
}

func markettimeNumberString(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func parseIntString(value string) (int, error) {
	return strconv.Atoi(value)
}
