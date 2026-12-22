package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/credentials"
	"app/services/providers"
)

// leadiqBaseURL is the LeadIQ GraphQL API root.
const leadiqBaseURL = "https://api.leadiq.com"

// leadiqGraphQLPath is the GraphQL endpoint.
const leadiqGraphQLPath = "/graphql"

const leadiqAccountQuery = `
query Account {
  account {
    plans { name product status nextBillingPeriod }
    dataHubPlan { name product status nextBillingPeriod available used }
    universalPlan { name product status nextBillingPeriod available used }
  }
}`

const leadiqSearchPeopleQuery = `
query SearchPeople($input: SearchPeopleInput!) {
  searchPeople(input: $input) {
    totalResults
    hasMore
    results {
      id
      name { fullName first last }
      currentPositions {
        title
        seniority
        function
        companyInfo { id name domain }
        emails { value status type }
        phones { value type verificationStatus }
      }
      linkedin { linkedinUrl }
    }
  }
}`

const leadiqSearchCompanyQuery = `
query SearchCompany($input: SearchCompanyInput!) {
  searchCompany(input: $input) {
    totalResults
    results {
      id
      name
      domain
      industry
      numberOfEmployees
      locationInfo { city areaLevel1 country }
      fundingInfo { fundingTotalUsd lastFundingType }
      technologies { name category }
    }
  }
}`

const leadiqFlatAdvancedSearchQuery = `
query FlatAdvancedSearch($input: FlatSearchInput!) {
  flatAdvancedSearch(input: $input) {
    totalPeople
    people { id }
  }
}`

const leadiqGroupedAdvancedSearchQuery = `
query GroupedAdvancedSearch($input: GroupedSearchInput!) {
  groupedAdvancedSearch(input: $input) {
    totalCompanies
    companies {
      totalContactsInCompany
      company { id name domain industry employeeCount }
      people { id name title seniority linkedinUrl }
    }
  }
}`

// LeadiqExecutor implements the LeadIQ GraphQL actions.
type LeadiqExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewLeadiqExecutor() *LeadiqExecutor {
	return &LeadiqExecutor{Client: http.DefaultClient, BaseURL: leadiqBaseURL}
}

func (e *LeadiqExecutor) baseURL() string {
	if strings.TrimSpace(e.BaseURL) == "" {
		return leadiqBaseURL
	}

	return strings.TrimRight(e.BaseURL, "/")
}

func (e *LeadiqExecutor) client() *http.Client {
	if e.Client == nil {
		return http.DefaultClient
	}

	return e.Client
}

func (e *LeadiqExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	queries := map[string]string{
		"leadiq.get_account":             leadiqAccountQuery,
		"leadiq.search_people":           leadiqSearchPeopleQuery,
		"leadiq.search_company":          leadiqSearchCompanyQuery,
		"leadiq.flat_advanced_search":    leadiqFlatAdvancedSearchQuery,
		"leadiq.grouped_advanced_search": leadiqGroupedAdvancedSearchQuery,
	}
	query, ok := queries[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "LeadIQ", providers.APIKeyHeader("Authorization", "Basic "))
	if err != nil {
		return nil, err
	}

	variables, dataField, err := leadiqVariables(req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	data, err := e.graphql(ctx, auth, query, variables)
	if err != nil {
		return nil, err
	}
	value, ok := data[dataField].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "LeadIQ response is missing data.%s.", dataField)
	}

	return value, nil
}

func leadiqVariables(actionID string, input map[string]any) (map[string]any, string, error) {
	switch actionID {
	case "leadiq.get_account":
		return nil, "account", nil
	case "leadiq.search_people":
		if !leadiqAnyString(input, "id", "linkedinUrl", "email", "firstName", "lastName") {
			return nil, "", contract.Errorf(contract.ErrInvalidInput, "provide at least one person identifier.")
		}
		searchInput := leadiqTrimFields(input, "id", "firstName", "lastName")
		if company, ok := searchInput["company"].(map[string]any); ok {
			searchInput["company"] = leadiqTrimFields(company, "name", "domain")
		}
		return map[string]any{"input": searchInput}, "searchPeople", nil
	case "leadiq.search_company":
		if !leadiqAnyString(input, "id", "name", "domain", "linkedinId") {
			return nil, "", contract.Errorf(contract.ErrInvalidInput, "provide at least one company identifier.")
		}
		return map[string]any{"input": leadiqTrimFields(input, "id", "name", "domain", "linkedinId")}, "searchCompany", nil
	default:
		if !leadiqAnyArray(input, "roles", "seniorities", "locations") {
			return nil, "", contract.Errorf(contract.ErrInvalidInput, "provide at least one advanced search filter.")
		}
		field := "flatAdvancedSearch"
		if actionID == "leadiq.grouped_advanced_search" {
			field = "groupedAdvancedSearch"
		}
		return map[string]any{"input": leadiqAdvancedSearchInput(input)}, field, nil
	}
}

