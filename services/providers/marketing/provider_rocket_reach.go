package marketing

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const rocketReachAPIBaseURL = "https://api.rocketreach.co/api/v2"

type rocketReachExecutor struct {
	client  *http.Client
	baseURL string
}

func NewRocketReachExecutor() *rocketReachExecutor {
	return &rocketReachExecutor{client: http.DefaultClient, baseURL: rocketReachAPIBaseURL}
}

var rocketReachActions = map[string]bool{
	"rocket_reach.get_account":               true,
	"rocket_reach.search_people":             true,
	"rocket_reach.lookup_person":             true,
	"rocket_reach.lookup_person_and_company": true,
	"rocket_reach.check_person_status":       true,
	"rocket_reach.search_companies":          true,
	"rocket_reach.lookup_company":            true,
	"rocket_reach.get_company_size":          true,
	"rocket_reach.get_company_funding":       true,
	"rocket_reach.get_company_industries":    true,
}

func (e *rocketReachExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !rocketReachActions[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "RocketReach", providers.APIKeyHeader("Api-Key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	call := providers.ProviderCall{
		Method:  http.MethodGet,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	query := url.Values{}
	switch req.ActionID {
	case "rocket_reach.get_account":
		call.URL = e.baseURL + "/account"
	case "rocket_reach.search_people":
		searchQuery, ok, err := providers.ProviderOptionalObject(input, "query")
		if err != nil || !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "query must be an object.")
		}
		limit, page, err := rocketReachPaging(input)
		if err != nil {
			return nil, err
		}
		body := map[string]any{}
		if options, ok, err := providers.ProviderOptionalObject(input, "options"); err != nil {
			return nil, err
		} else if ok {
			for key, value := range options {
				body[key] = value
			}
		}
		body["query"] = searchQuery
		body["start"] = (page-1)*limit + 1
		body["page_size"] = limit
		call.Method = http.MethodPost
		call.URL = e.baseURL + "/search"
		call.Body = body
	case "rocket_reach.lookup_person", "rocket_reach.lookup_person_and_company":
		for inputKey, queryKey := range map[string]string{
			"id": "id", "email": "email", "name": "name", "linkedin_url": "linkedin_url",
			"current_employer": "current_employer", "title": "title",
			"npi_number": "npi_number", "lookup_type": "lookup_type", "webhook_id": "webhook_id",
			"return_cached_emails": "return_cached_emails", "block": "block",
		} {
			if value, ok := input[inputKey]; ok && value != nil {
				query.Set(queryKey, providers.ProviderStringValue(value))
			}
		}
		call.URL = providers.ProviderURL(e.baseURL, "/person/lookup", query)
	case "rocket_reach.check_person_status":
		ids, _, err := providers.ProviderOptionalStrings(input, "ids")
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			query.Add("ids", id)
		}
		call.URL = providers.ProviderURL(e.baseURL, "/person/checkStatus", query)
	case "rocket_reach.search_companies":
		_, page, err := rocketReachPaging(input)
		if err != nil {
			return nil, err
		}
		if page > 1 {
			return map[string]any{"companies": []any{}, "exactMatchOnly": true}, nil
		}
		searchInput := map[string]any{}
		for key, value := range input {
			searchInput[key] = value
		}
		if searchInput["name"] == nil {
			for _, key := range []string{"query", "domain"} {
				if value := providers.ProviderOptionalString(input, key); value != "" {
					searchInput["name"] = value
					break
				}
			}
		}
		raw, err := e.lookupCompanyRaw(ctx, auth.HeaderValue, secret, searchInput)
		if err != nil {
			return nil, err
		}
		limit, _, _ := rocketReachPaging(input)
		companies := []any{}
		if limit >= 1 {
			companies = append(companies, rocketReachNormalizeCompany(raw))
		}
		return map[string]any{"companies": companies, "exactMatchOnly": true}, nil
	default:
		raw, err := e.lookupCompanyRaw(ctx, auth.HeaderValue, secret, input)
		if err != nil {
			return nil, err
		}
		company := rocketReachNormalizeCompany(raw)
		switch req.ActionID {
		case "rocket_reach.lookup_company":
			return map[string]any{"company": company}, nil
		case "rocket_reach.get_company_size":
			return map[string]any{"company": company, "numEmployees": company["numEmployees"]}, nil
		case "rocket_reach.get_company_funding":
			investors, _ := raw["funding_investors"].([]any)
			return map[string]any{"company": company, "revenue": company["revenue"], "fundingInvestors": investors}, nil
		default:
			keywords, _ := company["industryKeywords"].([]string)
			return map[string]any{"company": company, "primaryIndustry": company["industry"], "industryKeywords": keywords}, nil
		}
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderUpstreamError(raw, status, secret, "RocketReach"), secret)
	}
	switch req.ActionID {
	case "rocket_reach.get_account":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "RocketReach returned an invalid payload.")
		}
		return map[string]any{"account": record}, nil
	case "rocket_reach.search_people":
		record, _ := payload.(map[string]any)
		if record == nil {
			record = map[string]any{}
		}
		return map[string]any{"profiles": rocketReachObjectArray(record["profiles"]), "pagination": record["pagination"]}, nil
	case "rocket_reach.check_person_status":
		return map[string]any{"people": rocketReachObjectArray(payload)}, nil
	default:
		person, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "RocketReach returned an invalid payload.")
		}
		result := map[string]any{"person": person}
		if req.ActionID == "rocket_reach.lookup_person_and_company" {
			var company any
			for _, key := range []string{"company", "current_employer_data", "current_employer_profile", "current_employer_company", "organization"} {
				if candidate, ok := person[key].(map[string]any); ok {
					company = rocketReachNormalizeCompany(candidate)
					break
				}
			}
			result["company"] = company
		}
		return result, nil
	}
}

