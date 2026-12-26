package finance

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const tendataBaseURL = "https://open-api.tendata.cn/v2"

type tendataEndpoint struct {
	method string
	path   string
	trade  bool
}

var tendataEndpoints = map[string]tendataEndpoint{
	"count_trades":             {http.MethodPost, "/trade/row-count", true},
	"list_trades":              {http.MethodPost, "/trade", true},
	"count_specific_trades":    {http.MethodPost, "/trade/row-count/specific", true},
	"list_specific_trades":     {http.MethodPost, "/trade/specific", true},
	"get_importer_stats":       {http.MethodPost, "/trade/importers-stat", true},
	"get_exporter_stats":       {http.MethodPost, "/trade/exporters-stat", true},
	"list_importer_names":      {http.MethodPost, "/trade/importers-name", true},
	"list_exporter_names":      {http.MethodPost, "/trade/exporters-name", true},
	"list_importers":           {http.MethodPost, "/trade/importers", true},
	"list_exporters":           {http.MethodPost, "/trade/exporters", true},
	"analyze_origins":          {http.MethodPost, "/trade/country-of-origin-code", true},
	"analyze_destinations":     {http.MethodPost, "/trade/country-of-destination-code", true},
	"analyze_trade_trends":     {http.MethodPost, "/trade/volume-of-trade", true},
	"analyze_hs_codes":         {http.MethodPost, "/trade/hs-code", true},
	"list_companies":           {http.MethodGet, "/company/list", false},
	"get_company":              {http.MethodGet, "/company", false},
	"list_contacts":            {http.MethodGet, "/contact", false},
	"get_contact_social_links": {http.MethodGet, "/contact/{mailsouId}/social", false},
	"get_account":              {http.MethodGet, "/account", false},
	"list_charge_records":      {http.MethodPost, "/billing/charges/query", false},
}

var tendataRangeFields = map[string]bool{
	"weight": true, "quantity": true, "sumOfUSD": true, "weightUnitPriceUSD": true, "quantityUnitPriceUSD": true,
}

type tendataExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTendataExecutor() *tendataExecutor {
	return &tendataExecutor{client: http.DefaultClient, baseURL: tendataBaseURL}
}

func (e *tendataExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Tendata")
	if err != nil {
		return nil, err
	}
	name := strings.TrimPrefix(req.ActionID, "tendata.")
	endpoint, ok := tendataEndpoints[name]
	if !ok || req.ActionID != "tendata."+name {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	input := map[string]any{}
	for key, value := range req.Input {
		input[key] = value
	}
	tendataApplyDefaults(name, input)
	if endpoint.trade {
		if err := tendataValidateTrade(input); err != nil {
			return nil, err
		}
	}
	path := endpoint.path
	if name == "get_contact_social_links" {
		id, err := providers.ProviderInputString(input, "mailsouId")
		if err != nil || id == "." || id == ".." {
			return nil, contract.Errorf(contract.ErrInvalidInput, "mailsouId is required and must be a valid contact identifier.")
		}
		path = strings.ReplaceAll(path, "{mailsouId}", providers.JSEncode(id))
	}

	query := url.Values{}
	body := map[string]any{}
	for key, value := range input {
		if value == nil || key == "mailsouId" {
			continue
		}
		if endpoint.method == http.MethodGet {
			query.Set(key, providers.ProviderQueryString(value))
			continue
		}
		if tendataRangeFields[key] {
			if items, ok := value.([]any); ok {
				values := make([]string, 0, len(items))
				for _, item := range items {
					values = append(values, providers.ProviderQueryString(item))
				}
				body[key] = values
				continue
			}
		}
		body[key] = value
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if endpoint.method == http.MethodGet && len(query) > 0 {
		target += "?" + query.Encode()
	}

	token, err := e.accessToken(ctx, apiKey)
	if err != nil {
		return nil, err
	}
	for attempt := 0; ; attempt++ {
		var requestBody any
		if endpoint.method == http.MethodPost {
			requestBody = body
		}
		raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
			Method:  endpoint.method,
			URL:     target,
			Headers: map[string]string{"accept": "application/json", "content-type": "application/json", "Authorization": "Bearer " + token},
			Body:    requestBody,
		})
		if err != nil {
			return nil, providers.ProviderRedactAll(err, apiKey, token)
		}
		payload, parseErr := providers.ProviderJSONValue(raw)
		if parseErr != nil {
			return nil, providers.ProviderRedactAll(parseErr, apiKey, token)
		}
		if attempt == 0 && tendataInvalidToken(payload) {
			token, err = e.refreshToken(ctx, apiKey)
			if err != nil {
				return nil, err
			}
			continue
		}
		return tendataResult(status, payload, apiKey, token)
	}
}

