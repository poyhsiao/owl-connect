package security

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const ipregistryDefaultBaseURL = "https://api.ipregistry.co"

type ipregistryExecutor struct {
	client  *http.Client
	baseURL string
}

func NewIPRegistryExecutor() *ipregistryExecutor {
	return &ipregistryExecutor{client: http.DefaultClient, baseURL: ipregistryDefaultBaseURL}
}

func (e *ipregistryExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "Ipregistry", providers.APIKeyHeader("Authorization", "ApiKey "))
	if err != nil {
		return nil, err
	}

	action := strings.TrimPrefix(req.ActionID, "ipregistry.")
	segments := []string{}
	query := url.Values{}
	method := http.MethodGet
	var body any
	resultKey := "data"

	switch action {
	case "lookup_ip":
		ip, err := providers.ProviderInputString(req.Input, "ipAddress")
		if err != nil {
			return nil, err
		}
		segments = []string{ip}
		if req.Input["includeHostname"] == true {
			query.Set("hostname", "true")
		}
		ipregistrySetFields(query, req.Input)
	case "lookup_asn":
		asn, err := providers.ProviderInputString(req.Input, "asn")
		if err != nil {
			return nil, err
		}
		segments = []string{ipregistryNormalizeASN(asn)}
		ipregistrySetFields(query, req.Input)
	case "batch_lookup_ips":
		ips, err := ipregistryStringArray(req.Input, "ipAddresses")
		if err != nil {
			return nil, err
		}
		method, body, resultKey = http.MethodPost, ips, "results"
		if req.Input["includeHostname"] == true {
			query.Set("hostname", "true")
		}
		ipregistrySetFields(query, req.Input)
	case "parse_user_agents":
		agents, err := ipregistryStringArray(req.Input, "userAgents")
		if err != nil {
			return nil, err
		}
		segments, method, body, resultKey = []string{"user_agent"}, http.MethodPost, agents, "results"
		ipregistrySetFields(query, req.Input)
	case "batch_lookup_asns":
		asns, err := ipregistryStringArray(req.Input, "asns")
		if err != nil {
			return nil, err
		}
		for i, asn := range asns {
			asns[i] = ipregistryNormalizeASN(asn)
		}
		method, body, resultKey = http.MethodPost, asns, "results"
		ipregistrySetFields(query, req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	path := ""
	for _, segment := range segments {
		path += "/" + providers.JSEncode(segment)
	}
	requestURL := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		requestURL += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: requestURL, Headers: map[string]string{"authorization": auth.HeaderValue}, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := ""
		if object, ok := payload.(map[string]any); ok {
			message = providers.ProviderStringOrEmpty(object["message"])
			if message == "" {
				message = providers.ProviderStringOrEmpty(object["resolution"])
			}
			if message == "" {
				message = providers.ProviderStringOrEmpty(object["code"])
			}
		}
		if message == "" {
			message = http.StatusText(status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}
	if resultKey == "results" {
		items := []any{}
		switch typed := payload.(type) {
		case []any:
			items = typed
		case map[string]any:
			if list, ok := typed["results"].([]any); ok {
				items = list
			}
		}
		return map[string]any{"results": items}, nil
	}
	object, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Ipregistry response was not a JSON object.")
	}
	return map[string]any{"data": object}, nil
}

func ipregistrySetFields(query url.Values, input map[string]any) {
	if fields := providers.ProviderOptionalString(input, "fields"); fields != "" {
		query.Set("fields", fields)
	}
}

func ipregistryStringArray(input map[string]any, name string) ([]string, error) {
	items, ok := input[name].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array.", name)
	}
	values := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must contain non-empty strings.", name)
		}
		values = append(values, strings.TrimSpace(text))
	}
	return values, nil
}

func ipregistryNormalizeASN(asn string) string {
	trimmed := strings.ToUpper(strings.TrimSpace(asn))
	if strings.HasPrefix(trimmed, "AS") {
		return trimmed
	}
	return "AS" + trimmed
}
