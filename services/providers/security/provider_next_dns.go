package security

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"app/services/contract"
	"app/services/providers"
)

const nextDNSAPIBaseURL = "https://api.nextdns.io"

type nextDNSExecutor struct {
	client  *http.Client
	baseURL string
}

func NewNextDNSExecutor() *nextDNSExecutor {
	return &nextDNSExecutor{client: http.DefaultClient, baseURL: nextDNSAPIBaseURL}
}

var nextDNSAnalyticsFamilies = map[string]string{
	"next_dns.get_analytics_domains": "domains",
	"next_dns.get_analytics_devices": "devices",
	"next_dns.get_analytics_status":  "status",
	"next_dns.get_analytics_reasons": "reasons",
}

func (e *nextDNSExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "next_dns.list_profiles" && req.ActionID != "next_dns.get_profile" &&
		req.ActionID != "next_dns.get_logs" && nextDNSAnalyticsFamilies[req.ActionID] == "" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "NextDNS", providers.APIKeyHeader("X-Api-Key", ""))
	if err != nil {
		return nil, err
	}

	path := "/profiles"
	query := url.Values{}
	switch req.ActionID {
	case "next_dns.list_profiles":
	case "next_dns.get_profile":
		profileID, err := providers.ProviderInputString(req.Input, "profileId")
		if err != nil {
			return nil, err
		}
		path += "/" + providers.JSEncode(profileID)
	case "next_dns.get_logs":
		profileID, err := providers.ProviderInputString(req.Input, "profileId")
		if err != nil {
			return nil, err
		}
		path += "/" + providers.JSEncode(profileID) + "/logs"
		nextDNSScalars(query, req.Input, "from", "to", "limit", "cursor", "device", "search", "status", "sort", "raw")
	default:
		profileID, err := providers.ProviderInputString(req.Input, "profileId")
		if err != nil {
			return nil, err
		}
		path += "/" + providers.JSEncode(profileID) + "/analytics/" + nextDNSAnalyticsFamilies[req.ActionID]
		nextDNSScalars(query, req.Input, "from", "to", "limit", "cursor", "device", "status", "root")
	}

	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue, "accept": "application/json"},
	}
	payload, err := providers.ProviderRequestJSON(ctx, e.client, call, secret)
	if err != nil {
		return nil, err
	}
	if req.ActionID == "next_dns.get_profile" {
		object, _ := payload.(map[string]any)
		return map[string]any{"profile": nextDNSData(object), "raw": object}, nil
	}
	record, _ := payload.(map[string]any)
	if record == nil {
		record = map[string]any{}
	}
	data, _ := record["data"].([]any)
	if data == nil {
		data = []any{}
	}
	return map[string]any{"data": data, "meta": record["meta"], "raw": record}, nil
}

func nextDNSData(record map[string]any) map[string]any {
	if data, ok := record["data"].(map[string]any); ok {
		return data
	}
	if record == nil {
		return map[string]any{}
	}

	return record
}

func nextDNSScalars(query url.Values, input map[string]any, names ...string) {
	for _, name := range names {
		switch typed := input[name].(type) {
		case string:
			if typed != "" {
				query.Set(name, typed)
			}
		case float64:
			query.Set(name, strconv.FormatFloat(typed, 'f', -1, 64))
		case int:
			query.Set(name, strconv.Itoa(typed))
		case bool:
			query.Set(name, strconv.FormatBool(typed))
		}
	}
}