func (e *tendataExecutor) accessToken(ctx context.Context, apiKey string) (string, error) {
	url := strings.TrimRight(e.baseURL, "/") + "/access-token?apiKey=" + url.QueryEscape(apiKey)
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     url,
		Headers: map[string]string{"accept": "application/json"},
	})
	if err != nil {
		return "", providers.ProviderRedactError(err, apiKey)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		return "", providers.ProviderRedactError(parseErr, apiKey)
	}
	result, err := tendataResult(status, payload, apiKey)
	if err != nil {
		return "", err
	}
	envelope, ok := result.(map[string]any)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "Tendata response is missing its access token.")
	}
	data, ok := envelope["data"].(map[string]any)
	if !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "Tendata response is missing its access token.")
	}
	token := providers.ProviderOptionalString(data, "accessToken")
	if token == "" || providers.ProviderOptionalString(data, "unit") != "SECONDS" || providers.ProviderOptionalString(data, "tokenType") != "Bearer" {
		return "", contract.Errorf(contract.ErrProviderRequest, "Tendata returned unsupported access token metadata.")
	}
	return token, nil
}

func (e *tendataExecutor) refreshToken(ctx context.Context, apiKey string) (string, error) {
	return e.accessToken(ctx, apiKey)
}

func tendataResult(status int, payload any, secrets ...string) (any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Tendata response must be an object.")
	}
	if (status >= 200 && status < 300) && record["success"] == true {
		return record, nil
	}
	code := providers.ProviderQueryString(record["code"])
	if record["code"] == nil {
		code = ""
	}
	message := providers.ProviderOptionalString(record, "msg")
	if message == "" {
		message = "Tendata request failed"
	}
	message = providers.ProviderRedactKey(message, secrets...)
	if code == "40101" || code == "40102" {
		return nil, contract.Errorf(&contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests}, "%s", message)
	}
	if status >= 200 && status < 300 {
		status = http.StatusBadGateway
	}
	return nil, &contract.RuntimeError{Code: "provider_error", Status: status, Message: message}
}

func tendataInvalidToken(payload any) bool {
	record, ok := payload.(map[string]any)
	return ok && record["success"] == false && providers.ProviderQueryString(record["code"]) == "40302"
}

func tendataApplyDefaults(action string, input map[string]any) {
	paginated := map[string]bool{
		"list_trades": true, "list_specific_trades": true, "list_importer_names": true, "list_exporter_names": true,
		"list_importers": true, "list_exporters": true, "analyze_origins": true, "analyze_destinations": true,
		"analyze_trade_trends": true, "analyze_hs_codes": true,
	}
	if action == "list_companies" || action == "list_contacts" || paginated[action] {
		if input["pageNo"] == nil {
			input["pageNo"] = 1
		}
		if input["pageSize"] == nil {
			if action == "list_companies" {
				input["pageSize"] = 20
			} else {
				input["pageSize"] = 10
			}
		}
	}
	if action == "list_charge_records" && input["limit"] == nil {
		input["limit"] = 100
	}
}

