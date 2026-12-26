package devtools

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const litescrapeAPIBaseURL = "https://api.litescrape.com"

type litescrapeSpec struct {
	method   string
	path     string
	required []string
}

var litescrapeActionSpecs = map[string]litescrapeSpec{
	"get_job":                 {method: http.MethodGet, path: "/api/batch/jobs/{job_id}", required: []string{"job_id"}},
	"get_key_status":          {method: http.MethodGet, path: "/api/keys/status"},
	"set_zero_data_retention": {method: http.MethodPatch, path: "/api/keys/zdr", required: []string{"zdr_enabled"}},
	"rotate_key":              {method: http.MethodPost, path: "/api/keys/rotate"},
	"get_usage":               {method: http.MethodGet, path: "/api/usage"},
	"create_checkout":         {method: http.MethodPost, path: "/api/billing/checkout"},
	"get_auto_top_up":         {method: http.MethodGet, path: "/api/billing/auto-top-up"},
	"disable_auto_top_up":     {method: http.MethodPatch, path: "/api/billing/auto-top-up"},
	"setup_auto_top_up": {method: http.MethodPost, path: "/api/billing/auto-top-up/setup",
		required: []string{"threshold_units", "top_up_cents", "monthly_limit_cents", "consent"}},
	"get_email_bonus": {method: http.MethodGet, path: "/api/keys/email-bonus"},
	"find_tools":      {method: http.MethodPost, path: "/api/tools"},
	"submit_feedback": {method: http.MethodPost, path: "/api/feedback/{token}", required: []string{"token", "rating"}},
}

