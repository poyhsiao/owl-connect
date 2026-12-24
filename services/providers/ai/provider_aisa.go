package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const aisaAPIOrigin = "https://api.aisa.one"

// aisaResponseFormat describes an upstream text/table response.
type aisaResponseFormat struct {
	Header        string
	Columns       []string
	HeaderAliases [][]string
}

// aisaRoute maps one AIsa action onto an upstream request.
type aisaRoute struct {
	Path              string
	Method            string
	Query             map[string][]string
	CommaSeparated    map[string]bool
	Joined            map[string]string
	Body              map[string]string
	BodyArray         bool
	SnakeCaseBody     bool
	BodyKeyAliases    map[string]string
	PathParams        map[string]string
	FixedQuery        map[string]string
	OmitQueryDefaults map[string]any
	Response          *aisaResponseFormat
	BodyDefaults      map[string]any
	Timeout           time.Duration
	AsyncJob          string
}

func (r aisaRoute) method() string {
	if r.Method == "" {
		return http.MethodGet
	}
	return r.Method
}

var aisaActionRoutes = map[string]aisaRoute{
	"answer_exa": {
		Path:   "/apis/v1/exa/answer",
		Method: http.MethodPost,
		Body: map[string]string{
			"outputSchema": "outputSchema",
			"query":        "query",
			"stream":       "stream",
			"text":         "text",
			"type":         "type",
		},
		Timeout: 180000 * time.Millisecond,
	},
	"cancel_firecrawl_batch_scrape": {
		Path:   "/apis/v1/firecrawl/batch-scrape/{taskId}/cancel",
		Method: http.MethodPost,
		PathParams: map[string]string{
			"taskId": "taskId",
		},
		AsyncJob: "cancel",
	},
	"cancel_firecrawl_crawl": {
		Path:   "/apis/v1/firecrawl/crawl/{taskId}/cancel",
		Method: http.MethodPost,
		PathParams: map[string]string{
			"taskId": "taskId",
		},
		AsyncJob: "cancel",
	},
	"compare_semrush_domains": {
		Path: "/apis/v1/semrush/domain-vs-domain",
		Query: map[string][]string{
			"comparison": {"domains"},
			"database":   {"database"},
		},
		Response: &aisaResponseFormat{Header: "required"},
	},
	"crawl_tavily": {
		Path:   "/apis/v1/tavily/crawl",
		Method: http.MethodPost,
		Body: map[string]string{
			"allowExternal":   "allow_external",
			"chunksPerSource": "chunks_per_source",
			"excludeDomains":  "exclude_domains",
			"excludePaths":    "exclude_paths",
			"extractDepth":    "extract_depth",
			"format":          "format",
			"includeFavicon":  "include_favicon",
			"includeImages":   "include_images",
			"includeUsage":    "include_usage",
			"instructions":    "instructions",
			"limit":           "limit",
			"maxBreadth":      "max_breadth",
			"maxDepth":        "max_depth",
			"selectDomains":   "select_domains",
			"selectPaths":     "select_paths",
			"timeout":         "timeout",
			"url":             "url",
		},
		Timeout: 180000 * time.Millisecond,
	},
	"enrich_akta_company": {
		Path: "/apis/v1/akta/company/enrichment",
		Query: map[string][]string{
			"company":  {"company"},
			"sections": {"sections"},
		},
	},
	"enrich_apollo_organization": {
		Path: "/apis/v1/apollo/organizations/enrich",
		Query: map[string][]string{
			"domain": {"domain"},
		},
	},
	"enrich_apollo_organizations": {
		Path:   "/apis/v1/apollo/organizations/bulk_enrich",
		Method: http.MethodPost,
		Query: map[string][]string{
			"domains": {"domains[]"},
		},
	},
	"enrich_apollo_people": {
		Path:   "/apis/v1/apollo/people/bulk_match",
		Method: http.MethodPost,
		Body: map[string]string{
			"people": "details",
		},
		SnakeCaseBody: true,
		BodyKeyAliases: map[string]string{
			"personId": "id",
		},
	},
	"enrich_apollo_person": {
		Path:   "/apis/v1/apollo/people/match",
		Method: http.MethodPost,
		Body: map[string]string{
			"domain":           "domain",
			"email":            "email",
			"firstName":        "first_name",
			"hashedEmail":      "hashed_email",
			"lastName":         "last_name",
			"linkedinUrl":      "linkedin_url",
			"name":             "name",
			"organizationName": "organization_name",
			"personId":         "id",
		},
	},
	"extract_tavily": {
		Path:   "/apis/v1/tavily/extract",
		Method: http.MethodPost,
		Body: map[string]string{
			"chunksPerSource": "chunks_per_source",
			"extractDepth":    "extract_depth",
			"format":          "format",
			"includeFavicon":  "include_favicon",
			"includeImages":   "include_images",
			"includeUsage":    "include_usage",
			"query":           "query",
			"timeout":         "timeout",
			"urls":            "urls",
		},
		Timeout: 90000 * time.Millisecond,
	},
	"find_foreplay_brands": {
		Path: "/apis/v1/foreplay/brand/getBrandsByDomain",
		Query: map[string][]string{
			"domain": {"domain"},
			"limit":  {"limit"},
			"order":  {"order"},
		},
	},
	"find_similar_creators": {
		Path:   "/apis/v1/waveinflu/similar",
		Method: http.MethodPost,
		Body: map[string]string{
			"filters":       "filters",
			"limit":         "limit",
			"platform":      "platform",
			"targetAccount": "target_account",
		},
	},
	"get_ahrefs_domain_rating": {
		Path: "/apis/v1/ahrefs/site-explorer/domain-rating",
		Query: map[string][]string{
			"date":   {"date"},
			"target": {"target"},
		},
	},
	"get_ahrefs_site_metrics": {
		Path: "/apis/v1/ahrefs/site-explorer/metrics",
		Query: map[string][]string{
			"date":   {"date"},
			"target": {"target"},
		},
	},
	"get_analyst_estimates": {
		Path: "/apis/v1/financial/analyst-estimates",
		Query: map[string][]string{
			"limit":  {"limit"},
			"period": {"period"},
			"ticker": {"ticker"},
		},
	},
	"get_apollo_job_postings": {
		Path: "/apis/v1/apollo/organizations/{organizationId}/job_postings",
		Query: map[string][]string{
			"page":    {"page"},
			"perPage": {"per_page"},
		},
		PathParams: map[string]string{
			"organizationId": "organizationId",
		},
	},
	"get_apollo_organization": {
		Path: "/apis/v1/apollo/organizations/{organizationId}",
		PathParams: map[string]string{
			"organizationId": "organizationId",
		},
	},
	"get_balance_sheets": {
		Path: "/apis/v1/financial/financials/balance-sheets",
		Query: map[string][]string{
			"cik":    {"cik"},
			"limit":  {"limit"},
			"period": {"period"},
			"ticker": {"ticker"},
		},
	},
	"get_cash_flow_statements": {
		Path: "/apis/v1/financial/financials/cash-flow-statements",
		Query: map[string][]string{
			"cik":    {"cik"},
			"limit":  {"limit"},
			"period": {"period"},
			"ticker": {"ticker"},
		},
	},
	"get_company_facts": {
		Path: "/apis/v1/financial/company/facts",
		Query: map[string][]string{
			"cik":    {"cik"},
			"ticker": {"ticker"},
		},
	},
	"get_company_news": {
		Path: "/apis/v1/financial/news",
		Query: map[string][]string{
			"limit":  {"limit"},
			"ticker": {"ticker"},
		},
	},
	"get_credits_balance": {
		Path: "/v1/credits/balance",
	},
	"get_crypto_coin": {
		Path: "/apis/v1/coingecko/coins/{coinId}",
		Query: map[string][]string{
			"communityData": {"community_data"},
			"developerData": {"developer_data"},
			"localization":  {"localization"},
			"marketData":    {"market_data"},
			"sparkline":     {"sparkline"},
			"tickers":       {"tickers"},
		},
		PathParams: map[string]string{
			"coinId": "coinId",
		},
	},
	"get_crypto_market_chart": {
		Path: "/apis/v1/coingecko/coins/{coinId}/market_chart/range",
		Query: map[string][]string{
			"currency":      {"vs_currency"},
			"fromTimestamp": {"from"},
			"precision":     {"precision"},
			"toTimestamp":   {"to"},
		},
		PathParams: map[string]string{
			"coinId": "coinId",
		},
	},
	"get_crypto_news": {
		Path: "/apis/v1/coingecko/news",
		Query: map[string][]string{
			"articleType": {"type"},
			"coinId":      {"coin_id"},
			"language":    {"language"},
			"page":        {"page"},
			"perPage":     {"per_page"},
		},
	},
	"get_crypto_ohlc": {
		Path: "/apis/v1/coingecko/coins/{coinId}/ohlc",
		Query: map[string][]string{
			"currency":  {"vs_currency"},
			"days":      {"days"},
			"precision": {"precision"},
		},
		PathParams: map[string]string{
			"coinId": "coinId",
		},
	},
	"get_crypto_prices": {
		Path: "/apis/v1/coingecko/simple/price",
		Query: map[string][]string{
			"coinIds":              {"ids"},
			"currencies":           {"vs_currencies"},
			"include24HourChange":  {"include_24hr_change"},
			"include24HourVolume":  {"include_24hr_vol"},
			"includeLastUpdatedAt": {"include_last_updated_at"},
			"includeMarketCap":     {"include_market_cap"},
			"precision":            {"precision"},
		},
		CommaSeparated: map[string]bool{"coinIds": true, "currencies": true},
	},
	"get_dataforseo_ai_gemini_search": {
		Path:   "/apis/v1/dataforseo/ai_optimization/gemini/llm_scraper/live/advanced",
		Method: http.MethodPost,
		Body: map[string]string{
			"keyword":            "keyword",
			"languageCode":       "language_code",
			"languageName":       "language_name",
			"locationCode":       "location_code",
			"locationCoordinate": "location_coordinate",
			"locationName":       "location_name",
			"tag":                "tag",
		},
		BodyArray: true,
	},
	"get_dataforseo_ai_keyword_volume": {
		Path:   "/apis/v1/dataforseo/ai_optimization/ai_keyword_data/keywords_search_volume/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"keywords":     "keywords",
			"languageCode": "languageCode",
			"languageName": "languageName",
			"locationCode": "locationCode",
			"locationName": "locationName",
			"tag":          "tag",
		},
		BodyArray:     true,
		SnakeCaseBody: true,
	},
	"get_dataforseo_ai_mentions_top_brands": {
		Path:   "/apis/v1/dataforseo/ai_optimization/llm_mentions/top_mentioned_brands/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"excludeBrands":         "exclude_brands",
			"filters":               "filters",
			"includeBrands":         "include_brands",
			"initialDatasetFilters": "initial_dataset_filters",
			"internalListLimit":     "internal_list_limit",
			"languageCode":          "language_code",
			"languageName":          "language_name",
			"limit":                 "limit",
			"locationCode":          "location_code",
			"locationName":          "location_name",
			"offset":                "offset",
			"orderBy":               "order_by",
			"platform":              "platform",
			"tag":                   "tag",
			"target":                "target",
		},
		BodyArray: true,
	},
	"get_dataforseo_ai_mentions_top_pages": {
		Path:   "/apis/v1/dataforseo/ai_optimization/llm_mentions/top_pages/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"initialDatasetFilters": "initial_dataset_filters",
			"internalListLimit":     "internal_list_limit",
			"itemsListLimit":        "items_list_limit",
			"languageCode":          "language_code",
			"languageName":          "language_name",
			"linksScope":            "links_scope",
			"locationCode":          "location_code",
			"locationName":          "location_name",
			"platform":              "platform",
			"tag":                   "tag",
			"target":                "target",
		},
		BodyArray: true,
	},
	"get_dataforseo_amazon_asin": {
		Path:   "/apis/v1/dataforseo/merchant/amazon/asin/live/advanced",
		Method: http.MethodPost,
		Body: map[string]string{
			"asin":               "asin",
			"languageCode":       "language_code",
			"languageName":       "language_name",
			"locationCode":       "location_code",
			"locationCoordinate": "location_coordinate",
			"locationName":       "location_name",
			"seDomain":           "se_domain",
			"tag":                "tag",
		},
		BodyArray: true,
	},
	"get_dataforseo_amazon_products": {
		Path:   "/apis/v1/dataforseo/merchant/amazon/products/live/advanced",
		Method: http.MethodPost,
		Body: map[string]string{
			"department":         "department",
			"depth":              "depth",
			"keyword":            "keyword",
			"languageCode":       "language_code",
			"languageName":       "language_name",
			"locationCode":       "location_code",
			"locationCoordinate": "location_coordinate",
			"locationName":       "location_name",
			"maxCrawlPages":      "max_crawl_pages",
			"priceMax":           "price_max",
			"priceMin":           "price_min",
			"seDomain":           "se_domain",
			"searchParam":        "search_param",
			"sortBy":             "sort_by",
			"tag":                "tag",
			"url":                "url",
		},
		BodyArray: true,
	},
	"get_dataforseo_amazon_sellers": {
		Path:   "/apis/v1/dataforseo/merchant/amazon/sellers/live/advanced",
		Method: http.MethodPost,
		Body: map[string]string{
			"asin":               "asin",
			"languageCode":       "language_code",
			"languageName":       "language_name",
			"locationCode":       "location_code",
			"locationCoordinate": "location_coordinate",
			"locationName":       "location_name",
			"seDomain":           "se_domain",
			"tag":                "tag",
		},
		BodyArray: true,
	},
	"get_dataforseo_app_store_listings": {
		Path:   "/apis/v1/dataforseo/app_data/apple/app_listings/search/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"categories":  "categories",
			"description": "description",
			"filters":     "filters",
			"limit":       "limit",
			"offset":      "offset",
			"offsetToken": "offset_token",
			"orderBy":     "order_by",
			"tag":         "tag",
			"title":       "title",
		},
		BodyArray: true,
	},
	"get_dataforseo_backlinks_bulk_spam_score": {
		Path:   "/apis/v1/dataforseo/backlinks/bulk_spam_score/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"tag":     "tag",
			"targets": "targets",
		},
		BodyArray: true,
	},
	"get_dataforseo_backlinks_domain_pages_summary": {
		Path:   "/apis/v1/dataforseo/backlinks/domain_pages_summary/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"backlinksFilters":         "backlinks_filters",
			"backlinksStatusType":      "backlinks_status_type",
			"excludeInternalBacklinks": "exclude_internal_backlinks",
			"filters":                  "filters",
			"includeIndirectLinks":     "include_indirect_links",
			"includeSubdomains":        "include_subdomains",
			"internalListLimit":        "internal_list_limit",
			"limit":                    "limit",
			"offset":                   "offset",
			"orderBy":                  "order_by",
			"rankScale":                "rank_scale",
			"tag":                      "tag",
			"target":                   "target",
		},
		BodyArray: true,
	},
	"get_dataforseo_backlinks_page_intersection": {
		Path:   "/apis/v1/dataforseo/backlinks/page_intersection/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"backlinksStatusType":      "backlinks_status_type",
			"excludeInternalBacklinks": "exclude_internal_backlinks",
			"excludeTargets":           "exclude_targets",
			"filters":                  "filters",
			"includeIndirectLinks":     "include_indirect_links",
			"includeSubdomains":        "include_subdomains",
			"internalListLimit":        "internal_list_limit",
			"intersectionMode":         "intersection_mode",
			"limit":                    "limit",
			"offset":                   "offset",
			"orderBy":                  "order_by",
			"rankScale":                "rank_scale",
			"tag":                      "tag",
			"targets":                  "targets",
		},
		BodyArray: true,
	},
	"get_dataforseo_backlinks_referring_domains": {
		Path:   "/apis/v1/dataforseo/backlinks/referring_domains/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"backlinksFilters":         "backlinks_filters",
			"backlinksStatusType":      "backlinks_status_type",
			"excludeInternalBacklinks": "exclude_internal_backlinks",
			"filters":                  "filters",
			"includeIndirectLinks":     "include_indirect_links",
			"includeSubdomains":        "include_subdomains",
			"internalListLimit":        "internal_list_limit",
			"limit":                    "limit",
			"offset":                   "offset",
			"orderBy":                  "order_by",
			"rankScale":                "rank_scale",
			"tag":                      "tag",
			"target":                   "target",
		},
		BodyArray: true,
	},
	"get_dataforseo_content_category_trends": {
		Path:   "/apis/v1/dataforseo/content_analysis/category_trends/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"categoryCode":          "category_code",
			"dateFrom":              "date_from",
			"dateGroup":             "date_group",
			"dateTo":                "date_to",
			"initialDatasetFilters": "initial_dataset_filters",
			"internalListLimit":     "internal_list_limit",
			"pageType":              "page_type",
			"rankScale":             "rank_scale",
			"searchMode":            "search_mode",
			"tag":                   "tag",
		},
		BodyArray: true,
	},
	"get_dataforseo_content_phrase_trends": {
		Path:   "/apis/v1/dataforseo/content_analysis/phrase_trends/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"dateFrom":              "date_from",
			"dateGroup":             "date_group",
			"dateTo":                "date_to",
			"initialDatasetFilters": "initial_dataset_filters",
			"internalListLimit":     "internal_list_limit",
			"keyword":               "keyword",
			"keywordFields":         "keyword_fields",
			"pageType":              "page_type",
			"rankScale":             "rank_scale",
			"searchMode":            "search_mode",
			"tag":                   "tag",
		},
		BodyArray: true,
	},
	"get_dataforseo_content_sentiment": {
		Path:   "/apis/v1/dataforseo/content_analysis/sentiment_analysis/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"initialDatasetFilters":          "initial_dataset_filters",
			"internalListLimit":              "internal_list_limit",
			"keyword":                        "keyword",
			"keywordFields":                  "keyword_fields",
			"pageType":                       "page_type",
			"positiveConnotationThreshold":   "positive_connotation_threshold",
			"rankScale":                      "rank_scale",
			"sentimentsConnotationThreshold": "sentiments_connotation_threshold",
			"tag":                            "tag",
		},
		BodyArray: true,
	},
	"get_dataforseo_google_business_info": {
		Path:   "/apis/v1/dataforseo/business_data/google/my_business_info/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"keyword":            "keyword",
			"languageCode":       "language_code",
			"languageName":       "language_name",
			"locationCode":       "location_code",
			"locationCoordinate": "location_coordinate",
			"locationName":       "location_name",
			"tag":                "tag",
		},
		BodyArray: true,
	},
	"get_dataforseo_google_business_questions": {
		Path:   "/apis/v1/dataforseo/business_data/google/questions_and_answers/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"depth":              "depth",
			"keyword":            "keyword",
			"languageCode":       "language_code",
			"languageName":       "language_name",
			"locationCode":       "location_code",
			"locationCoordinate": "location_coordinate",
			"locationName":       "location_name",
			"tag":                "tag",
		},
		BodyArray: true,
	},
	"get_dataforseo_keyword_trends": {
		Path:   "/apis/v1/dataforseo/keywords_data/dataforseo_trends/explore/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"dateFrom":     "dateFrom",
			"dateTo":       "dateTo",
			"keywords":     "keywords",
			"locationCode": "locationCode",
			"locationName": "locationName",
			"tag":          "tag",
			"timeRange":    "timeRange",
			"type":         "type",
		},
		BodyArray:     true,
		SnakeCaseBody: true,
	},
	"get_dataforseo_keywords_bing_keywords_for_site": {
		Path:   "/apis/v1/dataforseo/keywords_data/bing/keywords_for_site/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"dateFrom":           "date_from",
			"dateTo":             "date_to",
			"device":             "device",
			"keywordsNegative":   "keywords_negative",
			"languageCode":       "language_code",
			"languageName":       "language_name",
			"locationCode":       "location_code",
			"locationCoordinate": "location_coordinate",
			"locationName":       "location_name",
			"searchPartners":     "search_partners",
			"sortBy":             "sort_by",
			"tag":                "tag",
			"target":             "target",
		},
		BodyArray: true,
	},
	"get_dataforseo_labs_amazon_bulk_search_volume": {
		Path:   "/apis/v1/dataforseo/dataforseo_labs/amazon/bulk_search_volume/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"keywords":     "keywords",
			"languageCode": "language_code",
			"languageName": "language_name",
			"locationCode": "location_code",
			"locationName": "location_name",
			"tag":          "tag",
		},
		BodyArray: true,
	},
	"get_dataforseo_labs_amazon_product_competitors": {
		Path:   "/apis/v1/dataforseo/dataforseo_labs/amazon/product_competitors/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"asin":         "asin",
			"filters":      "filters",
			"languageCode": "language_code",
			"languageName": "language_name",
			"limit":        "limit",
			"locationCode": "location_code",
			"locationName": "location_name",
			"offset":       "offset",
			"orderBy":      "order_by",
			"tag":          "tag",
		},
		BodyArray: true,
	},
	"get_dataforseo_labs_amazon_product_keyword_intersections": {
		Path:   "/apis/v1/dataforseo/dataforseo_labs/amazon/product_keyword_intersections/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"asins":            "asins",
			"filters":          "filters",
			"intersectionMode": "intersection_mode",
			"languageCode":     "language_code",
			"languageName":     "language_name",
			"limit":            "limit",
			"locationCode":     "location_code",
			"locationName":     "location_name",
			"offset":           "offset",
			"orderBy":          "order_by",
			"tag":              "tag",
		},
		BodyArray: true,
	},
	"get_dataforseo_labs_amazon_product_rank_overview": {
		Path:   "/apis/v1/dataforseo/dataforseo_labs/amazon/product_rank_overview/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"asins":        "asins",
			"languageCode": "language_code",
			"languageName": "language_name",
			"locationCode": "location_code",
			"locationName": "location_name",
			"tag":          "tag",
		},
		BodyArray: true,
	},
	"get_dataforseo_labs_amazon_ranked_keywords": {
		Path:   "/apis/v1/dataforseo/dataforseo_labs/amazon/ranked_keywords/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"asin":           "asin",
			"filters":        "filters",
			"ignoreSynonyms": "ignore_synonyms",
			"languageCode":   "language_code",
			"languageName":   "language_name",
			"limit":          "limit",
			"locationCode":   "location_code",
			"locationName":   "location_name",
			"offset":         "offset",
			"orderBy":        "order_by",
			"tag":            "tag",
		},
		BodyArray: true,
	},
	"get_dataforseo_labs_amazon_related_keywords": {
		Path:   "/apis/v1/dataforseo/dataforseo_labs/amazon/related_keywords/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"depth":              "depth",
			"ignoreSynonyms":     "ignore_synonyms",
			"includeSeedKeyword": "include_seed_keyword",
			"keyword":            "keyword",
			"languageCode":       "language_code",
			"languageName":       "language_name",
			"limit":              "limit",
			"locationCode":       "location_code",
			"locationName":       "location_name",
			"offset":             "offset",
			"tag":                "tag",
		},
		BodyArray: true,
	},
	"get_dataforseo_labs_app_store_app_competitors": {
		Path:   "/apis/v1/dataforseo/dataforseo_labs/apple/app_competitors/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"appId":        "app_id",
			"filters":      "filters",
			"languageCode": "language_code",
			"languageName": "language_name",
			"limit":        "limit",
			"locationCode": "location_code",
			"locationName": "location_name",
			"offset":       "offset",
			"orderBy":      "order_by",
			"tag":          "tag",
		},
		BodyArray: true,
	},
	"get_dataforseo_labs_app_store_bulk_app_metrics": {
		Path:   "/apis/v1/dataforseo/dataforseo_labs/apple/bulk_app_metrics/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"appIds":       "app_ids",
			"languageCode": "language_code",
			"languageName": "language_name",
			"locationCode": "location_code",
			"locationName": "location_name",
			"tag":          "tag",
		},
		BodyArray: true,
	},
	"get_dataforseo_labs_app_store_keywords_for_app": {
		Path:   "/apis/v1/dataforseo/dataforseo_labs/apple/keywords_for_app/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"appId":        "app_id",
			"filters":      "filters",
			"languageCode": "language_code",
			"languageName": "language_name",
			"limit":        "limit",
			"locationCode": "location_code",
			"locationName": "location_name",
			"offset":       "offset",
			"orderBy":      "order_by",
			"tag":          "tag",
		},
		BodyArray: true,
	},
	"get_dataforseo_labs_bulk_keyword_difficulty": {
		Path:   "/apis/v1/dataforseo/dataforseo_labs/google/bulk_keyword_difficulty/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"keywords":     "keywords",
			"languageCode": "language_code",
			"languageName": "language_name",
			"locationCode": "location_code",
			"locationName": "location_name",
			"tag":          "tag",
		},
		BodyArray: true,
	},
	"get_dataforseo_labs_competitors_domain": {
		Path:   "/apis/v1/dataforseo/dataforseo_labs/google/competitors_domain/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"excludeDomains":         "exclude_domains",
			"excludeTopDomains":      "exclude_top_domains",
			"filters":                "filters",
			"ignoreSynonyms":         "ignore_synonyms",
			"includeClickstreamData": "include_clickstream_data",
			"intersectingDomains":    "intersecting_domains",
			"itemTypes":              "item_types",
			"languageCode":           "language_code",
			"languageName":           "language_name",
			"limit":                  "limit",
			"locationCode":           "location_code",
			"locationName":           "location_name",
			"maxRankGroup":           "max_rank_group",
			"offset":                 "offset",
			"orderBy":                "order_by",
			"tag":                    "tag",
			"target":                 "target",
		},
		BodyArray: true,
	},
	"get_dataforseo_labs_domain_metrics_by_categories": {
		Path:   "/apis/v1/dataforseo/dataforseo_labs/google/domain_metrics_by_categories/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"categoryCodes":      "category_codes",
			"correlate":          "correlate",
			"etvMax":             "etv_max",
			"etvMin":             "etv_min",
			"filters":            "filters",
			"firstDate":          "first_date",
			"includeSubdomains":  "include_subdomains",
			"itemTypes":          "item_types",
			"languageCode":       "language_code",
			"languageName":       "language_name",
			"limit":              "limit",
			"locationCode":       "location_code",
			"locationName":       "location_name",
			"offset":             "offset",
			"orderBy":            "order_by",
			"secondDate":         "second_date",
			"tag":                "tag",
			"topCategoriesCount": "top_categories_count",
		},
		BodyArray: true,
	},
	"get_dataforseo_labs_google_play_app_competitors": {
		Path:   "/apis/v1/dataforseo/dataforseo_labs/google/app_competitors/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"appId":        "app_id",
			"filters":      "filters",
			"languageCode": "language_code",
			"languageName": "language_name",
			"limit":        "limit",
			"locationCode": "location_code",
			"locationName": "location_name",
			"offset":       "offset",
			"orderBy":      "order_by",
			"tag":          "tag",
		},
		BodyArray: true,
	},
	"get_dataforseo_labs_google_play_app_intersection": {
		Path:   "/apis/v1/dataforseo/dataforseo_labs/google/app_intersection/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"appIds":       "app_ids",
			"filters":      "filters",
			"languageCode": "language_code",
			"languageName": "language_name",
			"limit":        "limit",
			"locationCode": "location_code",
			"locationName": "location_name",
			"offset":       "offset",
			"orderBy":      "order_by",
			"tag":          "tag",
		},
		BodyArray: true,
	},
	"get_dataforseo_labs_keyword_ideas": {
		Path:   "/apis/v1/dataforseo/dataforseo_labs/google/keyword_ideas/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"closelyVariants":        "closely_variants",
			"filters":                "filters",
			"ignoreSynonyms":         "ignore_synonyms",
			"includeClickstreamData": "include_clickstream_data",
			"includeSerpInfo":        "include_serp_info",
			"keywords":               "keywords",
			"languageCode":           "language_code",
			"languageName":           "language_name",
			"limit":                  "limit",
			"locationCode":           "location_code",
			"locationName":           "location_name",
			"offset":                 "offset",
			"offsetToken":            "offset_token",
			"orderBy":                "order_by",
			"tag":                    "tag",
		},
		BodyArray: true,
	},
	"get_dataforseo_labs_keyword_overview": {
		Path:   "/apis/v1/dataforseo/dataforseo_labs/google/keyword_overview/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"includeClickstreamData": "include_clickstream_data",
			"includeSerpInfo":        "include_serp_info",
			"keywords":               "keywords",
			"languageCode":           "language_code",
			"languageName":           "language_name",
			"locationCode":           "location_code",
			"locationName":           "location_name",
			"tag":                    "tag",
		},
		BodyArray: true,
	},
	"get_dataforseo_labs_keywords_for_categories": {
		Path:   "/apis/v1/dataforseo/dataforseo_labs/google/keywords_for_categories/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"categoryCodes":          "category_codes",
			"categoryIntersection":   "category_intersection",
			"filters":                "filters",
			"ignoreSynonyms":         "ignore_synonyms",
			"includeClickstreamData": "include_clickstream_data",
			"includeSerpInfo":        "include_serp_info",
			"languageCode":           "language_code",
			"languageName":           "language_name",
			"limit":                  "limit",
			"locationCode":           "location_code",
			"locationName":           "location_name",
			"offset":                 "offset",
			"offsetToken":            "offset_token",
			"orderBy":                "order_by",
			"tag":                    "tag",
		},
		BodyArray: true,
	},
	"get_dataforseo_llm_mention_metrics": {
		Path:   "/apis/v1/dataforseo/ai_optimization/llm_mentions/aggregated_metrics/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"languageCode": "languageCode",
			"languageName": "languageName",
			"limit":        "limit",
			"linksScope":   "linksScope",
			"locationCode": "locationCode",
			"locationName": "locationName",
			"platform":     "platform",
			"tag":          "tag",
			"targets":      "target",
		},
		BodyArray:     true,
		SnakeCaseBody: true,
	},
	"get_dataforseo_llm_mention_top_domains": {
		Path:   "/apis/v1/dataforseo/ai_optimization/llm_mentions/top_domains/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"languageCode": "languageCode",
			"languageName": "languageName",
			"limit":        "limit",
			"linksScope":   "linksScope",
			"locationCode": "locationCode",
			"locationName": "locationName",
			"platform":     "platform",
			"tag":          "tag",
			"targets":      "target",
		},
		BodyArray:     true,
		SnakeCaseBody: true,
	},
	"get_dataforseo_onpage_content_parsing": {
		Path:   "/apis/v1/dataforseo/on_page/content_parsing/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"acceptLanguage":           "accept_language",
			"browserPreset":            "browser_preset",
			"browserScreenHeight":      "browser_screen_height",
			"browserScreenScaleFactor": "browser_screen_scale_factor",
			"browserScreenWidth":       "browser_screen_width",
			"customUserAgent":          "custom_user_agent",
			"disableCookiePopup":       "disable_cookie_popup",
			"enableBrowserRendering":   "enable_browser_rendering",
			"enableJavascript":         "enable_javascript",
			"enableXhr":                "enable_xhr",
			"ipPoolForScan":            "ip_pool_for_scan",
			"markdownView":             "markdown_view",
			"storeRawHtml":             "store_raw_html",
			"switchPool":               "switch_pool",
			"url":                      "url",
		},
		BodyArray: true,
	},
	"get_dataforseo_onpage_lighthouse": {
		Path:   "/apis/v1/dataforseo/on_page/lighthouse/live/json",
		Method: http.MethodPost,
		Body: map[string]string{
			"audits":                         "audits",
			"browserCpuThrottlingMultiplier": "browser_cpu_throttling_multiplier",
			"browserNetworkThrottling":       "browser_network_throttling",
			"browserNetworkThrottlingMethod": "browser_network_throttling_method",
			"browserScreenHeight":            "browser_screen_height",
			"browserScreenScaleFactor":       "browser_screen_scale_factor",
			"browserScreenWidth":             "browser_screen_width",
			"categories":                     "categories",
			"customUserAgent":                "custom_user_agent",
			"forMobile":                      "for_mobile",
			"languageCode":                   "language_code",
			"languageName":                   "language_name",
			"tag":                            "tag",
			"url":                            "url",
			"version":                        "version",
		},
		BodyArray: true,
	},
	"get_dataforseo_reference_data": {
		Path: "/apis/v1/dataforseo",
	},
	"get_dataforseo_serp_google_ai_mode": {
		Path:   "/apis/v1/dataforseo/serp/google/ai_mode/live/advanced",
		Method: http.MethodPost,
		Body: map[string]string{
			"browserScreenHeight":          "browser_screen_height",
			"browserScreenResolutionRatio": "browser_screen_resolution_ratio",
			"browserScreenWidth":           "browser_screen_width",
			"calculateRectangles":          "calculate_rectangles",
			"device":                       "device",
			"keyword":                      "keyword",
			"languageCode":                 "language_code",
			"languageName":                 "language_name",
			"locationCode":                 "location_code",
			"locationCoordinate":           "location_coordinate",
			"locationName":                 "location_name",
			"os":                           "os",
			"tag":                          "tag",
		},
		BodyArray: true,
	},
	"get_dataforseo_serp_google_finance_markets": {
		Path:   "/apis/v1/dataforseo/serp/google/finance_markets/live/advanced",
		Method: http.MethodPost,
		Body: map[string]string{
			"device":       "device",
			"languageCode": "language_code",
			"languageName": "language_name",
			"locationCode": "location_code",
			"locationName": "location_name",
			"marketType":   "market_type",
			"os":           "os",
			"tag":          "tag",
		},
		BodyArray: true,
	},
	"get_dataforseo_serp_google_finance_quote": {
		Path:   "/apis/v1/dataforseo/serp/google/finance_quote/live/advanced",
		Method: http.MethodPost,
		Body: map[string]string{
			"device":       "device",
			"keyword":      "keyword",
			"languageCode": "language_code",
			"languageName": "language_name",
			"locationCode": "location_code",
			"locationName": "location_name",
			"os":           "os",
			"tag":          "tag",
			"window":       "window",
		},
		BodyArray: true,
	},
	"get_dataforseo_serp_google_images": {
		Path:   "/apis/v1/dataforseo/serp/google/images/live/advanced",
		Method: http.MethodPost,
		Body: map[string]string{
			"depth":              "depth",
			"keyword":            "keyword",
			"languageCode":       "language_code",
			"languageName":       "language_name",
			"locationCode":       "location_code",
			"locationCoordinate": "location_coordinate",
			"locationName":       "location_name",
			"maxCrawlPages":      "max_crawl_pages",
			"os":                 "os",
			"seDomain":           "se_domain",
			"searchParam":        "search_param",
			"tag":                "tag",
			"url":                "url",
		},
		BodyArray: true,
	},
	"get_dataforseo_serp_google_local_finder": {
		Path:   "/apis/v1/dataforseo/serp/google/local_finder/live/advanced",
		Method: http.MethodPost,
		Body: map[string]string{
			"depth":              "depth",
			"device":             "device",
			"keyword":            "keyword",
			"languageCode":       "language_code",
			"languageName":       "language_name",
			"locationCode":       "location_code",
			"locationCoordinate": "location_coordinate",
			"locationName":       "location_name",
			"os":                 "os",
			"priority":           "priority",
			"tag":                "tag",
		},
		BodyArray: true,
	},
	"get_dataforseo_serp_google_news": {
		Path:   "/apis/v1/dataforseo/serp/google/news/live/advanced",
		Method: http.MethodPost,
		Body: map[string]string{
			"browserScreenHeight":          "browser_screen_height",
			"browserScreenResolutionRatio": "browser_screen_resolution_ratio",
			"browserScreenWidth":           "browser_screen_width",
			"calculateRectangles":          "calculate_rectangles",
			"depth":                        "depth",
			"keyword":                      "keyword",
			"languageCode":                 "language_code",
			"languageName":                 "language_name",
			"locationCode":                 "location_code",
			"locationCoordinate":           "location_coordinate",
			"locationName":                 "location_name",
			"maxCrawlPages":                "max_crawl_pages",
			"os":                           "os",
			"seDomain":                     "se_domain",
			"searchParam":                  "search_param",
			"url":                          "url",
		},
		BodyArray: true,
	},
	"get_dataforseo_serp_youtube_comments": {
		Path:   "/apis/v1/dataforseo/serp/youtube/video_comments/live/advanced",
		Method: http.MethodPost,
		Body: map[string]string{
			"depth":        "depth",
			"device":       "device",
			"languageCode": "language_code",
			"languageName": "language_name",
			"locationCode": "location_code",
			"locationName": "location_name",
			"os":           "os",
			"tag":          "tag",
			"videoId":      "video_id",
		},
		BodyArray: true,
	},
	"get_dataforseo_serp_youtube_organic": {
		Path:   "/apis/v1/dataforseo/serp/youtube/organic/live/advanced",
		Method: http.MethodPost,
		Body: map[string]string{
			"blockDepth":   "block_depth",
			"device":       "device",
			"keyword":      "keyword",
			"languageCode": "language_code",
			"languageName": "language_name",
			"locationCode": "location_code",
			"locationName": "location_name",
			"os":           "os",
			"searchParam":  "search_param",
			"tag":          "tag",
		},
		BodyArray: true,
	},
	"get_dataforseo_serp_youtube_subtitles": {
		Path:   "/apis/v1/dataforseo/serp/youtube/video_subtitles/live/advanced",
		Method: http.MethodPost,
		Body: map[string]string{
			"device":                     "device",
			"languageCode":               "language_code",
			"languageName":               "language_name",
			"locationCode":               "location_code",
			"locationName":               "location_name",
			"os":                         "os",
			"subtitlesLanguage":          "subtitles_language",
			"subtitlesTranslateLanguage": "subtitles_translate_language",
			"tag":                        "tag",
			"videoId":                    "video_id",
		},
		BodyArray: true,
	},
	"get_dataforseo_serp_youtube_video_info": {
		Path:   "/apis/v1/dataforseo/serp/youtube/video_info/live/advanced",
		Method: http.MethodPost,
		Body: map[string]string{
			"device":       "device",
			"languageCode": "language_code",
			"languageName": "language_name",
			"locationCode": "location_code",
			"locationName": "location_name",
			"os":           "os",
			"tag":          "tag",
			"videoId":      "video_id",
		},
		BodyArray: true,
	},
	"get_exa_contents": {
		Path:   "/apis/v1/exa/contents",
		Method: http.MethodPost,
		Body: map[string]string{
			"highlights": "highlights",
			"livecrawl":  "livecrawl",
			"stream":     "stream",
			"subpages":   "subpages",
			"summary":    "summary",
			"text":       "text",
			"urls":       "ids",
		},
		BodyDefaults: map[string]any{
			"text": true,
		},
		Timeout: 180000 * time.Millisecond,
	},
	"get_filing_items": {
		Path: "/apis/v1/financial/filings/items",
		Query: map[string][]string{
			"accessionNumber": {"accession_number"},
			"filingType":      {"filing_type"},
			"includeExhibits": {"include_exhibits"},
			"item":            {"item"},
			"quarter":         {"quarter"},
			"ticker":          {"ticker"},
			"year":            {"year"},
		},
	},
	"get_financial_metrics": {
		Path: "/apis/v1/financial/financial-metrics",
		Query: map[string][]string{
			"cik":    {"cik"},
			"limit":  {"limit"},
			"period": {"period"},
			"ticker": {"ticker"},
		},
	},
	"get_financial_metrics_snapshot": {
		Path: "/apis/v1/financial/financial-metrics/snapshot",
		Query: map[string][]string{
			"cik":    {"cik"},
			"ticker": {"ticker"},
		},
	},
	"get_firecrawl_batch_scrape": {
		Path: "/apis/v1/firecrawl/batch-scrape/{taskId}",
		PathParams: map[string]string{
			"taskId": "taskId",
		},
		AsyncJob: "get",
	},
	"get_firecrawl_crawl": {
		Path: "/apis/v1/firecrawl/crawl/{taskId}",
		PathParams: map[string]string{
			"taskId": "taskId",
		},
		AsyncJob: "get",
	},
	"get_foreplay_brand_ads": {
		Path: "/apis/v1/foreplay/brand/getAdsByBrandId",
		Query: map[string][]string{
			"brandIds":                {"brand_ids"},
			"collect":                 {"collect"},
			"cursor":                  {"cursor"},
			"displayFormats":          {"display_format"},
			"endDate":                 {"end_date"},
			"languages":               {"languages"},
			"limit":                   {"limit"},
			"live":                    {"live"},
			"marketTarget":            {"market_target"},
			"maxRunningDays":          {"running_duration_max_days"},
			"maxVideoDurationSeconds": {"video_duration_max"},
			"minRunningDays":          {"running_duration_min_days"},
			"minVideoDurationSeconds": {"video_duration_min"},
			"niches":                  {"niches"},
			"order":                   {"order"},
			"publisherPlatforms":      {"publisher_platform"},
			"startDate":               {"start_date"},
		},
		CommaSeparated: map[string]bool{"brandIds": true},
	},
	"get_foreplay_brand_analytics": {
		Path: "/apis/v1/foreplay/brand/analytics",
		Query: map[string][]string{
			"adLibraryId": {"id"},
			"endDate":     {"end_date"},
			"order":       {"order"},
			"startDate":   {"start_date"},
		},
	},
	"get_income_statements": {
		Path: "/apis/v1/financial/financials/income-statements",
		Query: map[string][]string{
			"cik":    {"cik"},
			"limit":  {"limit"},
			"period": {"period"},
			"ticker": {"ticker"},
		},
	},
	"get_insider_trades": {
		Path: "/apis/v1/financial/insider-trades",
		Query: map[string][]string{
			"filingDate":      {"filing_date"},
			"filingDateFrom":  {"filing_date_gte"},
			"filingDateTo":    {"filing_date_lte"},
			"insiderName":     {"name"},
			"limit":           {"limit"},
			"ticker":          {"ticker"},
			"transactionType": {"transaction_type"},
		},
	},
	"get_kalshi_markets": {
		Path: "/apis/v1/kalshi/markets",
		Query: map[string][]string{
			"cursor":                  {"cursor"},
			"eventTicker":             {"event_ticker"},
			"limit":                   {"limit"},
			"maxCloseTimestamp":       {"max_close_ts"},
			"maxCreatedTimestamp":     {"max_created_ts"},
			"maxSettledTimestamp":     {"max_settled_ts"},
			"minCloseTimestamp":       {"min_close_ts"},
			"minCreatedTimestamp":     {"min_created_ts"},
			"minSettledTimestamp":     {"min_settled_ts"},
			"minUpdatedTimestamp":     {"min_updated_ts"},
			"multivariateEventFilter": {"mve_filter"},
			"search":                  {"search"},
			"seriesTicker":            {"series_ticker"},
			"status":                  {"status"},
			"tickers":                 {"tickers"},
		},
	},
	"get_kalshi_trades": {
		Path: "/apis/v1/kalshi/trades",
		Query: map[string][]string{
			"cursor":       {"cursor"},
			"isBlockTrade": {"is_block_trade"},
			"limit":        {"limit"},
			"maxTimestamp": {"max_ts"},
			"minTimestamp": {"min_ts"},
			"ticker":       {"ticker"},
		},
	},
	"get_polymarket_activity": {
		Path: "/apis/v1/polymarket/activity",
		Query: map[string][]string{
			"conditionId":    {"condition_id"},
			"endTimestamp":   {"end_time"},
			"limit":          {"limit"},
			"marketSlug":     {"market_slug"},
			"paginationKey":  {"pagination_key"},
			"startTimestamp": {"start_time"},
			"user":           {"user"},
		},
	},
	"get_polymarket_events": {
		Path: "/apis/v1/polymarket/events",
		Query: map[string][]string{
			"active":       {"active"},
			"archived":     {"archived"},
			"ascending":    {"ascending"},
			"closed":       {"closed"},
			"featured":     {"featured"},
			"ids":          {"id"},
			"limit":        {"limit"},
			"maxEndDate":   {"end_date_max"},
			"maxLiquidity": {"liquidity_max"},
			"maxStartDate": {"start_date_max"},
			"maxVolume":    {"volume_max"},
			"minEndDate":   {"end_date_min"},
			"minLiquidity": {"liquidity_min"},
			"minStartDate": {"start_date_min"},
			"minVolume":    {"volume_min"},
			"offset":       {"offset"},
			"order":        {"order"},
			"slugs":        {"slug"},
			"tagId":        {"tag_id"},
			"tagSlug":      {"tag_slug"},
		},
	},
	"get_polymarket_markets": {
		Path: "/apis/v1/polymarket/markets",
		Query: map[string][]string{
			"ascending":    {"ascending"},
			"clobTokenIds": {"clob_token_ids"},
			"closed":       {"closed"},
			"conditionIds": {"condition_ids"},
			"ids":          {"id"},
			"includeTag":   {"include_tag"},
			"limit":        {"limit"},
			"maxEndDate":   {"end_date_max"},
			"maxStartDate": {"start_date_max"},
			"maxVolume":    {"volume_num_max"},
			"minEndDate":   {"end_date_min"},
			"minStartDate": {"start_date_min"},
			"minVolume":    {"volume_num_min"},
			"offset":       {"offset"},
			"order":        {"order"},
			"slugs":        {"slug"},
			"tagId":        {"tag_id"},
		},
	},
	"get_semrush_backlink_anchors": {
		Path: "/apis/v1/semrush/backlink-anchors",
		Query: map[string][]string{
			"target":     {"target"},
			"targetType": {"target_type"},
		},
		Response: &aisaResponseFormat{Header: "required"},
	},
	"get_semrush_backlink_competitors": {
		Path: "/apis/v1/semrush/backlink-competitors",
		Query: map[string][]string{
			"target":     {"target"},
			"targetType": {"target_type"},
		},
		Response: &aisaResponseFormat{Header: "required"},
	},
	"get_semrush_backlinks": {
		Path: "/apis/v1/semrush/backlinks",
		Query: map[string][]string{
			"target":     {"target"},
			"targetType": {"target_type"},
		},
		Response: &aisaResponseFormat{Header: "required"},
	},
	"get_semrush_backlinks_overview": {
		Path: "/apis/v1/semrush/backlinks-overview",
		Query: map[string][]string{
			"target": {"target"},
		},
		Response: &aisaResponseFormat{Header: "optional", Columns: []string{"ascore", "total_backlinks", "referring_domains", "referring_urls", "referring_ips"}, HeaderAliases: [][]string{{"ascore", "total", "domains_num", "urls_num", "ips_num"}}},
	},
	"get_semrush_broad_match_keywords": {
		Path: "/apis/v1/semrush/broad-match-keywords",
		Query: map[string][]string{
			"database": {"database"},
			"phrase":   {"phrase"},
		},
		Response: &aisaResponseFormat{Header: "required"},
	},
	"get_semrush_domain_organic_keywords": {
		Path: "/apis/v1/semrush/domain-organic-keywords",
		Query: map[string][]string{
			"database": {"database"},
			"domain":   {"domain"},
		},
		Response: &aisaResponseFormat{Header: "required"},
	},
	"get_semrush_domain_overview": {
		Path: "/apis/v1/semrush/domain-overview",
		Query: map[string][]string{
			"database": {"database"},
			"domain":   {"domain"},
		},
		Response: &aisaResponseFormat{Header: "optional", Columns: []string{"Database", "Domain", "Rank", "OrganicKeywords", "OrganicTraffic", "OrganicCost", "AdwordsKeywords"}},
	},
	"get_semrush_domain_rank_history": {
		Path: "/apis/v1/semrush/domain-rank-history",
		Query: map[string][]string{
			"database": {"database"},
			"domain":   {"domain"},
		},
		Response: &aisaResponseFormat{Header: "required"},
	},
	"get_semrush_indexed_pages": {
		Path: "/apis/v1/semrush/indexed-pages",
		Query: map[string][]string{
			"target":     {"target"},
			"targetType": {"target_type"},
		},
		Response: &aisaResponseFormat{Header: "required"},
	},
	"get_semrush_keyword_difficulty": {
		Path: "/apis/v1/semrush/keyword-difficulty",
		Query: map[string][]string{
			"database": {"database"},
			"phrases":  {"phrase"},
		},
		Joined: map[string]string{
			"phrases": ";",
		},
		Response: &aisaResponseFormat{Header: "required"},
	},
	"get_semrush_keyword_overview": {
		Path: "/apis/v1/semrush/keyword-overview",
		Query: map[string][]string{
			"database": {"database"},
			"phrase":   {"phrase"},
		},
		OmitQueryDefaults: map[string]any{
			"database": "us",
		},
		Response: &aisaResponseFormat{Header: "optional", Columns: []string{"Keyword", "SearchVolume", "CPC", "Competition", "NumberOfResults"}},
	},
	"get_semrush_organic_competitors": {
		Path: "/apis/v1/semrush/domain-organic-competitors",
		Query: map[string][]string{
			"database": {"database"},
			"domain":   {"domain"},
		},
		Response: &aisaResponseFormat{Header: "required"},
	},
	"get_semrush_organic_results": {
		Path: "/apis/v1/semrush/keyword-organic-results",
		Query: map[string][]string{
			"database": {"database"},
			"phrase":   {"phrase"},
		},
		Response: &aisaResponseFormat{Header: "required"},
	},
	"get_semrush_question_keywords": {
		Path: "/apis/v1/semrush/question-keywords",
		Query: map[string][]string{
			"database": {"database"},
			"phrase":   {"phrase"},
		},
		Response: &aisaResponseFormat{Header: "required"},
	},
	"get_semrush_referring_domains": {
		Path: "/apis/v1/semrush/referring-domains",
		Query: map[string][]string{
			"target":     {"target"},
			"targetType": {"target_type"},
		},
		Response: &aisaResponseFormat{Header: "required"},
	},
	"get_semrush_url_organic_keywords": {
		Path: "/apis/v1/semrush/url-organic-keywords",
		Query: map[string][]string{
			"database": {"database"},
			"url":      {"url"},
		},
		Response: &aisaResponseFormat{Header: "required"},
	},
	"get_similarweb_ad_networks": {
		Path: "/apis/v1/similarweb/website/ad-networks",
		Query: map[string][]string{
			"country":        {"country"},
			"domain":         {"domain"},
			"endMonth":       {"end_date"},
			"limit":          {"limit"},
			"mainDomainOnly": {"main_domain_only"},
			"offset":         {"offset"},
			"startMonth":     {"start_date"},
			"trafficSource":  {"traffic_source"},
			"webSource":      {"web_source"},
		},
	},
	"get_similarweb_audience_interests": {
		Path: "/apis/v1/similarweb/website/audience-interest",
		Query: map[string][]string{
			"country":        {"country"},
			"domain":         {"domain"},
			"endMonth":       {"end_date"},
			"limit":          {"limit"},
			"mainDomainOnly": {"main_domain_only"},
			"offset":         {"offset"},
			"startMonth":     {"start_date"},
			"trafficSource":  {"traffic_source"},
			"webSource":      {"web_source"},
		},
	},
	"get_similarweb_audience_overlap": {
		Path: "/apis/v1/similarweb/website/audience-overlap",
		Query: map[string][]string{
			"country":    {"country"},
			"domains":    {"domains"},
			"endMonth":   {"end_date"},
			"startMonth": {"start_date"},
		},
		CommaSeparated: map[string]bool{"domains": true},
	},
	"get_similarweb_deduplicated_audience": {
		Path: "/apis/v1/similarweb/website/deduplicated-audience",
		Query: map[string][]string{
			"country":        {"country"},
			"domain":         {"domain"},
			"endMonth":       {"end_date"},
			"mainDomainOnly": {"main_domain_only"},
			"startMonth":     {"start_date"},
			"webSource":      {"web_source"},
		},
	},
	"get_similarweb_demographics": {
		Path: "/apis/v1/similarweb/website/demographics",
		Query: map[string][]string{
			"country":        {"country"},
			"domain":         {"domain"},
			"mainDomainOnly": {"main_domain_only"},
			"month":          {"start_date", "end_date"},
		},
		FixedQuery: map[string]string{
			"granularity": "monthly",
		},
	},
	"get_similarweb_keyword_competitors": {
		Path: "/apis/v1/similarweb/search/keyword-competitors",
		Query: map[string][]string{
			"country":        {"country"},
			"domain":         {"domain"},
			"endMonth":       {"end_date"},
			"limit":          {"limit"},
			"mainDomainOnly": {"main_domain_only"},
			"offset":         {"offset"},
			"startMonth":     {"start_date"},
			"trafficSource":  {"traffic_source"},
			"webSource":      {"web_source"},
		},
	},
	"get_similarweb_landing_pages": {
		Path: "/apis/v1/similarweb/search/landing-pages",
		Query: map[string][]string{
			"country":        {"country"},
			"domain":         {"domain"},
			"endMonth":       {"end_date"},
			"limit":          {"limit"},
			"mainDomainOnly": {"main_domain_only"},
			"offset":         {"offset"},
			"startMonth":     {"start_date"},
			"trafficSource":  {"traffic_source"},
			"webSource":      {"web_source"},
		},
	},
	"get_similarweb_marketing_channels": {
		Path: "/apis/v1/similarweb/website/marketing-channel-sources-legacy",
		Query: map[string][]string{
			"country":        {"country"},
			"domain":         {"domain"},
			"endMonth":       {"end_date"},
			"mainDomainOnly": {"main_domain_only"},
			"startMonth":     {"start_date"},
			"webSource":      {"web_source"},
		},
	},
	"get_similarweb_popular_pages": {
		Path: "/apis/v1/similarweb/website/popular-pages",
		Query: map[string][]string{
			"country":        {"country"},
			"domain":         {"domain"},
			"endMonth":       {"end_date"},
			"limit":          {"limit"},
			"mainDomainOnly": {"main_domain_only"},
			"offset":         {"offset"},
			"startMonth":     {"start_date"},
			"trafficSource":  {"traffic_source"},
			"webSource":      {"web_source"},
		},
	},
	"get_similarweb_ppc_spend": {
		Path: "/apis/v1/similarweb/website/ppc-spend",
		Query: map[string][]string{
			"country":        {"country"},
			"domain":         {"domain"},
			"endMonth":       {"end_date"},
			"mainDomainOnly": {"main_domain_only"},
			"startMonth":     {"start_date"},
			"webSource":      {"web_source"},
		},
	},
	"get_similarweb_ranking": {
		Path: "/apis/v1/similarweb/website/ranking",
		Query: map[string][]string{
			"country":        {"country"},
			"domain":         {"domain"},
			"endMonth":       {"end_date"},
			"mainDomainOnly": {"main_domain_only"},
			"startMonth":     {"start_date"},
			"webSource":      {"web_source"},
		},
	},
	"get_similarweb_referrals": {
		Path: "/apis/v1/similarweb/website/referrals",
		Query: map[string][]string{
			"country":        {"country"},
			"domain":         {"domain"},
			"endMonth":       {"end_date"},
			"limit":          {"limit"},
			"mainDomainOnly": {"main_domain_only"},
			"offset":         {"offset"},
			"startMonth":     {"start_date"},
			"trafficSource":  {"traffic_source"},
			"webSource":      {"web_source"},
		},
	},
	"get_similarweb_serp_players_aggregated": {
		Path: "/apis/v1/similarweb/search/serp-players-aggregated",
		Query: map[string][]string{
			"country":    {"country"},
			"endMonth":   {"end_date"},
			"keyword":    {"keyword"},
			"limit":      {"limit"},
			"offset":     {"offset"},
			"startMonth": {"start_date"},
		},
	},
	"get_similarweb_serp_players_timeseries": {
		Path: "/apis/v1/similarweb/search/serp-players-timeseries",
		Query: map[string][]string{
			"country":    {"country"},
			"endMonth":   {"end_date"},
			"keyword":    {"keyword"},
			"limit":      {"limit"},
			"offset":     {"offset"},
			"startMonth": {"start_date"},
		},
	},
	"get_similarweb_similar_sites": {
		Path: "/apis/v1/similarweb/website/similar-sites",
		Query: map[string][]string{
			"country":        {"country"},
			"domain":         {"domain"},
			"endMonth":       {"end_date"},
			"limit":          {"limit"},
			"mainDomainOnly": {"main_domain_only"},
			"offset":         {"offset"},
			"startMonth":     {"start_date"},
			"trafficSource":  {"traffic_source"},
			"webSource":      {"web_source"},
		},
	},
	"get_similarweb_subdomains": {
		Path: "/apis/v1/similarweb/website/subdomains",
		Query: map[string][]string{
			"country":        {"country"},
			"domain":         {"domain"},
			"endMonth":       {"end_date"},
			"limit":          {"limit"},
			"mainDomainOnly": {"main_domain_only"},
			"offset":         {"offset"},
			"startMonth":     {"start_date"},
			"trafficSource":  {"traffic_source"},
			"webSource":      {"web_source"},
		},
	},
	"get_similarweb_technologies": {
		Path: "/apis/v1/similarweb/website/technologies",
		Query: map[string][]string{
			"country":        {"country"},
			"domain":         {"domain"},
			"limit":          {"limit"},
			"mainDomainOnly": {"main_domain_only"},
			"month":          {"start_date", "end_date"},
		},
		FixedQuery: map[string]string{
			"granularity": "monthly",
		},
	},
	"get_similarweb_top_geographies": {
		Path: "/apis/v1/similarweb/website-top-geographies",
		Query: map[string][]string{
			"domain": {"domain"},
		},
	},
	"get_similarweb_top_sites": {
		Path: "/apis/v1/similarweb/website/top-sites-ranking",
		Query: map[string][]string{
			"category": {"category"},
			"country":  {"country"},
			"limit":    {"limit"},
			"offset":   {"offset"},
		},
	},
	"get_similarweb_traffic_engagement": {
		Path: "/apis/v1/similarweb/website/traffic-engagement",
		Query: map[string][]string{
			"country":        {"country"},
			"domain":         {"domain"},
			"endMonth":       {"end_date"},
			"mainDomainOnly": {"main_domain_only"},
			"metrics":        {"metrics"},
			"monthToDate":    {"mtd"},
			"startMonth":     {"start_date"},
			"webSource":      {"web_source"},
		},
	},
	"get_similarweb_traffic_snapshot": {
		Path: "/apis/v1/similarweb/website-traffic-snapshot",
		Query: map[string][]string{
			"country": {"country"},
			"domain":  {"domain"},
		},
	},
	"get_similarweb_traffic_trend": {
		Path: "/apis/v1/similarweb/website-traffic-trend",
		Query: map[string][]string{
			"country": {"country"},
			"domain":  {"domain"},
		},
	},
	"get_similarweb_website_keywords": {
		Path: "/apis/v1/similarweb/search/website-keywords",
		Query: map[string][]string{
			"country":        {"country"},
			"domain":         {"domain"},
			"endMonth":       {"end_date"},
			"limit":          {"limit"},
			"mainDomainOnly": {"main_domain_only"},
			"offset":         {"offset"},
			"startMonth":     {"start_date"},
			"trafficSource":  {"traffic_source"},
			"webSource":      {"web_source"},
		},
		FixedQuery: map[string]string{
			"granularity": "monthly",
		},
	},
	"get_stock_earnings": {
		Path: "/apis/v1/financial/earnings",
		Query: map[string][]string{
			"ticker": {"ticker"},
		},
	},
	"get_stock_price_snapshot": {
		Path: "/apis/v1/financial/prices/snapshot",
		Query: map[string][]string{
			"ticker": {"ticker"},
		},
	},
	"get_stock_prices": {
		Path: "/apis/v1/financial/prices",
		Query: map[string][]string{
			"endDate":   {"end_date"},
			"interval":  {"interval"},
			"startDate": {"start_date"},
			"ticker":    {"ticker"},
		},
	},
	"get_token_data": {
		Path: "/apis/v1/coingecko/coins/{platformId}/contract/{contractAddress}",
		PathParams: map[string]string{
			"contractAddress": "contractAddress",
			"platformId":      "platformId",
		},
	},
	"get_token_prices": {
		Path: "/apis/v1/coingecko/simple/token_price/{platformId}",
		Query: map[string][]string{
			"contractAddresses": {"contract_addresses"},
			"currencies":        {"vs_currencies"},
		},
		CommaSeparated: map[string]bool{"contractAddresses": true, "currencies": true},
		PathParams: map[string]string{
			"platformId": "platformId",
		},
	},
	"get_trending_crypto": {
		Path: "/apis/v1/coingecko/search/trending",
	},
	"get_twitter_mentions": {
		Path: "/apis/v1/twitter/user/mentions",
		Query: map[string][]string{
			"cursor":         {"cursor"},
			"sinceTimestamp": {"sinceTime"},
			"untilTimestamp": {"untilTime"},
			"username":       {"userName"},
		},
	},
	"get_twitter_post_replies": {
		Path: "/apis/v1/twitter/tweet/replies",
		Query: map[string][]string{
			"cursor": {"cursor"},
			"postId": {"tweetId"},
		},
	},
	"get_twitter_posts": {
		Path: "/apis/v1/twitter/tweets",
		Query: map[string][]string{
			"postIds": {"tweet_ids"},
		},
		CommaSeparated: map[string]bool{"postIds": true},
	},
	"get_twitter_thread": {
		Path: "/apis/v1/twitter/tweet/thread_context",
		Query: map[string][]string{
			"cursor": {"cursor"},
			"postId": {"tweetId"},
		},
	},
	"get_twitter_trends": {
		Path: "/apis/v1/twitter/trends",
		Query: map[string][]string{
			"count": {"count"},
			"woeid": {"woeid"},
		},
	},
	"get_twitter_user": {
		Path: "/apis/v1/twitter/user/info",
		Query: map[string][]string{
			"username": {"userName"},
		},
	},
	"get_twitter_user_recent_posts": {
		Path: "/apis/v1/twitter/user/last_tweets",
		Query: map[string][]string{
			"cursor":         {"cursor"},
			"includeReplies": {"includeReplies"},
			"userId":         {"userId"},
			"username":       {"userName"},
		},
	},
	"get_twitter_user_timeline": {
		Path: "/apis/v1/twitter/user/tweet_timeline",
		Query: map[string][]string{
			"cursor":            {"cursor"},
			"includeParentPost": {"includeParentTweet"},
			"includeReplies":    {"includeReplies"},
			"userId":            {"userId"},
		},
	},
	"get_twitter_users": {
		Path: "/apis/v1/twitter/user/batch_info_by_ids",
		Query: map[string][]string{
			"userIds": {"userIds"},
		},
		CommaSeparated: map[string]bool{"userIds": true},
	},
	"get_usage": {
		Path: "/v1/usage",
		Query: map[string][]string{
			"endTimestamp":   {"end_time"},
			"startTimestamp": {"start_time"},
		},
	},
	"list_company_filings": {
		Path: "/apis/v1/financial/filings",
		Query: map[string][]string{
			"cik":        {"cik"},
			"filingType": {"filing_type"},
			"limit":      {"limit"},
			"ticker":     {"ticker"},
		},
	},
	"list_crypto_categories": {
		Path: "/apis/v1/coingecko/coins/categories",
		Query: map[string][]string{
			"order": {"order"},
		},
	},
	"list_crypto_exchanges": {
		Path: "/apis/v1/coingecko/exchanges",
		Query: map[string][]string{
			"page":    {"page"},
			"perPage": {"per_page"},
		},
	},
	"list_crypto_markets": {
		Path: "/apis/v1/coingecko/coins/markets",
		Query: map[string][]string{
			"category":               {"category"},
			"coinIds":                {"ids"},
			"currency":               {"vs_currency"},
			"order":                  {"order"},
			"page":                   {"page"},
			"perPage":                {"per_page"},
			"priceChangePercentages": {"price_change_percentage"},
			"sparkline":              {"sparkline"},
		},
		CommaSeparated: map[string]bool{"coinIds": true, "priceChangePercentages": true},
	},
	"lookup_creator_email": {
		Path:   "/apis/v1/waveinflu/email-lookup",
		Method: http.MethodPost,
		Body: map[string]string{
			"profileUrl": "profile_url",
		},
	},
	"map_firecrawl": {
		Path:   "/apis/v1/firecrawl/map",
		Method: http.MethodPost,
		Body: map[string]string{
			"limit": "limit",
			"url":   "url",
		},
		Timeout: 180000 * time.Millisecond,
	},
	"query_dataforseo_chatgpt": {
		Path:   "/apis/v1/dataforseo/ai_optimization/chat_gpt/llm_responses/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"forceWebSearch":       "forceWebSearch",
			"maxOutputTokens":      "maxOutputTokens",
			"messageChain":         "messageChain",
			"model":                "modelName",
			"prompt":               "userPrompt",
			"systemMessage":        "systemMessage",
			"tag":                  "tag",
			"temperature":          "temperature",
			"topP":                 "topP",
			"useReasoning":         "useReasoning",
			"webSearch":            "webSearch",
			"webSearchCity":        "webSearchCity",
			"webSearchCountryCode": "webSearchCountryIsoCode",
		},
		BodyArray:     true,
		SnakeCaseBody: true,
	},
	"query_dataforseo_claude": {
		Path:   "/apis/v1/dataforseo/ai_optimization/claude/llm_responses/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"forceWebSearch":       "forceWebSearch",
			"maxOutputTokens":      "maxOutputTokens",
			"messageChain":         "messageChain",
			"model":                "modelName",
			"prompt":               "userPrompt",
			"systemMessage":        "systemMessage",
			"tag":                  "tag",
			"temperature":          "temperature",
			"topP":                 "topP",
			"useReasoning":         "useReasoning",
			"webSearch":            "webSearch",
			"webSearchCity":        "webSearchCity",
			"webSearchCountryCode": "webSearchCountryIsoCode",
		},
		BodyArray:     true,
		SnakeCaseBody: true,
	},
	"query_dataforseo_gemini": {
		Path:   "/apis/v1/dataforseo/ai_optimization/gemini/llm_responses/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"forceWebSearch":       "forceWebSearch",
			"maxOutputTokens":      "maxOutputTokens",
			"messageChain":         "messageChain",
			"model":                "modelName",
			"prompt":               "userPrompt",
			"systemMessage":        "systemMessage",
			"tag":                  "tag",
			"temperature":          "temperature",
			"topP":                 "topP",
			"useReasoning":         "useReasoning",
			"webSearch":            "webSearch",
			"webSearchCity":        "webSearchCity",
			"webSearchCountryCode": "webSearchCountryIsoCode",
		},
		BodyArray:     true,
		SnakeCaseBody: true,
	},
	"query_dataforseo_perplexity": {
		Path:   "/apis/v1/dataforseo/ai_optimization/perplexity/llm_responses/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"forceWebSearch":       "forceWebSearch",
			"maxOutputTokens":      "maxOutputTokens",
			"messageChain":         "messageChain",
			"model":                "modelName",
			"prompt":               "userPrompt",
			"systemMessage":        "systemMessage",
			"tag":                  "tag",
			"temperature":          "temperature",
			"topP":                 "topP",
			"useReasoning":         "useReasoning",
			"webSearch":            "webSearch",
			"webSearchCity":        "webSearchCity",
			"webSearchCountryCode": "webSearchCountryIsoCode",
		},
		BodyArray:     true,
		SnakeCaseBody: true,
	},
	"scrape_firecrawl": {
		Path:   "/apis/v1/firecrawl/scrape",
		Method: http.MethodPost,
		Body: map[string]string{
			"url": "url",
		},
		BodyDefaults: map[string]any{
			"formats": []any{
				"markdown",
			},
			"onlyCleanContent": false,
			"proxy":            "basic",
		},
		Timeout: 180000 * time.Millisecond,
	},
	"search_akta_companies": {
		Path: "/apis/v1/akta/company/search",
		Query: map[string][]string{
			"query": {"query"},
		},
	},
	"search_akta_company_list": {
		Path:   "/apis/v1/akta/list/generate/companies",
		Method: http.MethodPost,
		Body: map[string]string{
			"filters":   "filters",
			"limit":     "limit",
			"offset":    "offset",
			"query":     "query",
			"sections":  "sections",
			"sortBy":    "sort_by",
			"sortOrder": "sort_order",
		},
	},
	"search_akta_industries": {
		Path: "/apis/v1/akta/industry/search",
		Query: map[string][]string{
			"level": {"level"},
			"query": {"query"},
		},
	},
	"search_apollo_company_news": {
		Path:   "/apis/v1/apollo/news_articles/search",
		Method: http.MethodPost,
		Query: map[string][]string{
			"categories":      {"categories[]"},
			"organizationIds": {"organization_ids[]"},
			"page":            {"page"},
			"perPage":         {"per_page"},
			"publishedFrom":   {"published_at[min]"},
			"publishedTo":     {"published_at[max]"},
		},
	},
	"search_apollo_organizations": {
		Path:   "/apis/v1/apollo/mixed_companies/search",
		Method: http.MethodPost,
		Query: map[string][]string{
			"domains":           {"q_organization_domains_list[]"},
			"employeeRanges":    {"organization_num_employees_ranges[]"},
			"excludedLocations": {"organization_not_locations[]"},
			"locations":         {"organization_locations[]"},
			"name":              {"q_organization_name"},
			"organizationIds":   {"organization_ids[]"},
			"page":              {"page"},
			"perPage":           {"per_page"},
		},
	},
	"search_apollo_people": {
		Path:   "/apis/v1/apollo/mixed_people/api_search",
		Method: http.MethodPost,
		Query: map[string][]string{
			"employeeRanges":        {"organization_num_employees_ranges[]"},
			"includeSimilarTitles":  {"include_similar_titles"},
			"keywords":              {"q_keywords"},
			"organizationDomains":   {"q_organization_domains_list[]"},
			"organizationIds":       {"organization_ids[]"},
			"organizationLocations": {"organization_locations[]"},
			"page":                  {"page"},
			"perPage":               {"per_page"},
			"personLocations":       {"person_locations[]"},
			"seniorities":           {"person_seniorities[]"},
			"titles":                {"person_titles[]"},
		},
	},
	"search_creators": {
		Path:   "/apis/v1/waveinflu/ai-search",
		Method: http.MethodPost,
		Body: map[string]string{
			"filters":  "filters",
			"limit":    "limit",
			"platform": "platform",
			"query":    "query",
		},
	},
	"search_dataforseo_llm_mentions": {
		Path:   "/apis/v1/dataforseo/ai_optimization/llm_mentions/search/live",
		Method: http.MethodPost,
		Body: map[string]string{
			"languageCode": "languageCode",
			"languageName": "languageName",
			"limit":        "limit",
			"linksScope":   "linksScope",
			"locationCode": "locationCode",
			"locationName": "locationName",
			"platform":     "platform",
			"tag":          "tag",
			"targets":      "target",
		},
		BodyArray:     true,
		SnakeCaseBody: true,
	},
	"search_exa": {
		Path:   "/apis/v1/exa/search",
		Method: http.MethodPost,
		Body: map[string]string{
			"category":           "category",
			"contents":           "contents",
			"endPublishedDate":   "endPublishedDate",
			"excludeDomains":     "excludeDomains",
			"includeDomains":     "includeDomains",
			"numResults":         "numResults",
			"outputSchema":       "outputSchema",
			"query":              "query",
			"startPublishedDate": "startPublishedDate",
			"stream":             "stream",
			"systemPrompt":       "systemPrompt",
			"type":               "type",
		},
		Timeout: 180000 * time.Millisecond,
	},
	"search_firecrawl": {
		Path:   "/apis/v1/firecrawl/search",
		Method: http.MethodPost,
		Body: map[string]string{
			"limit": "limit",
			"query": "query",
		},
		BodyDefaults: map[string]any{
			"enterprise": false,
			"sources": []any{
				"web",
			},
		},
	},
	"search_foreplay_ads": {
		Path: "/apis/v1/foreplay/discovery/ads",
		Query: map[string][]string{
			"cursor":                  {"cursor"},
			"displayFormats":          {"display_format"},
			"endDate":                 {"end_date"},
			"languages":               {"languages"},
			"limit":                   {"limit"},
			"live":                    {"live"},
			"marketTarget":            {"market_target"},
			"maxRunningDays":          {"running_duration_max_days"},
			"maxVideoDurationSeconds": {"video_duration_max"},
			"minRunningDays":          {"running_duration_min_days"},
			"minVideoDurationSeconds": {"video_duration_min"},
			"niches":                  {"niches"},
			"order":                   {"order"},
			"publisherPlatforms":      {"publisher_platform"},
			"query":                   {"query"},
			"startDate":               {"start_date"},
		},
	},
	"search_twitter_posts": {
		Path: "/apis/v1/twitter/tweet/advanced_search",
		Query: map[string][]string{
			"cursor":     {"cursor"},
			"query":      {"query"},
			"resultType": {"queryType"},
		},
	},
	"submit_firecrawl_batch_scrape": {
		Path:   "/apis/v1/firecrawl/batch-scrape",
		Method: http.MethodPost,
		Body: map[string]string{
			"excludeTags":     "excludeTags",
			"includeTags":     "includeTags",
			"maxAge":          "maxAge",
			"maxConcurrency":  "maxConcurrency",
			"minAge":          "minAge",
			"onlyMainContent": "onlyMainContent",
			"timeout":         "timeout",
			"urls":            "urls",
		},
		AsyncJob: "submit",
	},
	"submit_firecrawl_crawl": {
		Path:   "/apis/v1/firecrawl/crawl",
		Method: http.MethodPost,
		Body: map[string]string{
			"allowExternalLinks":    "allowExternalLinks",
			"allowSubdomains":       "allowSubdomains",
			"crawlEntireDomain":     "crawlEntireDomain",
			"delay":                 "delay",
			"excludePaths":          "excludePaths",
			"ignoreQueryParameters": "ignoreQueryParameters",
			"includePaths":          "includePaths",
			"limit":                 "limit",
			"maxConcurrency":        "maxConcurrency",
			"maxDiscoveryDepth":     "maxDiscoveryDepth",
			"scrapeOptions":         "scrapeOptions",
			"sitemap":               "sitemap",
			"url":                   "url",
		},
		AsyncJob: "submit",
	},
}

