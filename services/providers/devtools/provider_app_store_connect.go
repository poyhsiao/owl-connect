package devtools

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	appStoreConnectOrigin = "https://api.appstoreconnect.apple.com"
	appStoreConnectLabel  = "App Store Connect"
)

type appStoreConnectExecutor struct {
	client *http.Client
	origin string
	now    func() time.Time
}

func NewAppStoreConnectExecutor() *appStoreConnectExecutor {
	return &appStoreConnectExecutor{client: http.DefaultClient, origin: appStoreConnectOrigin, now: time.Now}
}

type appStoreConnectCredential struct {
	keyID      string
	issuerID   string
	privateKey string
}

func readAppStoreConnectCredential(credentials string) (appStoreConnectCredential, error) {
	values := map[string]string{}
	if strings.TrimSpace(credentials) != "" {
		var raw map[string]any
		if err := json.Unmarshal([]byte(credentials), &raw); err != nil {
			return appStoreConnectCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "App Store Connect Connection credential must be a JSON object.")
		}
		for key, value := range raw {
			if text, ok := value.(string); ok {
				values[key] = strings.TrimSpace(text)
			}
		}
	}
	cred := appStoreConnectCredential{
		keyID:      values["keyId"],
		issuerID:   values["issuerId"],
		privateKey: strings.ReplaceAll(values["privateKey"], `\n`, "\n"),
	}
	if cred.keyID == "" || !strings.Contains(cred.privateKey, "-----BEGIN PRIVATE KEY-----") {
		return appStoreConnectCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "App Store Connect Connection credential needs keyId and a PKCS#8 privateKey.")
	}
	return cred, nil
}

