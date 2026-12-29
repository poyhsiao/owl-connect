package devtools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const muxAPIBaseURL = "https://api.mux.com"

var muxActionNames = map[string]bool{
	"mux.cancel_direct_upload": true,
	"mux.create_asset":         true,
	"mux.create_direct_upload": true,
	"mux.create_playback_id":   true,
	"mux.delete_asset":         true,
	"mux.get_asset":            true,
	"mux.get_direct_upload":    true,
	"mux.get_playback_id":      true,
	"mux.list_assets":          true,
	"mux.list_direct_uploads":  true,
	"mux.update_asset":         true,
}

type muxExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMuxExecutor() *muxExecutor {
	return &muxExecutor{client: http.DefaultClient, baseURL: muxAPIBaseURL}
}

func (e *muxExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !muxActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var rawCredential struct {
		APIKey  string `json:"apiKey"`
		TokenID string `json:"tokenId"`
	}
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Mux Connection has no api_key credential.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &rawCredential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Mux Connection credential must be JSON with apiKey and tokenId.")
	}
	tokenSecret := strings.TrimSpace(rawCredential.APIKey)
	tokenID := strings.TrimSpace(rawCredential.TokenID)
	if tokenSecret == "" || tokenID == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Mux Connection credential needs apiKey and tokenId.")
	}
	basic := base64.StdEncoding.EncodeToString([]byte(tokenID + ":" + tokenSecret))
	secrets := []string{tokenSecret, tokenID + ":" + tokenSecret, basic}

	method, path := http.MethodGet, ""
	query := url.Values{}
	var body map[string]any
	switch req.ActionID {
	case "mux.create_asset":
		sourceURL, err := providers.ProviderInputString(req.Input, "sourceUrl")
		if err != nil {
			return nil, err
		}
		if err := muxValidateSourceURL(sourceURL); err != nil {
			return nil, err
		}
		body = map[string]any{"inputs": []any{map[string]any{"url": sourceURL}}}
		if policies := muxStringList(req.Input, "playbackPolicies"); policies != nil {
			body["playback_policies"] = policies
		}
		for src, dst := range map[string]string{"videoQuality": "video_quality", "maxResolutionTier": "max_resolution_tier", "passthrough": "passthrough"} {
			if value := providers.ProviderOptionalString(req.Input, src); value != "" {
				body[dst] = value
			}
		}
		if value, ok := req.Input["test"].(bool); ok {
			body["test"] = value
		}
		if meta := muxAssetMeta(req.Input["meta"]); meta != nil {
			body["meta"] = meta
		}
		method, path = http.MethodPost, "/video/v1/assets"
	case "mux.list_assets":
		path = "/video/v1/assets"
		if n, ok, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
			return nil, err
		} else if ok {
			query.Set("limit", strconv.Itoa(n))
		}
		if n, ok, err := providers.ProviderOptionalInt(req.Input, "page"); err != nil {
			return nil, err
		} else if ok {
			query.Set("page", strconv.Itoa(n))
		}
		if query.Get("page") != "" && req.Input["cursor"] != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "page and cursor cannot be used together.")
		}
		for src, dst := range map[string]string{"cursor": "cursor", "liveStreamId": "live_stream_id", "uploadId": "upload_id"} {
			if value := providers.ProviderOptionalString(req.Input, src); value != "" {
				query.Set(dst, value)
			}
		}
	case "mux.get_asset":
		assetID, err := providers.ProviderInputString(req.Input, "assetId")
		if err != nil {
			return nil, err
		}
		path = "/video/v1/assets/" + providers.JSEncode(assetID)
	case "mux.update_asset":
		assetID, err := providers.ProviderInputString(req.Input, "assetId")
		if err != nil {
			return nil, err
		}
		meta := muxAssetMeta(req.Input["meta"])
		passthrough, hasPassthrough := req.Input["passthrough"]
		if meta == nil && (!hasPassthrough || passthrough == nil) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "At least one of passthrough or meta must be provided.")
		}
		body = map[string]any{}
		if hasPassthrough && passthrough != nil {
			body["passthrough"] = passthrough
		}
		if meta != nil {
			body["meta"] = meta
		}
		method, path = http.MethodPatch, "/video/v1/assets/"+providers.JSEncode(assetID)
	case "mux.delete_asset":
		assetID, err := providers.ProviderInputString(req.Input, "assetId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/video/v1/assets/"+providers.JSEncode(assetID)
	case "mux.create_playback_id":
		assetID, err := providers.ProviderInputString(req.Input, "assetId")
		if err != nil {
			return nil, err
		}
		policy, err := providers.ProviderInputString(req.Input, "policy")
		if err != nil {
			return nil, err
		}
		drmID := providers.ProviderOptionalString(req.Input, "drmConfigurationId")
		if policy == "drm" && drmID == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "drmConfigurationId is required when policy is drm.")
		}
		if policy != "drm" && drmID != "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "drmConfigurationId can only be used when policy is drm.")
		}
		body = map[string]any{"policy": policy}
		if drmID != "" {
			body["drm_configuration_id"] = drmID
		}
		method, path = http.MethodPost, "/video/v1/assets/"+providers.JSEncode(assetID)+"/playback-ids"
	case "mux.create_direct_upload":
		corsOrigin, err := providers.ProviderInputString(req.Input, "corsOrigin")
		if err != nil {
			return nil, err
		}
		body = map[string]any{"cors_origin": corsOrigin}
		if value, ok := req.Input["test"].(bool); ok {
			body["test"] = value
		}
		if n, ok, err := providers.ProviderOptionalInt(req.Input, "timeout"); err != nil {
			return nil, err
		} else if ok {
			body["timeout"] = n
		}
		if settings, err := muxDirectUploadSettings(req.Input["newAssetSettings"]); err != nil {
			return nil, err
		} else if settings != nil {
			body["new_asset_settings"] = settings
		}
		method, path = http.MethodPost, "/video/v1/uploads"
	case "mux.get_direct_upload":
		uploadID, err := providers.ProviderInputString(req.Input, "uploadId")
		if err != nil {
			return nil, err
		}
		path = "/video/v1/uploads/" + providers.JSEncode(uploadID)
	case "mux.list_direct_uploads":
		path = "/video/v1/uploads"
		for _, key := range []string{"limit", "page"} {
			if n, ok, err := providers.ProviderOptionalInt(req.Input, key); err != nil {
				return nil, err
			} else if ok {
				query.Set(key, strconv.Itoa(n))
			}
		}
	case "mux.cancel_direct_upload":
		uploadID, err := providers.ProviderInputString(req.Input, "uploadId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodPut, "/video/v1/uploads/"+providers.JSEncode(uploadID)+"/cancel"
	case "mux.get_playback_id":
		playbackID, err := providers.ProviderInputString(req.Input, "playbackId")
		if err != nil {
			return nil, err
		}
		path = "/video/v1/playback-ids/" + providers.JSEncode(playbackID)
	}

	headers := map[string]string{"accept": "application/json", "authorization": "Basic " + basic}
	if body != nil {
		headers["content-type"] = "application/json"
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, muxRedact(err, secrets)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, muxRedact(err, secrets)
	}
	if status < 200 || status >= 300 {
		message := muxErrorMessage(payload, status)
		return nil, muxRedact(providers.ProviderStatusError(status, providers.ProviderRedactKey(message, secrets[0])), secrets)
	}
	envelope, _ := payload.(map[string]any)
	if envelope == nil {
		return nil, muxRedact(contract.Errorf(contract.ErrProviderRequest, "Mux returned a non-object JSON response."), secrets)
	}
	data, _ := envelope["data"].(map[string]any)

	switch req.ActionID {
	case "mux.create_asset", "mux.get_asset", "mux.update_asset":
		if data == nil {
			return nil, muxRedact(contract.Errorf(contract.ErrProviderRequest, "Mux response missing data object."), secrets)
		}
		return map[string]any{"asset": data}, nil
	case "mux.create_direct_upload", "mux.get_direct_upload", "mux.cancel_direct_upload":
		if data == nil {
			return nil, muxRedact(contract.Errorf(contract.ErrProviderRequest, "Mux response missing data object."), secrets)
		}
		return map[string]any{"upload": data}, nil
	case "mux.delete_asset":
		return map[string]any{"deleted": true, "assetId": providers.ProviderOptionalString(req.Input, "assetId")}, nil
	case "mux.list_assets":
		assets, _ := envelope["data"].([]any)
		if assets == nil {
			return nil, muxRedact(contract.Errorf(contract.ErrProviderRequest, "Mux list assets response missing data array."), secrets)
		}
		nextCursor := providers.ProviderOptionalString(envelope, "next_cursor")
		var cursor any
		if nextCursor != "" {
			cursor = nextCursor
		}
		return map[string]any{"assets": assets, "nextCursor": cursor}, nil
	case "mux.list_direct_uploads":
		uploads, _ := envelope["data"].([]any)
		if uploads == nil {
			return nil, muxRedact(contract.Errorf(contract.ErrProviderRequest, "Mux list uploads response missing data array."), secrets)
		}
		return map[string]any{"uploads": uploads}, nil
	case "mux.create_playback_id", "mux.get_playback_id":
		if data == nil {
			return nil, muxRedact(contract.Errorf(contract.ErrProviderRequest, "Mux response missing data object."), secrets)
		}
		return map[string]any{"playbackId": data}, nil
	}

	return payload, nil
}