var aisaAnyOfInputs = map[string][][]string{
	"enrich_apollo_person":           {{"firstName"}, {"lastName"}, {"name"}, {"email"}, {"hashedEmail"}, {"organizationName"}, {"domain"}, {"personId"}, {"linkedinUrl"}},
	"get_balance_sheets":             {{"ticker"}, {"cik"}},
	"get_cash_flow_statements":       {{"ticker"}, {"cik"}},
	"get_company_facts":              {{"ticker"}, {"cik"}},
	"get_financial_metrics":          {{"ticker"}, {"cik"}},
	"get_financial_metrics_snapshot": {{"ticker"}, {"cik"}},
	"get_income_statements":          {{"ticker"}, {"cik"}},
	"get_twitter_user_recent_posts":  {{"userId"}, {"username"}},
}

var aisaRequiredInputs = map[string][]string{
	"answer_exa":                                               {"query"},
	"cancel_firecrawl_batch_scrape":                            {"taskId"},
	"cancel_firecrawl_crawl":                                   {"taskId"},
	"compare_semrush_domains":                                  {"comparison", "database"},
	"crawl_tavily":                                             {"url", "limit"},
	"enrich_apollo_organization":                               {"domain"},
	"enrich_apollo_organizations":                              {"domains"},
	"enrich_apollo_people":                                     {"people"},
	"extract_tavily":                                           {"urls"},
	"find_foreplay_brands":                                     {"domain"},
	"find_similar_creators":                                    {"platform", "targetAccount"},
	"get_ahrefs_domain_rating":                                 {"target", "date"},
	"get_ahrefs_site_metrics":                                  {"target", "date"},
	"get_analyst_estimates":                                    {"ticker"},
	"get_apollo_job_postings":                                  {"organizationId"},
	"get_apollo_organization":                                  {"organizationId"},
	"get_balance_sheets":                                       {"period"},
	"get_cash_flow_statements":                                 {"period"},
	"get_crypto_coin":                                          {"coinId"},
	"get_crypto_market_chart":                                  {"coinId", "currency", "fromTimestamp", "toTimestamp"},
	"get_crypto_ohlc":                                          {"coinId", "currency", "days"},
	"get_crypto_prices":                                        {"coinIds", "currencies"},
	"get_dataforseo_ai_gemini_search":                          {"keyword"},
	"get_dataforseo_ai_keyword_volume":                         {"keywords"},
	"get_dataforseo_ai_mentions_top_brands":                    {"target"},
	"get_dataforseo_ai_mentions_top_pages":                     {"target"},
	"get_dataforseo_amazon_asin":                               {"asin"},
	"get_dataforseo_amazon_sellers":                            {"asin"},
	"get_dataforseo_backlinks_bulk_spam_score":                 {"targets"},
	"get_dataforseo_backlinks_domain_pages_summary":            {"target"},
	"get_dataforseo_backlinks_page_intersection":               {"targets"},
	"get_dataforseo_backlinks_referring_domains":               {"target"},
	"get_dataforseo_content_category_trends":                   {"categoryCode", "dateFrom"},
	"get_dataforseo_content_phrase_trends":                     {"dateFrom", "keyword"},
	"get_dataforseo_content_sentiment":                         {"keyword"},
	"get_dataforseo_google_business_info":                      {"keyword"},
	"get_dataforseo_google_business_questions":                 {"keyword"},
	"get_dataforseo_keyword_trends":                            {"keywords"},
	"get_dataforseo_keywords_bing_keywords_for_site":           {"target"},
	"get_dataforseo_labs_amazon_bulk_search_volume":            {"keywords"},
	"get_dataforseo_labs_amazon_product_competitors":           {"asin"},
	"get_dataforseo_labs_amazon_product_keyword_intersections": {"asins"},
	"get_dataforseo_labs_amazon_product_rank_overview":         {"asins"},
	"get_dataforseo_labs_amazon_ranked_keywords":               {"asin"},
	"get_dataforseo_labs_amazon_related_keywords":              {"keyword"},
	"get_dataforseo_labs_app_store_app_competitors":            {"appId"},
	"get_dataforseo_labs_app_store_bulk_app_metrics":           {"appIds"},
	"get_dataforseo_labs_app_store_keywords_for_app":           {"appId"},
	"get_dataforseo_labs_bulk_keyword_difficulty":              {"keywords"},
	"get_dataforseo_labs_competitors_domain":                   {"target"},
	"get_dataforseo_labs_domain_metrics_by_categories":         {"categoryCodes", "firstDate", "secondDate"},
	"get_dataforseo_labs_google_play_app_competitors":          {"appId"},
	"get_dataforseo_labs_google_play_app_intersection":         {"appIds"},
	"get_dataforseo_labs_keyword_ideas":                        {"keywords"},
	"get_dataforseo_labs_keyword_overview":                     {"keywords"},
	"get_dataforseo_labs_keywords_for_categories":              {"categoryCodes"},
	"get_dataforseo_llm_mention_metrics":                       {"targets"},
	"get_dataforseo_llm_mention_top_domains":                   {"targets"},
	"get_dataforseo_onpage_content_parsing":                    {"url"},
	"get_dataforseo_onpage_lighthouse":                         {"url"},
	"get_dataforseo_reference_data":                            {"resource"},
	"get_dataforseo_serp_google_ai_mode":                       {"keyword"},
	"get_dataforseo_serp_google_finance_quote":                 {"keyword"},
	"get_dataforseo_serp_google_local_finder":                  {"keyword"},
	"get_dataforseo_serp_youtube_comments":                     {"videoId"},
	"get_dataforseo_serp_youtube_organic":                      {"keyword"},
	"get_dataforseo_serp_youtube_subtitles":                    {"videoId"},
	"get_dataforseo_serp_youtube_video_info":                   {"videoId"},
	"get_exa_contents":                                         {"urls"},
	"get_filing_items":                                         {"ticker", "filingType", "year"},
	"get_financial_metrics":                                    {"period"},
	"get_firecrawl_batch_scrape":                               {"taskId"},
	"get_firecrawl_crawl":                                      {"taskId"},
	"get_foreplay_brand_ads":                                   {"brandIds"},
	"get_foreplay_brand_analytics":                             {"adLibraryId"},
	"get_income_statements":                                    {"period"},
	"get_insider_trades":                                       {"ticker"},
	"get_polymarket_activity":                                  {"user"},
	"get_semrush_backlink_anchors":                             {"target", "targetType"},
	"get_semrush_backlink_competitors":                         {"target", "targetType"},
	"get_semrush_backlinks":                                    {"target", "targetType"},
	"get_semrush_backlinks_overview":                           {"target"},
	"get_semrush_broad_match_keywords":                         {"phrase", "database"},
	"get_semrush_domain_organic_keywords":                      {"domain", "database"},
	"get_semrush_domain_overview":                              {"domain"},
	"get_semrush_domain_rank_history":                          {"domain", "database"},
	"get_semrush_indexed_pages":                                {"target", "targetType"},
	"get_semrush_keyword_difficulty":                           {"phrases", "database"},
	"get_semrush_keyword_overview":                             {"phrase"},
	"get_semrush_organic_competitors":                          {"domain", "database"},
	"get_semrush_organic_results":                              {"phrase"},
	"get_semrush_question_keywords":                            {"phrase", "database"},
	"get_semrush_referring_domains":                            {"target", "targetType"},
	"get_semrush_url_organic_keywords":                         {"url", "database"},
	"get_similarweb_ad_networks":                               {"domain", "startMonth", "endMonth", "limit"},
	"get_similarweb_audience_interests":                        {"domain", "startMonth", "endMonth", "limit"},
	"get_similarweb_audience_overlap":                          {"domains", "startMonth", "endMonth"},
	"get_similarweb_deduplicated_audience":                     {"domain", "startMonth", "endMonth"},
	"get_similarweb_demographics":                              {"domain", "month"},
	"get_similarweb_keyword_competitors":                       {"domain", "startMonth", "endMonth", "limit"},
	"get_similarweb_landing_pages":                             {"domain", "startMonth", "endMonth", "limit"},
	"get_similarweb_marketing_channels":                        {"domain", "startMonth", "endMonth"},
	"get_similarweb_popular_pages":                             {"domain", "startMonth", "endMonth", "limit"},
	"get_similarweb_ppc_spend":                                 {"domain", "startMonth", "endMonth"},
	"get_similarweb_ranking":                                   {"domain", "startMonth", "endMonth"},
	"get_similarweb_referrals":                                 {"domain", "startMonth", "endMonth", "limit"},
	"get_similarweb_serp_players_aggregated":                   {"keyword", "startMonth", "endMonth", "limit"},
	"get_similarweb_serp_players_timeseries":                   {"keyword", "startMonth", "endMonth", "limit"},
	"get_similarweb_similar_sites":                             {"domain", "startMonth", "endMonth", "limit"},
	"get_similarweb_subdomains":                                {"domain", "startMonth", "endMonth", "limit"},
	"get_similarweb_technologies":                              {"domain", "month", "limit"},
	"get_similarweb_top_geographies":                           {"domain"},
	"get_similarweb_top_sites":                                 {"category", "limit"},
	"get_similarweb_traffic_engagement":                        {"domain", "startMonth", "endMonth", "metrics"},
	"get_similarweb_traffic_snapshot":                          {"domain"},
	"get_similarweb_traffic_trend":                             {"domain"},
	"get_similarweb_website_keywords":                          {"domain", "startMonth", "endMonth", "limit"},
	"get_stock_earnings":                                       {"ticker"},
	"get_stock_price_snapshot":                                 {"ticker"},
	"get_stock_prices":                                         {"ticker", "interval", "startDate", "endDate"},
	"get_token_data":                                           {"platformId", "contractAddress"},
	"get_token_prices":                                         {"platformId", "contractAddresses", "currencies"},
	"get_twitter_mentions":                                     {"username"},
	"get_twitter_post_replies":                                 {"postId"},
	"get_twitter_posts":                                        {"postIds"},
	"get_twitter_thread":                                       {"postId"},
	"get_twitter_trends":                                       {"woeid"},
	"get_twitter_user":                                         {"username"},
	"get_twitter_user_timeline":                                {"userId"},
	"get_twitter_users":                                        {"userIds"},
	"get_usage":                                                {"startTimestamp"},
	"list_crypto_markets":                                      {"currency"},
	"lookup_creator_email":                                     {"profileUrl"},
	"map_firecrawl":                                            {"url", "limit"},
	"query_dataforseo_chatgpt":                                 {"prompt", "model"},
	"query_dataforseo_claude":                                  {"prompt", "model"},
	"query_dataforseo_gemini":                                  {"prompt", "model"},
	"query_dataforseo_perplexity":                              {"prompt", "model"},
	"scrape_firecrawl":                                         {"url"},
	"search_apollo_company_news":                               {"organizationIds"},
	"search_creators":                                          {"platform", "query"},
	"search_dataforseo_llm_mentions":                           {"targets"},
	"search_exa":                                               {"query"},
	"search_firecrawl":                                         {"query"},
	"search_twitter_posts":                                     {"query", "resultType"},
	"submit_firecrawl_batch_scrape":                            {"urls"},
	"submit_firecrawl_crawl":                                   {"url", "limit"},
}