func tendataValidateTrade(input map[string]any) error {
	start := providers.ProviderOptionalString(input, "startDate")
	end := providers.ProviderOptionalString(input, "endDate")
	if start == "" {
		return contract.Errorf(contract.ErrInvalidInput, "startDate is required.")
	}
	if end == "" {
		return contract.Errorf(contract.ErrInvalidInput, "endDate is required.")
	}
	from, err1 := time.Parse("2006-01-02", start)
	to, err2 := time.Parse("2006-01-02", end)
	maxDays := 1096
	if providers.ProviderOptionalString(input, "catalog") == "all" {
		maxDays = 365
	}
	days := to.Sub(from).Hours() / 24
	if err1 != nil || err2 != nil || days < 0 || days > float64(maxDays) {
		return contract.Errorf(contract.ErrInvalidInput, "endDate - startDate must be between 0 and %d days.", maxDays)
	}
	if pageNo, ok, err := providers.ProviderOptionalInt(input, "pageNo"); err != nil {
		return err
	} else if ok {
		if pageSize, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err != nil {
			return err
		} else if ok && pageNo*pageSize > 10000 {
			return contract.Errorf(contract.ErrInvalidInput, "pageNo × pageSize must not exceed 10000.")
		}
	}
	hasCriteria := false
	for _, key := range []string{"hsCode", "productDesc", "importer", "exporter"} {
		if providers.ProviderOptionalString(input, key) != "" {
			hasCriteria = true
		}
	}
	groups, _ := input["conditionGroups"].([]any)
	if !hasCriteria && len(groups) == 0 {
		return contract.Errorf(contract.ErrInvalidInput, "Trade queries require hsCode, productDesc, importer, exporter, or conditionGroups.")
	}
	if len(groups) > 0 {
		for _, key := range []string{"productDesc", "hsCode", "importer", "exporter", "portOfDeparture", "portOfArrival", "transportType", "quantityUnit", "searchMode"} {
			if _, exists := input[key]; exists {
				return contract.Errorf(contract.ErrInvalidInput, "%s cannot be combined with conditionGroups.", key)
			}
		}
		for key := range tendataRangeFields {
			if _, exists := input[key]; exists {
				return contract.Errorf(contract.ErrInvalidInput, "%s cannot be combined with conditionGroups.", key)
			}
		}
		total := 0
		for _, value := range groups {
			group, ok := value.(map[string]any)
			if !ok {
				return contract.Errorf(contract.ErrInvalidInput, "conditionGroups must contain objects.")
			}
			conditions, _ := group["conditions"].([]any)
			if len(conditions) == 0 {
				return contract.Errorf(contract.ErrInvalidInput, "Each condition group must include a CONTAINS condition.")
			}
			contains := false
			for _, condition := range conditions {
				record, ok := condition.(map[string]any)
				if !ok {
					return contract.Errorf(contract.ErrInvalidInput, "conditions must contain objects.")
				}
				operator := providers.ProviderOptionalString(record, "operator")
				if operator == "" || operator == "CONTAINS" {
					contains = true
				}
			}
			if !contains {
				return contract.Errorf(contract.ErrInvalidInput, "Each condition group must include a CONTAINS condition.")
			}
			total += len(conditions)
		}
		if total > 25 {
			return contract.Errorf(contract.ErrInvalidInput, "conditionGroups must contain at most 25 conditions in total.")
		}
	}
	for _, key := range []string{"weight", "quantity", "sumOfUSD", "weightUnitPriceUSD", "quantityUnitPriceUSD"} {
		raw, exists := input[key]
		if !exists || raw == nil {
			continue
		}
		items, ok := raw.([]any)
		if !ok || len(items) != 2 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must contain lower and upper bounds.", key)
		}
		low, err1 := strconv.ParseFloat(providers.ProviderQueryString(items[0]), 64)
		high, err2 := strconv.ParseFloat(providers.ProviderQueryString(items[1]), 64)
		if err1 != nil || err2 != nil || low > high {
			return contract.Errorf(contract.ErrInvalidInput, "%s must contain finite bounds in ascending order.", key)
		}
	}
	return nil
}