var litescrapeToolSpecs = map[string]litescrapeSpec{
	"airbnb_search":                 {path: "/api/airbnb/search", required: []string{}},
	"aliexpress_product":            {path: "/api/aliexpress/product", required: []string{"url"}},
	"aliexpress_search":             {path: "/api/aliexpress/search", required: []string{"query"}},
	"amazon_autocomplete":           {path: "/api/amazon/autocomplete", required: []string{"k"}},
	"amazon_featured_reviews":       {path: "/api/amazon/featured-reviews", required: []string{"asin"}},
	"amazon_media_reviews":          {path: "/api/amazon/media-reviews", required: []string{}},
	"amazon_product":                {path: "/api/amazon/product", required: []string{"asin"}},
	"amazon_search":                 {path: "/api/amazon/search", required: []string{}},
	"apartments_property":           {path: "/api/apartments/property", required: []string{"url"}},
	"apartments_search":             {path: "/api/apartments/search", required: []string{"url"}},
	"apple_app_store_product":       {path: "/api/apple/app-store/product", required: []string{"product_id"}},
	"apple_app_store_reviews":       {path: "/api/apple/app-store/reviews", required: []string{"product_id"}},
	"apple_app_store_search":        {path: "/api/apple/app-store/search", required: []string{"term"}},
	"apple_maps_places":             {path: "/api/apple/maps/places", required: []string{"muid"}},
	"apple_maps_reviews":            {path: "/api/apple/maps/reviews", required: []string{"muid"}},
	"ashby_search":                  {path: "/api/ashby/search", required: []string{"board"}},
	"baidu_search":                  {path: "/api/baidu/search", required: []string{"q"}},
	"bestbuy_product":               {path: "/api/bestbuy/product", required: []string{"url"}},
	"bestbuy_search":                {path: "/api/bestbuy/search", required: []string{"query"}},
	"bing_images":                   {path: "/api/bing/images", required: []string{"q"}},
	"bing_maps":                     {path: "/api/bing/maps", required: []string{}},
	"bing_product":                  {path: "/api/bing/product", required: []string{"product_token"}},
	"bing_search":                   {path: "/api/bing/search", required: []string{"q"}},
	"bing_shopping":                 {path: "/api/bing/shopping", required: []string{"q"}},
	"brave_ai_mode":                 {path: "/api/brave/ai-mode", required: []string{"q"}},
	"brave_search":                  {path: "/api/brave/search", required: []string{"q"}},
	"copilot_chat_completions":      {path: "/api/copilot/chat/completions", required: []string{"role", "content"}},
	"duckduckgo_maps":               {path: "/api/duckduckgo/maps", required: []string{"q"}},
	"duckduckgo_search":             {path: "/api/duckduckgo/search", required: []string{"q"}},
	"ebay_product":                  {path: "/api/ebay/product", required: []string{"product_id"}},
	"ebay_search":                   {path: "/api/ebay/search", required: []string{}},
	"ebay_seller":                   {path: "/api/ebay/seller", required: []string{"seller_id", "type"}},
	"etsy_product":                  {path: "/api/etsy/product", required: []string{"url"}},
	"etsy_search":                   {path: "/api/etsy/search", required: []string{"query"}},
	"eventbrite_search":             {path: "/api/eventbrite/search", required: []string{}},
	"facebook_hashtag_posts":        {path: "/api/facebook/hashtag-posts", required: []string{"tag"}},
	"facebook_marketplace_browse":   {path: "/api/facebook/marketplace-browse", required: []string{}},
	"facebook_page_posts":           {path: "/api/facebook/page-posts", required: []string{"handle"}},
	"facebook_post":                 {path: "/api/facebook/post", required: []string{"url"}},
	"facebook_reel":                 {path: "/api/facebook/reel", required: []string{"url"}},
	"facebook_search_pages":         {path: "/api/facebook/search-pages", required: []string{"query"}},
	"facebook_search_profiles":      {path: "/api/facebook/search-profiles", required: []string{"query"}},
	"glassdoor_search":              {path: "/api/glassdoor/search", required: []string{}},
	"google_ads":                    {path: "/api/google/ads", required: []string{"q", "location"}},
	"google_ai_mode":                {path: "/api/google/ai-mode", required: []string{"q"}},
	"google_ai_overview":            {path: "/api/google/ai-overview", required: []string{}},
	"google_contributor_reviews":    {path: "/api/google/contributor-reviews", required: []string{"contributor_id"}},
	"google_gemini":                 {path: "/api/google/gemini", required: []string{"prompt"}},
	"google_images":                 {path: "/api/google/images", required: []string{"q"}},
	"google_jobs":                   {path: "/api/google/jobs", required: []string{"q"}},
	"google_local":                  {path: "/api/google/local", required: []string{"q"}},
	"google_maps":                   {path: "/api/google/maps", required: []string{}},
	"google_maps_photo_meta":        {path: "/api/google/maps/photo-meta", required: []string{"data_id"}},
	"google_maps_popular_times":     {path: "/api/google/maps/popular-times", required: []string{"place_id"}},
	"google_maps_posts":             {path: "/api/google/maps/posts", required: []string{"data_id"}},
	"google_play_apps":              {path: "/api/google/play/apps", required: []string{}},
	"google_play_books":             {path: "/api/google/play/books", required: []string{}},
	"google_play_games":             {path: "/api/google/play/games", required: []string{}},
	"google_play_movies":            {path: "/api/google/play/movies", required: []string{}},
	"google_play_product":           {path: "/api/google/play/product", required: []string{"product_id"}},
	"google_play_reviews":           {path: "/api/google/play/reviews", required: []string{"product_id"}},
	"google_reviews":                {path: "/api/google/reviews", required: []string{}},
	"google_search":                 {path: "/api/google/search", required: []string{}},
	"google_shopping":               {path: "/api/google/shopping", required: []string{}},
	"google_shopping_merchant_urls": {path: "/api/google/shopping/merchant-urls", required: []string{"headline_offer_docid", "merchant"}},
	"google_shopping_product":       {path: "/api/google/shopping/product", required: []string{}},
	"homedepot_product":             {path: "/api/homedepot/product", required: []string{"url"}},
	"homedepot_search":              {path: "/api/homedepot/search", required: []string{"query"}},
	"homes_property":                {path: "/api/homes/property", required: []string{"url"}},
	"homes_search":                  {path: "/api/homes/search", required: []string{"url"}},
	"ikea_product":                  {path: "/api/ikea/product", required: []string{"url"}},
	"ikea_search":                   {path: "/api/ikea/search", required: []string{"query"}},
	"indeed_search":                 {path: "/api/indeed/search", required: []string{}},
	"instagram_embed":               {path: "/api/instagram/embed", required: []string{"handle"}},
	"instagram_post":                {path: "/api/instagram/post", required: []string{"url"}},
	"instagram_posts":               {path: "/api/instagram/posts", required: []string{"handle"}},
	"instagram_profile":             {path: "/api/instagram/profile", required: []string{"handle"}},
	"instagram_profile_post_count":  {path: "/api/instagram/profile-post-count", required: []string{"handle"}},
	"instagram_search_popular":      {path: "/api/instagram/search-popular", required: []string{"query"}},
	"kroger_product":                {path: "/api/kroger/product", required: []string{"url"}},
	"kroger_search":                 {path: "/api/kroger/search", required: []string{"query"}},
	"levels_search":                 {path: "/api/levels/search", required: []string{}},
	"naver_ai_overview":             {path: "/api/naver/ai-overview", required: []string{}},
	"naver_search":                  {path: "/api/naver/search", required: []string{"query"}},
	"realtor_property":              {path: "/api/realtor/property", required: []string{"url"}},
	"realtor_search":                {path: "/api/realtor/search", required: []string{"url"}},
	"redfin_property":               {path: "/api/redfin/property", required: []string{"url"}},
	"redfin_search":                 {path: "/api/redfin/search", required: []string{}},
	"sprouts_product":               {path: "/api/sprouts/product", required: []string{"url"}},
	"sprouts_search":                {path: "/api/sprouts/search", required: []string{"query"}},
	"target_product":                {path: "/api/target/product", required: []string{"url"}},
	"target_search":                 {path: "/api/target/search", required: []string{"query"}},
	"tiktok_collection_videos":      {path: "/api/tiktok/collection-videos", required: []string{}},
	"tiktok_comment_replies":        {path: "/api/tiktok/comment-replies", required: []string{"comment_id"}},
	"tiktok_comments":               {path: "/api/tiktok/comments", required: []string{}},
	"tiktok_followers":              {path: "/api/tiktok/followers", required: []string{}},
	"tiktok_following":              {path: "/api/tiktok/following", required: []string{}},
	"tiktok_live":                   {path: "/api/tiktok/live", required: []string{"room_id"}},
	"tiktok_profile":                {path: "/api/tiktok/profile", required: []string{}},
	"tiktok_profile_videos":         {path: "/api/tiktok/profile-videos", required: []string{}},
	"tiktok_search_hashtag":         {path: "/api/tiktok/search-hashtag", required: []string{"hashtag"}},
	"tiktok_search_keyword":         {path: "/api/tiktok/search-keyword", required: []string{"query"}},
	"tiktok_search_suggestions":     {path: "/api/tiktok/search-suggestions", required: []string{"query"}},
	"tiktok_search_top":             {path: "/api/tiktok/search-top", required: []string{"query"}},
	"tiktok_song":                   {path: "/api/tiktok/song", required: []string{"clip_id"}},
	"tiktok_song_videos":            {path: "/api/tiktok/song-videos", required: []string{"clip_id"}},
	"tiktok_transcript":             {path: "/api/tiktok/transcript", required: []string{}},
	"tiktok_trending_feed":          {path: "/api/tiktok/trending-feed", required: []string{}},
	"tiktok_user_live":              {path: "/api/tiktok/user-live", required: []string{"handle"}},
	"tiktok_video":                  {path: "/api/tiktok/video", required: []string{}},
	"tripadvisor_place":             {path: "/api/tripadvisor/place", required: []string{"place_id"}},
	"tripadvisor_reviews":           {path: "/api/tripadvisor/reviews", required: []string{"place_id"}},
	"tripadvisor_search":            {path: "/api/tripadvisor/search", required: []string{"q"}},
	"walmart_product":               {path: "/api/walmart/product", required: []string{"url"}},
	"walmart_search":                {path: "/api/walmart/search", required: []string{"query"}},
	"wayfair_product":               {path: "/api/wayfair/product", required: []string{"url"}},
	"wayfair_search":                {path: "/api/wayfair/search", required: []string{"query"}},
	"web_fetch":                     {path: "/api/web/fetch", required: []string{"width", "height"}},
	"web_screenshot":                {path: "/api/web/screenshot", required: []string{"width", "height"}},
	"wholefoods_product":            {path: "/api/wholefoods/product", required: []string{"url"}},
	"wholefoods_search":             {path: "/api/wholefoods/search", required: []string{"query"}},
	"x_community":                   {path: "/api/x/community", required: []string{"community_id"}},
	"x_community_posts":             {path: "/api/x/community-posts", required: []string{"community_id"}},
	"x_post":                        {path: "/api/x/post", required: []string{"post_id"}},
	"x_profile":                     {path: "/api/x/profile", required: []string{"username"}},
	"x_user_posts":                  {path: "/api/x/user-posts", required: []string{"username"}},
	"yahoo_images":                  {path: "/api/yahoo/images", required: []string{"p"}},
	"yahoo_search":                  {path: "/api/yahoo/search", required: []string{"p"}},
	"yandex_images":                 {path: "/api/yandex/images", required: []string{}},
	"yandex_search":                 {path: "/api/yandex/search", required: []string{"text"}},
	"yelp_place":                    {path: "/api/yelp/place", required: []string{"place_id"}},
	"yelp_reviews":                  {path: "/api/yelp/reviews", required: []string{"place_id"}},
	"yelp_search":                   {path: "/api/yelp/search", required: []string{"find_loc"}},
	"youtube_channel":               {path: "/api/youtube/channel", required: []string{}},
	"youtube_search":                {path: "/api/youtube/search", required: []string{}},
	"zillow_locations":              {path: "/api/zillow/locations", required: []string{}},
	"zillow_property":               {path: "/api/zillow/property", required: []string{}},
	"zillow_search":                 {path: "/api/zillow/search", required: []string{}},
	"ziprecruiter_search":           {path: "/api/ziprecruiter/search", required: []string{"q", "location"}},
}

type litescrapeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewLitescrapeExecutor() *litescrapeExecutor {
	return &litescrapeExecutor{client: http.DefaultClient, baseURL: litescrapeAPIBaseURL}
}

func (e *litescrapeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	name := strings.TrimPrefix(req.ActionID, "litescrape.")
	spec, method, ok := litescrapeResolveSpec(name)
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Litescrape", providers.APIKeyHeader("authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	if err := litescrapeValidateInput(name, req.Input); err != nil {
		return nil, err
	}

	path := spec.path
	body := map[string]any{}
	for key, value := range req.Input {
		if value != nil {
			body[key] = value
		}
	}
	for _, key := range []string{"job_id", "token"} {
		placeholder := "{" + key + "}"
		if !strings.Contains(path, placeholder) {
			continue
		}
		value := providers.ProviderOptionalString(body, key)
		if value == "." || value == ".." || value == "" || strings.ContainsAny(value, "/\\") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Invalid path identifier %s.", key)
		}
		path = strings.ReplaceAll(path, placeholder, providers.JSEncode(value))
		delete(body, key)
	}

	async := strings.HasSuffix(path, "/async")
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if name == "submit_feedback" {
		delete(headers, auth.HeaderName)
	}
	var payload any
	query := url.Values{}
	if async {
		bodyMap, ok := req.Input["body"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "body must be an object for asynchronous submission.")
		}
		payload = bodyMap
		headers["Idempotency-Key"] = providers.ProviderOptionalString(req.Input, "idempotencyKey")
		if headers["Idempotency-Key"] == "" {
			headers["Idempotency-Key"] = litescrapeUUID()
		}
		if batchID := providers.ProviderOptionalString(req.Input, "batchId"); batchID != "" {
			headers["X-Litescrape-Batch-Id"] = batchID
		}
		if batchSize, ok, err := providers.ProviderOptionalInt(req.Input, "batchSize"); err != nil {
			return nil, err
		} else if ok {
			headers["X-Litescrape-Batch-Size"] = strconv.Itoa(batchSize)
		}
	} else if method == http.MethodGet {
		for key, value := range body {
			query.Set(key, providers.ProviderStringValue(value))
		}
	} else {
		if name == "disable_auto_top_up" {
			payload = map[string]any{"enabled": false}
		} else {
			payload = body
		}
		if timeout, ok := body["timeout"]; ok {
			query.Set("timeout", providers.ProviderStringValue(timeout))
			delete(body, "timeout")
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: payload,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	result, parseErr := providers.ProviderJSONObject(raw, "Litescrape response")
	if parseErr != nil {
		if status < 200 || status >= 300 {
			result = map[string]any{"error": strings.TrimSpace(string(raw))}
		} else {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Litescrape response must be a JSON object.")
		}
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(litescrapeErrorMessage(result, status), secret)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	return result, nil
}

func litescrapeResolveSpec(name string) (litescrapeSpec, string, bool) {
	if spec, ok := litescrapeActionSpecs[name]; ok {
		method := spec.method
		if method == "" {
			method = http.MethodPost
		}
		return spec, method, true
	}
	if tool, ok := litescrapeToolSpecs[name]; ok {
		return tool, http.MethodPost, true
	}
	if tool, ok := litescrapeToolSpecs[strings.TrimPrefix(name, "submit_")]; ok && strings.HasPrefix(name, "submit_") {
		return litescrapeSpec{path: tool.path + "/async", required: []string{"body"}}, http.MethodPost, true
	}
	return litescrapeSpec{}, "", false
}

func litescrapeValidateInput(name string, input map[string]any) error {
	spec, _, _ := litescrapeResolveSpec(name)
	for _, key := range spec.required {
		value, ok := input[key]
		if !ok || value == nil {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required for %s.", key, name)
		}
		if key == "body" {
			if _, isObject := value.(map[string]any); !isObject {
				return contract.Errorf(contract.ErrInvalidInput, "%s must be an object for %s.", key, name)
			}
		} else if providers.ProviderStringValue(value) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required for %s.", key, name)
		}
	}
	if name == "google_search" || name == "submit_google_search" {
		search := input
		if name == "submit_google_search" {
			search, _ = input["body"].(map[string]any)
		}
		hasQuery := false
		for _, key := range []string{"q", "ludocid", "kgmid", "page_token"} {
			if providers.ProviderOptionalString(search, key) != "" {
				hasQuery = true
			}
		}
		if !hasQuery {
			return contract.Errorf(contract.ErrInvalidInput, "Provide q, ludocid, kgmid or page_token.")
		}
		if providers.ProviderOptionalString(search, "page_token") != "" {
			for key, value := range search {
				if key != "page_token" && key != "timeout" && value != nil {
					return contract.Errorf(contract.ErrInvalidInput, "Send page_token without other search parameters.")
				}
			}
		}
	}
	if name == "find_tools" && providers.ProviderOptionalString(input, "q") == "" {
		if _, ok := input["names"]; !ok {
			return contract.Errorf(contract.ErrInvalidInput, "Provide q or names.")
		}
	}
	if name == "setup_auto_top_up" {
		limit, _, _ := providers.ProviderOptionalNumber(input, "monthly_limit_cents")
		topUp, _, _ := providers.ProviderOptionalNumber(input, "top_up_cents")
		if limit < topUp {
			return contract.Errorf(contract.ErrInvalidInput, "monthly_limit_cents must cover one top-up.")
		}
	}
	return nil
}

func litescrapeErrorMessage(payload map[string]any, status int) string {
	parts := []string{}
	for _, key := range []string{"error_code", "error", "message"} {
		if value := providers.ProviderOptionalString(payload, key); value != "" {
			parts = append(parts, value)
		}
	}
	if len(parts) > 0 {
		return "Litescrape request failed: " + strings.Join(parts, ": ")
	}
	return ""
}

func litescrapeUUID() string {
	bytes := make([]byte, 16)
	if _, err := rand.Read(bytes); err != nil {
		return "00000000-0000-0000-0000-000000000000"
	}
	return hex.EncodeToString(bytes)
}
