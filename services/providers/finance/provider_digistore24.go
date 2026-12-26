package finance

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

const digistore24BaseURL = "https://www.digistore24.com/api/call"

type digistore24Executor struct {
	client  *http.Client
	baseURL string
}

func NewDigistore24Executor() *digistore24Executor {
	return &digistore24Executor{}
}

func (e *digistore24Executor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "digistore24.get_user_info", "digistore24.list_products", "digistore24.get_product",
		"digistore24.list_buyers", "digistore24.get_buyer", "digistore24.list_purchases", "digistore24.get_purchase":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Digistore24", providers.APIKeyHeader("X-DS-API-KEY", ""))
	if err != nil {
		return nil, err
	}
	headers := providers.ProviderRequestHeaders(auth, nil)
	input := req.Input
	query := url.Values{}
	function := ""

	switch req.ActionID {
	case "digistore24.get_user_info":
		function = "getUserInfo"
	case "digistore24.list_products":
		function = "listProducts"
		digistore24SetQuery(query, "sort_by", input["sortBy"])
	case "digistore24.get_product":
		function = "getProduct"
		id, ok, err := providers.ProviderOptionalInt(input, "productId")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "productId is required.")
		}
		query.Set("product_id", strconv.Itoa(id))
	case "digistore24.list_buyers":
		function = "listBuyers"
		digistore24SetQuery(query, "page_no", input["pageNo"])
		digistore24SetQuery(query, "page_size", input["pageSize"])
	case "digistore24.get_buyer":
		function = "getBuyer"
		id, ok, err := providers.ProviderOptionalInt(input, "buyerId")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "buyerId is required.")
		}
		query.Set("buyer_id", strconv.Itoa(id))
	case "digistore24.list_purchases":
		function = "listPurchases"
		for from, to := range map[string]string{
			"from": "from", "to": "to", "sortBy": "sort_by", "sortOrder": "sort_order",
			"loadTransactions": "load_transactions", "pageNo": "page_no", "pageSize": "page_size",
		} {
			digistore24SetQuery(query, to, input[from])
		}
		if search, ok, err := providers.ProviderOptionalObject(input, "search"); err != nil {
			return nil, err
		} else if ok {
			encoded, err := json.Marshal(digistore24Compact(map[string]any{
				"role": search["role"], "product_id": search["productId"],
				"first_name": search["firstName"], "last_name": search["lastName"],
				"email": search["email"], "has_affiliate": search["hasAffiliate"],
				"affiliate_name": search["affiliateName"], "order_type": search["orderType"],
				"pay_method": search["payMethod"], "billing_type": search["billingType"],
				"transaction_type": search["transactionType"], "currency": search["currency"],
				"purchase_id": search["purchaseId"],
			}))
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "search is not JSON serializable.")
			}
			query.Set("search", string(encoded))
		}
	case "digistore24.get_purchase":
		function = "getPurchase"
		purchaseID, err := providers.ProviderInputString(input, "purchaseId")
		if err != nil {
			return nil, err
		}
		query.Set("purchase_id", purchaseID)
	}

	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	base := e.baseURL
	if base == "" {
		base = digistore24BaseURL
	}
	target := providers.ProviderURL(base, "/"+function, query)
	raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
		Method: http.MethodGet, URL: target, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	var payload any
	if len(strings.TrimSpace(string(raw))) > 0 {
		if err := json.Unmarshal(raw, &payload); err != nil {
			payload = string(raw)
		}
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderError("Digistore24", secret, status, payload)
	}
	envelope, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Digistore24 returned an invalid response."), secret)
	}
	if envelope["result"] == "error" {
		return nil, providers.ProviderError("Digistore24", secret, http.StatusBadRequest, envelope)
	}
	data := envelope["data"]
	if data == nil {
		data = envelope
	}

	return digistore24Normalize(req.ActionID, data)
}

func digistore24Normalize(action string, payload any) (any, error) {
	switch action {
	case "digistore24.get_user_info":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Digistore24 returned invalid user info data.")
		}
		return map[string]any{"userId": digistore24Nullable(record["user_id"]), "userName": digistore24Nullable(record["user_name"]),
			"grantedRoles": digistore24Nullable(record["granted_roles"]), "grantedRolesMessage": digistore24Nullable(record["granted_roles_msg"]), "raw": record}, nil
	case "digistore24.list_products":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Digistore24 returned invalid product data.")
		}
		return map[string]any{"products": items}, nil
	case "digistore24.get_product":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Digistore24 returned invalid product data.")
		}
		if nested, ok := record["product"].(map[string]any); ok {
			record = nested
		}
		return map[string]any{"product": record}, nil
	case "digistore24.list_buyers":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Digistore24 returned invalid buyer list data.")
		}
		items, _ := record["items"].([]any)
		return map[string]any{"pageNo": digistore24Nullable(record["page_no"]), "pageSize": digistore24Nullable(record["page_size"]),
			"itemCount": digistore24Nullable(record["item_count"]), "pageCount": digistore24Nullable(record["page_count"]),
			"buyers": items, "raw": record}, nil
	case "digistore24.get_buyer":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Digistore24 returned invalid buyer data.")
		}
		if data, ok := record["data"].(map[string]any); ok {
			record = data
		}
		if buyer, ok := record["buyer"].(map[string]any); ok {
			record = buyer
		}
		return map[string]any{"buyer": record}, nil
	case "digistore24.list_purchases":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Digistore24 returned invalid purchase list data.")
		}
		items, _ := record["purchase_list"].([]any)
		return map[string]any{"purchases": items, "raw": record}, nil
	default:
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Digistore24 returned invalid purchase data.")
		}
		return map[string]any{"purchases": record, "raw": record}, nil
	}
}

func digistore24SetQuery(query url.Values, key string, value any) {
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) != "" {
			query.Set(key, strings.TrimSpace(typed))
		}
	case float64:
		if typed == float64(int(typed)) {
			query.Set(key, strconv.Itoa(int(typed)))
		}
	case int:
		query.Set(key, strconv.Itoa(typed))
	case bool:
		query.Set(key, strconv.FormatBool(typed))
	}
}

func digistore24Compact(input map[string]any) map[string]any {
	result := make(map[string]any, len(input))
	for key, value := range input {
		if value != nil && value != "" && value != false {
			result[key] = value
		}
	}

	return result
}

func digistore24Nullable(value any) any {
	if value == nil {
		return nil
	}

	return value
}

func NewDigistore24Proxy() *providers.PinnedProxy {
	return providers.NewPinnedProxy("Digistore24", digistore24BaseURL, func(apiKey string) (string, string) {
		return "X-DS-API-KEY", apiKey
	})
}