var aisaDataForSeoReferencePaths = map[string]string{
	"chatgptModels":                    "ai_optimization/chat_gpt/llm_responses/models",
	"geminiModels":                     "ai_optimization/gemini/llm_responses/models",
	"perplexityModels":                 "ai_optimization/perplexity/llm_responses/models",
	"mentionFilters":                   "ai_optimization/llm_mentions/available_filters",
	"mentionLocationsAndLanguages":     "ai_optimization/llm_mentions/locations_and_languages",
	"aiKeywordLocationsAndLanguages":   "ai_optimization/ai_keyword_data/locations_and_languages",
	"amazonLocations":                  "merchant/amazon/locations",
	"googlePlayCategories":             "app_data/google/categories",
	"googlePlayListingCategories":      "app_data/google/app_listings/categories",
	"appStoreListingCategories":        "app_data/apple/app_listings/categories",
	"googleShoppingLocations":          "merchant/google/locations",
	"clickstreamLocationsAndLanguages": "keywords_data/clickstream_data/locations_and_languages",
	"whoisFilters":                     "domain_analytics/whois/available_filters",
	"labsFilters":                      "dataforseo_labs/available_filters",
	"contentCategories":                "content_analysis/categories",
	"contentFilters":                   "content_analysis/available_filters",
	"baiduLocations":                   "serp/baidu/locations",
	"bingLocations":                    "serp/bing/locations",
	"googleLocations":                  "serp/google/locations",
	"seznamLocations":                  "serp/seznam/locations",
	"youtubeLocations":                 "serp/youtube/locations",
}

