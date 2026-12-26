package marketing

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const leadfeederAPIBaseURL = "https://api.leadfeeder.com"

// leadfeederExecutor implements the Leadfeeder account, company and IP actions.
type leadfeederExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLeadfeederExecutor() *leadfeederExecutor {
	return &leadfeederExecutor{client: http.DefaultClient, baseURL: leadfeederAPIBaseURL}
}

func (e *leadfeederExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Leadfeeder", providers.APIKeyHeader("X-Api-Key", ""))
	if err != nil {
		return nil, err
	}

	var method, path string
	query := url.Values{}
	var body any
	switch req.ActionID {
	case "leadfeeder.list_accounts":
		path = "/v1/accounts"
		leadfeederQuery(query, req.Input, [][2]string{{"accountId", "account_id"}})
	case "leadfeeder.get_current_user":
		path = "/v1/users/me"
	case "leadfeeder.get_company":
		id, idErr := providers.ProviderInputString(req.Input, "companyId")
		if idErr != nil {
			err = idErr
		}
		path = "/v1/companies/" + url.PathEscape(id)
		leadfeederQuery(query, req.Input, [][2]string{{"accountId", "account_id"}, {"include", "include"}})
	case "leadfeeder.get_companies":
		path = "/v1/companies"
		ids := providerStringList(req.Input["companyIds"])
		if len(ids) > 0 {
			query.Set("ids", strings.Join(ids, ","))
		}
		leadfeederQuery(query, req.Input, [][2]string{{"accountId", "account_id"}, {"include", "include"}})
	case "leadfeeder.enrich_ip":
		path = "/v1/ip/enrich"
		leadfeederQuery(query, req.Input, [][2]string{{"accountId", "account_id"}, {"ip", "ip"}})
	case "leadfeeder.search_companies":
		method, path = http.MethodPost, "/v1/companies/search"
		leadfeederQuery(query, req.Input, [][2]string{
			{"accountId", "account_id"}, {"pageCursor", "page[cursor]"}, {"pageSize", "page[size]"},
		})
		body, err = leadfeederSearchBody(req.Input)
	case "leadfeeder.match_companies":
		method, path = http.MethodPost, "/v1/companies/match"
		leadfeederQuery(query, req.Input, [][2]string{{"accountId", "account_id"}, {"maxResultsPerCompany", "max_results_per_company"}})
		body, err = leadfeederMatchBody(req.Input)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if err != nil {
		return nil, err
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if method == "" {
		method = http.MethodGet
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Leadfeeder")
	}

	return providers.ProviderJSONValue(raw)
}

func leadfeederQuery(query url.Values, input map[string]any, fields [][2]string) {
	for _, field := range fields {
		value := input[field[0]]
		if value == nil {
			continue
		}
		switch typed := value.(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				query.Set(field[1], typed)
			}
		case float64, int, bool:
			query.Set(field[1], fmt.Sprint(typed))
		}
	}
}

func providerStringList(value any) []string {
	items, _ := value.([]any)
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			out = append(out, strings.TrimSpace(text))
		}
	}

	return out
}

func leadfeederSearchBody(input map[string]any) (map[string]any, error) {
	criteria := []string{"searchTerms", "locations", "industries", "employeeRanges", "revenue", "icpIds", "filters"}
	present := false
	for _, key := range criteria {
		if input[key] != nil {
			present = true
			break
		}
	}
	if !present {
		return nil, contract.Errorf(contract.ErrInvalidInput, "At least one company search criterion is required.")
	}
	body := map[string]any{}
	for _, key := range []string{"searchTerms", "industries", "employeeRanges", "revenue", "icpIds"} {
		if input[key] != nil {
			body[leadfeederSnake(key)] = input[key]
		}
	}
	if rawLocations, ok := input["locations"].([]any); ok {
		locations := make([]any, 0, len(rawLocations))
		for _, item := range rawLocations {
			location, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "locations must be objects.")
			}
			converted := map[string]any{}
			for from, to := range map[string]string{
				"street": "street", "postalCode": "postal_code", "city": "city",
				"countryCode": "country_code", "regionCode": "region_code",
			} {
				if value := providers.ProviderOptionalString(location, from); value != "" {
					converted[to] = value
				}
			}
			if geo, ok := location["geo"].(map[string]any); ok {
				geoOut := map[string]any{}
				for key, value := range geo {
					geoOut[key] = value
				}
				converted["geo"] = geoOut
			}
			locations = append(locations, converted)
		}
		body["locations"] = locations
	}
	if filters, ok := input["filters"].(map[string]any); ok {
		converted := map[string]any{}
		for from, to := range map[string]string{
			"hasPhone": "has_phone", "hasEmail": "has_email",
			"hasSocialMediaProfiles": "has_social_media_profiles", "doNotContact": "do_not_contact",
			"hasFinancialsRevenue": "has_financials_revenue", "hasFinancialsEarnings": "has_financials_earnings",
			"hasFinancialsNetWorth": "has_financials_net_worth", "hasIpAddresses": "has_ip_addresses",
		} {
			if value, ok := filters[from]; ok {
				converted[to] = value
			}
		}
		body["filters"] = converted
	}

	return body, nil
}

func leadfeederMatchBody(input map[string]any) (map[string]any, error) {
	raw, ok := input["companies"].([]any)
	if !ok || len(raw) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "companies must be a non-empty array.")
	}
	companies := make([]any, 0, len(raw))
	for _, item := range raw {
		company, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "companies must be objects.")
		}
		found := false
		for _, key := range []string{"companyName", "url", "vatId", "registerId"} {
			if strings.TrimSpace(providers.ProviderOptionalString(company, key)) != "" {
				found = true
				break
			}
		}
		if !found {
			return nil, contract.Errorf(contract.ErrInvalidInput, "At least one of companyName, url, vatId, or registerId is required.")
		}
		out := map[string]any{}
		for from, to := range map[string]string{
			"companyName": "company_name", "url": "url", "email": "email", "phone": "phone",
			"country": "country", "countryCode": "country_code", "city": "city",
			"postalCode": "postal_code", "street": "street", "streetName": "street_name",
			"streetNumber": "street_number", "registerId": "register_id",
			"registerLocation": "register_location", "vatId": "vat_id",
		} {
			if value := providers.ProviderOptionalString(company, from); value != "" {
				out[to] = value
			}
		}
		companies = append(companies, out)
	}

	return map[string]any{"companies": companies}, nil
}

func leadfeederSnake(key string) string {
	var b strings.Builder
	for _, r := range key {
		if r >= 'A' && r <= 'Z' {
			b.WriteByte('_')
			b.WriteByte(byte(r + ('a' - 'A')))
			continue
		}
		b.WriteRune(r)
	}

	return strings.TrimPrefix(b.String(), "_")
}
