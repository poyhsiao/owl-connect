package devtools

import (
	"context"
	"crypto/rand"
	"encoding/hex"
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

const anyapiAPIBaseURL = "https://api.getanyapi.com"

type anyapiOperation struct {
	SKU     string
	Durable bool
}

var anyapiOperations = map[string]anyapiOperation{
	"aliexpress_product":                     {SKU: "aliexpress.product"},
	"aliexpress_reviews":                     {SKU: "aliexpress.reviews"},
	"aliexpress_search":                      {SKU: "aliexpress.search"},
	"asos_product":                           {SKU: "asos.product"},
	"asos_search":                            {SKU: "asos.search"},
	"bestbuy_product":                        {SKU: "bestbuy.product"},
	"bestbuy_reviews":                        {SKU: "bestbuy.reviews"},
	"bestbuy_search":                         {SKU: "bestbuy.search"},
	"bluesky_post":                           {SKU: "bluesky.post"},
	"bluesky_profile":                        {SKU: "bluesky.profile"},
	"bluesky_user_posts":                     {SKU: "bluesky.user_posts"},
	"congress_trades":                        {SKU: "congress.trades"},
	"email_finding_hunter_count":             {SKU: "email_finding.hunter_count"},
	"email_finding_hunter_domain":            {SKU: "email_finding.hunter_domain"},
	"email_finding_zerobounce_domain":        {SKU: "email_finding.zerobounce_domain"},
	"email_verification_allegrow":            {SKU: "email_verification.allegrow"},
	"email_verification_bounceban":           {SKU: "email_verification.bounceban", Durable: true},
	"email_verification_icypeas":             {SKU: "email_verification.icypeas"},
	"email_verification_zerobounce":          {SKU: "email_verification.zerobounce"},
	"email_verification_zerobounce_activity": {SKU: "email_verification.zerobounce_activity"},
	"facebook_events":                        {SKU: "facebook.events"},
	"facebook_followers":                     {SKU: "facebook.followers"},
	"facebook_marketplace_location_search":   {SKU: "facebook.marketplace_location_search"},
	"facebook_page_lookup":                   {SKU: "facebook.page_lookup"},
	"facebook_search_pages":                  {SKU: "facebook.search_pages"},
	"fiverr_search":                          {SKU: "fiverr.search"},
	"github_repository_readme":               {SKU: "github.repository_readme"},
	"github_trending_developers":             {SKU: "github.trending_developers"},
	"github_trending_repositories":           {SKU: "github.trending_repositories"},
	"github_user_activity":                   {SKU: "github.user_activity"},
	"github_user_contributions":              {SKU: "github.user_contributions"},
	"github_user_followers":                  {SKU: "github.user_followers"},
	"github_user_following":                  {SKU: "github.user_following"},
	"github_user_pull_requests":              {SKU: "github.user_pull_requests"},
	"google_job":                             {SKU: "google.job"},
	"google_jobs":                            {SKU: "google.jobs"},
	"google_hotels_details":                  {SKU: "google_hotels.details"},
	"google_hotels_search":                   {SKU: "google_hotels.search"},
	"hackernews_profile":                     {SKU: "hackernews.profile"},
	"hackernews_story":                       {SKU: "hackernews.story"},
	"hackernews_story_comments":              {SKU: "hackernews.story_comments"},
	"ikea_search":                            {SKU: "ikea.search"},
	"levels_jobs":                            {SKU: "levels.jobs"},
	"linkedin_ads":                           {SKU: "linkedin.ads"},
	"linkedin_group":                         {SKU: "linkedin.group"},
	"linkedin_group_posts":                   {SKU: "linkedin.group_posts"},
	"linkedin_search_groups":                 {SKU: "linkedin.search_groups"},
	"linkedin_search_services":               {SKU: "linkedin.search_services"},
	"linktree_profile":                       {SKU: "linktree.profile"},
	"naver_blog_search":                      {SKU: "naver.blog_search"},
	"nextdoor_business":                      {SKU: "nextdoor.business"},
	"nextdoor_search":                        {SKU: "nextdoor.search"},
	"pexels_search_photos":                   {SKU: "pexels.search_photos"},
	"property_records_enformion":             {SKU: "property_records.enformion"},
	"redfin_property":                        {SKU: "redfin.property"},
	"redfin_search":                          {SKU: "redfin.search"},
	"samsclub_product":                       {SKU: "samsclub.product"},
	"samsclub_search":                        {SKU: "samsclub.search"},
	"slickdeals_deal":                        {SKU: "slickdeals.deal"},
	"slickdeals_search":                      {SKU: "slickdeals.search"},
	"snapchat_profile":                       {SKU: "snapchat.profile"},
	"spotify_album":                          {SKU: "spotify.album"},
	"spotify_artist":                         {SKU: "spotify.artist"},
	"spotify_play_count":                     {SKU: "spotify.play_count"},
	"spotify_podcast":                        {SKU: "spotify.podcast"},
	"spotify_podcast_episodes":               {SKU: "spotify.podcast_episodes"},
	"spotify_search":                         {SKU: "spotify.search"},
	"spotify_track":                          {SKU: "spotify.track"},
	"target_product":                         {SKU: "target.product"},
	"target_reviews":                         {SKU: "target.reviews"},
	"target_search":                          {SKU: "target.search"},
	"tripadvisor_reviews":                    {SKU: "tripadvisor.reviews"},
	"tripadvisor_search":                     {SKU: "tripadvisor.search"},
	"truthsocial_post":                       {SKU: "truthsocial.post"},
	"truthsocial_profile":                    {SKU: "truthsocial.profile"},
	"unsplash_search_photos":                 {SKU: "unsplash.search_photos"},
	"yelp_search":                            {SKU: "yelp.search"},
	"zillow_agent":                           {SKU: "zillow.agent"},
}

// anyapiExecutor implements the AnyAPI data operations, durable request
// polling and cached-result reshaping.
type anyapiExecutor struct {
	client *http.Client
	// baseURL overrides the API host in tests.
	baseURL string
}

func NewAnyapiExecutor() *anyapiExecutor {
	return &anyapiExecutor{client: http.DefaultClient}
}

type anyapiResponse struct {
	payload             map[string]any
	status              int
	idempotencyReplayed any
	requestID           string
}

func (e *anyapiExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !strings.HasPrefix(req.ActionID, "anyapi.") {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	name := strings.TrimPrefix(req.ActionID, "anyapi.")
	operation, isOperation := anyapiOperations[name]
	switch name {
	case "get_balance", "get_request", "get_result":
	default:
		if !isOperation {
			return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
		}
	}

	auth, err := providers.ResolveAPIKey(req.Credentials, "AnyAPI", providers.APIKeyHeader("X-API-Key", ""))
	if err != nil {
		return nil, err
	}

	switch name {
	case "get_balance":
		response, err := e.request(ctx, auth, http.MethodGet, "/v1/balance", nil, nil, "", false)
		if err != nil {
			return nil, err
		}

		return response.payload, nil
	case "get_request":
		requestID, err := providers.ProviderInputString(req.Input, "requestId")
		if err != nil {
			return nil, err
		}
		response, err := e.request(ctx, auth, http.MethodGet, "/v1/requests/"+providers.JSEncode(requestID), nil, nil, "", false)
		if err != nil {
			return nil, err
		}

		return response.payload, nil
	case "get_result":
		resultID, err := providers.ProviderInputString(req.Input, "resultId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		for key, value := range req.Input {
			if key == "resultId" {
				continue
			}
			if text, ok := anyapiQueryValue(value); ok {
				query.Set(key, text)
			}
		}
		response, err := e.request(ctx, auth, http.MethodGet, "/v1/results/"+providers.JSEncode(resultID), query, nil, "", false)
		if err != nil {
			return nil, err
		}

		return response.payload, nil
	default:
		return e.runOperation(ctx, req, auth, name, operation)
	}
}

func (e *anyapiExecutor) runOperation(ctx context.Context, req contract.ExecuteRequest, auth providers.APIKeyAuth, name string, operation anyapiOperation) (any, error) {
	body := make(map[string]any, len(req.Input))
	for key, value := range req.Input {
		if key != "requestOptions" {
			body[key] = value
		}
	}
	query := url.Values{}
	idempotencyKey := ""
	if options, ok := req.Input["requestOptions"].(map[string]any); ok {
		for key, value := range options {
			if key == "idempotencyKey" {
				idempotencyKey, _ = value.(string)
				continue
			}
			if text, ok := anyapiQueryValue(value); ok {
				query.Set(key, text)
			}
		}
	}
	if idempotencyKey == "" {
		idempotencyKey = anyapiUUIDv7()
	}

	response, err := e.request(ctx, auth, http.MethodPost, "/v1/run/"+operation.SKU, query, body, idempotencyKey, operation.Durable)
	if err != nil {
		return nil, err
	}
	if operation.Durable {
		if response.status == http.StatusAccepted {
			if id, _ := response.payload["requestId"].(string); id == "" {
				return nil, contract.Errorf(contract.ErrProviderRequest, "AnyAPI accepted a request without its requestId.")
			}
			out := anyapiCopy(response.payload)
			out["idempotencyKey"] = idempotencyKey
			out["idempotencyReplayed"] = response.idempotencyReplayed

			return out, nil
		}

		return map[string]any{
			"requestId":           response.requestID,
			"sku":                 operation.SKU,
			"status":              "succeeded",
			"result":              response.payload,
			"idempotencyKey":      idempotencyKey,
			"idempotencyReplayed": response.idempotencyReplayed,
		}, nil
	}

	out := anyapiCopy(response.payload)
	requestID, _ := response.payload["requestId"].(string)
	if requestID == "" {
		requestID = response.requestID
	}
	if requestID != "" {
		out["requestId"] = requestID
	}
	out["idempotencyKey"] = idempotencyKey
	out["idempotencyReplayed"] = response.idempotencyReplayed

	return out, nil
}

func (e *anyapiExecutor) request(ctx context.Context, auth providers.APIKeyAuth, method, path string, query url.Values, body any, idempotencyKey string, durable bool) (*anyapiResponse, error) {
	target := e.baseURL
	if target == "" {
		target = anyapiAPIBaseURL
	}
	target += path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	header := http.Header{}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	if idempotencyKey != "" {
		headers["Idempotency-Key"] = idempotencyKey
	}
	if durable {
		headers["Prefer"] = "respond-async"
	}
	call := providers.ProviderCall{
		Method:         method,
		URL:            target,
		Headers:        headers,
		ResponseHeader: &header,
	}
	if body != nil {
		call.Body = body
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, auth.HeaderValue)
	}

	var payload any
	if text := strings.TrimSpace(string(raw)); text != "" {
		if err := json.Unmarshal(raw, &payload); err != nil {
			if status >= 200 && status < 300 {
				return nil, contract.Errorf(contract.ErrProviderRequest, "AnyAPI returned invalid JSON.")
			}
			payload = nil
		}
	}
	replayed := any(nil)
	switch header.Get("Idempotency-Replayed") {
	case "true":
		replayed = true
	case "false":
		replayed = false
	}
	if status < 200 || status >= 300 {
		record, _ := payload.(map[string]any)
		message := ""
		if text, ok := record["error"].(string); ok {
			message = text
		}
		if message == "" {
			message = fmt.Sprintf("AnyAPI request failed with status %d", status)
		}

		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(message, auth.HeaderValue))
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "AnyAPI response must be an object.")
	}

	return &anyapiResponse{
		payload:             record,
		status:              status,
		idempotencyReplayed: replayed,
		requestID:           header.Get("X-Anyapi-Request-Id"),
	}, nil
}

