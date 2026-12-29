package marketing

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const linkfoxAPIBaseURL = "https://tool-gateway.linkfox.com"

type linkfoxSpec struct {
	path     string
	method   string
	gateway  bool
	toolName string
}

var linkfoxActionSpecs = map[string]linkfoxSpec{
	"ask_amazon_alexa":                        {path: "/amazon/alexaSearch", method: "POST"},
	"check_copyright_risk":                    {path: "/ruiguan/copyrightDetection", method: "POST"},
	"check_design_patent_risk":                {path: "/ruiguan/detectionPatentDesign", method: "POST"},
	"check_graphic_trademark_risk":            {path: "/ruiguan/trademarkGraphicDetection", method: "POST"},
	"check_image_policy_compliance":           {path: "/ruiguan/gunPartsSearch", method: "POST"},
	"check_product_tro_risk":                  {path: "/maidalv/checkApiFlash", method: "POST"},
	"check_text_trademark_risk":               {path: "/ruiguan/textTrademarkDetection", method: "POST"},
	"check_utility_patent_risk":               {path: "/ruiguan/utilityPatentDetection", method: "POST"},
	"create_chuhaijiang_image_upload_url":     {path: "/chuhaijiang/upload/presigned-url", method: "POST"},
	"get_1688_product":                        {path: "/alibaba1688/productDetail", method: "POST"},
	"get_amazon_ads_authorization_url":        {path: "/amazonAds/authorizeUrl", method: "POST"},
	"get_amazon_opportunity_report":           {path: "/amazon/opportunity/reportByKeyword", method: "POST"},
	"get_amazon_policy_update":                {path: "/amazon/policyFeedDetail", method: "POST"},
	"get_amazon_product":                      {path: "/amazon/product/detail", method: "POST"},
	"get_amazon_store_authorization_url":      {path: "/spApi/authorizeUrl", method: "POST"},
	"get_chuhaijiang_ad":                      {path: "/chuhaijiang/ad-creative/ads/detail", method: "POST"},
	"get_chuhaijiang_creative":                {path: "/chuhaijiang/ad-creative/creatives/detail", method: "POST"},
	"get_chuhaijiang_creator":                 {path: "/chuhaijiang/creators/detail", method: "POST"},
	"get_chuhaijiang_live":                    {path: "/chuhaijiang/lives/detail", method: "POST"},
	"get_chuhaijiang_product":                 {path: "/chuhaijiang/products/detail", method: "POST"},
	"get_chuhaijiang_shop":                    {path: "/chuhaijiang/sellers/detail", method: "POST"},
	"get_chuhaijiang_video":                   {path: "/chuhaijiang/videos/detail", method: "POST"},
	"get_current_account":                     {path: "/account/currentByAPI", method: "GET"},
	"get_echotik_products":                    {path: "/echotik/batchProductDetail", method: "POST"},
	"get_echotik_seller":                      {path: "/echotik/sellerDetail", method: "POST"},
	"get_echotik_video_download":              {path: "/echotik/getVideoDownloadUrl", method: "POST"},
	"get_echotik_videos":                      {path: "/echotik/batchVideoDetail", method: "POST"},
	"get_etsy_product":                        {path: "/etsy/product/detail", method: "POST"},
	"get_kalodata_product":                    {path: "/kalodata/product/detail", method: "POST"},
	"get_mercado_account_usage":               {path: "/mercado/productSelection", method: "POST", toolName: "myUsage"},
	"get_mercado_catalog":                     {path: "/mercado/productSelection", method: "POST", toolName: "catalogInfo"},
	"get_mercado_catalog_history":             {path: "/mercado/productSelection", method: "POST", toolName: "catalogHistory"},
	"get_mercado_category_inventory_types":    {path: "/mercado/productSelection", method: "POST", toolName: "trendStoreInventoryType"},
	"get_mercado_category_price_distribution": {path: "/mercado/productSelection", method: "POST", toolName: "trendPrice"},
	"get_mercado_category_sales_distribution": {path: "/mercado/productSelection", method: "POST", toolName: "trendSale"},
	"get_mercado_category_sales_history":      {path: "/mercado/productSelection", method: "POST", toolName: "trendSoldHis"},
	"get_mercado_category_statistics":         {path: "/mercado/productSelection", method: "POST", toolName: "trendStatistical"},
	"get_mercado_exchange_rate":               {path: "/mercado/productSelection", method: "POST", toolName: "rateInfo"},
	"get_mercado_item":                        {path: "/mercado/productSelection", method: "POST", toolName: "itemInfo"},
	"get_mercado_item_history":                {path: "/mercado/productSelection", method: "POST", toolName: "itemHistory"},
	"get_mercado_new_item_opportunities":      {path: "/mercado/productSelection", method: "POST", toolName: "trendNewItems"},
	"get_ozon_product":                        {path: "/mpstats/ozon/productDetail", method: "POST"},
	"get_ozon_product_trend":                  {path: "/mpstats/ozon/productTrend", method: "POST"},
	"get_seerfar_ozon_product":                {path: "/seerfar/ozon/productDetailSearch", method: "POST"},
	"get_sif_asin_traffic_summary":            {path: "/sif/asinSummary", method: "POST", gateway: true},
	"get_sif_keyword_overview":                {path: "/sif/keywordOverview", method: "POST", gateway: true},
	"get_sif_keyword_traffic_summary":         {path: "/sif/keywordSummary", method: "POST", gateway: true},
	"get_tiktok_shop_product":                 {path: "/tiktok/shop/product/detail", method: "POST"},
	"get_zhihuiya_patent_abstract_images":     {path: "/zhihuiya/abstractImage", method: "POST"},
	"get_zhihuiya_patent_bibliography":        {path: "/zhihuiya/bibliography", method: "POST"},
	"get_zhihuiya_patent_citations":           {path: "/zhihuiya/patentForwardCitation", method: "POST"},
	"get_zhihuiya_patent_cited_by":            {path: "/zhihuiya/patentCited", method: "POST"},
	"get_zhihuiya_patent_claims":              {path: "/zhihuiya/claimData", method: "POST"},
	"get_zhihuiya_patent_descriptions":        {path: "/zhihuiya/descriptionData", method: "POST"},
	"get_zhihuiya_patent_families":            {path: "/zhihuiya/patentFamily", method: "POST"},
	"get_zhihuiya_patent_fulltext_images":     {path: "/zhihuiya/fulltextImage", method: "POST"},
	"get_zhihuiya_patent_legal_status":        {path: "/zhihuiya/legalStatus", method: "POST"},
	"get_zhihuiya_patent_pdfs":                {path: "/zhihuiya/pdfData", method: "POST"},
	"get_zhihuiya_patent_simple_bibliography": {path: "/zhihuiya/simpleBibliography", method: "POST"},
	"list_1688_hot_products":                  {path: "/dld/productBillboard", method: "POST"},
	"list_amazon_ads_profiles":                {path: "/amazonAds/profiles", method: "POST"},
	"list_amazon_policy_updates":              {path: "/amazon/policyFeed", method: "POST"},
	"list_amazon_product_reviews":             {path: "/amazon/reviews/list", method: "POST"},
	"list_authorized_amazon_ads_accounts":     {path: "/amazonAds/authorizedStores", method: "POST"},
	"list_authorized_amazon_stores":           {path: "/spApi/authorizedStores", method: "POST"},
	"list_chuhaijiang_ad_products":            {path: "/chuhaijiang/ad-creative/ads/related-products", method: "POST"},
	"list_chuhaijiang_commercial_creators":    {path: "/chuhaijiang/creators/rankings/commercial", method: "POST"},
	"list_chuhaijiang_creator_agencies":       {path: "/chuhaijiang/creators/rankings/agencies", method: "POST"},
	"list_chuhaijiang_creator_lives":          {path: "/chuhaijiang/creators/related-lives", method: "POST"},
	"list_chuhaijiang_creator_products":       {path: "/chuhaijiang/creators/related-products", method: "POST"},
	"list_chuhaijiang_creator_videos":         {path: "/chuhaijiang/creators/related-videos", method: "POST"},
	"list_chuhaijiang_growing_creators":       {path: "/chuhaijiang/creators/rankings/growth", method: "POST"},
	"list_chuhaijiang_live_products":          {path: "/chuhaijiang/lives/related-products", method: "POST"},
	"list_chuhaijiang_most_promoted_products": {path: "/chuhaijiang/products/rankings/most-promoted", method: "POST"},
	"list_chuhaijiang_most_promoted_shops":    {path: "/chuhaijiang/sellers/rankings/most-promoted", method: "POST"},
	"list_chuhaijiang_new_products":           {path: "/chuhaijiang/products/rankings/new-arrivals", method: "POST"},
	"list_chuhaijiang_product_creators":       {path: "/chuhaijiang/products/related-creators", method: "POST"},
	"list_chuhaijiang_product_lives":          {path: "/chuhaijiang/products/related-lives", method: "POST"},
	"list_chuhaijiang_product_reviews":        {path: "/chuhaijiang/products/reviews", method: "POST"},
	"list_chuhaijiang_product_videos":         {path: "/chuhaijiang/products/related-videos", method: "POST"},
	"list_chuhaijiang_shop_creators":          {path: "/chuhaijiang/sellers/related-creators", method: "POST"},
	"list_chuhaijiang_shop_products":          {path: "/chuhaijiang/sellers/related-products", method: "POST"},
	"list_chuhaijiang_shop_videos":            {path: "/chuhaijiang/sellers/related-videos", method: "POST"},
	"list_chuhaijiang_top_selling_products":   {path: "/chuhaijiang/products/rankings/top-selling", method: "POST"},
	"list_chuhaijiang_top_selling_shops":      {path: "/chuhaijiang/sellers/rankings/top-selling", method: "POST"},
	"list_chuhaijiang_video_products":         {path: "/chuhaijiang/videos/related-products", method: "POST"},
	"list_chuhaijiang_video_reviews":          {path: "/chuhaijiang/videos/reviews", method: "POST"},
	"list_echotik_new_products":               {path: "/echotik/listNewProductRank", method: "POST"},
	"list_echotik_product_videos":             {path: "/echotik/listProductVideo", method: "POST"},
	"list_echotik_seller_products":            {path: "/echotik/listSellerProduct", method: "POST"},
	"list_echotik_video_rankings":             {path: "/echotik/listVideoRank", method: "POST"},
	"list_fastmoss_top_selling_products":      {path: "/fastmoss/productRankTopSelling", method: "POST"},
	"list_kalodata_products":                  {path: "/kalodata/product/rank", method: "POST"},
	"list_mercado_item_reviews":               {path: "/mercado/productSelection", method: "POST", toolName: "reviewSearch"},
	"list_mercado_top_brands":                 {path: "/mercado/productSelection", method: "POST", toolName: "trendBrandTopBrand"},
	"list_mercado_top_items":                  {path: "/mercado/productSelection", method: "POST", toolName: "trendBrandTopItem"},
	"list_mercado_top_sellers":                {path: "/mercado/productSelection", method: "POST", toolName: "trendBrandTopSeller"},
	"list_ozon_brand_products":                {path: "/mpstats/ozon/brandProducts", method: "POST"},
	"list_ozon_category_products":             {path: "/mpstats/ozon/categoryProducts", method: "POST"},
	"list_ozon_seller_products":               {path: "/mpstats/ozon/sellerProducts", method: "POST"},
	"list_seerfar_ozon_category_products":     {path: "/seerfar/ozon/categorySearch", method: "POST"},
	"list_seerfar_ozon_shop_products":         {path: "/seerfar/ozon/shopSearch", method: "POST"},
	"list_sif_asin_keywords":                  {path: "/sif/asinKeywords", method: "POST", gateway: true},
	"mine_seerfar_ozon_keywords":              {path: "/seerfar/ozon/keywordMining", method: "POST"},
	"query_amazon_aba":                        {path: "/aba/intelligentQuery", method: "POST"},
	"reverse_search_mercado_item_keywords":    {path: "/mercado/productSelection", method: "POST", toolName: "keywordReverse"},
	"reverse_search_seerfar_ozon_keywords":    {path: "/seerfar/ozon/keywordBackSearch", method: "POST"},
	"search_1688_by_image":                    {path: "/alibaba1688/imageSearch", method: "POST"},
	"search_1688_products":                    {path: "/dld/productSearch", method: "POST"},
	"search_amazon_by_image":                  {path: "/amazon/searchByImage", method: "POST"},
	"search_amazon_opportunities":             {path: "/amazon/opportunity/searchByMetrics", method: "POST"},
	"search_amazon_products":                  {path: "/amazon/search", method: "POST"},
	"search_chuhaijiang_ads":                  {path: "/chuhaijiang/ad-creative/ads/search", method: "POST"},
	"search_chuhaijiang_creatives":            {path: "/chuhaijiang/ad-creative/creatives/search", method: "POST"},
	"search_chuhaijiang_creators":             {path: "/chuhaijiang/creators/search", method: "POST"},
	"search_chuhaijiang_lives":                {path: "/chuhaijiang/lives/search", method: "POST"},
	"search_chuhaijiang_products":             {path: "/chuhaijiang/products/search", method: "POST"},
	"search_chuhaijiang_products_by_image":    {path: "/chuhaijiang/products/image-search", method: "POST"},
	"search_chuhaijiang_shops":                {path: "/chuhaijiang/sellers/search", method: "POST"},
	"search_chuhaijiang_videos":               {path: "/chuhaijiang/videos/search", method: "POST"},
	"search_ebay_products":                    {path: "/ebay/search", method: "POST"},
	"search_echotik_products":                 {path: "/echotik/listProduct", method: "POST"},
	"search_echotik_sellers":                  {path: "/echotik/listSeller", method: "POST"},
	"search_echotik_videos":                   {path: "/echotik/listVideo", method: "POST"},
	"search_etsy_categories":                  {path: "/ehunt/etsy/etsyCategorySearch", method: "POST"},
	"search_etsy_products":                    {path: "/ehunt/etsy/productQuery", method: "POST"},
	"search_etsy_stores":                      {path: "/ehunt/etsy/storeQuery", method: "POST"},
	"search_fastmoss_products":                {path: "/fastmoss/productSearch", method: "POST"},
	"search_mercado_catalogs":                 {path: "/mercado/productSelection", method: "POST", toolName: "catalogSearch"},
	"search_mercado_categories":               {path: "/mercado/productSelection", method: "POST", toolName: "categorySearch"},
	"search_mercado_daily_keywords":           {path: "/mercado/productSelection", method: "POST", toolName: "keywordDateSearch"},
	"search_mercado_items":                    {path: "/mercado/productSelection", method: "POST", toolName: "itemSearch"},
	"search_mercado_leaf_categories":          {path: "/mercado/productSelection", method: "POST", toolName: "categorySmallSearch"},
	"search_mercado_monthly_keywords":         {path: "/mercado/productSelection", method: "POST", toolName: "keywordMonthSearch"},
	"search_mercado_sellers":                  {path: "/mercado/productSelection", method: "POST", toolName: "sellerSearch"},
	"search_ozon_products":                    {path: "/mpstats/ozon/productSearch", method: "POST"},
	"search_seerfar_ozon_market_keywords":     {path: "/seerfar/ozon/marketKeywordSearch", method: "POST"},
	"search_seerfar_ozon_product_reports":     {path: "/seerfar/ozon/productReportSearch", method: "POST"},
	"search_zhihuiya_patents":                 {path: "/zhihuiya/querySearchPatent", method: "POST"},
	"search_zhihuiya_patents_by_image":        {path: "/zhihuiya/patentImageSearch", method: "POST"},
	"translate_zhihuiya_patent_abstracts":     {path: "/zhihuiya/abstractDataTranslated", method: "POST"},
	"translate_zhihuiya_patent_claims":        {path: "/zhihuiya/claimDataTranslated", method: "POST"},
	"translate_zhihuiya_patent_descriptions":  {path: "/zhihuiya/descriptionDataTranslated", method: "POST"},
}

type linkfoxExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLinkfoxExecutor() *linkfoxExecutor {
	return &linkfoxExecutor{client: http.DefaultClient, baseURL: linkfoxAPIBaseURL}
}

func (e *linkfoxExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	name := strings.TrimPrefix(req.ActionID, "linkfox.")
	spec, ok := linkfoxActionSpecs[name]
	if !ok && !linkfoxCustomAction(name) {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	key, err := providers.ParseAPIKeyCredential(req.Credentials, "LinkFox")
	if err != nil {
		return nil, err
	}
	redact := func(err error) error { return providers.ProviderRedactError(err, key) }
	if err := linkfoxValidateInput(name, req.Input); err != nil {
		return nil, err
	}
	if ok {
		body := linkfoxBuildBody(name, spec, req.Input)
		payload, err := e.request(ctx, key, spec.method, spec.path, body, spec.gateway)
		if err != nil {
			return nil, redact(err)
		}
		if name == "get_current_account" {
			return linkfoxNormalizeAccount(payload), nil
		}
		return payload, nil
	}

	switch name {
	case "search_amazon_store_orders":
		return e.developerProxy(ctx, key, "/spApi/developerProxy", map[string]any{
			"region": req.Input["region"], "path": "orders/2026-01-01/orders", "method": "GET",
			"sellerId": req.Input["sellerId"], "queryString": linkfoxOrderQuery(req.Input),
		})
	case "list_sp_campaigns":
		body := map[string]any{"maxResults": float64(100)}
		for _, field := range []string{"campaignIdFilter", "stateFilter", "nameFilter", "portfolioIdFilter", "nextToken", "region", "profileId"} {
			if value, ok := req.Input[field]; ok {
				body[field] = value
			}
		}
		payload, err := e.developerProxy(ctx, key, "/amazonAds/developerProxy", map[string]any{
			"region": req.Input["region"], "path": "sp/campaigns/list", "method": "POST",
			"profileId": req.Input["profileId"], "body": linkfoxJSONString(body),
			"contentType": "application/vnd.spcampaign.v3+json",
		})
		if err != nil {
			return nil, err
		}
		record := linkfoxRecord(linkfoxRecord(payload)["body"])
		campaigns, _ := record["campaigns"].([]any)
		if campaigns == nil {
			campaigns = []any{}
		}
		return map[string]any{"campaigns": campaigns, "total": len(campaigns), "nextToken": providers.ProviderNullableString(record["nextToken"])}, nil
	case "get_amazon_store_report":
		return e.reportPoll(ctx, key, req.Input, false)
	case "get_amazon_ads_report":
		return e.reportPoll(ctx, key, req.Input, true)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *linkfoxExecutor) request(ctx context.Context, key, method, path string, body any, gatewayOnly bool) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: strings.TrimRight(e.baseURL, "/") + path,
		Headers: map[string]string{"authorization": key}, Body: body,
	})
	if err != nil {
		return nil, err
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if parseErr != nil {
		if status < 200 || status >= 300 {
			payload = strings.TrimSpace(string(raw))
		} else {
			return nil, contract.Errorf(contract.ErrProviderRequest, "LinkFox response was not valid JSON.")
		}
	}
	code := linkfoxBusinessCode(payload, gatewayOnly)
	if status < 200 || status >= 300 || (code != nil && *code != 200) {
		message := providers.ProviderRedactKey(linkfoxErrorMessage(payload, status, code), key)
		statusCode := status
		if statusCode < 400 || statusCode == 200 {
			statusCode = http.StatusBadGateway
		}
		if code != nil {
			switch *code {
			case 401, 403:
				statusCode = http.StatusBadGateway
			case 402:
				statusCode = http.StatusBadGateway
			case 429, 1003:
				return nil, &contract.RuntimeError{Code: "rate_limited", Status: http.StatusTooManyRequests, Message: message}
			case 400, 404, 1002, 1004, 1005:
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
			}
		}
		return nil, providers.ProviderStatusError(statusCode, message)
	}
	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func (e *linkfoxExecutor) developerProxy(ctx context.Context, key, path string, body map[string]any) (any, error) {
	payload, err := e.request(ctx, key, http.MethodPost, path, body, false)
	if err != nil {
		return nil, err
	}
	return linkfoxRecord(linkfoxRecord(payload)["body"]), nil
}

func (e *linkfoxExecutor) reportPoll(ctx context.Context, key string, input map[string]any, ads bool) (any, error) {
	reportID := providers.ProviderOptionalString(input, "reportId")
	proxyPath := "/spApi/developerProxy"
	if ads {
		proxyPath = "/amazonAds/developerProxy"
	}
	if reportID == "" {
		if ads {
			for _, field := range []string{"reportTypeId", "adProduct", "groupBy", "columns", "startDate", "endDate"} {
				if value, ok := input[field]; !ok || value == nil || linkfoxEmpty(value) {
					return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required when reportId is not provided.", field)
				}
			}
		} else if !linkfoxHasReportCreate(input) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Provide reportId, or provide reportType and marketplaceIds.")
		}
		proxyBody := map[string]any{
			"region": input["region"], "method": "POST", "body": linkfoxJSONString(linkfoxReportCreateBody(input, ads)),
			"contentType": "application/json",
		}
		if ads {
			proxyBody["path"] = "reporting/reports"
			proxyBody["profileId"] = input["profileId"]
			proxyBody["contentType"] = "application/vnd.createasyncreportrequest.v3+json"
		} else {
			proxyBody["path"] = "reports/2021-06-30/reports"
			proxyBody["sellerId"] = input["sellerId"]
		}
		created, err := e.request(ctx, key, http.MethodPost, proxyPath, proxyBody, false)
		if err != nil {
			return nil, err
		}
		reportID = providers.ProviderOptionalString(linkfoxRecord(linkfoxRecord(created)["body"]), "reportId")
		if reportID == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "LinkFox report creation did not return reportId.")
		}
	}
	proxyBody := map[string]any{"region": input["region"], "method": "GET"}
	if ads {
		proxyBody["path"] = "reporting/reports/" + providers.JSEncode(reportID)
		proxyBody["profileId"] = input["profileId"]
	} else {
		proxyBody["path"] = "reports/2021-06-30/reports/" + providers.JSEncode(reportID)
		proxyBody["sellerId"] = input["sellerId"]
	}
	statusPayload, err := e.request(ctx, key, http.MethodPost, proxyPath, proxyBody, false)
	if err != nil {
		return nil, err
	}
	body := linkfoxRecord(linkfoxRecord(statusPayload)["body"])
	state := strings.ToUpper(providers.ProviderOptionalString(body, "processingStatus"))
	if state == "" {
		state = strings.ToUpper(providers.ProviderOptionalString(body, "status"))
	}
	return map[string]any{
		"reportId": reportID, "status": state,
		"downloadUrl":  providers.ProviderNullableString(body["url"]),
		"pollAttempts": float64(1),
	}, nil
}

