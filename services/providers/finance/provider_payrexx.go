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

const payrexxAPIBaseURL = "https://api.payrexx.com/v1.16"

type payrexxExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPayrexxExecutor() *payrexxExecutor {
	return &payrexxExecutor{client: http.DefaultClient, baseURL: payrexxAPIBaseURL}
}

func (e *payrexxExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		APIKey   string         `json:"apiKey"`
		Instance string         `json:"instance"`
		Metadata map[string]any `json:"metadata"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil || strings.TrimSpace(credential.APIKey) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Payrexx Connection credential must be JSON with an apiKey.")
	}
	secret := strings.TrimSpace(credential.APIKey)
	instance := strings.TrimSpace(credential.Instance)
	if instance == "" {
		instance = providers.ProviderOptionalString(credential.Metadata, "instance")
	}
	if instance == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Payrexx Connection credential requires an instance.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method := http.MethodGet
	path := ""
	form := url.Values{}
	wrap := ""
	switch req.ActionID {
	case "payrexx.list_payment_providers":
		path = "/PaymentProvider/"
		wrap = "paymentProviders"
	case "payrexx.list_transactions":
		path = "/Transaction/"
		for _, key := range []string{"filterDatetimeUtcGreaterThan", "filterDatetimeUtcLessThan", "filterMyTransactionsOnly", "orderByTime", "offset", "limit"} {
			if value, present := input[key]; present && value != nil {
				if key == "filterMyTransactionsOnly" || key == "preAuthorization" || key == "reservation" {
					if boolean, ok, err := providers.ProviderOptionalBool(input, key); err == nil && ok {
						if boolean {
							form.Set(key, "1")
						} else {
							form.Set(key, "0")
						}
					}
					continue
				}
				form.Set(key, providers.ProviderStringValue(value))
			}
		}
		wrap = "transactions"
	case "payrexx.get_transaction", "payrexx.get_gateway":
		id, err := providers.ProviderRequiredInt(input, "id")
		if err != nil {
			return nil, err
		}
		if req.ActionID == "payrexx.get_transaction" {
			path = "/Transaction/" + strconv.Itoa(id) + "/"
			wrap = "transaction"
		} else {
			path = "/Gateway/" + strconv.Itoa(id) + "/"
			wrap = "gateway"
		}
	case "payrexx.create_gateway":
		method = http.MethodPost
		path = "/Gateway/"
		amount, err := providers.ProviderRequiredInt(input, "amount")
		if err != nil {
			return nil, err
		}
		currency, err := providers.ProviderInputString(input, "currency")
		if err != nil {
			return nil, err
		}
		form.Set("amount", strconv.Itoa(amount))
		form.Set("currency", strings.ToUpper(currency))
		for _, key := range []string{"purpose", "referenceId", "sku", "vatRate", "successRedirectUrl", "failedRedirectUrl", "cancelRedirectUrl"} {
			if value, present := input[key]; present && value != nil {
				form.Set(key, providers.ProviderStringValue(value))
			}
		}
		for _, key := range []string{"preAuthorization", "reservation"} {
			if boolean, ok, err := providers.ProviderOptionalBool(input, key); err == nil && ok {
				if boolean {
					form.Set(key, "1")
				} else {
					form.Set(key, "0")
				}
			}
		}
		wrap = "gateway"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	target := e.baseURL + path
	query := url.Values{}
	query.Set("instance", instance)
	target += "?" + query.Encode()
	headers := map[string]string{"X-API-KEY": secret, "Accept": "application/json"}
	var body any
	if len(form) > 0 {
		headers["Content-Type"] = "application/x-www-form-urlencoded;charset=UTF-8"
		body = form.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	record, _ := payload.(map[string]any)
	if status < 200 || status >= 300 || (record != nil && record["status"] == "error") {
		return nil, providers.ProviderRedactError(payrexxStatusError(status, payload), secret)
	}
	if record == nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Payrexx returned an invalid JSON payload."), secret)
	}
	if wrap == "paymentProviders" || wrap == "transactions" {
		data, _ := record["data"].(map[string]any)
		items := []any{}
		if data != nil {
			if list, ok := data[wrap].([]any); ok {
				items = list
			}
		}
		return map[string]any{wrap: items}, nil
	}
	data, _ := record["data"].(map[string]any)
	if data == nil {
		data = record
	}
	if object, ok := data[wrap].(map[string]any); ok {
		return map[string]any{wrap: object}, nil
	}

	return map[string]any{wrap: data}, nil
}

func payrexxStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}