// aisaExecutor implements AIsa's data, finance, social and research actions.
type aisaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAisaExecutor() *aisaExecutor {
	return &aisaExecutor{client: http.DefaultClient}
}

func (e *aisaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	name, ok := strings.CutPrefix(req.ActionID, "aisa.")
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	route, ok := aisaActionRoutes[name]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "AIsa", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	if err := aisaValidateInput(name, req.Input); err != nil {
		return nil, err
	}
	input, err := aisaNormalizeInput(name, req.Input)
	if err != nil {
		return nil, err
	}

	path := route.Path
	if name == "get_dataforseo_reference_data" {
		resource, err := providers.ProviderInputString(input, "resource")
		if err != nil {
			return nil, err
		}
		referencePath, ok := aisaDataForSeoReferencePaths[resource]
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "resource is not a supported DataForSEO reference.")
		}
		path += "/" + referencePath
	}
	path, err = aisaBuildPath(path, input, route.PathParams)
	if err != nil {
		return nil, err
	}
	body, err := aisaBuildBody(input, route)
	if err != nil {
		return nil, err
	}

	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if route.Response != nil {
		headers["accept"] = "text/plain, application/json;q=0.9"
	} else {
		headers["accept"] = "application/json"
	}
	if route.AsyncJob == "submit" {
		headers["Idempotency-Key"] = providers.RandomUUID()
		if maxPrice, ok := input["maxPriceUsd"].(string); ok && maxPrice != "" {
			headers["X-AISA-Max-Price-USD"] = maxPrice
		}
	}

	target := e.base() + path
	if encoded := aisaBuildQuery(input, route).Encode(); encoded != "" {
		target += "?" + encoded
	}
	call := providers.ProviderCall{Method: route.method(), URL: target, Headers: headers, Timeout: route.Timeout}
	if body != nil {
		call.Body = body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := aisaPayload(raw, status, route.Response)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, aisaError(status, payload, secret)
	}
	if route.AsyncJob == "" {
		return payload, nil
	}

	return aisaAsyncResult(payload, providers.ProviderOptionalString(input, "taskId"), route.AsyncJob)
}

