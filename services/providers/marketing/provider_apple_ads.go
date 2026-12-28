package marketing

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	appleAdsOrigin      = "https://api.ads.apple.com"
	appleAdsTokenOrigin = "https://appleid.apple.com"
	appleAdsLabel       = "Apple Ads"
)

type appleAdsExecutor struct {
	client      *http.Client
	origin      string
	tokenOrigin string
	now         func() time.Time
}

func NewAppleAdsExecutor() *appleAdsExecutor {
	return &appleAdsExecutor{
		client:      http.DefaultClient,
		origin:      appleAdsOrigin,
		tokenOrigin: appleAdsTokenOrigin,
		now:         time.Now,
	}
}

type appleAdsCredential struct {
	clientID    string
	teamID      string
	keyID       string
	privateKey  string
	adAccountID string
}

func readAppleAdsCredential(credentials string) (appleAdsCredential, error) {
	values := map[string]string{}
	if strings.TrimSpace(credentials) != "" {
		var raw map[string]any
		if err := json.Unmarshal([]byte(credentials), &raw); err != nil {
			return appleAdsCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "Apple Ads Connection credential must be a JSON object.")
		}
		for key, value := range raw {
			if text, ok := value.(string); ok {
				values[key] = strings.TrimSpace(text)
			}
		}
	}
	cred := appleAdsCredential{
		clientID:    values["clientId"],
		teamID:      values["teamId"],
		keyID:       values["keyId"],
		privateKey:  strings.ReplaceAll(values["privateKey"], `\n`, "\n"),
		adAccountID: values["adAccountId"],
	}
	if cred.clientID == "" || cred.teamID == "" || cred.keyID == "" ||
		(!strings.Contains(cred.privateKey, "-----BEGIN PRIVATE KEY-----") && !strings.Contains(cred.privateKey, "-----BEGIN EC PRIVATE KEY-----")) {
		return appleAdsCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "Apple Ads Connection credential needs clientId, teamId, keyId and an EC privateKey.")
	}
	return cred, nil
}

