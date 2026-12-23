package marketing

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

const apolloBaseURL = "https://api.apollo.io"

// apolloExecutor implements the Apollo usage, search and enrichment actions.
type apolloExecutor struct {
	client  *http.Client
	baseURL string
}

func NewApolloExecutor() *apolloExecutor {
	return &apolloExecutor{client: http.DefaultClient, baseURL: apolloBaseURL}
}

func (e *apolloExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Apollo", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "apollo.get_api_usage_stats":
		payload, err := e.request(ctx, auth, secret, http.MethodPost, "/api/v1/usage_stats/api_usage_stats", nil, nil)
		if err != nil {
			return nil, err
		}
		usage, err := apolloUsage(payload)
		if err != nil {
			return nil, err
		}

		return map[string]any{"usage": usage}, nil
	case "apollo.search_organizations":
		query, err := apolloOrganizationSearchQuery(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, http.MethodPost, "/api/v1/mixed_companies/search", query, nil)
		if err != nil {
			return nil, err
		}
		record, err := apolloObject(payload, "Apollo organization search response")
		if err != nil {
			return nil, err
		}

		return apolloOrganizationSearchResult(record), nil
	case "apollo.search_people":
		query, err := apolloPeopleSearchQuery(req.Input)
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, http.MethodPost, "/api/v1/mixed_people/api_search", query, nil)
		if err != nil {
			return nil, err
		}
		record, err := apolloObject(payload, "Apollo people search response")
		if err != nil {
			return nil, err
		}

		return apolloPeopleSearchResult(record), nil
	case "apollo.enrich_organization":
		domain, err := providers.ProviderInputString(req.Input, "domain")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		query.Set("domain", domain)
		payload, err := e.request(ctx, auth, secret, http.MethodGet, "/api/v1/organizations/enrich", query, nil)
		if err != nil {
			return nil, err
		}
		organization, err := apolloEntity(payload, "organization")
		if err != nil {
			return nil, err
		}

		return map[string]any{"organization": organization}, nil
	case "apollo.enrich_person":
		query := apolloPersonEnrichmentQuery(req.Input)
		payload, err := e.request(ctx, auth, secret, http.MethodPost, "/api/v1/people/match", query, nil)
		if err != nil {
			return nil, err
		}
		person, err := apolloEntity(payload, "person")
		if err != nil {
			return nil, err
		}

		return map[string]any{"person": person}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *apolloExecutor) request(
	ctx context.Context,
	auth providers.APIKeyAuth,
	secret string,
	method string,
	path string,
	query url.Values,
	body map[string]any,
) (any, error) {
	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	call := providers.ProviderCall{
		Method:  method,
		URL:     target,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	}
	if body != nil {
		call.Body = body
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := apolloPayload(raw)
	if status < 200 || status >= 300 {
		return nil, apolloStatusError(status, payload, secret)
	}

	return payload, nil
}

func apolloPayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return nil
	}

	var payload any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return string(raw)
	}

	return payload
}

func apolloStatusError(status int, payload any, secret string) error {
	message := apolloErrorMessage(payload)
	if message == "" {
		message = "Apollo request failed with " + strconv.Itoa(status)
	}
	message = providers.ProviderRedactKey(message, secret)
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(http.StatusTooManyRequests, message)
	}

	return providers.ProviderStatusError(status, message)
}

func apolloErrorMessage(payload any) string {
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	for _, field := range []string{"error", "message"} {
		if text, ok := record[field].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	errors, _ := record["errors"].([]any)
	if len(errors) == 0 {
		return ""
	}
	if text, ok := errors[0].(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	if first, ok := errors[0].(map[string]any); ok {
		if text, ok := first["message"].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}

	return ""
}

func apolloObject(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an object", label)
	}

	return record, nil
}

func apolloEntity(payload any, key string) (map[string]any, error) {
	record, err := apolloObject(payload, "Apollo "+key+" response")
	if err != nil {
		return nil, err
	}
	if nested, ok := record[key].(map[string]any); ok {
		return nested, nil
	}

	return record, nil
}

func apolloUsage(payload any) (map[string]any, error) {
	record, err := apolloObject(payload, "Apollo usage stats response")
	if err != nil {
		return nil, err
	}
	credits := map[string]any{}
	if source, ok := record["credits"].(map[string]any); ok {
		for _, field := range []string{"used", "limit", "remaining"} {
			if value, ok := source[field].(float64); ok {
				credits[field] = value
			}
		}
	}
	endpoints, _ := record["endpoints"].([]any)
	if endpoints == nil {
		endpoints = []any{}
	}
	usage := map[string]any{"credits": credits, "endpoints": endpoints, "raw": record}
	if text, ok := record["team_id"].(string); ok && text != "" {
		usage["teamId"] = text
	}
	if text, ok := record["usage_period_start"].(string); ok && text != "" {
		usage["usagePeriodStart"] = text
	}
	if text, ok := record["usage_period_end"].(string); ok && text != "" {
		usage["usagePeriodEnd"] = text
	}

	return usage, nil
}

func apolloOrganizationSearchResult(record map[string]any) map[string]any {
	organizations, _ := record["organizations"].([]any)
	if organizations == nil {
		organizations = []any{}
	}
	out := map[string]any{"organizations": organizations}
	if pagination, ok := record["pagination"].(map[string]any); ok {
		out["pagination"] = pagination
	}
	if breadcrumbs, ok := record["breadcrumbs"].([]any); ok {
		out["breadcrumbs"] = breadcrumbs
	}

	return out
}

func apolloPeopleSearchResult(record map[string]any) map[string]any {
	people, _ := record["people"].([]any)
	if people == nil {
		people = []any{}
	}
	out := map[string]any{"people": people}
	if pagination, ok := record["pagination"].(map[string]any); ok {
		out["pagination"] = pagination
	}

	return out
}

func apolloOrganizationSearchQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	if err := apolloSetNumber(query, "page", input, "page"); err != nil {
		return nil, err
	}
	if err := apolloSetNumber(query, "per_page", input, "perPage"); err != nil {
		return nil, err
	}
	apolloSetString(query, "q_organization_name", input, "organizationName")
	apolloSetList(query, "organization_ids[]", input["organizationIds"])
	apolloSetList(query, "organization_locations[]", input["organizationLocations"])
	apolloSetList(query, "organization_not_locations[]", input["excludedOrganizationLocations"])
	apolloSetList(query, "q_organization_domains_list[]", input["organizationDomains"])
	apolloSetList(query, "q_organization_keyword_tags[]", input["organizationKeywordTags"])
	apolloSetList(query, "organization_num_employees_ranges[]", input["organizationEmployeeRanges"])
	if err := apolloSetNumber(query, "revenue_range[min]", input, "organizationRevenueMin"); err != nil {
		return nil, err
	}
	if err := apolloSetNumber(query, "revenue_range[max]", input, "organizationRevenueMax"); err != nil {
		return nil, err
	}

	return query, nil
}

func apolloPeopleSearchQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	if err := apolloSetNumber(query, "page", input, "page"); err != nil {
		return nil, err
	}
	if err := apolloSetNumber(query, "per_page", input, "perPage"); err != nil {
		return nil, err
	}
	apolloSetString(query, "q_keywords", input, "keywords")
	apolloSetList(query, "person_titles[]", input["personTitles"])
	if value, ok := input["includeSimilarTitles"].(bool); ok {
		query.Set("include_similar_titles", strconv.FormatBool(value))
	}
	apolloSetList(query, "organization_ids[]", input["organizationIds"])
	apolloSetList(query, "person_locations[]", input["personLocations"])
	apolloSetList(query, "person_seniorities[]", input["personSeniorities"])
	apolloSetList(query, "contact_email_status[]", input["contactEmailStatus"])
	apolloSetList(query, "organization_locations[]", input["organizationLocations"])
	apolloSetList(query, "q_organization_domains_list[]", input["organizationDomains"])
	apolloSetList(query, "organization_num_employees_ranges[]", input["organizationEmployeeRanges"])
	if err := apolloSetNumber(query, "revenue_range[min]", input, "organizationRevenueMin"); err != nil {
		return nil, err
	}
	if err := apolloSetNumber(query, "revenue_range[max]", input, "organizationRevenueMax"); err != nil {
		return nil, err
	}

	return query, nil
}

func apolloPersonEnrichmentQuery(input map[string]any) url.Values {
	query := url.Values{}
	apolloSetString(query, "id", input, "id")
	apolloSetString(query, "email", input, "email")
	apolloSetString(query, "hashed_email", input, "hashedEmail")
	apolloSetString(query, "linkedin_url", input, "linkedinUrl")
	apolloSetString(query, "name", input, "name")
	apolloSetString(query, "first_name", input, "firstName")
	apolloSetString(query, "last_name", input, "lastName")
	apolloSetString(query, "organization_name", input, "organizationName")
	apolloSetString(query, "domain", input, "domain")
	if value, ok := input["revealPersonalEmails"].(bool); ok {
		query.Set("reveal_personal_emails", strconv.FormatBool(value))
	}

	return query
}

func apolloSetString(query url.Values, name string, input map[string]any, key string) {
	if value, ok := input[key].(string); ok && strings.TrimSpace(value) != "" {
		query.Set(name, strings.TrimSpace(value))
	}
}

func apolloSetNumber(query url.Values, name string, input map[string]any, key string) error {
	value, ok, err := providers.ProviderOptionalNumber(input, key)
	if err != nil {
		return err
	}
	if ok {
		query.Set(name, strconv.FormatFloat(value, 'f', -1, 64))
	}

	return nil
}

func apolloSetList(query url.Values, name string, value any) {
	for _, item := range apolloStringList(value) {
		query.Add(name, item)
	}
}

// apolloProxy forwards caller requests to the Apollo API with the stored key.
type apolloProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewApolloProxy() *apolloProxy {
	forward := providers.NewHTTPProxyExecutor()
	forward.Authorize = func(apiKey string) (string, string) { return "x-api-key", apiKey }
	forward.Headers = func(string) map[string]string {
		return map[string]string{"accept": "application/json"}
	}

	return &apolloProxy{forward: forward, baseURL: apolloBaseURL}
}

func (p *apolloProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "Apollo")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Apollo Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)

	return p.forward.Proxy(ctx, req)
}

func apolloStringList(value any) []string {
	var items []string
	switch typed := value.(type) {
	case []any:
		for _, item := range typed {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				items = append(items, strings.TrimSpace(text))
			}
		}
	case []string:
		for _, text := range typed {
			if strings.TrimSpace(text) != "" {
				items = append(items, strings.TrimSpace(text))
			}
		}
	}

	return items
}