func muxValidateSourceURL(value string) error {
	parsed, err := url.Parse(value)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return contract.Errorf(contract.ErrInvalidInput, "sourceUrl must be a valid http or https URL.")
	}
	host := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if strings.Contains(host, ":") || host == "localhost" || host == "metadata.google.internal" ||
		strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".localhost") {
		return contract.Errorf(contract.ErrInvalidInput, "sourceUrl must not target local or metadata hosts.")
	}
	if ip := net.ParseIP(host); ip != nil && providers.BlockedProxyIP(ip) {
		return contract.Errorf(contract.ErrInvalidInput, "sourceUrl must not target a private or reserved IP address.")
	}

	return nil
}

func muxStringList(input map[string]any, key string) []any {
	value, exists := input[key]
	if !exists || value == nil {
		return nil
	}
	list, ok := value.([]any)
	if !ok {
		return nil
	}
	for _, item := range list {
		if _, ok := item.(string); !ok {
			return nil
		}
	}

	return list
}

func muxAssetMeta(value any) map[string]any {
	if value == nil {
		return nil
	}
	meta, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	out := map[string]any{}
	for src, dst := range map[string]string{"title": "title", "creatorId": "creator_id", "externalId": "external_id"} {
		if text := providers.ProviderOptionalString(meta, src); text != "" {
			out[dst] = text
		}
	}
	if len(out) == 0 {
		return nil
	}

	return out
}

