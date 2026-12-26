package productivity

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

const cloudinaryBaseURL = "https://api.cloudinary.com/v1_1"

type cloudinaryExecutor struct {
	client              *http.Client
	baseURL             string
	AllowPrivateNetwork bool
}

func NewCloudinaryExecutor() *cloudinaryExecutor {
	return &cloudinaryExecutor{client: http.DefaultClient, baseURL: cloudinaryBaseURL, AllowPrivateNetwork: providers.AllowPrivateNetwork()}
}

func (e *cloudinaryExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Cloudinary", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}
	credential, err := cloudinaryCredential(req.Credentials, secret)
	if err != nil {
		return nil, err
	}
	authorization := "Basic " + base64.StdEncoding.EncodeToString([]byte(credential.apiKey+":"+credential.apiSecret))
	call := func(method, path string, query url.Values, form *providers.MultipartBody) (any, error) {
		target := strings.TrimRight(e.baseURL, "/") + "/" + url.PathEscape(credential.cloudName) + "/" + path
		if len(query) > 0 {
			target += "?" + query.Encode()
		}
		return e.request(ctx, authorization, secret, method, target, form)
	}

	switch req.ActionID {
	case "cloudinary.upload_asset":
		resourceType, err := cloudinaryResourceType(req.Input)
		if err != nil {
			return nil, err
		}
		source, err := e.uploadSource(req.Input)
		if err != nil {
			return nil, err
		}
		form := &providers.MultipartBody{Parts: []providers.MultipartPart{{Name: "file", Content: []byte(source)}}}
		cloudinaryCommonUploadFields(form, req.Input)
		payload, err := call(http.MethodPost, resourceType+"/upload", nil, form)
		if err != nil {
			return nil, err
		}
		asset, err := cloudinaryAsset(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"asset": asset}, nil
	case "cloudinary.update_asset":
		if _, ok := req.Input["displayName"]; !ok {
			if _, ok := req.Input["assetFolder"]; !ok {
				if _, ok := req.Input["tags"]; !ok {
					return nil, contract.Errorf(contract.ErrInvalidInput, "at least one of displayName, assetFolder, or tags is required.")
				}
			}
		}
		resourceType, err := cloudinaryResourceType(req.Input)
		if err != nil {
			return nil, err
		}
		publicID, err := providers.ProviderInputString(req.Input, "publicId")
		if err != nil {
			return nil, err
		}
		parts := []providers.MultipartPart{{Name: "public_id", Content: []byte(publicID)}}
		for field, name := range map[string]string{"displayName": "display_name", "assetFolder": "asset_folder"} {
			if value := providers.ProviderOptionalString(req.Input, field); value != "" {
				parts = append(parts, providers.MultipartPart{Name: name, Content: []byte(strings.TrimSpace(value))})
			}
		}
		if tags := cloudinaryTags(req.Input["tags"]); tags != "" {
			parts = append(parts, providers.MultipartPart{Name: "tags", Content: []byte(tags)})
		}
		payload, err := call(http.MethodPost, resourceType+"/explicit", nil, &providers.MultipartBody{Parts: parts})
		if err != nil {
			return nil, err
		}
		asset, err := cloudinaryAsset(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"asset": asset}, nil
	case "cloudinary.rename_asset":
		resourceType, err := cloudinaryResourceType(req.Input)
		if err != nil {
			return nil, err
		}
		from, err := providers.ProviderInputString(req.Input, "fromPublicId")
		if err != nil {
			return nil, err
		}
		to, err := providers.ProviderInputString(req.Input, "toPublicId")
		if err != nil {
			return nil, err
		}
		form := &providers.MultipartBody{Parts: []providers.MultipartPart{
			{Name: "from_public_id", Content: []byte(from)},
			{Name: "to_public_id", Content: []byte(to)},
		}}
		payload, err := call(http.MethodPost, resourceType+"/rename", nil, form)
		if err != nil {
			return nil, err
		}
		asset, err := cloudinaryAsset(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"asset": asset}, nil
	case "cloudinary.list_assets":
		resourceType, err := cloudinaryResourceType(req.Input)
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		for field, name := range map[string]string{"prefix": "prefix", "nextCursor": "next_cursor", "direction": "direction"} {
			if value := providers.ProviderOptionalString(req.Input, field); value != "" {
				query.Set(name, strings.TrimSpace(value))
			}
		}
		if value, ok, err := providers.ProviderOptionalInt(req.Input, "maxResults"); err != nil {
			return nil, err
		} else if ok {
			query.Set("max_results", strconv.Itoa(value))
		}
		for field, name := range map[string]string{"includeTags": "tags", "includeContext": "context"} {
			if value, ok := req.Input[field].(bool); ok {
				query.Set(name, strconv.FormatBool(value))
			}
		}
		payload, err := call(http.MethodGet, "resources/"+resourceType+"/upload", query, nil)
		if err != nil {
			return nil, err
		}
		record, err := cloudinaryRecord(payload, "Cloudinary list assets response")
		if err != nil {
			return nil, err
		}
		resources, ok := record["resources"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Cloudinary list assets response missing resources.")
		}
		assets := make([]any, 0, len(resources))
		for _, resource := range resources {
			asset, err := cloudinaryAsset(resource)
			if err != nil {
				return nil, err
			}
			assets = append(assets, asset)
		}
		nextCursor, _ := record["next_cursor"].(string)
		var nextCursorValue any
		if strings.TrimSpace(nextCursor) != "" {
			nextCursorValue = strings.TrimSpace(nextCursor)
		}
		return map[string]any{"assets": assets, "nextCursor": nextCursorValue}, nil
	case "cloudinary.get_asset":
		assetID, err := providers.ProviderInputString(req.Input, "assetId")
		if err != nil {
			return nil, err
		}
		payload, err := call(http.MethodGet, "resources/"+url.PathEscape(assetID), nil, nil)
		if err != nil {
			return nil, err
		}
		asset, err := cloudinaryAsset(payload)
		if err != nil {
			return nil, err
		}
		return map[string]any{"asset": asset}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *cloudinaryExecutor) request(ctx context.Context, authorization, secret, method, target string, form *providers.MultipartBody) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:    method,
		URL:       target,
		Multipart: form,
		Headers:   map[string]string{"accept": "application/json", "authorization": authorization},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(cloudinaryErrorMessage(payload), secret))
	}

	return payload, nil
}

