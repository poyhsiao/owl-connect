package marketing

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const spyfuAPIBaseURL = "https://api.spyfu.com"

type spyfuCall struct {
	method  string
	path    string
	query   url.Values
	body    map[string]any
	extras  map[string]any
	outMode string
}

type spyfuExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSpyfuExecutor() *spyfuExecutor {
	return &spyfuExecutor{client: http.DefaultClient, baseURL: spyfuAPIBaseURL}
}

func (e *spyfuExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	apiKey, err := providers.ProviderAPIKey(req.Credentials, "SpyFu", true)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	call, err := spyfuBuildCall(req.ActionID, input)
	if err != nil {
		return nil, err
	}

	query := cloneSpyfuQuery(call.query)
	query.Set("api_key", apiKey)
	endpoint := e.baseURL + call.path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}
	headers := map[string]string{"accept": "application/json"}
	if call.body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: call.method, URL: endpoint, Body: call.body, Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := spyfuErrorMessage(raw)
		if message == "" {
			message = "SpyFu request failed with " + strconv.Itoa(status) + "."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), apiKey)
	}

	switch call.outMode {
	case "usage":
		items, err := spyfuUsageRows(raw)
		if err != nil {
			return nil, err
		}
		out := map[string]any{"usage": items}
		for key, value := range call.extras {
			out[key] = value
		}
		return out, nil
	case "result", "rank_history", "domain_ad_history":
		record, err := spyfuRecord(raw)
		if err != nil {
			return nil, err
		}
		var typed []string
		switch call.outMode {
		case "rank_history":
			typed = []string{"totalVolume", "totalClicks", "totalClicksChange", "totalRankChange", "rankAverage", "rankAverageChange"}
		case "domain_ad_history":
			typed = []string{"totalMatchingResultsIsPartial", "startingRow", "pageSize", "hasMoreResults", "totalMatchingKeywords", "hasMoreKeywordResults"}
		}
		return spyfuNormalizeRecord(record, call.extras, typed), nil
	case "live_seo":
		return spyfuNormalizeLiveSEO(raw)
	case "combined_competitors":
		return spyfuNormalizeCombinedCompetitors(raw, call.extras)
	case "keyword_ad_history_with_stats":
		record, err := spyfuRecord(raw)
		if err != nil {
			return nil, err
		}
		domains := spyfuResultRows(record["domains"])
		out := map[string]any{"resultCount": spyfuCount(record["resultCount"], len(domains)), "domains": domains}
		if value, ok := record["topAds"].([]any); ok {
			out["topAds"] = value
		}
		return out, nil
	default:
		return nil, contract.Errorf(contract.ErrProviderRequest, "Unsupported SpyFu output mode.")
	}
}