func linkfoxCustomAction(name string) bool {
	switch name {
	case "search_amazon_store_orders", "get_amazon_store_report", "list_sp_campaigns", "get_amazon_ads_report":
		return true
	}
	return false
}

func linkfoxBuildBody(name string, spec linkfoxSpec, input map[string]any) any {
	body := map[string]any{}
	for key, value := range input {
		if value != nil {
			body[key] = value
		}
	}
	if spec.toolName != "" {
		return map[string]any{"toolName": spec.toolName, "arguments": body}
	}
	switch name {
	case "check_copyright_risk":
		body = linkfoxWithDefaults(body, map[string]any{"topNumber": float64(100), "enableRadar": true})
	case "check_design_patent_risk":
		body = linkfoxWithDefaults(body, map[string]any{
			"queryMode": "hybrid", "topNumber": float64(100), "regions": "US",
			"patentStatus": "1", "enableRadar": true,
		})
	case "check_graphic_trademark_risk":
		body = linkfoxWithDefaults(body, map[string]any{"enableLocalizing": false, "enableRadar": true})
	case "check_product_tro_risk":
		body = linkfoxWithDefaults(body, map[string]any{"language": "zh"})
	}
	return body
}

func linkfoxWithDefaults(body, defaults map[string]any) map[string]any {
	out := map[string]any{}
	for key, value := range defaults {
		out[key] = value
	}
	for key, value := range body {
		out[key] = value
	}
	return out
}

