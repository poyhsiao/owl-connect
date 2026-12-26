package marketing

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const partnerstackAPIBaseURL = "https://api.partnerstack.com/api"

type partnerstackExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPartnerstackExecutor() *partnerstackExecutor {
	return &partnerstackExecutor{client: http.DefaultClient, baseURL: partnerstackAPIBaseURL}
}

var partnerstackCommonQuery = []string{"limit", "startingAfter", "endingBefore", "minCreated", "maxCreated", "minUpdated", "maxUpdated", "group"}

var partnerstackRoutes = map[string]struct {
	method   string
	path     string
	query    []string
	bodyKeys []string
	result   string
}{
	"partnerstack.list_customers":    {path: "/v2/customers", query: append(append([]string{}, partnerstackCommonQuery...), "partnerKey", "partnershipKey"), result: "customers"},
	"partnerstack.get_customer":      {path: "/v2/customers/", result: "customer"},
	"partnerstack.create_customer":   {method: http.MethodPost, path: "/v2/customers", bodyKeys: []string{"customerKey", "partnerKey", "email", "name", "memberKey", "providerKey", "meta"}, result: "customer"},
	"partnerstack.list_deals":        {path: "/v2/deals", query: append(append([]string{}, partnerstackCommonQuery...), "partnerKey", "customerKeys", "dealKey"), result: "deals"},
	"partnerstack.list_leads":        {path: "/v2/leads", query: append(append([]string{}, partnerstackCommonQuery...), "partnerKey", "leadKey"), result: "leads"},
	"partnerstack.list_partnerships": {path: "/v2/partnerships", query: append(append([]string{}, partnerstackCommonQuery...), "orderBy", "email", "approvedStatus", "includeArchived", "partnershipKey"), result: "partnerships"},
	"partnerstack.get_partnership":   {path: "/v2/partnerships/", result: "partnership"},
}

func (e *partnerstackExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := partnerstackRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential struct {
		APIKey    string `json:"apiKey"`
		PublicKey string `json:"publicKey"`
		Values    struct {
			PublicKey string `json:"publicKey"`
		} `json:"values"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The PartnerStack Connection credential must be JSON with an apiKey and publicKey.")
	}
	secret := strings.TrimSpace(credential.APIKey)
	publicKey := strings.TrimSpace(credential.PublicKey)
	if publicKey == "" {
		publicKey = strings.TrimSpace(credential.Values.PublicKey)
	}
	if secret == "" || publicKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The PartnerStack Connection credential must include apiKey and publicKey.")
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	path := route.path
	switch req.ActionID {
	case "partnerstack.get_customer":
		key, err := providers.ProviderInputString(input, "customerKey")
		if err != nil {
			return nil, err
		}
		path += providers.JSEncode(key)
	case "partnerstack.get_partnership":
		key, err := providers.ProviderInputString(input, "uniqueIdentifier")
		if err != nil {
			return nil, err
		}
		path += providers.JSEncode(key)
	case "partnerstack.create_customer":
		for _, key := range []string{"customerKey", "partnerKey", "email"} {
			if _, err := providers.ProviderInputString(input, key); err != nil {
				return nil, err
			}
		}
	}
	query := url.Values{}
	for _, key := range route.query {
		value, present := input[key]
		if !present || value == nil {
			continue
		}
		if list, ok := value.([]any); ok {
			for _, item := range list {
				query.Add(strings.ToLower(key), providers.ProviderStringValue(item))
			}
			continue
		}
		keyName := partnerstackQueryName(key)
		query.Set(keyName, providers.ProviderStringValue(value))
	}
	target := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	method := route.method
	if method == "" {
		method = http.MethodGet
	}
	basic := base64.StdEncoding.EncodeToString([]byte(publicKey + ":" + secret))
	headers := map[string]string{"Authorization": "Basic " + basic, "accept": "application/json"}
	var body any
	if len(route.bodyKeys) > 0 {
		payload := map[string]any{}
		for _, key := range route.bodyKeys {
			if value, present := input[key]; present && value != nil {
				payload[key] = value
			}
		}
		body = payload
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(partnerstackStatusError(status, payload), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "PartnerStack returned an invalid JSON payload."), secret)
	}
	data, _ := record["data"].(map[string]any)
	if route.result == "customers" || route.result == "deals" || route.result == "leads" || route.result == "partnerships" {
		items, _ := data["items"].([]any)
		if items == nil {
			items = []any{}
		}
		return map[string]any{route.result: items, "hasMore": data["has_more"] == true}, nil
	}
	if data != nil {
		return map[string]any{route.result: data}, nil
	}

	return map[string]any{route.result: record}, nil
}

func partnerstackQueryName(name string) string {
	switch name {
	case "startingAfter":
		return "starting_after"
	case "endingBefore":
		return "ending_before"
	case "minCreated":
		return "min_created"
	case "maxCreated":
		return "max_created"
	case "minUpdated":
		return "min_updated"
	case "maxUpdated":
		return "max_updated"
	case "partnerKey":
		return "partner_key"
	case "partnershipKey":
		return "partnership_key"
	case "customerKeys":
		return "customer_key"
	case "dealKey":
		return "deal_key"
	case "leadKey":
		return "lead_key"
	case "orderBy":
		return "order_by"
	case "approvedStatus":
		return "approved_status"
	case "includeArchived":
		return "include_archived"
	default:
		return name
	}
}

func partnerstackStatusError(status int, payload any) error {
	message := providers.ProviderErrorMessage(payload)
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}