func muxDirectUploadSettings(value any) (map[string]any, error) {
	if value == nil {
		return nil, nil
	}
	settings, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "newAssetSettings must be an object.")
	}
	out := map[string]any{}
	if policies := muxStringList(settings, "playbackPolicies"); policies != nil {
		out["playback_policies"] = policies
	}
	for src, dst := range map[string]string{"videoQuality": "video_quality", "maxResolutionTier": "max_resolution_tier", "passthrough": "passthrough"} {
		if text := providers.ProviderOptionalString(settings, src); text != "" {
			out[dst] = text
		}
	}
	if meta := muxAssetMeta(settings["meta"]); meta != nil {
		out["meta"] = meta
	}
	if len(out) == 0 {
		return nil, nil
	}

	return out, nil
}

func muxErrorMessage(payload any, status int) string {
	envelope, _ := payload.(map[string]any)
	if envelope != nil {
		errorObject, _ := envelope["error"].(map[string]any)
		if errorObject != nil {
			if messages, ok := errorObject["messages"].([]any); ok {
				parts := make([]string, 0, len(messages))
				for _, item := range messages {
					if text, ok := item.(string); ok && text != "" {
						parts = append(parts, text)
					}
				}
				if len(parts) > 0 {
					return strings.Join(parts, "; ")
				}
			}
			if errorType := providers.ProviderOptionalString(errorObject, "type"); errorType != "" {
				return errorType
			}
		}
		if errorsList, ok := envelope["errors"].([]any); ok {
			parts := make([]string, 0, len(errorsList))
			for _, item := range errorsList {
				if text, ok := item.(string); ok && text != "" {
					parts = append(parts, text)
				}
			}
			if len(parts) > 0 {
				return strings.Join(parts, "; ")
			}
		}
	}

	return "Mux request failed with HTTP " + strconv.Itoa(status)
}

func muxRedact(err error, secrets []string) error {
	for _, secret := range secrets {
		err = providers.ProviderRedactError(err, secret)
		if runtimeErr, ok := err.(*contract.RuntimeError); ok {
			runtimeErr.Message = providers.ProviderRedactKey(runtimeErr.Message, secret)
		}
	}

	return err
}