func linkfoxValidateInput(name string, input map[string]any) error {
	switch name {
	case "search_amazon_by_image":
		if input["deliveryZip"] != nil && input["countryOrAreaCode"] != nil {
			return contract.Errorf(contract.ErrInvalidInput, "deliveryZip and countryOrAreaCode cannot be used together.")
		}
	case "search_amazon_opportunities":
		meaningful := false
		for key, value := range input {
			if key != "amazonDomain" && key != "limit" && value != nil {
				meaningful = true
			}
		}
		if !meaningful {
			return contract.Errorf(contract.ErrInvalidInput, "Provide keyword, nicheName, or at least one opportunity metric filter.")
		}
	case "search_1688_products":
		if providers.ProviderOptionalString(input, "keyWord") == "" &&
			providers.ProviderOptionalString(input, "goodsUrl") == "" && input["productIds"] == nil {
			return contract.Errorf(contract.ErrInvalidInput, "Provide keyWord, goodsUrl, or productIds.")
		}
	case "search_1688_by_image":
		if providers.ProviderOptionalString(input, "imageUrl") == "" && providers.ProviderOptionalString(input, "imageId") == "" {
			return contract.Errorf(contract.ErrInvalidInput, "Provide imageUrl or imageId.")
		}
	case "search_amazon_store_orders":
		if (input["createdAfter"] != nil) == (input["lastUpdatedAfter"] != nil) {
			return contract.Errorf(contract.ErrInvalidInput, "Provide exactly one of createdAfter or lastUpdatedAfter.")
		}
	case "search_ozon_products":
		if providers.ProviderOptionalString(input, "keyword") == "" && input["productIds"] == nil {
			return contract.Errorf(contract.ErrInvalidInput, "Provide keyword or productIds.")
		}
	}
	if filters, ok := input["filters"].([]any); ok {
		for _, item := range filters {
			filter, ok := item.(map[string]any)
			if ok && filter["op"] == "BETWEEN" && filter["value2"] == nil {
				return contract.Errorf(contract.ErrInvalidInput, "value2 is required when op is BETWEEN.")
			}
		}
	}
	if strings.HasPrefix(name, "get_sif_") || name == "list_sif_asin_keywords" {
		start := providers.ProviderOptionalString(input, "startDate")
		end := providers.ProviderOptionalString(input, "endDate")
		if (start != "") != (end != "") || (start != "" && input["last7d"] != false) || (start != "" && end != "" && start > end) {
			return contract.Errorf(contract.ErrInvalidInput, "Invalid startDate, endDate or last7d combination.")
		}
	}
	return nil
}

