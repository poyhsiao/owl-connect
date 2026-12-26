package marketing

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const prospeoAPIBaseURL = "https://api.prospeo.io"

type prospeoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewProspeoExecutor() *prospeoExecutor {
	return &prospeoExecutor{client: http.DefaultClient, baseURL: prospeoAPIBaseURL}
}

var prospeoActionNames = map[string]bool{
	"prospeo.get_account_information": true,
	"prospeo.enrich_person":           true,
	"prospeo.enrich_company":          true,
	"prospeo.search_people":           true,
	"prospeo.search_companies":        true,
	"prospeo.search_suggestions":      true,
}

var prospeoSuggestionFields = []struct{ input, request string }{
	{"locationSearch", "location_search"},
	{"jobTitleSearch", "job_title_search"},
	{"technologySearch", "technology_search"},
	{"industrySearch", "industry_search"},
	{"naicsSearch", "naics_search"},
	{"sicSearch", "sic_search"},
	{"companyOperatingLanguagesSearch", "company_operating_languages_search"},
	{"companyGoogleDiscoverySearch", "company_google_discovery_search"},
	{"companyKeyCustomersSearch", "company_key_customers_search"},
	{"companyIntegrationsSearch", "company_integrations_search"},
	{"companyProductsServicesProductsSearch", "company_products_services_products_search"},
	{"companyProductsServicesServicesSearch", "company_products_services_services_search"},
	{"companyIcpTitlesSearch", "company_icp_titles_search"},
	{"companyIcpIndustriesSearch", "company_icp_industries_search"},
	{"companyIcpGeographicMarketsSearch", "company_icp_geographic_markets_search"},
	{"companyIcpOtherDepartmentsSearch", "company_icp_other_departments_search"},
	{"companyAwardsSearch", "company_awards_search"},
	{"companyAwardsComplianceSearch", "company_awards_compliance_search"},
	{"companyHeadcountByLocationSearch", "company_headcount_by_location_search"},
	{"companyFundingInvestorsSearch", "company_funding_investors_search"},
	{"companyFundingAcceleratorSearch", "company_funding_accelerator_search"},
	{"companyWebsiteTrafficCountriesSearch", "company_website_traffic_countries_search"},
}

func (e *prospeoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !prospeoActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Prospeo", providers.APIKeyHeader("X-KEY", ""))
	if err != nil {
		return nil, err
	}

	method := http.MethodPost
	path := ""
	var body map[string]any
	switch req.ActionID {
	case "prospeo.get_account_information":
		method, path = http.MethodGet, "/account-information"
	case "prospeo.enrich_person":
		path = "/enrich-person"
		body = map[string]any{"data": prospeoCompact(map[string]any{
			"linkedin_url":          prospeoNonEmpty(req.Input, "linkedinUrl"),
			"first_name":            prospeoNonEmpty(req.Input, "firstName"),
			"last_name":             prospeoNonEmpty(req.Input, "lastName"),
			"full_name":             prospeoNonEmpty(req.Input, "fullName"),
			"email":                 prospeoNonEmpty(req.Input, "email"),
			"id":                    prospeoNonEmpty(req.Input, "personId"),
			"company":               prospeoNonEmpty(req.Input, "company"),
			"company_domain":        prospeoNonEmpty(req.Input, "companyDomain"),
			"company_linkedin_url":  prospeoNonEmpty(req.Input, "companyLinkedinUrl"),
			"only_verified_email":   req.Input["onlyVerifiedEmail"],
			"enrich_mobile":         req.Input["enrichMobile"],
			"only_verified_mobile":  req.Input["onlyVerifiedMobile"],
		})}
	case "prospeo.enrich_company":
		path = "/enrich-company"
		body = map[string]any{"data": prospeoCompact(map[string]any{
			"company_website":      prospeoNonEmpty(req.Input, "domain"),
			"company_linkedin_url": prospeoNonEmpty(req.Input, "linkedinUrl"),
			"company_name":         prospeoNonEmpty(req.Input, "companyName"),
			"id":                   prospeoNonEmpty(req.Input, "companyId"),
		})}
	case "prospeo.search_people":
		path = "/search-person"
		body, err = prospeoSearchBody(req.Input)
		if err != nil {
			return nil, err
		}
	case "prospeo.search_companies":
		path = "/search-company"
		body, err = prospeoSearchBody(req.Input)
		if err != nil {
			return nil, err
		}
	case "prospeo.search_suggestions":
		path = "/search-suggestions"
		// Upstream sends the first search field present in its canonical order.
		body = map[string]any{}
		for _, field := range prospeoSuggestionFields {
			if value := prospeoNonEmpty(req.Input, field.input); value != "" {
				body[field.request] = value
				break
			}
		}
	}

	headers := map[string]string{"accept": "application/json", "X-KEY": auth.HeaderValue}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     strings.TrimRight(e.baseURL, "/") + path,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderExtractErrorMessage(raw)
		if status == http.StatusBadRequest || status == http.StatusNotFound {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", providers.ProviderRedactKey(message, secret))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	if _, ok := payload.(map[string]any); !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Prospeo returned an invalid payload.")
	}
	return payload, nil
}

func prospeoSearchBody(input map[string]any) (map[string]any, error) {
	body := map[string]any{}
	if filters, ok, err := providers.ProviderOptionalObject(input, "filters"); err != nil {
		return nil, err
	} else if ok {
		body["filters"] = filters
	}
	if page, ok, err := providers.ProviderOptionalInt(input, "page"); err != nil {
		return nil, err
	} else if ok {
		body["page"] = page
	}
	return body, nil
}

func prospeoNonEmpty(input map[string]any, name string) string {
	return strings.TrimSpace(providers.ProviderOptionalString(input, name))
}

func prospeoCompact(values map[string]any) map[string]any {
	out := make(map[string]any, len(values))
	for key, value := range values {
		switch typed := value.(type) {
		case nil:
		case string:
			if typed != "" {
				out[key] = typed
			}
		default:
			out[key] = value
		}
	}
	return out
}