func leadiqAdvancedSearchInput(input map[string]any) map[string]any {
	contactFilter := map[string]any{}
	if roles, ok := input["roles"]; ok {
		contactFilter["roles"] = leadiqTrimStringArray(roles)
	}
	if seniorities, ok := input["seniorities"]; ok {
		contactFilter["seniorities"] = leadiqTrimStringArray(seniorities)
	}
	if locations, ok := input["locations"].([]any); ok {
		normalized := make([]any, 0, len(locations))
		for _, location := range locations {
			if record, ok := location.(map[string]any); ok {
				normalized = append(normalized, leadiqTrimFields(record, "city", "areaLevel1", "country"))
			} else {
				normalized = append(normalized, location)
			}
		}
		contactFilter["locations"] = normalized
	}

	result := map[string]any{"contactFilter": contactFilter}
	if limit, ok := input["limit"]; ok {
		result["limit"] = limit
	}
	if skip, ok := input["skip"]; ok {
		result["skip"] = skip
	}

	return result
}

func leadiqTrimFields(input map[string]any, fields ...string) map[string]any {
	output := make(map[string]any, len(input))
	for key, value := range input {
		output[key] = value
	}
	for _, field := range fields {
		if text, ok := output[field].(string); ok {
			output[field] = strings.TrimSpace(text)
		}
	}

	return output
}

func leadiqTrimStringArray(value any) any {
	list, ok := value.([]any)
	if !ok {
		return value
	}
	trimmed := make([]any, 0, len(list))
	for _, item := range list {
		if text, ok := item.(string); ok {
			trimmed = append(trimmed, strings.TrimSpace(text))
		} else {
			trimmed = append(trimmed, item)
		}
	}

	return trimmed
}

func leadiqAnyString(input map[string]any, fields ...string) bool {
	for _, field := range fields {
		if text, ok := input[field].(string); ok && strings.TrimSpace(text) != "" {
			return true
		}
	}

	return false
}

func leadiqAnyArray(input map[string]any, fields ...string) bool {
	for _, field := range fields {
		if _, ok := input[field].([]any); ok {
			return true
		}
	}

	return false
}

// LeadIQIdentitySpec declares LeadIQ's identity query; IdentityRunner owns the
// auth, call, classify, parse, extract and redact flow.
var LeadIQIdentitySpec = credentials.IdentitySpec{
	Label:                "LeadIQ",
	Method:               http.MethodPost,
	Path:                 leadiqGraphQLPath,
	Body:                 map[string]any{"query": leadiqAccountQuery},
	Injection:            providers.APIKeyHeader("Authorization", "Basic "),
	ErrorMessage:         leadiqIdentityErrorMessage,
	PayloadError:         leadiqIdentityPayloadError,
	Record:               leadiqIdentityRecord,
	AllowMissingIdentity: true,
	InvalidResponse:      "LeadIQ response is missing data.",
	MissingIdentity:      "LeadIQ response is missing data.account.",
}

// QueryIdentity resolves the LeadIQ account of an API key. A key LeadIQ
// rejects is contract.ErrCredentialInvalid; anything else stays a transient failure.
func (e *LeadiqExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	return providers.NewIdentityRunner(e.client(), e.baseURL(), LeadIQIdentitySpec).QueryIdentity(ctx, credential)
}

func leadiqIdentityErrorMessage(raw []byte) string {
	payload, _ := providers.ProviderJSONValue(raw)
	record, _ := payload.(map[string]any)

	return leadiqErrorMessage(record)
}