func (e *rocketReachExecutor) lookupCompanyRaw(ctx context.Context, headerValue, secret string, input map[string]any) (map[string]any, error) {
	query := url.Values{}
	if id, ok, err := providers.ProviderOptionalInt(input, "id"); err != nil {
		return nil, err
	} else if ok {
		query.Set("id", strconv.Itoa(id))
	} else if id, ok, err := providers.ProviderOptionalInt(input, "company_id"); err != nil {
		return nil, err
	} else if ok {
		query.Set("id", strconv.Itoa(id))
	}
	name := providers.ProviderOptionalString(input, "name")
	if name == "" {
		name = providers.ProviderOptionalString(input, "query")
	}
	if name != "" {
		query.Set("name", name)
	}
	domain := providers.ProviderOptionalString(input, "domain")
	if domain == "" {
		if companyID, ok := input["company_id"].(string); ok {
			domain = companyID
		}
	}
	if domain != "" {
		query.Set("domain", domain)
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     providers.ProviderURL(e.baseURL, "/company/lookup", query),
		Headers: map[string]string{"Api-Key": headerValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, _ := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderUpstreamError(raw, status, secret, "RocketReach"), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "RocketReach returned an invalid payload.")
	}
	return record, nil
}

func rocketReachPaging(input map[string]any) (int, int, error) {
	limit := 10
	if value, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return 0, 0, err
	} else if ok && value > 0 {
		limit = value
	}
	page := 1
	if value, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
		return 0, 0, err
	} else if ok && value > 0 {
		page = value
	}
	return limit, page, nil
}

func rocketReachNormalizeCompany(raw map[string]any) map[string]any {
	domain := rocketReachFirstString(raw, "domain", "website_domain", "email_domain")
	return map[string]any{
		"companyId":        rocketReachNullableNumber(raw["id"]),
		"name":             rocketReachNullableString(raw["name"]),
		"domain":           domain,
		"emailDomain":      rocketReachNullableString(raw["email_domain"]),
		"websiteDomain":    rocketReachNullableString(raw["website_domain"]),
		"rrProfileUrl":     rocketReachNullableString(raw["rr_profile_url"]),
		"yearFounded":      rocketReachNullableString(raw["year_founded"]),
		"numEmployees":     rocketReachNullableNumber(raw["num_employees"]),
		"revenue":          rocketReachNullableNumber(raw["revenue"]),
		"industry":         rocketReachNullableString(raw["industry"]),
		"industryKeywords": rocketReachStrings(raw["industry_keywords"]),
		"description":      rocketReachNullableString(raw["description"]),
		"links":            raw["links"],
		"address":          raw["address"],
		"raw":              raw,
	}
}

func rocketReachObjectArray(value any) []map[string]any {
	items, ok := value.([]any)
	if !ok {
		return []map[string]any{}
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			record = map[string]any{}
		}
		out = append(out, record)
	}
	return out
}

func rocketReachFirstString(record map[string]any, keys ...string) any {
	for _, key := range keys {
		if value := rocketReachNullableString(record[key]); value != nil {
			return value
		}
	}
	return nil
}

func rocketReachNullableString(value any) any {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return nil
	}
	return text
}

func rocketReachNullableNumber(value any) any {
	number, ok, err := providers.ProviderOptionalNumber(map[string]any{"v": value}, "v")
	if err != nil || !ok {
		return nil
	}
	return number
}

func rocketReachStrings(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return []string{}
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}
