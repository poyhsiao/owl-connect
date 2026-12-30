package marketing

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const orbitAPIBaseURL = "https://api.orbitsearch.com"

type orbitRoute struct {
	method   string
	path     string
	body     bool
	required []string
}

var orbitRoutes = map[string]orbitRoute{
	"orbit.search":               {http.MethodPost, "/v3/search", true, nil},
	"orbit.get_search":           {http.MethodGet, "/v3/search/{search_id}", false, []string{"search_id"}},
	"orbit.quote_population":     {http.MethodPost, "/v3/search/populations/quote", true, []string{"population"}},
	"orbit.search_population":    {http.MethodPost, "/v3/search/populations", true, []string{"population"}},
	"orbit.batch_enrich":         {http.MethodPost, "/v3/enrich", true, []string{"profile_ids", "operation"}},
	"orbit.read_profile":         {http.MethodGet, "/v3/enrich/{profile_id}", false, []string{"profile_id"}},
	"orbit.enrich_profile":       {http.MethodPost, "/v3/enrich/{profile_id}", true, []string{"profile_id", "operation"}},
	"orbit.get_enrichment":       {http.MethodGet, "/v3/enrich/requests/{request_id}", false, []string{"request_id"}},
	"orbit.create_watcher":       {http.MethodPost, "/v3/watchers", true, []string{"orbit_id", "interval_seconds"}},
	"orbit.list_watchers":        {http.MethodGet, "/v3/watchers", false, nil},
	"orbit.get_watcher":          {http.MethodGet, "/v3/watchers/{watcher_id}", false, []string{"watcher_id"}},
	"orbit.update_watcher":       {http.MethodPatch, "/v3/watchers/{watcher_id}", true, []string{"watcher_id"}},
	"orbit.delete_watcher":       {http.MethodDelete, "/v3/watchers/{watcher_id}", false, []string{"watcher_id"}},
	"orbit.list_watcher_runs":    {http.MethodGet, "/v3/watchers/{watcher_id}/runs", false, []string{"watcher_id"}},
	"orbit.create_webhook":       {http.MethodPost, "/v3/webhooks", true, []string{"url"}},
	"orbit.list_webhooks":        {http.MethodGet, "/v3/webhooks", false, nil},
	"orbit.delete_webhook":       {http.MethodDelete, "/v3/webhooks/{webhook_id}", false, []string{"webhook_id"}},
	"orbit.test_webhook":         {http.MethodPost, "/v3/webhooks/{webhook_id}/test", true, []string{"webhook_id"}},
	"orbit.detect_faces":         {http.MethodPost, "/v3/faces/detect", true, []string{"imageUrl"}},
	"orbit.search_face_index":    {http.MethodPost, "/v3/faces/index-search", true, []string{"image_url"}},
	"orbit.bulk_search":          {http.MethodPost, "/v3/search/bulk", true, []string{"request_id", "items"}},
	"orbit.get_bulk_search":      {http.MethodGet, "/v3/search/bulk/{job_id}", false, []string{"job_id"}},
	"orbit.get_bulk_results":     {http.MethodGet, "/v3/search/bulk/{job_id}/results", false, []string{"job_id"}},
	"orbit.cancel_bulk_search":   {http.MethodPost, "/v3/search/bulk/{job_id}/cancel", false, []string{"job_id"}},
	"orbit.get_batch_enrichment": {http.MethodGet, "", false, []string{"request_ids"}},
}

type orbitExecutor struct {
	client       *http.Client
	baseURL      string
	allowPrivate bool
}

func NewOrbitExecutor() *orbitExecutor {
	return &orbitExecutor{
		client:       http.DefaultClient,
		baseURL:      orbitAPIBaseURL,
		allowPrivate: providers.AllowPrivateNetwork(),
	}
}

func (e *orbitExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Orbit", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	route, ok := orbitRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	for _, field := range route.required {
		if req.Input[field] == nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
		}
	}

	if req.ActionID == "orbit.get_batch_enrichment" {
		requestIDs, ok := req.Input["request_ids"].([]any)
		if !ok || len(requestIDs) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "request_ids must be a non-empty array.")
		}
		results := make([]any, 0, len(requestIDs))
		running, failed := false, false
		for _, item := range requestIDs {
			id := providers.ProviderStringValue(item)
			if id == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "request_ids must contain non-empty strings.")
			}
			result, err := e.orbitRequest(ctx, auth.HeaderValue, secret, "orbit.get_enrichment", map[string]any{"request_id": id})
			if err != nil {
				return nil, err
			}
			results = append(results, result)
			status, _ := result["status"].(string)
			if status != "completed" && status != "failed" {
				running = true
			} else if status == "failed" {
				failed = true
			}
		}
		status := "completed"
		if running {
			status = "running"
		} else if failed {
			status = "completed_with_errors"
		}
		return map[string]any{"status": status, "results": results}, nil
	}

	result, err := e.orbitRequest(ctx, auth.HeaderValue, secret, req.ActionID, req.Input)
	if err != nil {
		return nil, err
	}
	if req.ActionID == "orbit.batch_enrich" {
		children, _ := result["results"].([]any)
		requestIDs := make([]string, 0, len(children))
		for _, child := range children {
			record, _ := child.(map[string]any)
			id, _ := record["request_id"].(string)
			if len(children) == 0 || id == "" {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Orbit batch response is missing child request IDs.")
			}
			requestIDs = append(requestIDs, id)
		}
		out := make(map[string]any, len(result)+1)
		for key, value := range result {
			out[key] = value
		}
		out["request_ids"] = requestIDs

		return out, nil
	}

	return result, nil
}

