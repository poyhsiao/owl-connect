package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const cloudflarer2APIBaseURL = "https://api.cloudflare.com/client/v4"

type CloudflareR2Route struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var cloudflarer2RequiredFields = map[string][]string{
	"cloudflare_r2.add_custom_domain":                   []string{"bucketName", "domain", "zoneId"},
	"cloudflare_r2.create_bucket":                       []string{"name"},
	"cloudflare_r2.create_event_notification_rules":     []string{"bucketName", "queueId", "rules"},
	"cloudflare_r2.create_temporary_access_credentials": []string{"bucketName", "permission"},
	"cloudflare_r2.delete_bucket":                       []string{"bucketName"},
	"cloudflare_r2.delete_bucket_cors_policy":           []string{"bucketName"},
	"cloudflare_r2.delete_custom_domain":                []string{"bucketName", "domain"},
	"cloudflare_r2.delete_event_notification_rules":     []string{"bucketName", "queueId"},
	"cloudflare_r2.delete_object":                       []string{"bucketName", "objectKey"},
	"cloudflare_r2.delete_objects":                      []string{"bucketName", "objectKeys"},
	"cloudflare_r2.delete_objects_by_prefix":            []string{"bucketName"},
	"cloudflare_r2.disable_sippy":                       []string{"bucketName"},
	"cloudflare_r2.download_object":                     []string{"bucketName", "objectKey"},
	"cloudflare_r2.enable_sippy":                        []string{"bucketName", "source"},
	"cloudflare_r2.generate_presigned_url":              []string{"bucketName", "objectKey"},
	"cloudflare_r2.get_account_metrics":                 nil,
	"cloudflare_r2.get_bucket":                          []string{"bucketName"},
	"cloudflare_r2.get_bucket_cors_policy":              []string{"bucketName"},
	"cloudflare_r2.get_bucket_job":                      []string{"bucketName", "jobId"},
	"cloudflare_r2.get_bucket_lifecycle":                []string{"bucketName"},
	"cloudflare_r2.get_bucket_local_uploads":            []string{"bucketName"},
	"cloudflare_r2.get_bucket_lock":                     []string{"bucketName"},
	"cloudflare_r2.get_custom_domain":                   []string{"bucketName", "domain"},
	"cloudflare_r2.get_event_notification_rules":        []string{"bucketName", "queueId"},
	"cloudflare_r2.get_managed_domain":                  []string{"bucketName"},
	"cloudflare_r2.get_sippy_config":                    []string{"bucketName"},
	"cloudflare_r2.list_accounts":                       nil,
	"cloudflare_r2.list_bucket_jobs":                    []string{"bucketName"},
	"cloudflare_r2.list_buckets":                        nil,
	"cloudflare_r2.list_custom_domains":                 []string{"bucketName"},
	"cloudflare_r2.list_event_notification_rules":       []string{"bucketName"},
	"cloudflare_r2.list_objects":                        []string{"bucketName"},
	"cloudflare_r2.put_object":                          []string{"bucketName", "objectKey"},
	"cloudflare_r2.update_bucket":                       []string{"bucketName"},
	"cloudflare_r2.update_bucket_cors_policy":           []string{"bucketName", "rules"},
	"cloudflare_r2.update_bucket_lifecycle":             []string{"bucketName", "rules"},
	"cloudflare_r2.update_bucket_local_uploads":         []string{"bucketName", "enabled"},
	"cloudflare_r2.update_bucket_lock":                  []string{"bucketName", "rules"},
	"cloudflare_r2.update_custom_domain":                []string{"bucketName", "domain"},
	"cloudflare_r2.update_managed_domain":               []string{"bucketName", "enabled"},
}

