package ai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	tinyfishMainOrigin    = "https://agent.tinyfish.ai"
	tinyfishSearchOrigin  = "https://api.search.tinyfish.ai"
	tinyfishFetchOrigin   = "https://api.fetch.tinyfish.ai"
	tinyfishBrowserOrigin = "https://api.browser.tinyfish.ai"
)

type tinyfishRoute struct {
	origin       string
	method       string
	path         string
	pathKeys     []string
	queryKeys    []string
	responseType string
}

var tinyfishRoutes = map[string]tinyfishRoute{
	"tinyfish.submit_run":                   {tinyfishMainOrigin, http.MethodPost, "/v1/automation/run-async", nil, nil, ""},
	"tinyfish.submit_run_batch":             {tinyfishMainOrigin, http.MethodPost, "/v1/automation/run-batch", nil, nil, ""},
	"tinyfish.list_runs":                    {tinyfishMainOrigin, http.MethodGet, "/v1/runs", nil, []string{"status", "goal", "created_after", "created_before", "sort_direction", "cursor", "limit"}, ""},
	"tinyfish.get_runs":                     {tinyfishMainOrigin, http.MethodPost, "/v1/runs/batch", nil, nil, ""},
	"tinyfish.cancel_runs":                  {tinyfishMainOrigin, http.MethodPost, "/v1/runs/batch/cancel", nil, nil, ""},
	"tinyfish.get_run":                      {tinyfishMainOrigin, http.MethodGet, "/v1/runs/{id}", []string{"id"}, []string{"screenshots", "html"}, ""},
	"tinyfish.cancel_run":                   {tinyfishMainOrigin, http.MethodPost, "/v1/runs/{id}/cancel", []string{"id"}, nil, ""},
	"tinyfish.get_step_screenshot":          {tinyfishMainOrigin, http.MethodGet, "/v1/runs/{id}/steps/{stepId}/screenshot", []string{"id", "stepId"}, nil, "screenshot"},
	"tinyfish.get_step_html":                {tinyfishMainOrigin, http.MethodGet, "/v1/runs/{id}/steps/{stepId}/html", []string{"id", "stepId"}, nil, "html"},
	"tinyfish.search":                       {tinyfishSearchOrigin, http.MethodGet, "/", nil, nil, ""},
	"tinyfish.list_search_usage":            {tinyfishSearchOrigin, http.MethodGet, "/usage", nil, nil, ""},
	"tinyfish.fetch_urls":                   {tinyfishFetchOrigin, http.MethodPost, "/", nil, nil, ""},
	"tinyfish.list_fetch_usage":             {tinyfishFetchOrigin, http.MethodGet, "/usage", nil, nil, ""},
	"tinyfish.start_research":               {tinyfishMainOrigin, http.MethodPost, "/v1/automation/run-research-async", nil, nil, ""},
	"tinyfish.list_research_runs":           {tinyfishMainOrigin, http.MethodGet, "/v1/research-run", nil, nil, ""},
	"tinyfish.get_research_run":             {tinyfishMainOrigin, http.MethodGet, "/v1/research-run/{research_run_id}", []string{"research_run_id"}, nil, ""},
	"tinyfish.cancel_research_run":          {tinyfishMainOrigin, http.MethodPost, "/v1/research-run/{research_run_id}/cancel", []string{"research_run_id"}, nil, ""},
	"tinyfish.create_monitor":               {tinyfishMainOrigin, http.MethodPost, "/v1/monitors", nil, nil, ""},
	"tinyfish.list_monitors":                {tinyfishMainOrigin, http.MethodGet, "/v1/monitors", nil, nil, ""},
	"tinyfish.get_monitor":                  {tinyfishMainOrigin, http.MethodGet, "/v1/monitors/{id}", []string{"id"}, nil, ""},
	"tinyfish.update_monitor":               {tinyfishMainOrigin, http.MethodPatch, "/v1/monitors/{id}", []string{"id"}, nil, ""},
	"tinyfish.delete_monitor":               {tinyfishMainOrigin, http.MethodDelete, "/v1/monitors/{id}", []string{"id"}, nil, ""},
	"tinyfish.run_monitor":                  {tinyfishMainOrigin, http.MethodPost, "/v1/monitors/{id}/runs", []string{"id"}, nil, ""},
	"tinyfish.list_profiles":                {tinyfishMainOrigin, http.MethodGet, "/v1/profiles", nil, nil, ""},
	"tinyfish.create_profile":               {tinyfishMainOrigin, http.MethodPost, "/v1/profiles", nil, nil, ""},
	"tinyfish.get_profile":                  {tinyfishMainOrigin, http.MethodGet, "/v1/profiles/{profileId}", []string{"profileId"}, nil, ""},
	"tinyfish.update_profile":               {tinyfishMainOrigin, http.MethodPatch, "/v1/profiles/{profileId}", []string{"profileId"}, nil, ""},
	"tinyfish.delete_profile":               {tinyfishMainOrigin, http.MethodDelete, "/v1/profiles/{profileId}", []string{"profileId"}, nil, ""},
	"tinyfish.create_profile_setup_session": {tinyfishMainOrigin, http.MethodPost, "/v1/profiles/{profileId}/setup-session", []string{"profileId"}, nil, ""},
	"tinyfish.cancel_profile_setup_session": {tinyfishMainOrigin, http.MethodPost, "/v1/profiles/{profileId}/setup-session/cancel", []string{"profileId"}, nil, ""},
	"tinyfish.save_profile_setup_session":   {tinyfishMainOrigin, http.MethodPost, "/v1/profiles/{profileId}/save", []string{"profileId"}, nil, ""},
	"tinyfish.upload_profile_state":         {tinyfishMainOrigin, http.MethodPost, "/v1/profiles/{profileId}/upload", []string{"profileId"}, nil, ""},
	"tinyfish.delete_profile_domain":        {tinyfishMainOrigin, http.MethodDelete, "/v1/profiles/{profileId}/domains/{domain}", []string{"profileId", "domain"}, nil, ""},
	"tinyfish.connect_vault":                {tinyfishMainOrigin, http.MethodPost, "/v1/vault/connections", nil, nil, ""},
	"tinyfish.list_vault_connections":       {tinyfishMainOrigin, http.MethodGet, "/v1/vault/connections", nil, nil, ""},
	"tinyfish.disconnect_vault":             {tinyfishMainOrigin, http.MethodDelete, "/v1/vault/connections/{connectionId}", []string{"connectionId"}, nil, ""},
	"tinyfish.list_vault_items":             {tinyfishMainOrigin, http.MethodGet, "/v1/vault/items", nil, nil, ""},
	"tinyfish.sync_vault_items":             {tinyfishMainOrigin, http.MethodPost, "/v1/vault/items/sync", nil, nil, ""},
	"tinyfish.get_wallet":                   {tinyfishMainOrigin, http.MethodGet, "/v1/wallet", nil, nil, ""},
	"tinyfish.top_up_wallet":                {tinyfishMainOrigin, http.MethodPost, "/v1/wallet/top-up", nil, nil, ""},
	"tinyfish.create_browser_session":       {tinyfishBrowserOrigin, http.MethodPost, "/", nil, nil, ""},
	"tinyfish.list_browser_usage":           {tinyfishBrowserOrigin, http.MethodGet, "/usage", nil, []string{"session_id", "start_after", "end_before", "status", "limit", "page"}, ""},
	"tinyfish.terminate_browser_session":    {tinyfishBrowserOrigin, http.MethodDelete, "/{sessionId}", []string{"sessionId"}, nil, ""},
}

