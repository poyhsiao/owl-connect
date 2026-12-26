package finance

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const paystackAPIBaseURL = "https://api.paystack.co"

type paystackExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPaystackExecutor() *paystackExecutor {
	return &paystackExecutor{client: http.DefaultClient, baseURL: paystackAPIBaseURL}
}

type paystackRoute struct {
	method   string
	path     string
	pathKey  string
	query    []string
	body     []string
	required []string
	shape    string
}

var paystackRoutes = map[string]paystackRoute{
	"paystack.list_customers": {
		path:  "/customer",
		query: []string{"page", "perPage", "from", "to"},
		shape: "customers",
	},
	"paystack.create_customer": {
		method:   http.MethodPost,
		path:     "/customer",
		body:     []string{"email", "first_name", "last_name", "phone", "metadata"},
		required: []string{"email"},
		shape:    "customer",
	},
	"paystack.get_customer": {
		path:     "/customer/",
		pathKey:  "email_or_code",
		required: []string{"email_or_code"},
		shape:    "customer",
	},
	"paystack.update_customer": {
		method:   http.MethodPut,
		path:     "/customer/",
		pathKey:  "code",
		body:     []string{"first_name", "last_name", "phone", "metadata"},
		required: []string{"code", "email"},
		shape:    "customer",
	},
	"paystack.initialize_transaction": {
		method:   http.MethodPost,
		path:     "/transaction/initialize",
		body:     []string{"email", "amount", "currency", "reference", "callback_url", "metadata"},
		required: []string{"email", "amount"},
		shape:    "data",
	},
	"paystack.list_transactions": {
		path:  "/transaction",
		query: []string{"page", "perPage", "from", "to", "status", "customer"},
		shape: "transactions",
	},
	"paystack.get_transaction": {
		path:     "/transaction/",
		pathKey:  "id",
		required: []string{"id"},
		shape:    "transaction",
	},
	"paystack.verify_transaction": {
		path:     "/transaction/verify/",
		pathKey:  "reference",
		required: []string{"reference"},
		shape:    "transaction",
	},
}

func (e *paystackExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := paystackRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Paystack", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, name := range route.required {
		if name == "amount" {
			if _, err := providers.ProviderRequiredInt(input, name); err != nil {
				return nil, err
			}
			continue
		}
		if _, err := providers.ProviderInputString(input, name); err != nil {
			return nil, err
		}
	}
	path := route.path
	if route.pathKey != "" {
		id, err := providers.ProviderInputString(input, route.pathKey)
		if err != nil {
			return nil, err
		}
		path += providers.JSEncode(id)
	}
	query := url.Values{}
	for _, key := range route.query {
		value, present := input[key]
		if !present || value == nil {
			continue
		}
		if key == "page" || key == "perPage" {
			if n, ok := providers.ProviderInteger(value); ok {
				query.Set(key, strconv.Itoa(n))
				continue
			}
		}
		query.Set(key, providers.ProviderStringValue(value))
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  route.method,
		URL:     target,
		Headers: map[string]string{"Authorization": auth.HeaderValue, "Accept": "application/json", "Content-Type": "application/json"},
	}
	if call.Method == "" {
		call.Method = http.MethodGet
	}
	if len(route.body) > 0 {
		body := map[string]any{}
		for _, key := range route.body {
			if value := input[key]; value != nil {
				body[key] = value
			}
		}
		if len(body) > 0 {
			call.Body = body
		}
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		if status == http.StatusBadRequest || status == http.StatusNotFound {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", providers.ProviderRedactKey(paystackStatusMessage(payload, status), secret))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, paystackStatusMessage(payload, status)), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Paystack returned an invalid response object.")
	}
	switch route.shape {
	case "data":
		data, ok := record["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Paystack response missing data object.")
		}
		return data, nil
	case "customers", "transactions":
		items, _ := record["data"].([]any)
		if items == nil {
			items = []any{}
		}
		return map[string]any{route.shape: items, "meta": providers.ProviderNullableObject(record["meta"])}, nil
	default:
		data, ok := record["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Paystack response missing data object.")
		}
		return map[string]any{route.shape: data}, nil
	}
}

func paystackStatusMessage(payload any, status int) string {
	if message := providers.ProviderErrorMessage(payload); message != "" {
		return message
	}
	return "Paystack request failed with HTTP " + strconv.Itoa(status) + "."
}