func (e *cloudinaryExecutor) uploadSource(input map[string]any) (string, error) {
	fileURL := providers.ProviderOptionalString(input, "fileUrl")
	fileDataURI := providers.ProviderOptionalString(input, "fileDataUri")
	count := 0
	if strings.TrimSpace(fileURL) != "" {
		count++
	}
	if strings.TrimSpace(fileDataURI) != "" {
		count++
	}
	if count != 1 {
		return "", contract.Errorf(contract.ErrInvalidInput, "exactly one of fileUrl or fileDataUri is required.")
	}
	if strings.TrimSpace(fileURL) != "" {
		return e.publicURL(strings.TrimSpace(fileURL), "fileUrl")
	}
	value := strings.TrimSpace(fileDataURI)
	if !cloudinaryValidDataURI(value) {
		return "", contract.Errorf(contract.ErrInvalidInput, "fileDataUri must be a valid base64 data URI.")
	}

	return value, nil
}

// cloudinaryValidDataURI checks the RFC 2397 data URI form Cloudinary accepts
// for inline uploads, rejecting ordinary URLs and malformed base64 payloads.
func cloudinaryValidDataURI(value string) bool {
	metadata, payload, ok := strings.Cut(value, ",")
	if !ok || !strings.HasPrefix(strings.ToLower(metadata), "data:") {
		return false
	}
	metadata = metadata[len("data:"):]
	if !strings.HasSuffix(strings.ToLower(metadata), ";base64") || payload == "" {
		return false
	}
	_, err := base64.StdEncoding.DecodeString(payload)

	return err == nil
}

// publicURL validates the remote upload URL, blocking private targets.
func (e *cloudinaryExecutor) publicURL(value, field string) (string, error) {
	parsed, err := url.Parse(value)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be an absolute http(s) URL.", field)
	}
	if !e.AllowPrivateNetwork {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s must not target a private address.", field)
		}
	}

	return parsed.String(), nil
}

type cloudinaryCredentialValues struct {
	apiKey    string
	apiSecret string
	cloudName string
}

func cloudinaryCredential(credentials, apiKey string) (cloudinaryCredentialValues, error) {
	var raw struct {
		APISecret string `json:"apiSecret"`
		CloudName string `json:"cloudName"`
	}
	if err := json.Unmarshal([]byte(credentials), &raw); err != nil {
		return cloudinaryCredentialValues{}, contract.Errorf(contract.ErrCredentialInvalid, "The Cloudinary Connection credential must be JSON.")
	}
	secret := strings.TrimSpace(raw.APISecret)
	if secret == "" {
		return cloudinaryCredentialValues{}, contract.Errorf(contract.ErrCredentialInvalid, "The Cloudinary Connection credential needs an apiSecret.")
	}
	cloudName := strings.TrimSpace(raw.CloudName)
	if cloudName == "" {
		return cloudinaryCredentialValues{}, contract.Errorf(contract.ErrCredentialInvalid, "The Cloudinary Connection credential needs a cloudName.")
	}

	return cloudinaryCredentialValues{apiKey: apiKey, apiSecret: secret, cloudName: cloudName}, nil
}