func spyfuBuildCall(action string, input map[string]any) (spyfuCall, error) {
	call := spyfuCall{method: http.MethodGet, query: url.Values{}, extras: map[string]any{}}
	q := call.query
	setString := func(field, key string, required bool) error {
		value, err := spyfuRequiredOrOptionalString(input, field, required)
		if err != nil {
			return err
		}
		if value != "" {
			q.Set(key, value)
		}
		return nil
	}
	setBool := func(field, key string) error {
		if value, ok, err := providers.ProviderOptionalBool(input, field); err != nil {
			return err
		} else if ok {
			q.Set(key, strconv.FormatBool(value))
		}
		return nil
	}
	setInt := func(field, key string, def int) error {
		if value, ok, err := providers.ProviderOptionalInt(input, field); err != nil {
			return err
		} else if ok {
			q.Set(key, strconv.Itoa(value))
		} else if def > 0 {
			q.Set(key, strconv.Itoa(def))
		}
		return nil
	}
	setCSV := func(field, key string, required bool) error {
		value, err := spyfuCSV(input, field, required)
		if err != nil {
			return err
		}
		if value != "" {
			q.Set(key, value)
		}
		return nil
	}
	setKeywordQuery := func() error {
		for _, field := range []string{"countryCode", "sortOrder"} {
			if err := setString(field, field, false); err != nil {
				return err
			}
		}
		if err := setCSV("includeTerms", "includeTerms", false); err != nil {
			return err
		}
		if err := setBool("includeAnyTerm", "includeAnyTerm"); err != nil {
			return err
		}
		if err := setCSV("excludeTerms", "excludeTerms", false); err != nil {
			return err
		}
		if err := setInt("pageSize", "pageSize", 0); err != nil {
			return err
		}
		if err := setInt("startingRow", "startingRow", 0); err != nil {
			return err
		}
		if err := setBool("adultFilter", "adultFilter"); err != nil {
			return err
		}
		return setBool("onlyAdultKeywords", "onlyAdultKeywords")
	}
	setMonthRange := func() (string, string, error) {
		start, err := spyfuOptionalYearMonth(input, "startMonth")
		if err != nil {
			return "", "", err
		}
		end, err := spyfuOptionalYearMonth(input, "endMonth")
		if err != nil {
			return "", "", err
		}
		if start != "" && end != "" && start > end {
			return "", "", contract.Errorf(contract.ErrInvalidInput, "startMonth must not be later than endMonth.")
		}
		return start, end, nil
	}
	setRanges := func(pairs [][2]string) error {
		for _, pair := range pairs {
			min, okMin, err := providers.ProviderOptionalNumber(input, pair[0])
			if err != nil {
				return err
			}
			max, okMax, err := providers.ProviderOptionalNumber(input, pair[1])
			if err != nil {
				return err
			}
			if okMin && okMax && min > max {
				return contract.Errorf(contract.ErrInvalidInput, "%s must not be greater than %s.", pair[0], pair[1])
			}
			if okMin {
				q.Set(pair[0], strconv.FormatFloat(min, 'f', -1, 64))
			}
			if okMax {
				q.Set(pair[1], strconv.FormatFloat(max, 'f', -1, 64))
			}
		}
		return nil
	}

	switch action {
	case "spyfu.get_monthly_usage":
		month, err := spyfuUsageMonth(input)
		if err != nil {
			return call, err
		}
		call.path = "/apis/accounts_api/v2/usage/month/" + month
		call.extras["usageMonth"] = month
		call.outMode = "usage"
	case "spyfu.get_usage_breakdown":
		month, err := spyfuUsageMonth(input)
		if err != nil {
			return call, err
		}
		kind, err := providers.ProviderInputString(input, "breakdownType")
		if err != nil {
			return call, err
		}
		if kind != "daily" && kind != "method" {
			return call, contract.Errorf(contract.ErrInvalidInput, "unsupported usage breakdownType: %s", kind)
		}
		call.path = "/apis/accounts_api/v2/usage/month/" + month + "/" + kind
		call.extras["usageMonth"] = month
		call.extras["breakdownType"] = kind
		call.outMode = "usage"
	case "spyfu.get_latest_domain_stats":
		domain, err := providers.ProviderInputString(input, "domain")
		if err != nil {
			return call, err
		}
		call.path = "/apis/domain_stats_api/v2/getLatestDomainStats"
		call.extras["domain"] = domain
		if err := setString("domain", "domain", true); err != nil {
			return call, err
		}
		if err := setString("countryCode", "countryCode", false); err != nil {
			return call, err
		}
		if err := setInt("pastNMonths", "pastNMonths", 0); err != nil {
			return call, err
		}
		call.outMode = "result"
	case "spyfu.get_bulk_domain_stats":
		domains, err := spyfuCSV(input, "domains", true)
		if err != nil {
			return call, err
		}
		showOnlyLatest, ok, err := providers.ProviderOptionalBool(input, "showOnlyLatest")
		if err != nil || !ok {
			return call, contract.Errorf(contract.ErrInvalidInput, "showOnlyLatest is required.")
		}
		if !showOnlyLatest && len(strings.Split(domains, ",")) > 10 {
			return call, contract.Errorf(contract.ErrInvalidInput, "get_bulk_domain_stats accepts at most 10 domains when showOnlyLatest is false.")
		}
		call.path = "/apis/domain_stats_api/v2/getBulkDomainStats"
		q.Set("domains", domains)
		q.Set("showOnlyLatest", strconv.FormatBool(showOnlyLatest))
		if err := setString("countryCode", "countryCode", false); err != nil {
			return call, err
		}
		call.outMode = "result"
	case "spyfu.find_matching_domains":
		call.path = "/apis/domain_stats_api/v2/getMatchingDomains"
		for _, err := range []error{
			setString("query", "query", true), setString("countryCode", "countryCode", false),
			setString("sortBy", "sortBy", false), setString("sortOrder", "sortOrder", false),
			setRanges([][2]string{
				{"minMonthlyBudget", "maxMonthlyBudget"},
				{"minMonthlyOrganicClicks", "maxMonthlyOrganicClicks"},
				{"minMonthlyOrganicValue", "maxMonthlyOrganicValue"},
				{"minMonthlyPaidClicks", "maxMonthlyPaidClicks"},
				{"minTotalOrganicResults", "maxTotalOrganicResults"},
				{"minStrength", "maxStrength"},
				{"minAverageOrganicRank", "maxAverageOrganicRank"},
				{"minAverageAdRank", "maxAverageAdRank"},
			}),
			setInt("pageSize", "pageSize", 5), setInt("startingRow", "startingRow", 0),
		} {
			if err != nil {
				return call, err
			}
		}
		call.outMode = "result"
	case "spyfu.get_seo_keywords":
		searchType, err := providers.ProviderInputString(input, "searchType")
		if err != nil {
			return call, err
		}
		call.path = "/apis/serp_api/v2/seo/getSeoKeywords"
		call.extras["searchType"] = searchType
		for _, err := range []error{
			setString("query", "query", true), setString("searchType", "searchType", true),
			setString("compareDomain", "compareDomain", false),
			setBool("excludeHomepageKeywords", "excludeHomepageKeywords"),
			setBool("exactMatch", "exactMatch"), setKeywordQuery(),
		} {
			if err != nil {
				return call, err
			}
		}
		call.outMode = "result"
	case "spyfu.get_top_pages":
		searchType, err := providers.ProviderInputString(input, "searchType")
		if err != nil {
			return call, err
		}
		call.path = "/apis/serp_api/v2/seo/getTopPages"
		call.extras["searchType"] = searchType
		for _, err := range []error{
			setString("query", "query", true), setString("searchType", "searchType", true),
			setString("keywordFilter", "keywordFilter", false),
			setRanges([][2]string{{"minSeoClicks", "maxSeoClicks"}}),
			setString("countryCode", "countryCode", false), setString("sortOrder", "sortOrder", false),
			setInt("pageSize", "pageSize", 5), setInt("startingRow", "startingRow", 0),
		} {
			if err != nil {
				return call, err
			}
		}
		call.outMode = "result"
	case "spyfu.get_serp_analysis":
		call.path = "/apis/serp_api/v2/seo/getSerpAnalysisKeywords"
		for _, err := range []error{
			setString("keyword", "keyword", true), setString("countryCode", "countryCode", false),
			setInt("pageSize", "pageSize", 10),
		} {
			if err != nil {
				return call, err
			}
		}
		call.outMode = "result"
	case "spyfu.get_live_seo_stats":
		call.path = "/apis/serp_api/v2/seo/getLiveSeoStats"
		for _, err := range []error{setString("query", "query", true), setString("countryCode", "countryCode", false)} {
			if err != nil {
				return call, err
			}
		}
		call.outMode = "live_seo"
	case "spyfu.get_domain_ranking_history":
		start, end, err := setMonthRange()
		if err != nil {
			return call, err
		}
		call.path = "/apis/organic_history_api/v2/historic/getHistoricRankingsForDomain"
		for _, err := range []error{
			setString("domain", "domain", true), setString("queryType", "queryType", false),
			setCSV("includeTerms", "includeTerms", false),
			setBool("includeAnyTerm", "includeAnyTerm"),
			setCSV("excludeTerms", "excludeTerms", false),
			setString("countryCode", "countryCode", false),
			setString("sortBy", "sortBy", false), setString("sortOrder", "sortOrder", false),
			setInt("pageSize", "pageSize", 5), setInt("startingRow", "startingRow", 0),
		} {
			if err != nil {
				return call, err
			}
		}
		if start != "" {
			q.Set("startDate", start)
		}
		if end != "" {
			q.Set("endDate", end)
		}
		call.outMode = "rank_history"
	case "spyfu.get_keyword_domain_rankings":
		start, end, err := setMonthRange()
		if err != nil {
			return call, err
		}
		call.path = "/apis/organic_history_api/v2/historic/getHistoricRankingsForKeywordOnDomains"
		for _, err := range []error{
			setString("keyword", "keyword", true), setCSV("domains", "domains", true),
			setString("countryCode", "countryCode", false),
		} {
			if err != nil {
				return call, err
			}
		}
		if start != "" {
			q.Set("startDate", start)
		}
		if end != "" {
			q.Set("endDate", end)
		}
		call.outMode = "result"
	case "spyfu.get_domain_keyword_rankings":
		start, end, err := setMonthRange()
		if err != nil {
			return call, err
		}
		call.path = "/apis/organic_history_api/v2/historic/getHistoricRankingsForDomainOnKeywords"
		for _, err := range []error{
			setString("domain", "domain", true), setCSV("keywords", "keywords", true),
			setString("countryCode", "countryCode", false),
		} {
			if err != nil {
				return call, err
			}
		}
		if start != "" {
			q.Set("startDate", start)
		}
		if end != "" {
			q.Set("endDate", end)
		}
		call.outMode = "result"
	case "spyfu.get_competitors":
		kind, err := providers.ProviderInputString(input, "competitorType")
		if err != nil {
			return call, err
		}
		if kind != "seo" && kind != "ppc" && kind != "combined" {
			return call, contract.Errorf(contract.ErrInvalidInput, "unsupported competitorType: %s", kind)
		}
		call.extras["competitorType"] = kind
		if kind == "combined" {
			call.path = "/apis/competitors_api/v2/combined/getCombinedTopCompetitors"
			call.outMode = "combined_competitors"
		} else {
			call.path = "/apis/competitors_api/v2/" + kind + "/getTopCompetitors"
			call.outMode = "result"
		}
		for _, err := range []error{
			setString("domain", "domain", true), setString("countryCode", "countryCode", false),
			setInt("pageSize", "pageSize", 5), setInt("startingRow", "startingRow", 0),
			setString("sortBy", "sortBy", false), setString("sortOrder", "sortOrder", false),
		} {
			if err != nil {
				return call, err
			}
		}
	case "spyfu.get_competing_keywords":
		kind, err := providers.ProviderInputString(input, "keywordType")
		if err != nil {
			return call, err
		}
		if kind != "seo" && kind != "ppc" {
			return call, contract.Errorf(contract.ErrInvalidInput, "unsupported keywordType: %s", kind)
		}
		suffix := "Ppc"
		if kind == "seo" {
			suffix = "Seo"
		}
		call.path = "/apis/keyword_api/v2/kombat/getCompeting" + suffix + "Keywords"
		call.extras["keywordType"] = kind
		if _, ok, err := providers.ProviderOptionalBool(input, "isIntersection"); err != nil {
			return call, err
		} else if !ok {
			return call, contract.Errorf(contract.ErrInvalidInput, "isIntersection is required.")
		}
		for _, err := range []error{
			setCSV("includedDomains", "includeDomainsCsv", true),
			setCSV("excludedDomains", "excludeDomainsCsv", false),
			setBool("isIntersection", "isIntersection"),
			setString("countryCode", "countryCode", false),
			setInt("pageSize", "pageSize", 5), setInt("startingRow", "startingRow", 0),
			setString("sortOrder", "sortOrder", false), setBool("adultFilter", "adultFilter"),
		} {
			if err != nil {
				return call, err
			}
		}
		call.outMode = "result"
	case "spyfu.get_keyword_information":
		keywords, err := spyfuCSV(input, "keywords", true)
		if err != nil {
			return call, err
		}
		call.method = http.MethodPost
		call.path = "/apis/keyword_api/v2/related/getKeywordInformation"
		call.body = map[string]any{"keywords": keywords}
		if country, err := spyfuRequiredOrOptionalString(input, "countryCode", false); err != nil {
			return call, err
		} else if country != "" {
			call.body["countryCode"] = country
		}
		for _, field := range []string{"adultFilter", "onlyAdultKeywords"} {
			if value, ok, err := providers.ProviderOptionalBool(input, field); err != nil {
				return call, err
			} else if ok {
				call.body[field] = value
			}
		}
		call.outMode = "result"
	case "spyfu.get_keyword_expansions":
		kind, err := providers.ProviderInputString(input, "keywordSearchType")
		if err != nil {
			return call, err
		}
		call.path = "/apis/keyword_api/v2/related/getKeywordExpansions"
		call.extras["keywordSearchType"] = kind
		for _, err := range []error{
			setString("query", "query", true), setString("keywordSearchType", "keywordSearchType", true),
			setKeywordQuery(),
		} {
			if err != nil {
				return call, err
			}
		}
		call.outMode = "result"
	case "spyfu.get_ppc_keywords":
		kind, err := providers.ProviderInputString(input, "searchType")
		if err != nil {
			return call, err
		}
		routes := map[string]string{
			"current_ads":     "/apis/serp_api/v2/ppc/getPaidSerps",
			"most_successful": "/apis/keyword_api/v2/ppc/getMostSuccessful",
			"newly_acquired":  "/apis/keyword_api/v2/ppc/getNewKeywords",
		}
		route, ok := routes[kind]
		if !ok {
			return call, contract.Errorf(contract.ErrInvalidInput, "unsupported PPC searchType: %s", kind)
		}
		excludeDomain, err := spyfuRequiredOrOptionalString(input, "excludeDomain", false)
		if err != nil {
			return call, err
		}
		if kind == "current_ads" && excludeDomain != "" {
			return call, contract.Errorf(contract.ErrInvalidInput, "excludeDomain is not supported when searchType is current_ads")
		}
		call.path = route
		call.extras["searchType"] = kind
		for _, err := range []error{
			setString("query", "query", true), setString("excludeDomain", "excludeDomain", false),
			setKeywordQuery(),
		} {
			if err != nil {
				return call, err
			}
		}
		call.outMode = "result"
	case "spyfu.get_domain_ad_history":
		minDate, err := spyfuDateID(input, "minSearchDateId")
		if err != nil {
			return call, err
		}
		maxDate, err := spyfuDateID(input, "maxSearchDateId")
		if err != nil {
			return call, err
		}
		if minDate != 0 && maxDate != 0 && minDate > maxDate {
			return call, contract.Errorf(contract.ErrInvalidInput, "minSearchDateId must not be later than maxSearchDateId.")
		}
		call.path = "/apis/cloud_ad_history_api/v2/domain/getDomainAdHistoryByDate"
		for _, err := range []error{
			setString("domain", "domain", true), setString("keywordFilter", "keywordFilter", false),
			setString("countryCode", "countryCode", false),
			setInt("pageSize", "pageSize", 5), setInt("startingRow", "startingRow", 0),
		} {
			if err != nil {
				return call, err
			}
		}
		if minDate != 0 {
			q.Set("minSearchDateId", strconv.Itoa(minDate))
		}
		if maxDate != 0 {
			q.Set("maxSearchDateId", strconv.Itoa(maxDate))
		}
		call.outMode = "domain_ad_history"
	case "spyfu.get_keyword_ad_history":
		call.path = "/apis/cloud_ad_history_api/v2/term/getTermAdHistory"
		for _, err := range []error{
			setString("term", "term", true), setString("countryCode", "countryCode", false),
			setInt("pageSize", "pageSize", 5), setInt("startingRow", "startingRow", 0),
		} {
			if err != nil {
				return call, err
			}
		}
		call.outMode = "result"
	case "spyfu.get_keyword_ad_history_with_stats":
		call.path = "/apis/cloud_ad_history_api/v2/term/getTermAdHistoryWithStats"
		for _, err := range []error{
			setString("term", "term", true), setString("countryCode", "countryCode", false),
			setInt("pageSize", "pageSize", 5), setInt("startingRow", "startingRow", 0),
		} {
			if err != nil {
				return call, err
			}
		}
		call.outMode = "keyword_ad_history_with_stats"
	default:
		return call, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
	return call, nil
}

func cloneSpyfuQuery(values url.Values) url.Values {
	out := url.Values{}
	for key, items := range values {
		out[key] = append([]string(nil), items...)
	}
	return out
}

func spyfuRequiredOrOptionalString(input map[string]any, field string, required bool) (string, error) {
	value, _ := input[field].(string)
	value = strings.TrimSpace(value)
	if required && value == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
	}
	return value, nil
}