type tinyfishExecutor struct {
	client  *http.Client
	origins map[string]string
}

func NewTinyFishExecutor() *tinyfishExecutor {
	return &tinyfishExecutor{client: http.DefaultClient, origins: map[string]string{
		tinyfishMainOrigin: tinyfishMainOrigin, tinyfishSearchOrigin: tinyfishSearchOrigin,
		tinyfishFetchOrigin: tinyfishFetchOrigin, tinyfishBrowserOrigin: tinyfishBrowserOrigin,
	}}
}

func (e *tinyfishExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := tinyfishRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "TinyFish", providers.APIKeyHeader("X-API-Key", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	origin := route.origin
	if override, ok := e.origins[origin]; ok && override != "" {
		origin = override
	}
	path := route.path
	query := url.Values{}
	body := map[string]any{}
	for key, value := range input {
		if value == nil {
			continue
		}
		body[key] = value
	}
	for _, key := range route.pathKeys {
		value, err := providers.ProviderInputString(body, key)
		if err != nil {
			return nil, err
		}
		if value == "." || value == ".." {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is invalid.", key)
		}
		path = strings.ReplaceAll(path, "{"+key+"}", providers.JSEncode(value))
		delete(body, key)
	}
	for _, key := range route.queryKeys {
		if value, ok := body[key]; ok {
			if text, ok := value.(string); ok {
				query.Set(key, text)
			} else {
				query.Set(key, providers.ProviderQueryString(value))
			}
			delete(body, key)
		}
	}
	headers := map[string]string{"accept": "application/json", auth.HeaderName: auth.HeaderValue}
	if route.responseType == "screenshot" {
		headers["accept"] = "image/jpeg"
	} else if route.responseType == "html" {
		headers["accept"] = "text/html"
	}
	if req.ActionID == "tinyfish.top_up_wallet" {
		amount, ok, err := providers.ProviderOptionalNumber(body, "amount")
		if err != nil || !ok || amount < 10 || amount > 500 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Wallet top-up amount must be between 10 and 500 USD.")
		}
		if authorization := providers.ProviderOptionalString(body, "paymentAuthorization"); authorization != "" {
			headers["Payment-Authorization"] = authorization
		}
		delete(body, "paymentAuthorization")
	}
	if req.ActionID == "tinyfish.search" && body["fetch"] != nil {
		encoded, _ := json.Marshal(body["fetch"])
		if len(encoded) > 256 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Search fetch configuration must encode to at most 256 characters.")
		}
	}

	call := providers.ProviderCall{Method: route.method, URL: providers.ProviderURL(origin, path, query), Headers: headers}
	if route.method == http.MethodPost || route.method == http.MethodPatch {
		if len(body) > 0 {
			call.Body = body
			headers["content-type"] = "application/json"
		}
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status == http.StatusNoContent {
		return map[string]any{"success": true}, nil
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(tinyfishStatusError(status, raw, req.ActionID, secret), secret)
	}
	if route.responseType != "" {
		mimeType := "text/html"
		if route.responseType == "screenshot" {
			mimeType = "image/jpeg"
		}
		return map[string]any{"contentBase64": base64.StdEncoding.EncodeToString(raw), "mimeType": mimeType}, nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "TinyFish response must be an object.")
	}
	if req.ActionID == "tinyfish.top_up_wallet" && status == http.StatusPaymentRequired {
		return map[string]any{"status": "payment_required", "body": record}, nil
	}
	switch req.ActionID {
	case "tinyfish.submit_run":
		if text, _ := record["run_id"].(string); text == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "TinyFish task creation failed: missing task ID.")
		}
	case "tinyfish.start_research":
		if text, _ := record["research_run_id"].(string); text == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "TinyFish task creation failed: missing task ID.")
		}
	case "tinyfish.submit_run_batch":
		if _, ok := record["run_ids"].([]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "TinyFish batch creation failed: missing run IDs.")
		}
	}

	return record, nil
}

func tinyfishStatusError(status int, raw []byte, action string, secret string) error {
	message := providers.ProviderRESTMessage(raw)
	if message == "" {
		message = "TinyFish request failed with " + strconv.Itoa(status)
	}
	return providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
}