func (e *appStoreConnectExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	cred, err := readAppStoreConnectCredential(req.Credentials)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	method, path, query, body, err := appStoreConnectRoute(req.ActionID, input)
	if err != nil {
		return nil, err
	}
	claims := map[string]any{"aud": "appstoreconnect-v1"}
	if cred.issuerID != "" {
		claims["iss"] = cred.issuerID
	} else {
		claims["sub"] = "user"
	}
	now := time.Now()
	if e.now != nil {
		now = e.now()
	}
	jwt, err := providers.AppleES256JWT(cred.privateKey, cred.keyID, claims, 600, now)
	if err != nil {
		return nil, err
	}
	secrets := []string{cred.privateKey, strings.ReplaceAll(cred.privateKey, "\n", `\n`), jwt}
	headers := map[string]string{
		"accept":        "application/json",
		"authorization": "Bearer " + jwt,
		"user-agent":    providers.ProviderUserAgent,
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	target := strings.TrimRight(e.origin, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	if status < 200 || status >= 300 {
		detail := appStoreConnectErrorText(raw, status)
		return nil, providers.ProviderRedactAll(providers.ProviderStatusError(status, detail), secrets...)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{"ok": true}, nil
	}
	return providers.ProviderJSONValue(raw)
}

type appStoreConnectRouteSpec struct {
	method  string
	path    string
	idField string
	filters map[string]string // input field -> JSON:API query key
}

var appStoreConnectRoutes = map[string]appStoreConnectRouteSpec{
	"list_apps":                          {http.MethodGet, "/v1/apps", "", map[string]string{"bundleId": "filter[bundleId]", "name": "filter[name]", "sku": "filter[sku]", "sort": "sort"}},
	"get_app":                            {http.MethodGet, "/v1/apps/{id}", "appId", nil},
	"list_app_store_versions":            {http.MethodGet, "/v1/apps/{id}/appStoreVersions", "appId", map[string]string{"platform": "filter[platform]", "versionString": "filter[versionString]", "appVersionState": "filter[appVersionState]"}},
	"get_app_store_version":              {http.MethodGet, "/v1/appStoreVersions/{id}", "appStoreVersionId", nil},
	"list_builds":                        {http.MethodGet, "/v1/builds", "", map[string]string{"appId": "filter[app]", "version": "filter[version]", "preReleaseVersion": "filter[preReleaseVersion.version]", "platform": "filter[preReleaseVersion.platform]", "processingState": "filter[processingState]", "sort": "sort"}},
	"get_build":                          {http.MethodGet, "/v1/builds/{id}", "buildId", nil},
	"list_customer_reviews":              {http.MethodGet, "/v1/apps/{id}/customerReviews", "appId", map[string]string{"rating": "filter[rating]", "territory": "filter[territory]", "sort": "sort"}},
	"get_customer_review":                {http.MethodGet, "/v1/customerReviews/{id}", "customerReviewId", nil},
	"list_beta_groups":                   {http.MethodGet, "/v1/betaGroups", "", map[string]string{"appId": "filter[app]", "name": "filter[name]", "isInternalGroup": "filter[isInternalGroup]", "publicLinkEnabled": "filter[publicLinkEnabled]"}},
	"get_beta_group":                     {http.MethodGet, "/v1/betaGroups/{id}", "betaGroupId", nil},
	"create_beta_group":                  {http.MethodPost, "/v1/betaGroups", "", nil},
	"delete_beta_group":                  {http.MethodDelete, "/v1/betaGroups/{id}", "betaGroupId", nil},
	"list_beta_testers":                  {http.MethodGet, "/v1/betaTesters", "", map[string]string{"appId": "filter[apps]", "betaGroupId": "filter[betaGroups]"}},
	"get_beta_tester":                    {http.MethodGet, "/v1/betaTesters/{id}", "betaTesterId", nil},
	"list_users":                         {http.MethodGet, "/v1/users", "", map[string]string{"username": "filter[username]", "roles": "filter[roles]", "visibleAppId": "filter[visibleApps]", "sort": "sort"}},
	"get_user":                           {http.MethodGet, "/v1/users/{id}", "userId", nil},
	"list_review_submissions":            {http.MethodGet, "/v1/reviewSubmissions", "", map[string]string{"appId": "filter[app]"}},
	"get_review_submission":              {http.MethodGet, "/v1/reviewSubmissions/{id}", "reviewSubmissionId", nil},
	"create_review_submission":           {http.MethodPost, "/v1/reviewSubmissions", "", nil},
	"cancel_review_submission":           {http.MethodPost, "/v1/reviewSubmissions/{id}/cancel", "reviewSubmissionId", nil},
	"list_app_infos":                     {http.MethodGet, "/v1/apps/{id}/appInfos", "appId", nil},
	"get_app_info":                       {http.MethodGet, "/v1/appInfos/{id}", "appInfoId", nil},
	"list_in_app_purchases":              {http.MethodGet, "/v1/apps/{id}/inAppPurchasesV2", "appId", nil},
	"get_in_app_purchase":                {http.MethodGet, "/v1/inAppPurchases/{id}", "inAppPurchaseId", nil},
	"list_subscriptions":                 {http.MethodGet, "/v1/apps/{id}/subscriptions", "appId", nil},
	"get_subscription":                   {http.MethodGet, "/v1/subscriptions/{id}", "subscriptionId", nil},
	"list_webhooks":                      {http.MethodGet, "/v1/webhooks", "", nil},
	"get_webhook":                        {http.MethodGet, "/v1/webhooks/{id}", "webhookId", nil},
	"create_webhook":                     {http.MethodPost, "/v1/webhooks", "", nil},
	"delete_webhook":                     {http.MethodDelete, "/v1/webhooks/{id}", "webhookId", nil},
	"list_prices":                        {http.MethodGet, "/v1/appPrices", "", map[string]string{"appId": "filter[app]"}},
	"list_territories":                   {http.MethodGet, "/v1/territories", "", nil},
	"list_app_categories":                {http.MethodGet, "/v1/appCategories", "", nil},
	"list_publishers":                    {http.MethodGet, "/v1/publishers", "", nil},
	"get_app_store_version_localization": {http.MethodGet, "/v1/appStoreVersionLocalizations/{id}", "appStoreVersionLocalizationId", nil},
	"respond_to_customer_review":         {http.MethodPost, "/v1/customerReviewResponses", "", nil},
	"add_beta_testers_to_group":          {http.MethodPost, "/v1/betaGroups/{id}/relationships/betaTesters", "betaGroupId", nil},
}

func appStoreConnectRoute(actionID string, input map[string]any) (string, string, url.Values, any, error) {
	name := strings.TrimPrefix(actionID, "app_store_connect.")
	spec, ok := appStoreConnectRoutes[name]
	if !ok {
		return "", "", nil, nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", actionID)
	}
	query := url.Values{}
	path := spec.path
	if strings.Contains(path, "{id}") {
		id, err := providers.ProviderInputString(input, spec.idField)
		if err != nil {
			return "", "", nil, nil, err
		}
		path = strings.ReplaceAll(path, "{id}", url.PathEscape(id))
	}
	for inputField, queryKey := range spec.filters {
		if value := providers.ProviderOptionalString(input, inputField); value != "" {
			query.Set(queryKey, value)
		} else if value, ok, err := providers.ProviderOptionalBool(input, inputField); err == nil && ok {
			query.Set(queryKey, strconv.FormatBool(value))
		} else if value, ok, err := providers.ProviderOptionalInt(input, inputField); err == nil && ok {
			query.Set(queryKey, strconv.Itoa(value))
		}
	}
	if strings.HasPrefix(name, "list_") {
		if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
			return "", "", nil, nil, err
		} else if ok {
			query.Set("limit", strconv.Itoa(limit))
		}
		if cursor := providers.ProviderOptionalString(input, "cursor"); cursor != "" {
			query.Set("cursor", cursor)
		}
	}
	var body any
	if spec.method == http.MethodPost || spec.method == http.MethodPut || spec.method == http.MethodPatch {
		payload := map[string]any{}
		if data, ok := input["data"]; ok {
			payload["data"] = data
		} else {
			attributes := map[string]any{}
			relationships := map[string]any{}
			for key, value := range input {
				if value == nil || key == "cursor" || key == "limit" {
					continue
				}
				if strings.HasSuffix(key, "Id") || strings.HasSuffix(key, "Ids") {
					relationships[key] = value
				} else {
					attributes[key] = value
				}
			}
			resourceType := strings.TrimSuffix(strings.TrimPrefix(path, "/v1/"), "s")
			item := map[string]any{"type": resourceType}
			if len(attributes) > 0 {
				item["attributes"] = attributes
			}
			if len(relationships) > 0 {
				item["relationships"] = relationships
			}
			payload["data"] = item
		}
		body = payload
	}
	return spec.method, path, query, body, nil
}

func appStoreConnectErrorText(raw []byte, status int) string {
	var payload struct {
		Errors []struct {
			Title  string `json:"title"`
			Detail string `json:"detail"`
		} `json:"errors"`
	}
	_ = json.Unmarshal(raw, &payload)
	parts := make([]string, 0, len(payload.Errors))
	for _, item := range payload.Errors {
		text := strings.TrimSpace(strings.TrimPrefix(item.Title+": "+item.Detail, ": "))
		if text != "" {
			parts = append(parts, text)
		}
	}
	if joined := strings.Join(parts, "; "); joined != "" {
		return joined
	}
	if detail := providers.ProviderJSONErrorMessage(raw, "detail", "message"); detail != "" {
		return detail
	}
	return fmt.Sprintf("%s request failed with HTTP %d", appStoreConnectLabel, status)
}