func spyfuCSV(input map[string]any, field string, required bool) (string, error) {
	value, ok := input[field]
	if !ok || value == nil {
		if required {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
		}
		return "", nil
	}
	items, ok := value.([]any)
	if !ok {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be an array of strings.", field)
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s must contain non-empty strings.", field)
		}
		if strings.Contains(text, ",") {
			return "", contract.Errorf(contract.ErrInvalidInput, "array items must not contain commas because SpyFu uses CSV parameters.")
		}
		parts = append(parts, strings.TrimSpace(text))
	}
	return strings.Join(parts, ","), nil
}

func spyfuYearMonth(input map[string]any, field string) (string, error) {
	value, err := spyfuRequiredOrOptionalString(input, field, true)
	if err != nil {
		return "", err
	}
	parts := strings.Split(value, "-")
	if len(parts) != 2 || len(parts[0]) != 4 || len(parts[1]) != 2 {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must use YYYY-MM format.", field)
	}
	year, err1 := strconv.Atoi(parts[0])
	month, err2 := strconv.Atoi(parts[1])
	if err1 != nil || err2 != nil || year < 1900 || year > 2999 || month < 1 || month > 12 {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must use YYYY-MM format.", field)
	}
	return value, nil
}

func spyfuOptionalYearMonth(input map[string]any, field string) (string, error) {
	if value, ok := input[field]; !ok || value == nil {
		return "", nil
	}
	return spyfuYearMonth(input, field)
}