func (e *aisaExecutor) base() string {
	if e.baseURL != "" {
		return strings.TrimRight(e.baseURL, "/")
	}
	return aisaAPIOrigin
}

// QueryIdentity validates an API key against the balance endpoint, matching the
// reference credential validator.
func (e *aisaExecutor) QueryIdentity(ctx context.Context, credential string) (string, error) {
	_, secret, err := providers.ResolveAPIKeySecret(credential, "AIsa", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return "", err
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     e.base() + "/v1/credits/balance",
		Headers: map[string]string{"authorization": "Bearer " + secret, "accept": "application/json"},
	})
	if err != nil {
		return "", providers.ProviderRedactError(err, secret)
	}
	payload, err := aisaPayload(raw, status, nil)
	if err != nil {
		return "", err
	}
	if status < 200 || status >= 300 {
		mapped := aisaError(status, payload, secret)
		var runtimeError *contract.RuntimeError
		if ok := asRuntimeError(mapped, &runtimeError); ok &&
			(runtimeError.Status == http.StatusBadRequest || runtimeError.Status == http.StatusUnauthorized ||
				runtimeError.Status == http.StatusForbidden || runtimeError.Status == http.StatusConflict) {
			return "", contract.Errorf(contract.ErrCredentialInvalid, "%s", runtimeError.Message)
		}
		return "", mapped
	}
	if _, ok := payload.(map[string]any); !ok {
		return "", contract.Errorf(contract.ErrProviderRequest, "AIsa balance response must be an object")
	}

	return "api_key", nil
}