func linkfoxBusinessCode(payload any, gatewayOnly bool) *float64 {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil
	}
	keys := []string{"errcode", "errorCode", "code"}
	if gatewayOnly {
		keys = []string{"errcode", "errorCode"}
	}
	for _, key := range keys {
		if code, ok, err := providers.ProviderOptionalNumber(record, key); ok && err == nil {
			return &code
		}
		if text := providers.ProviderOptionalString(record, key); text != "" {
			if code, ok, err := providers.ProviderOptionalNumber(map[string]any{"v": parseJSONNumber(text)}, "v"); ok && err == nil {
				return &code
			}
		}
	}
	return nil
}

func parseJSONNumber(text string) any {
	var value any
	if err := json.Unmarshal([]byte(text), &value); err == nil {
		return value
	}
	return nil
}

func linkfoxErrorMessage(payload any, status int, code *float64) string {
	if record, ok := payload.(map[string]any); ok {
		for _, key := range []string{"message", "errorMsg", "error", "detail"} {
			if value := providers.ProviderOptionalString(record, key); value != "" {
				return value
			}
		}
	}
	if text, ok := payload.(string); ok && text != "" {
		return text
	}
	if code != nil {
		return ""
	}
	return ""
}

func linkfoxRecord(value any) map[string]any {
	record, _ := value.(map[string]any)
	if record == nil {
		return map[string]any{}
	}
	return record
}