func cloudinaryResourceType(input map[string]any) (string, error) {
	value := strings.TrimSpace(providers.ProviderOptionalString(input, "resourceType"))
	if value == "" {
		return "image", nil
	}
	switch value {
	case "image", "video", "raw":
		return value, nil
	default:
		return "", contract.Errorf(contract.ErrInvalidInput, "resourceType must be image, video, or raw.")
	}
}

func cloudinaryCommonUploadFields(form *providers.MultipartBody, input map[string]any) {
	for field, name := range map[string]string{"publicId": "public_id", "displayName": "display_name", "assetFolder": "asset_folder"} {
		if value := providers.ProviderOptionalString(input, field); value != "" {
			form.Parts = append(form.Parts, providers.MultipartPart{Name: name, Content: []byte(strings.TrimSpace(value))})
		}
	}
	if tags := cloudinaryTags(input["tags"]); tags != "" {
		form.Parts = append(form.Parts, providers.MultipartPart{Name: "tags", Content: []byte(tags)})
	}
}

func cloudinaryTags(value any) string {
	items, ok := value.([]any)
	if !ok {
		return ""
	}
	tags := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
			tags = append(tags, strings.TrimSpace(text))
		}
	}

	return strings.Join(tags, ",")
}

func cloudinaryRecord(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s is not an object.", label)
	}

	return record, nil
}

func cloudinaryAsset(payload any) (map[string]any, error) {
	record, err := cloudinaryRecord(payload, "Cloudinary asset response")
	if err != nil {
		return nil, err
	}
	required := map[string]string{}
	for field, key := range map[string]string{"assetId": "asset_id", "publicId": "public_id", "resourceType": "resource_type", "deliveryType": "type", "createdAt": "created_at"} {
		value, ok := record[key].(string)
		if !ok || strings.TrimSpace(value) == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Cloudinary asset response missing required fields.")
		}
		required[field] = strings.TrimSpace(value)
	}
	asset := map[string]any{
		"assetId":      required["assetId"],
		"publicId":     required["publicId"],
		"resourceType": required["resourceType"],
		"deliveryType": required["deliveryType"],
		"createdAt":    required["createdAt"],
	}
	if value, ok := cloudinaryOptionalInt(record["version"]); ok {
		asset["version"] = value
	}
	for field, key := range map[string]string{"versionId": "version_id", "signature": "signature", "format": "format", "assetFolder": "asset_folder", "displayName": "display_name", "url": "url", "secureUrl": "secure_url"} {
		if value, ok := record[key].(string); ok && strings.TrimSpace(value) != "" {
			asset[field] = strings.TrimSpace(value)
		}
	}
	for field, key := range map[string]string{"bytes": "bytes", "width": "width", "height": "height"} {
		if value, ok := cloudinaryOptionalInt(record[key]); ok {
			asset[field] = value
		}
	}
	if tags, ok := record["tags"].([]any); ok {
		normalized := make([]any, 0, len(tags))
		for _, tag := range tags {
			normalized = append(normalized, providers.ProviderStringValue(tag))
		}
		asset["tags"] = normalized
	}
	if context, ok := record["context"].(map[string]any); ok {
		asset["context"] = context
	}

	return asset, nil
}

func cloudinaryOptionalInt(value any) (int, bool) {
	switch typed := value.(type) {
	case float64:
		if typed != float64(int(typed)) {
			return 0, false
		}
		return int(typed), true
	case int:
		return typed, true
	case string:
		parsed, err := strconv.Atoi(strings.TrimSpace(typed))
		if err != nil {
			return 0, false
		}
		return parsed, true
	default:
		return 0, false
	}
}

func cloudinaryErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if ok {
		if errorRecord, ok := record["error"].(map[string]any); ok {
			if message, ok := errorRecord["message"].(string); ok && strings.TrimSpace(message) != "" {
				return strings.TrimSpace(message)
			}
		}
		if message, ok := record["message"].(string); ok && strings.TrimSpace(message) != "" {
			return strings.TrimSpace(message)
		}
	}
	if text, ok := payload.(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}

	return "Cloudinary request failed"
}