func asRuntimeError(err error, target **contract.RuntimeError) bool {
	runtimeError, ok := err.(*contract.RuntimeError)
	if ok {
		*target = runtimeError
	}
	return ok
}

func aisaValidateInput(name string, input map[string]any) error {
	for _, field := range aisaRequiredInputs[name] {
		if value, ok := input[field]; !ok || value == nil {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
		}
	}
	if alternatives := aisaAnyOfInputs[name]; len(alternatives) > 0 && !aisaAnyAlternative(input, alternatives) {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", strings.Join(alternatives[0], " or "))
	}
	if stream, ok := input["stream"].(bool); ok && stream {
		return contract.Errorf(contract.ErrInvalidInput, "stream must be false.")
	}
	switch name {
	case "search_akta_company_list":
		_, hasQuery := input["query"]
		_, hasFilters := input["filters"]
		if hasQuery && hasFilters {
			return contract.Errorf(contract.ErrInvalidInput, "query and filters cannot be combined.")
		}
	}

	return nil
}

func aisaAnyAlternative(input map[string]any, alternatives [][]string) bool {
	for _, fields := range alternatives {
		all := true
		for _, field := range fields {
			if value, ok := input[field]; !ok || value == nil {
				all = false
				break
			}
		}
		if all {
			return true
		}
	}

	return false
}