var cloudflarer2Routes = map[string]CloudflareR2Route{
	"cloudflare_r2.add_custom_domain": {
		Method:   "POST",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}/domains/custom",
		PathKeys: []string{"accountId", "bucketName"},
		Body:     []string{"domain", "zoneId", "enabled", "minTLS", "ciphers", "jurisdiction"},
	},
	"cloudflare_r2.create_bucket": {
		Method:   "POST",
		Path:     "/accounts/{accountId}/r2/buckets",
		PathKeys: []string{"accountId"},
		Body:     []string{"name", "locationHint", "storageClass", "jurisdiction"},
	},
	"cloudflare_r2.create_event_notification_rules": {
		Method:   "PUT",
		Path:     "/accounts/{accountId}/event_notifications/r2/{bucketName}/configuration/queues/{queueId}",
		PathKeys: []string{"accountId", "bucketName", "queueId"},
		Body:     []string{"rules", "jurisdiction"},
	},
	"cloudflare_r2.create_temporary_access_credentials": {
		Method:   "POST",
		Path:     "/accounts/{accountId}/r2/temp-access-credentials",
		PathKeys: []string{"accountId"},
		Body:     []string{"bucketName", "permission", "ttlSeconds", "parentAccessKeyId", "prefixes", "objects"},
	},
	"cloudflare_r2.delete_bucket": {
		Method:   "DELETE",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}",
		PathKeys: []string{"accountId", "bucketName"},
	},
	"cloudflare_r2.delete_bucket_cors_policy": {
		Method:   "DELETE",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}/cors",
		PathKeys: []string{"accountId", "bucketName"},
	},
	"cloudflare_r2.delete_custom_domain": {
		Method:   "DELETE",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}/domains/custom/{domain}",
		PathKeys: []string{"accountId", "bucketName", "domain"},
	},
	"cloudflare_r2.delete_event_notification_rules": {
		Method:   "DELETE",
		Path:     "/accounts/{accountId}/event_notifications/r2/{bucketName}/configuration/queues/{queueId}",
		PathKeys: []string{"accountId", "bucketName", "queueId"},
		Query:    []string{"ruleIds"},
	},
	"cloudflare_r2.delete_object": {
		Method:   "DELETE",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}/objects/{objectKey}",
		PathKeys: []string{"accountId", "bucketName", "objectKey"},
	},
	"cloudflare_r2.delete_objects": {
		Method:   "DELETE",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}/objects",
		PathKeys: []string{"accountId", "bucketName"},
		Body:     []string{"objectKeys", "jurisdiction"},
		BodyCSV:  []string{"objectKeys"},
	},
	"cloudflare_r2.delete_objects_by_prefix": {
		Method:   "DELETE",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}/objects",
		PathKeys: []string{"accountId", "bucketName"},
		Query:    []string{"prefix", "emptyBucket", "rejectWhenDataCatalogEnabled"},
	},
	"cloudflare_r2.disable_sippy": {
		Method:   "DELETE",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}/sippy",
		PathKeys: []string{"accountId", "bucketName"},
	},
	"cloudflare_r2.download_object": {
		Method:   "GET",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}/objects/{objectKey}",
		PathKeys: []string{"accountId", "bucketName", "objectKey"},
	},
	"cloudflare_r2.enable_sippy": {
		Method:   "PUT",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}/sippy",
		PathKeys: []string{"accountId", "bucketName"},
		Body:     []string{"source", "destination", "jurisdiction"},
	},
	"cloudflare_r2.generate_presigned_url": {
		Method:   "POST",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}/objects/{objectKey}",
		PathKeys: []string{"accountId", "bucketName", "objectKey"},
		Query:    []string{"method", "expiresSeconds", "contentType"},
	},
	"cloudflare_r2.get_account_metrics": {
		Method:   "GET",
		Path:     "/accounts/{accountId}/r2/metrics",
		PathKeys: []string{"accountId"},
	},
	"cloudflare_r2.get_bucket": {
		Method:   "GET",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}",
		PathKeys: []string{"accountId", "bucketName"},
	},
	"cloudflare_r2.get_bucket_cors_policy": {
		Method:   "GET",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}/cors",
		PathKeys: []string{"accountId", "bucketName"},
	},
	"cloudflare_r2.get_bucket_job": {
		Method:   "GET",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}/jobs/{jobId}",
		PathKeys: []string{"accountId", "bucketName", "jobId"},
	},
	"cloudflare_r2.get_bucket_lifecycle": {
		Method:   "GET",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}/lifecycle",
		PathKeys: []string{"accountId", "bucketName"},
	},
	"cloudflare_r2.get_bucket_local_uploads": {
		Method:   "GET",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}/local-uploads",
		PathKeys: []string{"bucketName"},
	},
	"cloudflare_r2.get_bucket_lock": {
		Method:   "GET",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}/lock",
		PathKeys: []string{"accountId", "bucketName"},
	},
	"cloudflare_r2.get_custom_domain": {
		Method:   "GET",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}/domains/custom/{domain}",
		PathKeys: []string{"accountId", "bucketName", "domain"},
	},
	"cloudflare_r2.get_event_notification_rules": {
		Method:   "GET",
		Path:     "/accounts/{accountId}/event_notifications/r2/{bucketName}/configuration",
		PathKeys: []string{"accountId", "bucketName"},
	},
	"cloudflare_r2.get_managed_domain": {
		Method:   "GET",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}/domains/managed",
		PathKeys: []string{"accountId", "bucketName"},
	},
	"cloudflare_r2.get_sippy_config": {
		Method:   "GET",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}/sippy",
		PathKeys: []string{"accountId", "bucketName"},
	},
	"cloudflare_r2.list_accounts": {
		Method: "GET",
		Path:   "/accounts",
		Query:  []string{"page", "perPage"},
		QueryMap: map[string]string{
			"per_page": "perPage",
		},
	},
	"cloudflare_r2.list_bucket_jobs": {
		Method:   "GET",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}/jobs",
		PathKeys: []string{"accountId", "bucketName"},
		Query:    []string{"jobType", "status", "maxKeys", "continuationToken"},
	},
	"cloudflare_r2.list_buckets": {
		Method:   "GET",
		Path:     "/accounts/{accountId}/r2/buckets",
		PathKeys: []string{"accountId"},
		Query:    []string{"cursor", "direction", "nameContains", "order", "perPage"},
		QueryMap: map[string]string{
			"name_contains": "nameContains",
			"per_page":      "perPage",
		},
	},
	"cloudflare_r2.list_custom_domains": {
		Method:   "GET",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}/domains/custom",
		PathKeys: []string{"accountId", "bucketName"},
	},
	"cloudflare_r2.list_event_notification_rules": {
		Method:   "GET",
		Path:     "/accounts/{accountId}/event_notifications/r2/{bucketName}/configuration",
		PathKeys: []string{"accountId", "bucketName"},
	},
	"cloudflare_r2.list_objects": {
		Method:   "GET",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}/objects",
		PathKeys: []string{"accountId", "bucketName"},
		Query:    []string{"prefix", "delimiter", "startAfter", "cursor", "perPage"},
		QueryMap: map[string]string{
			"per_page":    "perPage",
			"start_after": "startAfter",
		},
	},
	"cloudflare_r2.put_object": {
		Method:   "PUT",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}/objects/{objectKey}",
		PathKeys: []string{"accountId", "bucketName", "objectKey"},
		Body:     []string{"sourceUrl", "contentText", "contentBase64", "contentType", "jurisdiction"},
	},
	"cloudflare_r2.update_bucket": {
		Method:   "PATCH",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}",
		PathKeys: []string{"accountId", "bucketName"},
		Body:     []string{"storageClass", "jurisdiction"},
	},
	"cloudflare_r2.update_bucket_cors_policy": {
		Method:   "PUT",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}/cors",
		PathKeys: []string{"accountId", "bucketName"},
		Body:     []string{"rules", "jurisdiction"},
	},
	"cloudflare_r2.update_bucket_lifecycle": {
		Method:   "PUT",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}/lifecycle",
		PathKeys: []string{"accountId", "bucketName"},
		Body:     []string{"rules", "jurisdiction"},
	},
	"cloudflare_r2.update_bucket_local_uploads": {
		Method:   "PUT",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}/local-uploads",
		PathKeys: []string{"bucketName"},
		Body:     []string{"enabled"},
	},
	"cloudflare_r2.update_bucket_lock": {
		Method:   "PUT",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}/lock",
		PathKeys: []string{"accountId", "bucketName"},
		Body:     []string{"rules", "jurisdiction"},
	},
	"cloudflare_r2.update_custom_domain": {
		Method:   "PUT",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}/domains/custom/{domain}",
		PathKeys: []string{"accountId", "bucketName", "domain"},
		Body:     []string{"enabled", "minTLS", "ciphers", "jurisdiction"},
	},
	"cloudflare_r2.update_managed_domain": {
		Method:   "PUT",
		Path:     "/accounts/{accountId}/r2/buckets/{bucketName}/domains/managed",
		PathKeys: []string{"accountId", "bucketName"},
		Body:     []string{"enabled", "jurisdiction"},
	},
}

