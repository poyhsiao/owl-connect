package productivity

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const kaonaviBaseURL = "https://api.kaonavi.jp/api/v2.0"

type kaonaviCredential struct {
	ConsumerKey    string `json:"consumerKey"`
	ConsumerSecret string `json:"consumerSecret"`
}

type kaonaviRoute struct {
	Method    string
	Path      string
	BodyField string
	BodyWrap  string
	PathKeys  []string
	QueryMap  map[string]string
}

var kaonaviRoutes = map[string]kaonaviRoute{
	"kaonavi.list_members":           {Path: "/members", QueryMap: map[string]string{"updatedSince": "updated_since"}},
	"kaonavi.create_members":         {Method: http.MethodPost, Path: "/members", BodyField: "members", BodyWrap: "member_data"},
	"kaonavi.update_members":         {Method: http.MethodPatch, Path: "/members", BodyField: "members", BodyWrap: "member_data"},
	"kaonavi.get_member_layout":      {Path: "/member_layouts"},
	"kaonavi.list_member_photo_urls": {Path: "/members/face_image", QueryMap: map[string]string{"updatedSince": "updated_since"}},
	"kaonavi.list_sheet_layouts":     {Path: "/sheet_layouts"},
	"kaonavi.get_sheet_layout":       {Path: "/sheet_layouts/{sheetId}", PathKeys: []string{"sheetId"}},
	"kaonavi.get_sheet":              {Path: "/sheets/{sheetId}", PathKeys: []string{"sheetId"}, QueryMap: map[string]string{"getCalcType": "get_calc_type"}},
	"kaonavi.update_sheet":           {Method: http.MethodPatch, Path: "/sheets/{sheetId}", PathKeys: []string{"sheetId"}, BodyField: "members", BodyWrap: "member_data"},
	"kaonavi.append_sheet_records":   {Method: http.MethodPost, Path: "/sheets/{sheetId}/add", PathKeys: []string{"sheetId"}, BodyField: "members", BodyWrap: "member_data"},
	"kaonavi.list_sheet_file_urls":   {Path: "/sheets/{sheetId}/custom_fields/{customFieldId}/file", PathKeys: []string{"sheetId", "customFieldId"}, QueryMap: map[string]string{"updatedSince": "updated_since"}},
	"kaonavi.list_departments":       {Path: "/departments"},
	"kaonavi.list_users":             {Path: "/users"},
	"kaonavi.get_user":               {Path: "/users/{userId}", PathKeys: []string{"userId"}},
	"kaonavi.create_user":            {Method: http.MethodPost, Path: "/users", BodyField: "user"},
	"kaonavi.update_user":            {Method: http.MethodPatch, Path: "/users/{userId}", PathKeys: []string{"userId"}, BodyField: "user"},
	"kaonavi.delete_user":            {Method: http.MethodDelete, Path: "/users/{userId}", PathKeys: []string{"userId"}},
	"kaonavi.create_users":           {Method: http.MethodPost, Path: "/users/bulk", BodyField: "users", BodyWrap: "user_data"},
	"kaonavi.update_users":           {Method: http.MethodPatch, Path: "/users/bulk", BodyField: "users", BodyWrap: "user_data"},
	"kaonavi.list_roles":             {Path: "/roles"},
	"kaonavi.list_enum_options":      {Path: "/enum_options"},
	"kaonavi.get_enum_options":       {Path: "/enum_options/{customFieldId}", PathKeys: []string{"customFieldId"}},
	"kaonavi.get_task":               {Path: "/tasks/{taskId}", PathKeys: []string{"taskId"}},
}

type kaonaviExecutor struct {
	client  *http.Client
	baseURL string
	mu      sync.Mutex
	token   string
	expires time.Time
}

func NewKaonaviExecutor() *kaonaviExecutor {
	return &kaonaviExecutor{client: http.DefaultClient, baseURL: kaonaviBaseURL}
}

