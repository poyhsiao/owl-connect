package finance

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const vatlayerAPIBaseURL = "https://apilayer.net/api"

type vatlayerExecutor struct {
	client  *http.Client
	baseURL string
}

func NewVatlayerExecutor() *vatlayerExecutor {
	return &vatlayerExecutor{client: http.DefaultClient, baseURL: vatlayerAPIBaseURL}
}

func (e *vatlayerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "VATlayer", providers.APIKeyQuery("access_key"))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	var path string
	query := url.Values{}
	switch strings.TrimPrefix(req.ActionID, "vatlayer.") {
	case "validate_vat_number":
		vat, err := providers.ProviderInputString(input, "vatNumber")
		if err != nil {
			return nil, err
		}
		path = "/validate"
		query.Set("vat_number", vat)
	case "get_rate":
		path = "/rate"
		if err := vatlayerCountrySelector(query, input); err != nil {
			return nil, err
		}
	case "list_rates":
		path = "/rate_list"
	case "calculate_price":
		amount, ok, err := providers.ProviderOptionalNumber(input, "amount")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "amount must be a finite number.")
		}
		path = "/price"
		query.Set("amount", strconv.FormatFloat(amount, 'f', -1, 64))
		if text := providers.ProviderOptionalString(input, "type"); text != "" {
			query.Set("type", text)
		}
		if flag, ok, err := providers.ProviderOptionalBool(input, "incl"); err != nil {
			return nil, err
		} else if ok {
			if flag {
				query.Set("incl", "1")
			} else {
				query.Set("incl", "0")
			}
		}
		if err := vatlayerCountrySelector(query, input); err != nil {
			return nil, err
		}
	case "list_types":
		path = "/types"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	query.Set(auth.QueryName, auth.QueryValue)

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodGet,
		URL:    providers.ProviderURL(e.baseURL, path, query),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	record, ok := payload.(map[string]any)
	if ok && record["success"] == false {
		errorRecord, _ := record["error"].(map[string]any)
		code, _ := providers.ProviderInteger(errorRecord["code"])
		errorType := providers.ProviderStringOrEmpty(errorRecord["type"])
		message := providers.ProviderRedactKey(providers.ProviderStringOrEmpty(errorRecord["info"]), secret)
		if message == "" {
			message = "vatlayer request failed"
		}
		switch {
		case code == 104 || errorType == "usage_limit_reached":
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusTooManyRequests, message), secret)
		case code == 500 || errorType == "internal_server_error":
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, message), secret)
		default:
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrInvalidInput, "%s", message), secret)
		}
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(providers.ProviderRESTMessage(raw), secret)
		if message == "" {
			message = "vatlayer request failed"
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "VATlayer returned an invalid JSON response.")
	}
	return record, nil
}

func vatlayerCountrySelector(query url.Values, input map[string]any) error {
	country := providers.ProviderOptionalString(input, "countryCode")
	ip := providers.ProviderOptionalString(input, "ipAddress")
	useClientIP, _, err := providers.ProviderOptionalBool(input, "useClientIp")
	if err != nil {
		return err
	}
	selected := 0
	if country != "" {
		selected++
	}
	if ip != "" {
		selected++
	}
	if useClientIP {
		selected++
	}
	if selected != 1 {
		return contract.Errorf(contract.ErrInvalidInput, "exactly one of countryCode, ipAddress, or useClientIp must be provided.")
	}
	if country != "" {
		query.Set("country_code", strings.ToUpper(country))
	}
	if ip != "" {
		query.Set("ip_address", ip)
	}
	if useClientIP {
		query.Set("use_client_ip", "1")
	}
	return nil
}