func (e *appleAdsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	cred, err := readAppleAdsCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method, path, body, err := appleAdsRoute(req.ActionID, input)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	if e.now != nil {
		now = e.now()
	}
	secret, err := providers.AppleES256JWT(cred.privateKey, cred.keyID, map[string]any{
		"sub": cred.clientID, "iss": cred.teamID, "aud": "https://appleid.apple.com",
	}, 300, now)
	if err != nil {
		return nil, err
	}
	secrets := []string{cred.privateKey, strings.ReplaceAll(cred.privateKey, "\n", `\n`), secret}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    strings.TrimRight(e.tokenOrigin, "/") + "/auth/oauth2/token",
		Form: url.Values{
			"grant_type":    {"client_credentials"},
			"client_id":     {cred.clientID},
			"client_secret": {secret},
			"scope":         {"searchadsorg"},
		},
		Headers: map[string]string{"accept": "application/json", "user-agent": providers.ProviderUserAgent},
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	var token struct {
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(raw, &token); err != nil || token.AccessToken == "" {
		detail := providers.ProviderJSONErrorMessage(raw, "error_description", "error")
		if detail == "" {
			detail = fmt.Sprintf("%s token request failed with HTTP %d", appleAdsLabel, status)
		}
		return nil, providers.ProviderRedactAll(providers.ProviderStatusError(status, detail), secrets...)
	}
	secrets = append(secrets, token.AccessToken)

	headers := map[string]string{
		"accept":        "application/json",
		"authorization": "Bearer " + token.AccessToken,
		"user-agent":    providers.ProviderUserAgent,
	}
	adAccountID := providers.ProviderOptionalString(input, "adAccountId")
	if adAccountID == "" {
		adAccountID = cred.adAccountID
	}
	if adAccountID != "" {
		headers["x-ap-context"] = "adAccountId=" + adAccountID
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	target := strings.TrimRight(e.origin, "/") + path
	raw, status, err = providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Apple Ads returned an invalid JSON response."), secrets...)
	}
	if status < 200 || status >= 300 || (payload["success"] != nil && payload["success"] != true) {
		detail := providers.ProviderJSONErrorMessage(raw, "message", "error", "detail")
		if detail == "" {
			detail = fmt.Sprintf("%s request failed with HTTP %d", appleAdsLabel, status)
		}
		return nil, providers.ProviderRedactAll(providers.ProviderStatusError(status, detail), secrets...)
	}
	return payload, nil
}

// appleAdsResource maps action names to an Apple Ads REST endpoint.
type appleAdsResource struct {
	method     string
	path       string
	idField    string
	bodyFormat string // "body" (whole input), "query", or "" (no body)
}

func appleAdsRoute(actionID string, input map[string]any) (string, string, any, error) {
	name := strings.TrimPrefix(actionID, "apple_ads.")
	fixed := map[string]appleAdsResource{
		"get_me":                               {http.MethodGet, "/v1/me", "", ""},
		"get_user_acls":                        {http.MethodGet, "/v1/acls", "", ""},
		"get_advertiser_resources":             {http.MethodGet, "/v1/advertiser-resources", "", ""},
		"search_apps":                          {http.MethodPost, "/v1/search/apps", "", "query"},
		"get_app_rejection_reasons":            {http.MethodPost, "/v1/rejection-reasons/apps", "", "query"},
		"query_app_rejection_reasons":          {http.MethodPost, "/v1/rejection-reasons/apps", "", "query"},
		"query_supported_app_languages":        {http.MethodPost, "/v1/metadata/apps/supported-languages/query", "", "body"},
		"query_app_eligibilities":              {http.MethodPost, "/v1/eligibilities/apps/query", "", "body"},
		"query_product_page_locale_details":    {http.MethodPost, "/v1/product-pages/locales/query", "", "body"},
		"query_app_locale_details":             {http.MethodPost, "/v1/apps/locales/query", "", "body"},
		"query_brand_rejection_reasons":        {http.MethodPost, "/v1/rejection-reasons/business-brands", "", "body"},
		"query_geo_locations":                  {http.MethodPost, "/v1/search/geo", "", "query"},
		"search_geo_locations":                 {http.MethodPost, "/v1/search/geo", "", "query"},
		"query_impression_share":               {http.MethodPost, "/v1/insights/apps/impression-share/query", "", "body"},
		"query_search_term_popularity":         {http.MethodPost, "/v1/insights/apps/search-term-popularity/query", "", "body"},
		"query_target_cpa_recommendations":     {http.MethodPost, "/v1/recommendations/target-cpas/query", "", "body"},
		"query_daily_budget_recommendations":   {http.MethodPost, "/v1/recommendations/daily-budgets/query", "", "body"},
		"apply_target_cpa_recommendations":     {http.MethodPost, "/v1/recommendations/target-cpas", "", "body"},
		"dismiss_target_cpa_recommendations":   {http.MethodDelete, "/v1/recommendations/target-cpas", "", "body"},
		"apply_daily_budget_recommendations":   {http.MethodPost, "/v1/recommendations/daily-budgets", "", "body"},
		"dismiss_daily_budget_recommendations": {http.MethodDelete, "/v1/recommendations/daily-budgets", "", "body"},
		"query_keyword_suggestions":            {http.MethodPost, "/v1/suggestions/keywords/query", "", "body"},
		"query_phrase_suggestions":             {http.MethodPost, "/v1/suggestions/phrases/query", "", "body"},
		"query_category_suggestions":           {http.MethodPost, "/v1/suggestions/categories/query", "", "body"},
		"query_target_cpa_suggestion":          {http.MethodPost, "/v1/suggestions/target-cpas/query", "", "body"},
		"query_change_history":                 {http.MethodPost, "/v1/change-history/query", "", "body"},
		"get_change_history_detail":            {http.MethodGet, "/v1/change-history", "changeHistoryId", ""},
		"bulk_create_keywords":                 {http.MethodPost, "/v1/keywords/bulk", "", "body"},
		"bulk_update_keywords":                 {http.MethodPut, "/v1/keywords/bulk", "", "body"},
		"bulk_create_negative_keywords":        {http.MethodPost, "/v1/negative-keywords/bulk", "", "body"},
		"bulk_update_negative_keywords":        {http.MethodPut, "/v1/negative-keywords/bulk", "", "body"},
	}
	collections := map[string]struct {
		path    string
		idField string
	}{
		"campaigns":           {"/v1/campaigns", "campaignId"},
		"ad_groups":           {"/v1/adgroups", "adGroupId"},
		"ads":                 {"/v1/ads", "adId"},
		"creatives":           {"/v1/creatives", "creativeId"},
		"keywords":            {"/v1/keywords", "keywordId"},
		"negative_keywords":   {"/v1/negative-keywords", "negativeKeywordId"},
		"assets":              {"/v1/assets", "assetId"},
		"product_pages":       {"/v1/product-pages", "productPageId"},
		"apps":                {"/v1/apps", "appId"},
		"brands":              {"/v1/business-brands", "brandId"},
		"business_categories": {"/v1/business-categories", "businessCategoryId"},
		"budget_orders":       {"/v1/shared-budgets", "budgetOrderId"},
		"locations":           {"/v1/locations", "locationId"},
		"location_groups":     {"/v1/location-groups", "locationGroupId"},
		"ad_accounts":         {"/v1/ad-accounts", "adAccountId"},
		"orgs":                {"/v1/orgs", "orgId"},
	}
	reports := map[string]string{
		"campaign": "/v1/reports/campaigns", "ad_group": "/v1/reports/adgroups",
		"ad": "/v1/reports/ads", "keyword": "/v1/reports/keywords",
		"search_term":    "/v1/reports/search-terms",
		"brand_campaign": "/v1/reports/brand/campaigns", "brand_ad_group": "/v1/reports/brand/adgroups",
		"brand_ad": "/v1/reports/brand/ads", "brand_keyword": "/v1/reports/brand/keywords",
		"brand_search_term": "/v1/reports/brand/search-terms",
	}
	var spec appleAdsResource
	if r, ok := fixed[name]; ok {
		spec = r
	} else if path, ok := reports[strings.TrimSuffix(strings.TrimPrefix(name, "get_"), "_report")]; ok && strings.HasSuffix(name, "_report") {
		spec = appleAdsResource{http.MethodPost, path, "", "body"}
	} else if name == "get_campaign_limited_status_details" {
		spec = appleAdsResource{http.MethodGet, "/v1/campaigns", "campaignId", ""}
		spec.path += "/{id}/limited-status-details"
	} else if strings.HasPrefix(name, "get_") || strings.HasPrefix(name, "query_") || strings.HasPrefix(name, "create_") || strings.HasPrefix(name, "update_") || strings.HasPrefix(name, "delete_") {
		verb := strings.SplitN(name, "_", 2)[0]
		collection := strings.TrimSuffix(strings.TrimPrefix(name, verb+"_"), "s")
		resource, ok := collections[collection+"s"]
		if !ok {
			resource, ok = collections[collection]
		}
		if !ok {
			return "", "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", actionID)
		}
		spec.path = resource.path
		spec.idField = resource.idField
		switch verb {
		case "get":
			spec.method, spec.path = http.MethodGet, spec.path+"/{id}"
		case "query":
			spec.method, spec.path, spec.bodyFormat = http.MethodPost, spec.path+"/query", "body"
		case "create":
			spec.method, spec.bodyFormat = http.MethodPost, "body"
		case "update":
			spec.method, spec.path, spec.bodyFormat = http.MethodPut, spec.path+"/{id}", "body"
		case "delete":
			spec.method, spec.path = http.MethodDelete, spec.path+"/{id}"
		}
	} else {
		return "", "", nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", actionID)
	}

	if strings.Contains(spec.path, "{id}") {
		id, err := providers.ProviderInputString(input, spec.idField)
		if err != nil {
			return "", "", nil, err
		}
		spec.path = strings.ReplaceAll(spec.path, "{id}", url.PathEscape(id))
	}
	var body any
	if spec.bodyFormat == "body" || spec.bodyFormat == "query" {
		payload := make(map[string]any, len(input))
		for key, value := range input {
			if key != "adAccountId" && value != nil {
				payload[key] = value
			}
		}
		body = payload
	}
	return spec.method, spec.path, body, nil
}
