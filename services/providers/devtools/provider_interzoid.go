package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const interzoidDefaultBaseURL = "https://api.interzoid.com"

type interzoidExecutor struct {
	client  *http.Client
	baseURL string
}

func NewInterzoidExecutor() *interzoidExecutor {
	return &interzoidExecutor{client: http.DefaultClient, baseURL: interzoidDefaultBaseURL}
}

func (e *interzoidExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, apiKey, err := providers.ResolveAPIKeySecret(req.Credentials, "Interzoid", providers.APIKeyQuery("license"))
	if err != nil {
		return nil, err
	}

	action := strings.TrimPrefix(req.ActionID, "interzoid.")
	path, query := "", url.Values{}
	switch action {
	case "get_company_match_key":
		company, err := providers.ProviderInputString(req.Input, "company")
		if err != nil {
			return nil, err
		}
		algorithm, err := providers.ProviderInputString(req.Input, "algorithm")
		if err != nil {
			return nil, err
		}
		path, query = "/getcompanymatchadvanced", url.Values{"company": {company}, "algorithm": {algorithm}}
	case "get_full_name_match_key":
		name, err := providers.ProviderInputString(req.Input, "fullName")
		if err != nil {
			return nil, err
		}
		path, query = "/getfullnamematch", url.Values{"fullname": {name}}
	case "get_full_name_match_score":
		first, err := providers.ProviderInputString(req.Input, "fullName1")
		if err != nil {
			return nil, err
		}
		second, err := providers.ProviderInputString(req.Input, "fullName2")
		if err != nil {
			return nil, err
		}
		path, query = "/getfullnamematchscore", url.Values{"fullname1": {first}, "fullname2": {second}}
	case "standardize_organization_name":
		org, err := providers.ProviderInputString(req.Input, "organization")
		if err != nil {
			return nil, err
		}
		path, query = "/getorgstandard", url.Values{"org": {org}}
	case "get_email_info":
		email, err := providers.ProviderInputString(req.Input, "email")
		if err != nil {
			return nil, err
		}
		path, query = "/getemailinfo", url.Values{"email": {email}}
	case "get_ip_profile":
		ip, err := providers.ProviderInputString(req.Input, "ip")
		if err != nil {
			return nil, err
		}
		path, query = "/getipprofile", url.Values{"lookup": {ip}}
	case "get_remaining_credits":
		path = "/getremainingcredits"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if query == nil {
		query = url.Values{}
	}
	query.Set(auth.QueryName, auth.QueryValue)

	requestURL := strings.TrimRight(e.baseURL, "/") + path + "?" + query.Encode()
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: requestURL})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	record, err := providers.ProviderJSONObject(raw, "Interzoid")
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	code := providers.ProviderStringOrEmpty(record["Code"])
	message := providers.ProviderStringOrEmpty(record["Message"])
	if message == "" {
		message = providers.ProviderStringOrEmpty(record["Error"])
	}
	if status < 200 || status >= 300 || (code != "" && !strings.EqualFold(code, "Success")) {
		if message == "" {
			message = http.StatusText(status)
		}
		if status < 400 {
			status = http.StatusBadGateway
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}

	out := map[string]any{
		"code":    code,
		"credits": nil,
		"message": providers.ProviderNullableString(record["Message"]),
		"raw":     record,
	}
	if credits, ok := record["Credits"].(float64); ok && credits == float64(int(credits)) {
		out["credits"] = int(credits)
	}
	if action == "get_company_match_key" || action == "get_full_name_match_key" {
		out["simKey"] = providers.ProviderNullableString(record["SimKey"])
	}
	switch action {
	case "get_full_name_match_score":
		if score, ok := record["Score"].(float64); ok && score == float64(int(score)) {
			out["score"] = int(score)
		} else {
			out["score"] = nil
		}
	case "standardize_organization_name":
		out["standard"] = providers.ProviderNullableString(record["Standard"])
	case "get_email_info":
		for _, field := range []string{"Email", "Response", "Info", "Domain", "Organization", "Geolocation", "DomainOwner", "IsDisposable", "IsGeneric"} {
			key := field
			if field == "DomainOwner" {
				key = "domainOwner"
			} else if field == "IsDisposable" {
				key = "isDisposable"
			} else if field == "IsGeneric" {
				key = "isGeneric"
			}
			out[key] = providers.ProviderNullableString(record[field])
		}
	case "get_ip_profile":
		for field, key := range map[string]string{
			"Version": "version", "CIDR": "cidr", "ASN": "asn", "Hostname": "hostname",
			"Organization": "organization", "Geolocation": "geolocation",
			"Reputation": "reputation", "AbuseContact": "abuseContact",
		} {
			out[key] = providers.ProviderNullableString(record[field])
		}
	}

	return out, nil
}
