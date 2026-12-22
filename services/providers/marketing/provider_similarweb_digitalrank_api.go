package marketing

import (
	"app/services/contract"
	"app/services/providers"
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

const similarwebBaseURL = "https://api.similarweb.com"

// similarwebExecutor implements the Similarweb DigitalRank actions.
type similarwebExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSimilarwebExecutor() *similarwebExecutor {
	return &similarwebExecutor{client: http.DefaultClient, baseURL: similarwebBaseURL}
}

func (e *similarwebExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "Similarweb", providers.APIKeyQuery("api_key"))
	if err != nil {
		return nil, err
	}

	path := ""
	params := url.Values{}
	switch req.ActionID {
	case "similarweb_digitalrank_api.get_subscription_status":
		path = "/user-capabilities"
	case "similarweb_digitalrank_api.get_rank_tracker_describe":
		path = "/v4/rank-tracker/reports/describe"
	case "similarweb_digitalrank_api.get_similar_rank_top_sites":
		category := providers.ProviderOptionalString(req.Input, "category")
		if category == "" || strings.EqualFold(category, "all") || strings.EqualFold(category, "$all") {
			category = "$All"
		}
		path = "/v4/website/" + strings.ReplaceAll(url.PathEscape(category), "$", "%24") + "/topsites/total"
		country := strings.ToLower(providers.ProviderOptionalString(req.Input, "country"))
		if country == "" {
			country = "world"
		}
		params.Set("country", country)
		params.Set("format", "json")
		if limit, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			if limit < 1 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be at least 1.")
			}
			params.Set("limit", strconv.Itoa(limit))
		}
		if offset, ok, err := providers.ProviderOptionalInt(req.Input, "offset"); err != nil {
			return nil, err
		} else if ok {
			if offset < 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "offset must not be negative.")
			}
			params.Set("offset", strconv.Itoa(offset))
		}
		startDate := providers.ProviderOptionalString(req.Input, "startDate")
		endDate := providers.ProviderOptionalString(req.Input, "endDate")
		for name, value := range map[string]string{"start_date": startDate, "end_date": endDate} {
			if value == "" {
				continue
			}
			if len(value) != 7 || value[4] != '-' {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must use YYYY-MM format.", name)
			}
			if _, err := strconv.Atoi(value[:4]); err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must use YYYY-MM format.", name)
			}
			if _, err := strconv.Atoi(value[5:]); err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must use YYYY-MM format.", name)
			}
			params.Set(name, value)
		}
		if startDate == "" && endDate != "" {
			params.Set("start_date", endDate)
		}
		if endDate == "" && startDate != "" {
			params.Set("end_date", startDate)
		}
		for name, field := range map[string]string{"sort": "sort"} {
			if value := providers.ProviderOptionalString(req.Input, field); value != "" {
				params.Set(name, value)
			}
		}
		for name, field := range map[string]string{
			"asc":              "ascending",
			"show_verified":    "showVerified",
			"main_domain_only": "mainDomainOnly",
		} {
			if value, ok := req.Input[field].(bool); ok {
				params.Set(name, strconv.FormatBool(value))
			}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	params.Set(auth.QueryName, auth.QueryValue)

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: e.baseURL + path + "?" + params.Encode()})
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.QueryValue)
	}
	payload, decodeErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, similarwebResponseError(payload, raw, status)
	}
	if decodeErr != nil {
		return nil, decodeErr
	}

	switch req.ActionID {
	case "similarweb_digitalrank_api.get_subscription_status":
		record := similarwebData(payload)
		allowance, ok := providers.ProviderInteger(record["allowance"])
		if !ok {
			allowance, ok = providers.ProviderInteger(record["total_allowance"])
		}
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Similarweb response missing allowance.")
		}
		remaining, ok := providers.ProviderInteger(record["user_remaining"])
		if !ok {
			remaining, ok = providers.ProviderInteger(record["userRemaining"])
		}
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Similarweb response missing user_remaining.")
		}

		return map[string]any{"allowance": allowance, "userRemaining": remaining}, nil
	case "similarweb_digitalrank_api.get_rank_tracker_describe":
		record := similarwebData(payload)
		campaigns, ok := record["campaigns"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Similarweb response missing campaigns array.")
		}
		normalized := make([]any, 0, len(campaigns))
		for _, item := range campaigns {
			campaign, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Similarweb campaign must be an object.")
			}
			normalized = append(normalized, similarwebCampaign(campaign))
		}

		return map[string]any{"campaigns": normalized}, nil
	default:
		record := similarwebData(payload)
		topSites, ok := record["top_sites"].([]any)
		if !ok {
			topSites, ok = record["topSites"].([]any)
		}
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Similarweb response missing top_sites array.")
		}
		sites := make([]any, 0, len(topSites))
		for _, item := range topSites {
			site, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Similarweb top site must be an object.")
			}
			rank, ok := providers.ProviderInteger(site["rank"])
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Similarweb top site rank is invalid.")
			}
			domain := providers.ProviderStringOrEmpty(site["domain"])
			if domain == "" {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Similarweb top site domain is invalid.")
			}
			sites = append(sites, map[string]any{"rank": rank, "domain": domain})
		}
		output := map[string]any{"topSites": sites}
		if meta, ok := record["meta"].(map[string]any); ok {
			output["meta"] = meta
		}

		return output, nil
	}
}

