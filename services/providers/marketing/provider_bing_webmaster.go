package marketing

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const bingWebmasterBaseURL = "https://ssl.bing.com/webmaster/api.svc/json"

// bingWebmasterAction describes how one Bing Webmaster action maps onto the
// upstream JSON API: the output field it wraps, the expected payload kind and
// whether it is sent as a POST.
type bingWebmasterAction struct {
	output string
	kind   string
	post   bool
}

var bingWebmasterActions = map[string]bingWebmasterAction{
	"add_blocked_url":                {output: "success", kind: "boolean", post: true},
	"add_connected_page":             {output: "success", kind: "boolean", post: true},
	"add_country_region_settings":    {output: "success", kind: "boolean", post: true},
	"add_deep_link_block":            {output: "success", kind: "boolean", post: true},
	"add_query_parameter":            {output: "success", kind: "boolean", post: true},
	"add_site":                       {output: "success", kind: "boolean", post: true},
	"add_site_roles":                 {output: "success", kind: "boolean", post: true},
	"get_content_submission_quota":   {output: "quota", kind: "object", post: false},
	"get_crawl_issues":               {output: "issues", kind: "array", post: false},
	"get_crawl_settings":             {output: "settings", kind: "object", post: false},
	"get_crawl_stats":                {output: "stats", kind: "array", post: false},
	"get_fetched_url_details":        {output: "details", kind: "object", post: false},
	"get_keyword_stats":              {output: "stats", kind: "array", post: false},
	"get_page_query_stats":           {output: "stats", kind: "array", post: false},
	"get_page_stats":                 {output: "stats", kind: "array", post: false},
	"get_query_page_detail_stats":    {output: "stats", kind: "array", post: false},
	"get_query_page_stats":           {output: "stats", kind: "array", post: false},
	"get_query_stats":                {output: "stats", kind: "array", post: false},
	"get_query_traffic_stats":        {output: "stats", kind: "array", post: false},
	"get_rank_and_traffic_stats":     {output: "stats", kind: "array", post: false},
	"get_sitemap_details":            {output: "sitemaps", kind: "array", post: false},
	"get_url_info":                   {output: "info", kind: "object", post: false},
	"get_url_submission_quota":       {output: "quota", kind: "object", post: false},
	"get_url_traffic_info":           {output: "traffic", kind: "object", post: false},
	"list_blocked_urls":              {output: "blocks", kind: "array", post: false},
	"list_child_url_info":            {output: "urls", kind: "array", post: true},
	"list_child_url_traffic_info":    {output: "urls", kind: "array", post: false},
	"list_connected_pages":           {output: "pages", kind: "array", post: false},
	"list_country_region_settings":   {output: "settings", kind: "array", post: false},
	"list_deep_link_blocks":          {output: "blocks", kind: "array", post: false},
	"list_fetched_urls":              {output: "urls", kind: "array", post: false},
	"list_link_counts":               {output: "links", kind: "object", post: false},
	"list_page_preview_blocks":       {output: "blocks", kind: "array", post: false},
	"list_query_parameters":          {output: "parameters", kind: "array", post: false},
	"list_site_moves":                {output: "moves", kind: "array", post: false},
	"list_site_roles":                {output: "roles", kind: "array", post: false},
	"list_sitemaps":                  {output: "sitemaps", kind: "array", post: false},
	"list_sites":                     {output: "sites", kind: "array", post: false},
	"list_url_links":                 {output: "links", kind: "object", post: false},
	"remove_blocked_url":             {output: "success", kind: "boolean", post: true},
	"remove_country_region_settings": {output: "success", kind: "boolean", post: true},
	"remove_deep_link_block":         {output: "success", kind: "boolean", post: true},
	"remove_page_preview_block":      {output: "success", kind: "boolean", post: true},
	"remove_query_parameter":         {output: "success", kind: "boolean", post: true},
	"remove_site":                    {output: "success", kind: "boolean", post: true},
	"remove_site_role":               {output: "success", kind: "boolean", post: true},
	"remove_sitemap":                 {output: "success", kind: "boolean", post: true},
	"save_crawl_settings":            {output: "success", kind: "boolean", post: true},
	"set_query_parameter_enabled":    {output: "success", kind: "boolean", post: true},
	"submit_site_move":               {output: "success", kind: "boolean", post: true},
	"submit_sitemap":                 {output: "submitted", kind: "boolean", post: true},
	"submit_url":                     {output: "submitted", kind: "boolean", post: true},
	"submit_url_batch":               {output: "submitted", kind: "boolean", post: true},
	"verify_site":                    {output: "verified", kind: "boolean", post: true},
}

