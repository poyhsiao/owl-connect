package finance

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const gumroadAPIBaseURL = "https://api.gumroad.com/v2"

type gumroadExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGumroadExecutor() *gumroadExecutor {
	return &gumroadExecutor{client: http.DefaultClient, baseURL: gumroadAPIBaseURL}
}

func (e *gumroadExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Gumroad", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}

	method, path := http.MethodGet, ""
	params := url.Values{}
	switch req.ActionID {
	case "gumroad.get_current_user":
		path = "/user"
	case "gumroad.list_products":
		path = "/products"
	case "gumroad.get_product":
		id, err := providers.ProviderInputString(req.Input, "productId")
		if err != nil {
			return nil, err
		}
		path = "/products/" + providers.JSEncode(id)
	case "gumroad.list_sales":
		path = "/sales"
		for inputKey, param := range map[string]string{
			"after": "after", "before": "before", "productId": "product_id", "email": "email",
			"orderId": "order_id", "name": "name", "licenseKey": "license_key", "pageKey": "page_key",
		} {
			gumroadSetParam(params, param, req.Input[inputKey])
		}
	case "gumroad.get_sale":
		id, err := providers.ProviderInputString(req.Input, "saleId")
		if err != nil {
			return nil, err
		}
		path = "/sales/" + providers.JSEncode(id)
	case "gumroad.list_product_subscribers":
		id, err := providers.ProviderInputString(req.Input, "productId")
		if err != nil {
			return nil, err
		}
		path = "/products/" + providers.JSEncode(id) + "/subscribers"
		gumroadSetParam(params, "email", req.Input["email"])
		gumroadSetParam(params, "paginated", req.Input["paginated"])
		gumroadSetParam(params, "page_key", req.Input["pageKey"])
	case "gumroad.mark_sale_as_shipped":
		id, err := providers.ProviderInputString(req.Input, "saleId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPut, "/sales/"+providers.JSEncode(id)+"/mark_as_shipped"
		gumroadSetParam(params, "tracking_url", req.Input["trackingUrl"])
	case "gumroad.refund_sale":
		id, err := providers.ProviderInputString(req.Input, "saleId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPut, "/sales/"+providers.JSEncode(id)+"/refund"
		gumroadSetParam(params, "amount_cents", req.Input["amountCents"])
	case "gumroad.resend_sale_receipt":
		id, err := providers.ProviderInputString(req.Input, "saleId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPost, "/sales/"+providers.JSEncode(id)+"/resend_receipt"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	params.Set("access_token", secret)
	call := providers.ProviderCall{
		Method: method,
		URL:    strings.TrimRight(e.baseURL, "/") + path,
		Headers: map[string]string{
			"accept": "application/json",
		},
	}
	if method == http.MethodGet {
		call.URL += "?" + params.Encode()
	} else {
		call.Form = params
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(gumroadErrorMessage(payload, status), secret))
	}
	if parseErr != nil {
		return nil, parseErr
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Gumroad response must be an object.")
	}
	if success, ok := record["success"].(bool); ok && !success {
		return nil, providers.ProviderStatusError(http.StatusBadGateway,
			providers.ProviderRedactKey(gumroadErrorMessage(record, status), secret))
	}
	if req.ActionID == "gumroad.list_sales" || req.ActionID == "gumroad.list_product_subscribers" {
		if _, ok := record["next_page_url"]; !ok {
			record["next_page_url"] = nil
		}
		if _, ok := record["next_page_key"]; !ok {
			record["next_page_key"] = nil
		}
	}

	return record, nil
}

func gumroadSetParam(params url.Values, key string, value any) {
	switch typed := value.(type) {
	case nil:
		return
	case string:
		if strings.TrimSpace(typed) != "" {
			params.Set(key, typed)
		}
	case bool:
		params.Set(key, fmt.Sprint(typed))
	case int:
		params.Set(key, fmt.Sprint(typed))
	case float64:
		params.Set(key, fmt.Sprint(int64(typed)))
	}
}

func gumroadErrorMessage(payload any, status int) string {
	record, _ := payload.(map[string]any)
	if message, ok := record["message"].(string); ok && strings.TrimSpace(message) != "" {
		return message
	}

	return fmt.Sprintf("Gumroad request failed with status %d", status)
}