func spyfuUsageMonth(input map[string]any) (string, error) {
	if _, ok := input["usageMonth"]; !ok || input["usageMonth"] == nil {
		now := time.Now().UTC()
		return fmt.Sprintf("%04d-%02d", now.Year(), int(now.Month())), nil
	}
	return spyfuYearMonth(input, "usageMonth")
}

func spyfuDateID(input map[string]any, field string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, field)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, nil
	}
	year, month, day := value/10000, (value%10000)/100, value%100
	if year < 1900 || year > 2999 || month < 1 || month > 12 || day < 1 || day > 31 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a valid YYYYMMDD date.", field)
	}
	check := time.Date(year, time.Month(month), day, 0, 0, 0, 0, time.UTC)
	if check.Year() != year || int(check.Month()) != month || check.Day() != day {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a valid YYYYMMDD date.", field)
	}
	return value, nil
}

func spyfuRecord(raw []byte) (map[string]any, error) {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "SpyFu returned an invalid result wrapper.")
	}
	return record, nil
}

func spyfuUsageRows(raw []byte) ([]any, error) {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "SpyFu returned an invalid usage response.")
	}
	for _, item := range items {
		if _, ok := item.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "SpyFu returned an invalid usage row.")
		}
	}
	return items, nil
}

func spyfuResultRows(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		if record, ok := item.(map[string]any); ok {
			out = append(out, record)
		}
	}
	return out
}