var bingWebmasterEndpointOverrides = map[string]string{
	"list_sites":                   "GetUserSites",
	"list_sitemaps":                "GetFeeds",
	"submit_sitemap":               "SubmitFeed",
	"remove_sitemap":               "RemoveFeed",
	"list_child_url_info":          "GetChildrenUrlInfo",
	"list_child_url_traffic_info":  "GetChildrenUrlTrafficInfo",
	"list_connected_pages":         "GetConnectedPages",
	"list_fetched_urls":            "GetFetchedUrls",
	"list_link_counts":             "GetLinkCounts",
	"list_url_links":               "GetUrlLinks",
	"list_blocked_urls":            "GetBlockedUrls",
	"list_page_preview_blocks":     "GetActivePagePreviewBlocks",
	"list_deep_link_blocks":        "GetDeepLinkBlocks",
	"list_query_parameters":        "GetQueryParameters",
	"list_country_region_settings": "GetCountryRegionSettings",
	"list_site_moves":              "GetSiteMoves",
	"list_site_roles":              "GetSiteRoles",
	"get_sitemap_details":          "GetFeedDetails",
	"set_query_parameter_enabled":  "EnableDisableQueryParameter",
}

// bingWebmasterJSONQueryFields are serialized as JSON in GET query strings,
// matching how the upstream service expects URL and paging values.
var bingWebmasterJSONQueryFields = map[string]bool{
	"page": true, "query": true, "url": true, "link": true, "feedUrl": true,
}

// bingWebmasterExecutor implements every Bing Webmaster Tools action against
// the JSON API.
type bingWebmasterExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBingWebmasterExecutor() *bingWebmasterExecutor {
	return &bingWebmasterExecutor{client: http.DefaultClient, baseURL: bingWebmasterBaseURL}
}

func (e *bingWebmasterExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	name, found := strings.CutPrefix(req.ActionID, "bing_webmaster.")
	action, known := bingWebmasterActions[name]
	if !found || !known {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Bing Webmaster", providers.APIKeyQuery("apikey"))
	if err != nil {
		return nil, err
	}

	target, err := url.Parse(e.baseURL + "/" + bingWebmasterEndpoint(name))
	if err != nil {
		return nil, contract.Errorf(contract.ErrInvalidInput, "The Bing Webmaster request URL is invalid.")
	}
	query := target.Query()
	query.Set("apikey", auth.QueryValue)
	if !action.post {
		for key, value := range req.Input {
			if bingWebmasterJSONQueryFields[key] {
				encoded, err := json.Marshal(value)
				if err != nil {
					return nil, contract.Errorf(contract.ErrInvalidInput, "%s is not JSON serializable.", key)
				}
				query.Set(key, string(encoded))
				continue
			}
			query.Set(key, bingWebmasterQueryValue(value))
		}
	}
	target.RawQuery = query.Encode()

	method := http.MethodGet
	call := providers.ProviderCall{
		Method:  method,
		URL:     target.String(),
		Headers: map[string]string{"accept": "application/json"},
	}
	if action.post {
		call.Method = http.MethodPost
		// Bing's WCF JSON POST endpoints use WrappedRequest bodies: the upstream
		// parameter names are the top-level keys of the JSON object.
		call.Body = req.Input
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	payload, parseErr := bingWebmasterPayload(raw, status)
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	envelope, _ := payload.(map[string]any)
	errorCode, hasErrorCode := envelope["ErrorCode"]
	if status < 200 || status >= 300 || hasErrorCode {
		label := "Bing Webmaster"
		if hasErrorCode {
			label += " (" + providers.ProviderStringValue(errorCode) + ")"
		}
		detail := "request failed (HTTP " + strconv.Itoa(status) + ")"
		if message, ok := envelope["Message"].(string); ok && message != "" {
			detail = message
		}
		errorStatus := status
		if errorStatus < 400 {
			errorStatus = http.StatusBadGateway
		}

		return nil, providers.ProviderRedactError(providers.ProviderStatusError(errorStatus, label+": "+detail), secret)
	}

	var data any
	if payload != nil {
		if envelope == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Bing Webmaster response is missing d")
		}
		value, ok := envelope["d"]
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Bing Webmaster response is missing d")
		}
		data = value
	}
	if action.post && data == nil {
		return map[string]any{action.output: true}, nil
	}
	switch action.kind {
	case "array":
		if _, ok := data.([]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Bing Webmaster %s must be a list", action.output)
		}
	case "object":
		if _, ok := data.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Bing Webmaster %s must be an object", action.output)
		}
	}

	return map[string]any{action.output: data}, nil
}

func bingWebmasterEndpoint(name string) string {
	if endpoint, ok := bingWebmasterEndpointOverrides[name]; ok {
		return endpoint
	}
	parts := strings.Split(name, "_")
	for index, part := range parts {
		if part != "" {
			parts[index] = strings.ToUpper(part[:1]) + part[1:]
		}
	}

	return strings.Join(parts, "")
}

func bingWebmasterQueryValue(value any) string {
	switch typed := value.(type) {
	case string:
		return typed
	case bool:
		return strconv.FormatBool(typed)
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64)
	case int:
		return strconv.Itoa(typed)
	case nil:
		return "null"
	default:
		return fmt.Sprint(typed)
	}
}

func bingWebmasterPayload(raw []byte, status int) (any, error) {
	if strings.TrimSpace(string(raw)) == "" {
		return nil, nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		message := fmt.Sprintf("Bing Webmaster returned invalid JSON (HTTP %d)", status)
		if status >= 200 && status < 300 {
			return nil, providers.ProviderStatusError(http.StatusBadGateway, message)
		}

		return nil, providers.ProviderStatusError(status, message)
	}

	return value, nil
}