func anyapiCopy(record map[string]any) map[string]any {
	out := make(map[string]any, len(record)+2)
	for key, value := range record {
		out[key] = value
	}

	return out
}

func anyapiQueryValue(value any) (string, bool) {
	switch typed := value.(type) {
	case string:
		return typed, true
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), true
	case int:
		return strconv.Itoa(typed), true
	case bool:
		return strconv.FormatBool(typed), true
	default:
		return "", false
	}
}

// anyapiUUIDv7 builds a time-ordered UUID for the idempotency key.
func anyapiUUIDv7() string {
	var bytes [16]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return providers.RandomUUID()
	}
	milliseconds := uint64(time.Now().UnixMilli())
	bytes[0] = byte(milliseconds >> 40)
	bytes[1] = byte(milliseconds >> 32)
	bytes[2] = byte(milliseconds >> 24)
	bytes[3] = byte(milliseconds >> 16)
	bytes[4] = byte(milliseconds >> 8)
	bytes[5] = byte(milliseconds)
	bytes[6] = (bytes[6] & 0x0f) | 0x70
	bytes[8] = (bytes[8] & 0x3f) | 0x80

	return fmt.Sprintf("%s-%s-%s-%s-%s",
		hex.EncodeToString(bytes[0:4]), hex.EncodeToString(bytes[4:6]), hex.EncodeToString(bytes[6:8]),
		hex.EncodeToString(bytes[8:10]), hex.EncodeToString(bytes[10:16]))
}

// anyapiProxy forwards caller requests to the AnyAPI host with the
// connection's key, reusing the bounded generic proxy.
type anyapiProxy struct{}

func NewAnyapiProxy() *anyapiProxy {
	return &anyapiProxy{}
}

func (p *anyapiProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	apiKey, err := providers.ParseAPIKeyCredential(req.Credentials, "AnyAPI")
	if err != nil {
		return nil, err
	}
	forwarded, err := json.Marshal(map[string]string{"baseUrl": anyapiAPIBaseURL, "apiKey": apiKey})
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The AnyAPI Connection credential is invalid.")
	}
	req.Credentials = string(forwarded)
	headers := map[string]string{"X-API-Key": apiKey}
	if len(req.Headers["accept"]) == 0 {
		headers["accept"] = "application/json"
	}
	if len(req.Headers["user-agent"]) == 0 {
		headers["user-agent"] = providers.ProviderUserAgent
	}
	forward := &providers.HTTPProxyExecutor{
		MaxResponseBytes: contract.DefaultProxyMaxResponseBytes,
		Headers: func(string) map[string]string {
			return headers
		},
	}

	return forward.Proxy(ctx, req)
}