func aisaBuildPath(path string, input map[string]any, pathParams map[string]string) (string, error) {
	for placeholder, inputName := range pathParams {
		value, err := providers.ProviderInputString(input, inputName)
		if err != nil {
			return "", err
		}
		if value == "." || value == ".." {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s is not a valid path segment.", inputName)
		}
		path = strings.Replace(path, "{"+placeholder+"}", providers.JSEncode(value), 1)
	}

	return path, nil
}

func aisaBuildQuery(input map[string]any, route aisaRoute) url.Values {
	query := url.Values{}
	for name, value := range route.FixedQuery {
		query.Set(name, value)
	}
	for inputName, queryNames := range route.Query {
		value, ok := input[inputName]
		if !ok || value == nil {
			continue
		}
		if expected, ok := route.OmitQueryDefaults[inputName]; ok && aisaScalarString(value) == aisaScalarString(expected) {
			continue
		}
		if items, isSlice := aisaSlice(value); isSlice {
			if separator, ok := route.Joined[inputName]; ok {
				joined := aisaJoinItems(items, separator)
				for _, name := range queryNames {
					query.Set(name, joined)
				}
				continue
			}
			if route.CommaSeparated[inputName] {
				joined := aisaJoinItems(items, ",")
				for _, name := range queryNames {
					query.Set(name, joined)
				}
				continue
			}
			for _, item := range items {
				for _, name := range queryNames {
					query.Add(name, aisaScalarString(item))
				}
			}
			continue
		}
		for _, name := range queryNames {
			query.Set(name, aisaScalarString(value))
		}
	}

	return query
}