func linkfoxNormalizeAccount(payload any) map[string]any {
	record := linkfoxRecord(payload)
	return map[string]any{
		"accountId":   providers.ProviderNullableString(record["id"]),
		"accountType": providers.ProviderNullableString(record["accountType"]),
		"nickname":    providers.ProviderNullableString(record["nickName"]),
		"verified":    providers.ProviderNullableBool(record["verified"]),
	}
}

func linkfoxJSONString(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "{}"
	}
	return string(encoded)
}

func linkfoxEmpty(value any) bool {
	list, ok := value.([]any)
	return ok && len(list) == 0
}

func linkfoxHasReportCreate(input map[string]any) bool {
	return providers.ProviderOptionalString(input, "reportType") != "" &&
		!linkfoxEmpty(input["marketplaceIds"])
}

func linkfoxReportCreateBody(input map[string]any, ads bool) map[string]any {
	body := map[string]any{}
	if ads {
		for _, key := range []string{"name", "startDate", "endDate"} {
			if value, ok := input[key]; ok {
				body[key] = value
			}
		}
		config := map[string]any{"reportTypeId": input["reportTypeId"], "timeUnit": "SUMMARY", "format": "GZIP_JSON"}
		for _, key := range []string{"adProduct", "groupBy", "columns", "filters"} {
			if value, ok := input[key]; ok {
				config[key] = value
			}
		}
		body["configuration"] = config
		return body
	}
	for _, key := range []string{"reportType", "marketplaceIds", "dataStartTime", "dataEndTime", "lastUpdatedDate", "reportOptions"} {
		if value, ok := input[key]; ok {
			body[key] = value
		}
	}
	return body
}

func linkfoxOrderQuery(input map[string]any) string {
	query := url.Values{}
	for _, key := range []string{
		"createdAfter", "createdBefore", "lastUpdatedAfter", "lastUpdatedBefore",
		"marketplaceIds", "fulfillmentStatuses", "fulfilledBy", "includedData",
		"maxResultsPerPage", "paginationToken",
	} {
		if value, ok := input[key]; ok && value != nil {
			if list, ok := value.([]any); ok {
				parts := make([]string, 0, len(list))
				for _, item := range list {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}
	return query.Encode()
}