func (e *kaonaviExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := kaonaviRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential kaonaviCredential
	if err := readJSONCredential(req.Credentials, &credential, "Kaonavi"); err != nil {
		return nil, err
	}
	credential.ConsumerKey = strings.TrimSpace(credential.ConsumerKey)
	credential.ConsumerSecret = strings.TrimSpace(credential.ConsumerSecret)
	if credential.ConsumerKey == "" || credential.ConsumerSecret == "" || strings.Contains(credential.ConsumerKey, ":") {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "Kaonavi needs consumerKey (without colons) and consumerSecret.")
	}
	token, err := e.accessToken(ctx, credential)
	if err != nil {
		return nil, err
	}
	input := req.Input
	path := route.Path
	for _, key := range route.PathKeys {
		value, ok := input[key]
		if !ok || value == nil || providers.ProviderStringValue(value) == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", key)
		}
		path = strings.ReplaceAll(path, "{"+key+"}", providers.JSEncode(providers.ProviderStringValue(value)))
	}
	query := url.Values{}
	for field, param := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(param, providers.ProviderStringValue(value))
		}
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{"Kaonavi-Token": token, "accept": "application/json"}
	if dryRun, ok := input["dryRun"]; ok && dryRun != nil {
		if value, ok := dryRun.(bool); ok && value {
			headers["Dry-Run"] = "1"
		} else {
			headers["Dry-Run"] = "0"
		}
	}
	call := providers.ProviderCall{Method: route.Method, URL: target, Headers: headers}
	if call.Method == "" {
		call.Method = http.MethodGet
	}
	if value, ok := input[route.BodyField]; ok && value != nil {
		if route.BodyWrap != "" {
			call.Body = map[string]any{route.BodyWrap: value}
		} else {
			call.Body = value
		}
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, token, credential.ConsumerSecret)
	}
	if status == http.StatusNoContent && call.Method == http.MethodDelete {
		return map[string]any{"success": true}, nil
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(kaonaviStatusError(raw, status), token, credential.ConsumerSecret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Kaonavi returned invalid JSON."), token, credential.ConsumerSecret)
	}

	return payload, nil
}

func (e *kaonaviExecutor) accessToken(ctx context.Context, credential kaonaviCredential) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.token != "" && time.Now().Before(e.expires) {
		return e.token, nil
	}
	basic := base64.StdEncoding.EncodeToString([]byte(credential.ConsumerKey + ":" + credential.ConsumerSecret))
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodPost,
		URL:     strings.TrimRight(e.baseURL, "/") + "/token",
		Form:    url.Values{"grant_type": {"client_credentials"}},
		Headers: map[string]string{"authorization": "Basic " + basic, "content-type": "application/x-www-form-urlencoded;charset=UTF-8", "accept": "application/json"},
	})
	if err != nil {
		return "", providers.ProviderRedactAll(err, credential.ConsumerSecret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return "", providers.ProviderRedactAll(kaonaviStatusError(raw, status), credential.ConsumerSecret)
	}
	if parseErr != nil {
		return "", providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Kaonavi returned invalid JSON."), credential.ConsumerSecret)
	}
	record, _ := payload.(map[string]any)
	token := providers.ProviderOptionalString(record, "access_token")
	ttl, ok, err := providers.ProviderOptionalNumber(record, "expire_in")
	if token == "" || err != nil || !ok || ttl <= 0 {
		return "", providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Kaonavi token response is missing a valid access_token or expire_in."), credential.ConsumerSecret)
	}
	e.token = token
	e.expires = time.Now().Add(time.Duration(ttl*1000-60_000) * time.Millisecond)

	return token, nil
}

func kaonaviStatusError(raw []byte, status int) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: "Kaonavi rate limit exceeded."}
	}
	message := providers.ProviderJSONErrorMessage(raw, "errors", "message", "error")
	var record map[string]any
	if json.Unmarshal(raw, &record) == nil {
		if messages, ok := record["errors"].([]any); ok {
			parts := make([]string, 0, len(messages))
			for _, item := range messages {
				if text := providers.ProviderStringOrEmpty(item); text != "" {
					parts = append(parts, text)
				}
			}
			if len(parts) > 0 {
				message = strings.Join(parts, "; ")
			}
		}
	}
	if message == "" {
		message = providers.ProviderExtractErrorMessage(raw)
	}
	if status == http.StatusUnauthorized || status == http.StatusForbidden {
		return contract.Errorf(contract.ErrCredentialInvalid, "%s", message)
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}

	return providers.ProviderStatusError(status, message)
}