type CloudflareR2Executor struct {
	client  *http.Client
	baseURL string
}

func NewCloudflareR2Executor() *CloudflareR2Executor {
	return &CloudflareR2Executor{client: http.DefaultClient, baseURL: cloudflarer2APIBaseURL}
}

func (e *CloudflareR2Executor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := cloudflarer2Routes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "Cloudflare R2")
	if err != nil {
		return nil, err
	}
	_, _ = tokenType, oauthValues

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range cloudflarer2RequiredFields[req.ActionID] {
		if err := cloudflarer2RequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := cloudflarer2RequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path
	if providers.ProviderOptionalString(input, "accountId") == "" {
		if accountID := strings.TrimSpace(oauthValues["accountId"]); accountID != "" {
			input["accountId"] = accountID
		}
	}

	for _, key := range route.PathKeys {
		value, err := cloudflarer2PathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := cloudflarer2PathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret}
	if jurisdiction := providers.ProviderOptionalString(input, "jurisdiction"); jurisdiction != "" {
		headers["cf-r2-jurisdiction"] = jurisdiction
	}

	body, err := cloudflarer2BuildBody(input, route, secret)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(cloudflarer2StatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Cloudflare R2"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Cloudflare R2"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func cloudflarer2BuildBody(input map[string]any, route CloudflareR2Route, secret string) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}

	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func cloudflarer2RequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func cloudflarer2PathValue(input map[string]any, name string) (string, error) {
	if err := cloudflarer2RequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func cloudflarer2StatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
