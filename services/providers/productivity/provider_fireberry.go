package productivity

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const fireberryBaseURL = "https://api.fireberry.com"

type fireberryExecutor struct {
	client  *http.Client
	baseURL string
}

func NewFireberryExecutor() *fireberryExecutor {
	return &fireberryExecutor{client: http.DefaultClient, baseURL: fireberryBaseURL}
}

func (e *fireberryExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Fireberry", providers.APIKeyHeader("tokenid", ""))
	if err != nil {
		return nil, err
	}

	var method, path string
	var body any
	query := url.Values{}
	switch req.ActionID {
	case "fireberry.query_records":
		if _, err := providers.ProviderInputString(req.Input, "objectType"); err != nil {
			return nil, err
		}
		fields, ok := req.Input["fields"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "fields must be an array.")
		}
		method, path = http.MethodPost, "/api/v3/query"
		body = map[string]any{"objectType": req.Input["objectType"], "fields": fields}
		for _, key := range []string{"filter", "orderBy", "groupBy", "pageNumber", "pageSize"} {
			if value := req.Input[key]; value != nil {
				body.(map[string]any)[key] = value
			}
		}
	case "fireberry.list_accounts", "fireberry.list_contacts":
		object := fireberryObject(req.ActionID)
		path = "/api/record/" + object
		for _, pair := range [][2]string{{"pagesize", "pageSize"}, {"pagenumber", "pageNumber"}} {
			if value := req.Input[pair[1]]; value != nil {
				query.Set(pair[0], fmt.Sprint(value))
			}
		}
	case "fireberry.get_account", "fireberry.get_contact", "fireberry.delete_account", "fireberry.delete_contact":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/api/record/"+fireberryObject(req.ActionID)+"/"+providers.JSEncode(id)
		if strings.HasPrefix(req.ActionID, "fireberry.delete_") {
			method = http.MethodDelete
		}
	case "fireberry.create_account", "fireberry.create_contact", "fireberry.update_account", "fireberry.update_contact":
		fields, ok := req.Input["fields"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "fields must be an object.")
		}
		method = http.MethodPost
		if strings.HasPrefix(req.ActionID, "fireberry.update_") {
			method = http.MethodPut
		}
		path = "/api/record/" + fireberryObject(req.ActionID)
		if method == http.MethodPut {
			id, err := providers.ProviderInputString(req.Input, "id")
			if err != nil {
				return nil, err
			}
			path += "/" + providers.JSEncode(id)
		}
		body = fields
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{"tokenid": auth.HeaderValue},
		Body:    body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := fireberryErrorMessage(payload)
		if message == "" {
			message = "fireberry request failed with " + strconv.Itoa(status)
		}
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secret))
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "fireberry returned invalid JSON.")
	}

	switch {
	case req.ActionID == "fireberry.query_records":
		records := fireberryQueryRecords(object)
		return map[string]any{"records": records, "raw": object}, nil
	case strings.HasPrefix(req.ActionID, "fireberry.list_"):
		data, ok := object["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "fireberry response is missing data.")
		}
		records, ok := data["Records"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "fireberry response is missing Records.")
		}
		return map[string]any{
			"primaryKey":   fireberryStringField(data, "PrimaryKey"),
			"primaryField": fireberryStringField(data, "PrimaryField"),
			"totalRecords": fireberryNumberField(data, "Total_Records"),
			"pageSize":     fireberryNumberField(data, "Page_Size"),
			"pageNumber":   fireberryNumberField(data, "Page_Number"),
			"records":      records,
			"raw":          object,
		}, nil
	case strings.HasPrefix(req.ActionID, "fireberry.get_"):
		data, ok := object["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "fireberry response is missing data.")
		}
		record, ok := data["Record"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "fireberry response is missing Record.")
		}
		return map[string]any{"record": record, "raw": object}, nil
	case strings.HasPrefix(req.ActionID, "fireberry.delete_"):
		return map[string]any{"success": object["success"] == true, "message": fireberryStringOrEmpty(object["message"]), "raw": object}, nil
	default:
		data, _ := object["data"].(map[string]any)
		record := any(data)
		if data == nil {
			record = map[string]any{}
		} else if nested, ok := data["Record"].(map[string]any); ok {
			record = nested
		}
		return map[string]any{
			"success": object["success"] == true,
			"message": fireberryStringOrEmpty(object["message"]),
			"record":  record,
			"raw":     object,
		}, nil
	}
}

func fireberryObject(action string) string {
	if strings.HasSuffix(action, "_accounts") || strings.HasSuffix(action, "_account") {
		return "account"
	}

	return "contact"
}

func fireberryQueryRecords(payload map[string]any) []any {
	data := payload["data"]
	if list, ok := data.([]any); ok {
		return list
	}
	if object, ok := data.(map[string]any); ok {
		if list, ok := object["Records"].([]any); ok {
			return list
		}
		if list, ok := object["records"].([]any); ok {
			return list
		}
	}

	return []any{}
}

func fireberryStringField(object map[string]any, key string) string {
	value, _ := object[key].(string)

	return value
}

func fireberryStringOrEmpty(value any) string {
	text, _ := value.(string)

	return text
}

func fireberryNumberField(object map[string]any, key string) float64 {
	value, _ := object[key].(float64)

	return value
}

func fireberryErrorMessage(payload any) string {
	object, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"Message", "message"} {
		if value, ok := object[key].(string); ok && strings.TrimSpace(value) != "" {
			return value
		}
	}
	if nested, ok := object["error"].(map[string]any); ok {
		for _, key := range []string{"Message", "message"} {
			if value, ok := nested[key].(string); ok && strings.TrimSpace(value) != "" {
				return value
			}
		}
	}

	return ""
}