func similarwebData(payload any) map[string]any {
	record, _ := payload.(map[string]any)
	if data, ok := record["data"].(map[string]any); ok {
		return data
	}

	return record
}

func similarwebCampaign(record map[string]any) map[string]any {
	stringArray := func(value any) []any {
		items, _ := value.([]any)
		values := make([]any, 0, len(items))
		for _, item := range items {
			if text, ok := item.(string); ok {
				values = append(values, text)
			}
		}

		return values
	}
	configurations, _ := record["scraping_configurations"].([]any)
	configs := make([]any, 0, len(configurations))
	for _, item := range configurations {
		config, ok := item.(map[string]any)
		if !ok {
			continue
		}
		configs = append(configs, map[string]any{
			"id":           providers.ProviderStringOrEmpty(config["id"]),
			"device":       providers.ProviderNullableString(config["device"]),
			"language":     providers.ProviderNullableString(config["language"]),
			"location":     providers.ProviderNullableString(config["location"]),
			"searchEngine": providers.ProviderNullableString(config["search_engine"]),
		})
	}

	return map[string]any{
		"campaignId":             providers.ProviderStringOrEmpty(record["campaign_id"]),
		"campaignName":           providers.ProviderNullableString(record["campaign_name"]),
		"mainDomain":             providers.ProviderNullableString(record["main_domain"]),
		"user":                   providers.ProviderNullableString(record["user"]),
		"createdTime":            providers.ProviderNullableString(record["created_time"]),
		"tags":                   stringArray(record["tags"]),
		"competitors":            stringArray(record["competitors"]),
		"scrapingConfigurations": configs,
	}
}

func similarwebResponseError(payload any, raw []byte, status int) error {
	message := ""
	if object, ok := payload.(map[string]any); ok {
		message = providers.ProviderStringOrEmpty(object["error"])
		if message == "" {
			message = providers.ProviderStringOrEmpty(object["message"])
		}
		if meta, ok := object["meta"].(map[string]any); ok {
			if message == "" {
				message = providers.ProviderStringOrEmpty(meta["error"])
			}
			if message == "" {
				message = providers.ProviderStringOrEmpty(meta["message"])
			}
			if message == "" {
				message = providers.ProviderStringOrEmpty(meta["status"])
			}
		}
	}
	if message == "" && len(raw) > 0 && raw[0] != '{' {
		message = strings.TrimSpace(string(raw))
	}

	return providers.ProviderStatusError(status, message)
}
