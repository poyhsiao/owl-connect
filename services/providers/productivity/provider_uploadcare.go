package productivity

import (
	"context"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const uploadcareAPIBaseURL = "https://api.uploadcare.com"

type UploadcareRoute struct {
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

var uploadcareRequiredFields = map[string][]string{
	"uploadcare.delete_file":      []string{"uuid"},
	"uploadcare.get_file_info":    []string{"uuid"},
	"uploadcare.get_group_info":   []string{"uuid"},
	"uploadcare.get_project_info": nil,
	"uploadcare.list_files":       nil,
	"uploadcare.list_groups":      nil,
	"uploadcare.store_file":       []string{"uuid"},
}

var uploadcareRoutes = map[string]UploadcareRoute{
	"uploadcare.delete_file": {
		Method:   "DELETE",
		Path:     "/files/{uuid}/storage/",
		PathKeys: []string{"uuid"},
	},
	"uploadcare.get_file_info": {
		Method:   "GET",
		Path:     "/files/{uuid}/",
		PathKeys: []string{"uuid"},
		Query:    []string{"include"},
	},
	"uploadcare.get_group_info": {
		Method:   "GET",
		Path:     "/groups/{uuid}/",
		PathKeys: []string{"uuid"},
	},
	"uploadcare.get_project_info": {
		Method: "GET",
		Path:   "/project/",
	},
	"uploadcare.list_files": {
		Method: "GET",
		Path:   "/files/",
		Query:  []string{"removed", "stored", "limit", "ordering", "from", "include"},
	},
	"uploadcare.list_groups": {
		Method: "GET",
		Path:   "/groups/",
		Query:  []string{"limit", "from", "ordering"},
	},
	"uploadcare.store_file": {
		Method:   "PUT",
		Path:     "/files/{uuid}/storage/",
		PathKeys: []string{"uuid"},
	},
}

type UploadcareExecutor struct {
	client  *http.Client
	baseURL string
}

func NewUploadcareExecutor() *UploadcareExecutor {
	return &UploadcareExecutor{client: http.DefaultClient, baseURL: uploadcareAPIBaseURL}
}

func (e *UploadcareExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := uploadcareRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ProviderAPIKey(req.Credentials, "uploadcare", true)
	if err != nil {
		return nil, err
	}

	var extra struct {
		PublicKey string `json:"publicKey"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &extra); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Uploadcare Connection credential must be JSON with an apiKey.")
	}
	publicKey := strings.TrimSpace(extra.PublicKey)
	if publicKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Uploadcare Connection credential needs a publicKey.")
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range uploadcareRequiredFields[req.ActionID] {
		if err := uploadcareRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := uploadcareRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := uploadcarePathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := uploadcarePathValue(input, key)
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

	contentType := "application/json"
	date := time.Now().UTC().Format(http.TimeFormat)
	uri := path
	if encoded := query.Encode(); encoded != "" {
		uri += "?" + encoded
	}
	contentMD5 := md5.Sum(nil)
	signString := method + "\n" + hex.EncodeToString(contentMD5[:]) + "\n" + contentType + "\n" + date + "\n" + uri
	mac := hmac.New(sha1.New, []byte(secret))
	_, _ = mac.Write([]byte(signString))
	headers := map[string]string{
		"accept":        "application/vnd.uploadcare-v0.7+json",
		"content-type":  contentType,
		"date":          date,
		"authorization": "Uploadcare " + publicKey + ":" + hex.EncodeToString(mac.Sum(nil)),
	}

	body, err := uploadcareBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, providers.ProviderJSONErrorMessage(raw, "detail")), secret)

	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "uploadcare"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "uploadcare"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func uploadcareBuildBody(input map[string]any, route UploadcareRoute, secret string) (any, error) {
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

func uploadcareRequireField(input map[string]any, name string) error {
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

func uploadcarePathValue(input map[string]any, name string) (string, error) {
	if err := uploadcareRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func uploadcareStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