func aisaJoinItems(items []any, separator string) string {
	joined := make([]string, len(items))
	for i, item := range items {
		joined[i] = aisaScalarString(item)
	}

	return strings.Join(joined, separator)
}

func aisaBuildBody(input map[string]any, route aisaRoute) (any, error) {
	if route.Body == nil {
		return nil, nil
	}
	body := make(map[string]any, len(route.BodyDefaults)+len(route.Body))
	for name, value := range route.BodyDefaults {
		body[name] = value
	}
	for inputName, bodyName := range route.Body {
		if value, ok := input[inputName]; ok {
			body[bodyName] = value
		}
	}
	var normalized any = body
	if route.SnakeCaseBody {
		normalized = aisaToSnakeCaseJSON(body, route.BodyKeyAliases)
	}
	if route.BodyArray {
		return []any{normalized}, nil
	}

	return normalized, nil
}

func aisaToSnakeCaseJSON(value any, aliases map[string]string) any {
	switch typed := value.(type) {
	case []any:
		output := make([]any, len(typed))
		for i, item := range typed {
			output[i] = aisaToSnakeCaseJSON(item, aliases)
		}
		return output
	case map[string]any:
		output := make(map[string]any, len(typed))
		for key, child := range typed {
			name := aliases[key]
			if name == "" {
				name = aisaCamelToSnake(key)
			}
			output[name] = aisaToSnakeCaseJSON(child, aliases)
		}
		return output
	default:
		return value
	}
}

func aisaCamelToSnake(value string) string {
	var output strings.Builder
	output.Grow(len(value) + 4)
	for i := range len(value) {
		character := value[i]
		if character >= 'A' && character <= 'Z' {
			output.WriteByte('_')
			output.WriteByte(character + ('a' - 'A'))
			continue
		}
		output.WriteByte(character)
	}

	return output.String()
}

func aisaNormalizeInput(name string, input map[string]any) (map[string]any, error) {
	normalized := make(map[string]any, len(input))
	for key, value := range input {
		normalized[key] = value
	}
	if !strings.Contains(name, "firecrawl") {
		return normalized, nil
	}
	submission := strings.HasPrefix(name, "submit_")
	validateURL := func(value any) (string, error) {
		text := strings.TrimSpace(aisaScalarString(value))
		parsed, err := url.Parse(text)
		if err != nil || !strings.EqualFold(parsed.Scheme, "https") || parsed.Hostname() == "" ||
			((submission || name == "scrape_firecrawl") && strings.HasSuffix(strings.ToLower(parsed.Path), ".pdf")) ||
			(submission && (parsed.User != nil || parsed.Fragment != "")) {
			return "", contract.Errorf(contract.ErrInvalidInput, "Firecrawl requires an HTTPS URL without credentials, fragment or PDF suffix")
		}
		return text, nil
	}
	if value, ok := input["url"]; ok {
		validated, err := validateURL(value)
		if err != nil {
			return nil, err
		}
		normalized["url"] = validated
	}
	if !submission {
		return aisaNormalizeSelectors(normalized)
	}
	if raw, ok := input["urls"]; ok {
		items, isSlice := aisaSlice(raw)
		if !isSlice {
			return nil, contract.Errorf(contract.ErrInvalidInput, "urls must be an array.")
		}
		urls := make([]any, 0, len(items))
		seen := make(map[string]bool, len(items))
		for _, item := range items {
			validated, err := validateURL(item)
			if err != nil {
				return nil, err
			}
			unique := strings.TrimRight(validated, "/")
			if seen[unique] {
				return nil, contract.Errorf(contract.ErrInvalidInput, "URLs must be unique after trimming whitespace and trailing slashes")
			}
			seen[unique] = true
			urls = append(urls, validated)
		}
		normalized["urls"] = urls
	}
	if value, ok := input["maxPriceUsd"]; ok {
		amount := strings.TrimSpace(aisaScalarString(value))
		number, err := strconv.ParseFloat(amount, 64)
		if amount == "" || err != nil || math.IsNaN(number) || math.IsInf(number, 0) || number < 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Expected a non-negative USD amount")
		}
		normalized["maxPriceUsd"] = amount
	}
	if options, ok := input["scrapeOptions"].(map[string]any); ok {
		normalizedOptions, err := aisaNormalizeSelectors(options)
		if err != nil {
			return nil, err
		}
		normalized["scrapeOptions"] = normalizedOptions
	}

	return aisaNormalizeSelectors(normalized)
}

func aisaNormalizeSelectors(values map[string]any) (map[string]any, error) {
	output := make(map[string]any, len(values))
	for key, value := range values {
		output[key] = value
	}
	limits := []struct {
		name  string
		limit int
	}{
		{"includeTags", 128},
		{"excludeTags", 128},
		{"includePaths", 256},
		{"excludePaths", 256},
	}
	for _, field := range limits {
		raw, ok := values[field.name]
		if !ok {
			continue
		}
		items, isSlice := aisaSlice(raw)
		if !isSlice {
			continue
		}
		normalized := make([]any, 0, len(items))
		for _, entry := range items {
			text := strings.TrimSpace(aisaScalarString(entry))
			if text == "" || len(text) > field.limit || strings.ContainsAny(text, "\r\n") {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s entries must fit %d UTF-8 bytes and contain no newlines", field.name, field.limit)
			}
			normalized = append(normalized, text)
		}
		output[field.name] = normalized
	}

	return output, nil
}

func aisaPayload(raw []byte, status int, format *aisaResponseFormat) (any, error) {
	text := string(raw)
	ok := status >= 200 && status < 300
	if strings.TrimSpace(text) == "" {
		if ok && format != nil {
			return aisaSemicolonOutput(text, *format)
		}
		return nil, nil
	}
	if ok && format != nil {
		return aisaSemicolonOutput(text, *format)
	}
	var payload any
	if err := json.Unmarshal(raw, &payload); err == nil {
		return payload, nil
	}
	if !ok {
		return text, nil
	}

	return nil, contract.Errorf(contract.ErrProviderRequest, "AIsa returned invalid JSON.")
}

func aisaError(status int, payload any, secret string) error {
	payloadRecord, _ := payload.(map[string]any)
	errorValue := any(nil)
	if payloadRecord != nil {
		errorValue = payloadRecord["error"]
	}
	errorRecord, _ := errorValue.(map[string]any)
	code := ""
	if errorRecord != nil {
		if text, ok := errorRecord["code"].(string); ok {
			code = text
		}
	}
	message := ""
	if errorRecord != nil {
		if text, ok := errorRecord["message"].(string); ok {
			message = text
		}
	}
	if message == "" {
		if text, ok := errorValue.(string); ok {
			message = text
		}
	}
	if message == "" {
		if text, ok := payload.(string); ok {
			message = text
		}
	}
	if message == "" && payloadRecord != nil {
		if text, ok := payloadRecord["message"].(string); ok {
			message = text
		}
	}
	if message == "" {
		message = fmt.Sprintf("AIsa request failed with status %d", status)
	}
	message = providers.ProviderRedactKey(message, secret)

	if status == http.StatusTooManyRequests || status == http.StatusPaymentRequired {
		return providers.ProviderStatusError(status, message)
	}
	switch code {
	case "missing_api_key", "invalid_api_key", "revoked_api_key":
		return &contract.RuntimeError{Code: "provider_error", Status: http.StatusConflict, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
		return &contract.RuntimeError{Code: "invalid_input", Status: http.StatusBadRequest, Message: message}
	}

	return providers.ProviderStatusError(status, message)
}

func aisaAsyncResult(payload any, taskID, phase string) (any, error) {
	job, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AIsa returned an invalid job handle or state")
	}
	id, _ := job["id"].(string)
	status, _ := job["status"].(string)
	if id == "" || (phase != "submit" && status == "") {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AIsa returned an invalid job handle or state")
	}
	if phase == "submit" {
		return map[string]any{"taskId": id}, nil
	}
	if id != taskID {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AIsa returned a different job")
	}
	result := make(map[string]any, len(job))
	for key, value := range job {
		if key != "id" && key != "object" {
			result[key] = value
		}
	}
	result["taskId"] = id

	return result, nil
}

func aisaSemicolonOutput(rawText string, format aisaResponseFormat) (any, error) {
	records, err := aisaSemicolonRecords(rawText)
	if err != nil {
		return nil, err
	}
	columns := append([]string{}, format.Columns...)
	if format.Header == "required" {
		if len(records) > 0 {
			columns, records = records[0], records[1:]
		} else {
			columns = []string{}
		}
	}
	acceptedHeaders := make([][]string, 0, len(format.HeaderAliases)+1)
	acceptedHeaders = append(acceptedHeaders, columns)
	acceptedHeaders = append(acceptedHeaders, format.HeaderAliases...)
	if format.Header == "optional" && len(records) > 0 && aisaColumnsMatchAny(records[0], acceptedHeaders) {
		records = records[1:]
	}

	return map[string]any{"rawText": rawText, "columns": columns, "rows": records}, nil
}

func aisaSemicolonRecords(rawText string) ([][]string, error) {
	empty, err := aisaEmptySemrushReport(rawText)
	if err != nil {
		return nil, err
	}
	if empty {
		return [][]string{}, nil
	}

	return aisaParseSemicolonRecords(rawText), nil
}

func aisaEmptySemrushReport(rawText string) (bool, error) {
	message := strings.TrimSpace(rawText)
	if !strings.HasPrefix(message, "ERROR ") {
		return false, nil
	}
	separatorIndex := strings.Index(message, " :: ")
	code := ""
	if separatorIndex != -1 {
		code = strings.TrimSpace(message[6:separatorIndex])
	}
	// Semrush code 50 means no matching data.
	if code == "50" {
		return true, nil
	}
	detail := message
	if separatorIndex != -1 {
		detail = strings.TrimSpace(message[separatorIndex+4:])
	}
	if code != "" {
		return false, contract.Errorf(contract.ErrProviderRequest, "Semrush error %s: %s", code, detail)
	}

	return false, contract.Errorf(contract.ErrProviderRequest, "Semrush error: %s", detail)
}

func aisaColumnsMatchAny(values []string, headers [][]string) bool {
	for _, header := range headers {
		if aisaColumnsMatch(values, header) {
			return true
		}
	}

	return false
}

func aisaColumnsMatch(values, columns []string) bool {
	if len(values) != len(columns) {
		return false
	}
	for i, value := range values {
		if aisaNormalizeColumnName(value) != aisaNormalizeColumnName(columns[i]) {
			return false
		}
	}

	return true
}

func aisaNormalizeColumnName(value string) string {
	var output strings.Builder
	for _, character := range strings.ToLower(value) {
		if (character >= '0' && character <= '9') || (character >= 'a' && character <= 'z') {
			output.WriteRune(character)
		}
	}

	return output.String()
}

func aisaParseSemicolonRecords(text string) [][]string {
	records := make([][]string, 0, strings.Count(text, "\n")+1)
	record := []string{}
	var field strings.Builder
	quoted := false
	commitField := func() {
		record = append(record, field.String())
		field.Reset()
	}
	commitRecord := func() {
		commitField()
		records = append(records, record)
		record = []string{}
	}
	for index := 0; index < len(text); index++ {
		character := text[index]
		if quoted {
			if character != '"' {
				field.WriteByte(character)
				continue
			}
			if index+1 < len(text) && text[index+1] == '"' {
				field.WriteByte('"')
				index++
				continue
			}
			quoted = false
			continue
		}
		switch {
		case character == '"' && field.Len() == 0:
			quoted = true
		case character == ';':
			commitField()
		case character == '\n':
			commitRecord()
		case character != '\r':
			field.WriteByte(character)
		}
	}
	commitRecord()
	for len(records) > 0 && aisaAllEmpty(records[len(records)-1]) {
		records = records[:len(records)-1]
	}
	if len(records) > 0 && len(records[0]) > 0 && strings.HasPrefix(records[0][0], "\ufeff") {
		records[0][0] = strings.TrimPrefix(records[0][0], "\ufeff")
	}

	return records
}

func aisaAllEmpty(values []string) bool {
	for _, value := range values {
		if value != "" {
			return false
		}
	}

	return true
}

func aisaSlice(value any) ([]any, bool) {
	switch typed := value.(type) {
	case []any:
		return typed, true
	case []string:
		items := make([]any, len(typed))
		for i, item := range typed {
			items[i] = item
		}
		return items, true
	default:
		return nil, false
	}
}

func aisaScalarString(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case float32:
		return strconv.FormatFloat(float64(typed), 'f', -1, 32)
	case int:
		return strconv.Itoa(typed)
	case int64:
		return strconv.FormatInt(typed, 10)
	case json.Number:
		return typed.String()
	default:
		return fmt.Sprint(value)
	}
}

// aisaProxy forwards caller requests to the AIsa API with the connection's
// Bearer key, mirroring the reference proxy executor.
type aisaProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewAisaProxy() *aisaProxy {
	return &aisaProxy{
		forward: &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
		baseURL: aisaAPIOrigin,
	}
}

func (p *aisaProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ProviderAPIKey(req.Credentials, "AIsa", true)
	if err != nil {
		return nil, err
	}
	baseURL := p.baseURL
	if baseURL == "" {
		baseURL = aisaAPIOrigin
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": baseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The AIsa Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	if req.Headers == nil {
		req.Headers = map[string][]string{}
	}
	if _, ok := req.Headers["accept"]; !ok {
		req.Headers["accept"] = []string{"application/json, text/plain;q=0.9, */*;q=0.8"}
	}

	return p.forward.Proxy(ctx, req)
}