func spyfuCount(value any, fallback int) int {
	if count, ok := providers.ProviderInteger(value); ok && count >= 0 {
		return count
	}
	return fallback
}

func spyfuNormalizeRecord(record, extras map[string]any, typedFields []string) map[string]any {
	results := spyfuResultRows(record["results"])
	out := map[string]any{"resultCount": spyfuCount(record["resultCount"], len(results)), "results": results}
	if count, ok := providers.ProviderInteger(record["totalMatchingResults"]); ok && count >= 0 {
		out["totalMatchingResults"] = count
	}
	for key, value := range extras {
		out[key] = value
	}
	for _, key := range typedFields {
		if value, exists := record[key]; exists {
			out[key] = value
		}
	}
	return out
}

func spyfuNormalizeLiveSEO(raw []byte) (map[string]any, error) {
	record, err := spyfuRecord(raw)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"resultCount": spyfuCount(record["resultCount"], 1)}
	if value, ok := record["domain"]; ok && (value == nil || spyfuIsString(value)) {
		out["domain"] = value
	}
	if value, ok := record["url"]; ok && (value == nil || spyfuIsString(value)) {
		out["url"] = value
	}
	for _, key := range []string{"totalOrganicResults", "monthlyOrganicClicks", "monthlyOrganicClickValue", "totalSearchVolume"} {
		if value, ok := record[key].(float64); ok {
			out[key] = value
		}
	}
	return out, nil
}