func (e *orbitExecutor) orbitRequest(ctx context.Context, auth, secret, action string, input map[string]any) (map[string]any, error) {
	route := orbitRoutes[action]
	path := route.path
	for _, segment := range orbitPathSegments(route.path) {
		value := providers.ProviderStringValue(input[segment])
		if value == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", segment)
		}
		path = strings.Replace(path, "{"+segment+"}", providers.JSEncode(value), 1)
	}
	data := make(map[string]any, len(input))
	query := url.Values{}
	for key, value := range input {
		if orbitPathContainsSegment(route.path, key) || key == "idempotencyKey" {
			continue
		}
		if key == "format" || key == "limit" || key == "offset" {
			query.Set(key, providers.ProviderStringValue(value))
			continue
		}
		data[key] = value
	}

	headers := map[string]string{"Authorization": auth}
	if idempotencyKey := providers.ProviderOptionalString(input, "idempotencyKey"); idempotencyKey != "" {
		headers["Idempotency-Key"] = idempotencyKey
	}
	var body any
	var multipart *providers.MultipartBody
	if action == "orbit.detect_faces" {
		imageURL, _ := input["imageUrl"].(string)
		part, err := e.orbitImagePart(ctx, imageURL)
		if err != nil {
			return nil, err
		}
		multipart = &providers.MultipartBody{Parts: []providers.MultipartPart{part}}
		delete(data, "imageUrl")
	} else if route.body && len(data) > 0 {
		body = data
	}
	if body != nil {
		headers["content-type"] = "application/json"
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:    route.method,
		URL:       target,
		Body:      body,
		Multipart: multipart,
		Headers:   headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, decodeErr := providers.ProviderJSONObject(raw, "Orbit")
	if status < 200 || status >= 300 {
		message := orbitErrorMessage(payload, status)
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if decodeErr != nil {
		return nil, providers.ProviderRedactError(decodeErr, secret)
	}

	return payload, nil
}

func (e *orbitExecutor) orbitImagePart(ctx context.Context, rawURL string) (providers.MultipartPart, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Hostname() == "" {
		return providers.MultipartPart{}, contract.Errorf(contract.ErrInvalidInput, "imageUrl must be an absolute http or https URL.")
	}
	if !e.allowPrivate {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return providers.MultipartPart{}, contract.Errorf(contract.ErrInvalidInput, "imageUrl must not target a private address.")
		}
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return providers.MultipartPart{}, contract.Errorf(contract.ErrInvalidInput, "imageUrl is invalid.")
	}
	response, err := providers.ProviderHTTPClient(ctx, e.client).Do(request)
	if err != nil {
		return providers.MultipartPart{}, contract.Errorf(contract.ErrProviderRequest, "Failed to fetch imageUrl: %s.", err)
	}
	defer response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return providers.MultipartPart{}, contract.Errorf(contract.ErrProviderRequest, "Failed to fetch imageUrl: HTTP %d.", response.StatusCode)
	}
	content, err := io.ReadAll(io.LimitReader(response.Body, 25*1024*1024+1))
	if err != nil {
		return providers.MultipartPart{}, contract.Errorf(contract.ErrProviderRequest, "Failed to read imageUrl: %s.", err)
	}
	if len(content) > 25*1024*1024 {
		return providers.MultipartPart{}, contract.Errorf(contract.ErrInvalidInput, "imageUrl exceeds 25 MB.")
	}
	mime := strings.ToLower(strings.TrimSpace(strings.SplitN(response.Header.Get("content-type"), ";", 2)[0]))
	var fileName string
	switch mime {
	case "image/jpeg":
		fileName = "image.jpg"
	case "image/png":
		fileName = "image.png"
	case "image/webp":
		fileName = "image.webp"
	default:
		return providers.MultipartPart{}, contract.Errorf(contract.ErrInvalidInput, "imageUrl must return a JPG, PNG or WebP image.")
	}

	return providers.MultipartPart{Name: "image", FileName: fileName, ContentType: mime, Content: content}, nil
}

func orbitPathSegments(template string) []string {
	var segments []string
	for _, part := range strings.Split(template, "/") {
		if strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}") {
			segments = append(segments, part[1:len(part)-1])
		}
	}

	return segments
}

func orbitPathContainsSegment(template, key string) bool {
	for _, segment := range orbitPathSegments(template) {
		if segment == key {
			return true
		}
	}

	return false
}

func orbitErrorMessage(payload map[string]any, status int) string {
	errorRecord, _ := payload["error"].(map[string]any)
	code, _ := errorRecord["code"].(string)
	message, _ := errorRecord["message"].(string)
	detail := strings.TrimSpace(strings.Join([]string{code, message}, ": "))
	if detail != "" {
		return "Orbit request failed (" + http.StatusText(status) + "): " + detail
	}
	if text, ok := payload["message"].(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}

	return "Orbit request failed with HTTP " + http.StatusText(status)
}
