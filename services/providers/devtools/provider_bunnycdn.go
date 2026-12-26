package devtools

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

const bunnycdnBaseURL = "https://api.bunny.net"

// bunnycdnExecutor implements the BunnyCDN pull zone actions.
type bunnycdnExecutor struct {
	client  *http.Client
	baseURL string
}

func NewBunnycdnExecutor() *bunnycdnExecutor {
	return &bunnycdnExecutor{client: http.DefaultClient, baseURL: bunnycdnBaseURL}
}

func (e *bunnycdnExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "bunnycdn.list_pull_zones", "bunnycdn.get_pull_zone", "bunnycdn.purge_pull_zone_cache":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "BunnyCDN", providers.APIKeyHeader("AccessKey", ""))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "bunnycdn.list_pull_zones":
		return e.listPullZones(ctx, req, auth, secret)
	case "bunnycdn.get_pull_zone":
		return e.getPullZone(ctx, req, auth, secret)
	default:
		return e.purgePullZoneCache(ctx, req, auth, secret)
	}
}

func (e *bunnycdnExecutor) listPullZones(ctx context.Context, req contract.ExecuteRequest, auth providers.APIKeyAuth, secret string) (any, error) {
	query := url.Values{}
	page, ok, err := providers.ProviderOptionalInt(req.Input, "page")
	if err != nil {
		return nil, err
	}
	if ok {
		if page <= 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "page must be a positive integer.")
		}
		query.Set("page", strconv.Itoa(page))
	}
	perPage, ok, err := providers.ProviderOptionalInt(req.Input, "perPage")
	if err != nil {
		return nil, err
	}
	if ok {
		if perPage < 5 || perPage > 1000 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "perPage must be between 5 and 1000.")
		}
		query.Set("perPage", strconv.Itoa(perPage))
	}
	if search := providers.ProviderOptionalString(req.Input, "search"); search != "" {
		query.Set("search", search)
	}
	if value, ok := req.Input["includeCertificate"].(bool); ok {
		query.Set("includeCertificate", strconv.FormatBool(value))
	}

	raw, status, err := e.call(ctx, http.MethodGet, "/pullzone", query, nil, auth)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(bunnycdnStatusError(status, raw), secret)
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}

	return bunnycdnNormalizeList(payload)
}

func (e *bunnycdnExecutor) getPullZone(ctx context.Context, req contract.ExecuteRequest, auth providers.APIKeyAuth, secret string) (any, error) {
	pullZoneID, err := bunnycdnPullZoneID(req.Input)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	if value, ok := req.Input["includeCertificate"].(bool); ok {
		query.Set("includeCertificate", strconv.FormatBool(value))
	}

	raw, status, err := e.call(ctx, http.MethodGet, "/pullzone/"+strconv.Itoa(pullZoneID), query, nil, auth)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(bunnycdnStatusError(status, raw), secret)
	}

	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "bunnycdn get_pull_zone did not return an object")
	}

	return map[string]any{"pullZone": bunnycdnStripCertificateKey(record)}, nil
}

func (e *bunnycdnExecutor) purgePullZoneCache(ctx context.Context, req contract.ExecuteRequest, auth providers.APIKeyAuth, secret string) (any, error) {
	pullZoneID, err := bunnycdnPullZoneID(req.Input)
	if err != nil {
		return nil, err
	}
	cacheTag := providers.ProviderOptionalString(req.Input, "cacheTag")
	var body any
	if cacheTag != "" {
		body = map[string]any{"CacheTag": cacheTag}
	}

	raw, status, err := e.call(ctx, http.MethodPost, "/pullzone/"+strconv.Itoa(pullZoneID)+"/purgeCache", nil, body, auth)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(bunnycdnStatusError(status, raw), secret)
	}

	out := map[string]any{"pullZoneId": pullZoneID, "purged": true}
	if cacheTag != "" {
		out["cacheTag"] = cacheTag
	}

	return out, nil
}

func (e *bunnycdnExecutor) call(ctx context.Context, method, path string, query url.Values, body any, auth providers.APIKeyAuth) ([]byte, int, error) {
	target := e.baseURL + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}

	return providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
}

func bunnycdnPullZoneID(input map[string]any) (int, error) {
	id, ok, err := providers.ProviderOptionalInt(input, "pullZoneId")
	if err != nil {
		return 0, err
	}
	if !ok || id <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "pullZoneId must be a positive integer.")
	}

	return id, nil
}

func bunnycdnStatusError(status int, raw []byte) error {
	message := ""
	var payload any
	if json.Unmarshal(raw, &payload) == nil {
		if record, ok := payload.(map[string]any); ok {
			if text, ok := record["Message"].(string); ok {
				message = text
			}
		} else if text, ok := payload.(string); ok {
			message = text
		}
	} else if text := strings.TrimSpace(string(raw)); text != "" {
		message = text
	}
	if message == "" {
		message = fmt.Sprintf("bunnycdn request failed with status %d", status)
	}

	return providers.ProviderStatusError(status, message)
}

func bunnycdnNormalizeList(payload any) (any, error) {
	if items, ok := payload.([]any); ok {
		zones := make([]any, 0, len(items))
		for index, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "bunnycdn list_pull_zones returned a non-object item at index %d", index)
			}
			zones = append(zones, bunnycdnStripCertificateKey(record))
		}

		return map[string]any{"pullZones": zones}, nil
	}

	envelope, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "bunnycdn list_pull_zones did not return a list")
	}
	items, ok := envelope["Items"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "bunnycdn list_pull_zones did not return Items")
	}

	zones := make([]any, 0, len(items))
	for index, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "bunnycdn list_pull_zones returned a non-object item at index %d", index)
		}
		zones = append(zones, bunnycdnStripCertificateKey(record))
	}

	out := map[string]any{"pullZones": zones}
	if value, ok := envelope["CurrentPage"].(float64); ok {
		out["currentPage"] = int(value)
	}
	if value, ok := envelope["TotalItems"].(float64); ok {
		out["totalItems"] = int(value)
	}
	if value, ok := envelope["HasMoreItems"].(bool); ok {
		out["hasMoreItems"] = value
	}

	return out, nil
}

func bunnycdnStripCertificateKey(value any) any {
	switch typed := value.(type) {
	case []any:
		out := make([]any, 0, len(typed))
		for _, item := range typed {
			out = append(out, bunnycdnStripCertificateKey(item))
		}

		return out
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, field := range typed {
			if key == "CertificateKey" {
				continue
			}
			out[key] = bunnycdnStripCertificateKey(field)
		}

		return out
	default:
		return value
	}
}