func spyfuNormalizeCombinedCompetitors(raw []byte, extras map[string]any) (map[string]any, error) {
	record, err := spyfuRecord(raw)
	if err != nil {
		return nil, err
	}
	results := spyfuResultRows(record["combinedCompetitors"])
	out := map[string]any{"resultCount": spyfuCount(record["resultCount"], len(results)), "results": results}
	for key, value := range extras {
		out[key] = value
	}
	if count, ok := providers.ProviderInteger(record["totalMatchingResults"]); ok && count >= 0 {
		out["totalMatchingResults"] = count
	}
	out["ppcResults"] = spyfuResultRows(record["ppcCompetitors"])
	out["seoResults"] = spyfuResultRows(record["seoCompetitors"])
	return out, nil
}

func spyfuIsString(value any) bool {
	_, ok := value.(string)
	return ok
}

func spyfuErrorMessage(raw []byte) string {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return ""
	}
	if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	record, ok := value.(map[string]any)
	if !ok {
		return ""
	}
	for _, key := range []string{"message", "Message", "error", "Error"} {
		if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
			return strings.TrimSpace(text)
		}
	}
	for _, key := range []string{"AuthenticationFailed", "Details"} {
		switch field := record[key].(type) {
		case string:
			if strings.TrimSpace(field) != "" {
				return strings.TrimSpace(field)
			}
		case []any:
			for _, item := range field {
				if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
					return strings.TrimSpace(text)
				}
			}
		}
	}
	return ""
}