// leadiqIdentityPayloadError maps a GraphQL error payload onto the identity
// error codes: a rejected credential stays contract.ErrCredentialInvalid, anything else
// is a provider error.
func leadiqIdentityPayloadError(payload any) error {
	record, _ := payload.(map[string]any)
	errorStatus, message, ok := leadiqGraphQLError(record)
	if !ok {
		return nil
	}
	if err := providers.IdentityStatusError("LeadIQ", errorStatus, message); err != nil {
		return err
	}

	return contract.Errorf(contract.ErrProviderRequest, "%s", message)
}

// leadiqIdentityRecord selects data.account. The Account type exposes only
// plans (public API reference), so there is no provider account id to store
// (issue #118); the credential is still validated.
func leadiqIdentityRecord(payload any) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "LeadIQ response is missing data.")
	}
	data, ok := record["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "LeadIQ response is missing data.")
	}
	account, ok := data["account"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "LeadIQ response is missing data.account.")
	}

	return account, nil
}

func (e *LeadiqExecutor) graphql(ctx context.Context, auth providers.APIKeyAuth, query string, variables map[string]any) (map[string]any, error) {
	payload, status, err := e.graphqlRequest(ctx, auth, query, variables)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, leadiqStatusError(status, leadiqErrorMessage(payload))
	}
	if errorStatus, message, ok := leadiqGraphQLError(payload); ok {
		return nil, leadiqStatusError(errorStatus, message)
	}

	data, ok := payload["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "LeadIQ response is missing data.")
	}

	return data, nil
}

// graphqlRequest performs one GraphQL call and leaves status classification to
// the caller, which needs different rules for identity validation.
func (e *LeadiqExecutor) graphqlRequest(ctx context.Context, auth providers.APIKeyAuth, query string, variables map[string]any) (map[string]any, int, error) {
	body := map[string]any{"query": query}
	if variables != nil {
		body["variables"] = variables
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: http.MethodPost,
		URL:    e.baseURL() + leadiqGraphQLPath,
		Body:   body,
		Headers: map[string]string{
			auth.HeaderName: auth.HeaderValue,
		},
	})
	if err != nil {
		return nil, 0, err
	}
	payload, err := providers.ProviderJSONObjectExact(raw, "LeadIQ")
	if err != nil {
		if status == http.StatusUnauthorized || status == http.StatusForbidden {
			return map[string]any{}, status, nil
		}

		return nil, 0, err
	}

	return payload, status, nil
}

// leadiqGraphQLError returns the status and message of a GraphQL error payload.
func leadiqGraphQLError(payload map[string]any) (int, string, bool) {
	errors, ok := payload["errors"].([]any)
	if !ok || len(errors) == 0 {
		return 0, "", false
	}
	message := "LeadIQ GraphQL request failed."
	status := http.StatusInternalServerError
	if first, ok := errors[0].(map[string]any); ok {
		if text, ok := first["message"].(string); ok && strings.TrimSpace(text) != "" {
			message = text
		}
		if extensions, ok := first["extensions"].(map[string]any); ok {
			if response, ok := extensions["response"].(map[string]any); ok {
				if number, ok := leadiqStatusNumber(response["status"]); ok {
					status = number
				}
			}
		}
	}

	return status, message, true
}

func leadiqStatusError(status int, message string) error {
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return providers.ProviderStatusError(status, message)
	}
	if status >= 400 && status < 500 && status != http.StatusTooManyRequests && status != http.StatusPaymentRequired {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}

// leadiqStatusNumber reads a GraphQL error status, which the exact decoder
// yields as json.Number and the regular decoder as float64.
func leadiqStatusNumber(value any) (int, bool) {
	switch number := value.(type) {
	case float64:
		return int(number), true
	case json.Number:
		parsed, err := number.Int64()
		if err == nil {
			return int(parsed), true
		}
	}

	return 0, false
}

func leadiqErrorMessage(payload map[string]any) string {
	if errors, ok := payload["errors"].([]any); ok && len(errors) > 0 {
		if first, ok := errors[0].(map[string]any); ok {
			if message, ok := first["message"].(string); ok {
				return message
			}
		}
	}

	return "LeadIQ request failed."
}
