package productivity

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const imgbbBaseURL = "https://api.imgbb.com"

// imgbbExecutor implements ImgBB image upload.
type imgbbExecutor struct {
	client  *http.Client
	baseURL string
}

func NewImgbbExecutor() *imgbbExecutor {
	return &imgbbExecutor{client: http.DefaultClient, baseURL: imgbbBaseURL}
}

func (e *imgbbExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if req.ActionID != "imgbb.upload_image" {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "ImgBB", providers.APIKeyQuery("key"))
	if err != nil {
		return nil, err
	}
	parts, err := imgbbForm(req.Input)
	if err != nil {
		return nil, err
	}
	target := e.baseURL + "/1/upload?key=" + providers.JSEncode(auth.QueryValue)
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:    http.MethodPost,
		URL:       target,
		Multipart: &providers.MultipartBody{Parts: parts},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := imgbbPayload(raw)
	record, _ := payload.(map[string]any)
	effective := status
	if number, ok := record["status"].(float64); ok {
		effective = int(number)
	}
	success, hasSuccess := record["success"].(bool)
	failed := status < 200 || status >= 300 || (hasSuccess && !success) || (effective >= 400)
	if failed {
		mapped := effective
		if mapped != http.StatusTooManyRequests && mapped != http.StatusBadRequest {
			mapped = http.StatusBadGateway
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(mapped, imgbbMessage(payload)), secret)
	}
	data, ok := record["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ImgBB upload response.data did not include an object.")
	}
	upload, err := imgbbNormalize(data)
	if err != nil {
		return nil, err
	}
	return map[string]any{"upload": upload}, nil
}

func imgbbForm(input map[string]any) ([]providers.MultipartPart, error) {
	imageURL := providers.ProviderOptionalString(input, "imageUrl")
	content := providers.ProviderOptionalString(input, "contentBase64")
	if (imageURL == "") == (content == "") {
		return nil, contract.Errorf(contract.ErrInvalidInput, "exactly one of imageUrl or contentBase64 is required.")
	}
	image := imageURL
	if content != "" {
		image = content
	}
	parts := []providers.MultipartPart{
		{Name: "image", Content: []byte(image)},
	}
	if name := providers.ProviderOptionalString(input, "name"); name != "" {
		parts = append(parts, providers.MultipartPart{Name: "name", Content: []byte(name)})
	}
	if expiration, ok, err := providers.ProviderOptionalInt(input, "expiration"); err != nil {
		return nil, err
	} else if ok {
		if expiration < 60 || expiration > 15552000 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "expiration must be from 60 to 15552000.")
		}
		parts = append(parts, providers.MultipartPart{Name: "expiration", Content: []byte(strconv.Itoa(expiration))})
	}
	return parts, nil
}

func imgbbRequiredString(record map[string]any, key string) (string, error) {
	text, ok := record[key].(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "ImgBB upload response.%s did not include a string.", key)
	}
	return text, nil
}

func imgbbRequiredInt(record map[string]any, key string) (float64, error) {
	value, ok := record[key].(float64)
	if !ok || value < 0 || value != float64(int(value)) {
		return 0, contract.Errorf(contract.ErrProviderRequest, "ImgBB upload response.%s did not include an integer.", key)
	}
	return value, nil
}

func imgbbVariant(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ImgBB %s did not include an object.", label)
	}
	filename, err := imgbbRequiredString(record, "filename")
	if err != nil {
		return nil, err
	}
	name, err := imgbbRequiredString(record, "name")
	if err != nil {
		return nil, err
	}
	mime, err := imgbbRequiredString(record, "mime")
	if err != nil {
		return nil, err
	}
	extension, err := imgbbRequiredString(record, "extension")
	if err != nil {
		return nil, err
	}
	target, err := imgbbRequiredString(record, "url")
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"filename": filename, "name": name, "mimeType": mime, "extension": extension, "url": target,
	}, nil
}

func imgbbNormalize(data map[string]any) (map[string]any, error) {
	id, err := imgbbRequiredString(data, "id")
	if err != nil {
		return nil, err
	}
	viewerURL, err := imgbbRequiredString(data, "url_viewer")
	if err != nil {
		return nil, err
	}
	imageURL, err := imgbbRequiredString(data, "url")
	if err != nil {
		return nil, err
	}
	width, err := imgbbRequiredInt(data, "width")
	if err != nil {
		return nil, err
	}
	height, err := imgbbRequiredInt(data, "height")
	if err != nil {
		return nil, err
	}
	size, err := imgbbRequiredInt(data, "size")
	if err != nil {
		return nil, err
	}
	uploadedAt, err := imgbbRequiredInt(data, "time")
	if err != nil {
		return nil, err
	}
	deleteURL, err := imgbbRequiredString(data, "delete_url")
	if err != nil {
		return nil, err
	}
	image, err := imgbbVariant(data["image"], "image")
	if err != nil {
		return nil, err
	}
	upload := map[string]any{
		"id": id, "title": image["name"], "viewerUrl": viewerURL, "imageUrl": imageURL,
		"displayUrl": imageURL, "width": width, "height": height, "sizeBytes": size,
		"uploadedAtUnix": uploadedAt, "expirationSeconds": float64(0), "image": image,
		"thumb": nil, "medium": nil, "deleteUrl": deleteURL,
	}
	if title, ok := data["title"].(string); ok && strings.TrimSpace(title) != "" {
		upload["title"] = title
	}
	if display, ok := data["display_url"].(string); ok && strings.TrimSpace(display) != "" {
		upload["displayUrl"] = display
	}
	if expiration, ok, err := providers.ProviderOptionalInt(data, "expiration"); err == nil && ok {
		upload["expirationSeconds"] = float64(expiration)
	}
	if data["thumb"] != nil {
		thumb, err := imgbbVariant(data["thumb"], "thumb")
		if err != nil {
			return nil, err
		}
		upload["thumb"] = thumb
	}
	if data["medium"] != nil {
		medium, err := imgbbVariant(data["medium"], "medium")
		if err != nil {
			return nil, err
		}
		upload["medium"] = medium
	}
	return upload, nil
}

func imgbbPayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return map[string]any{}
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	return payload
}

func imgbbMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if ok {
		for _, key := range []string{"message", "status_txt"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
		if text, ok := record["error"].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
		if nested, ok := record["error"].(map[string]any); ok {
			if text, ok := nested["message"].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
		if data, ok := record["data"].(map[string]any); ok {
			if text, ok := data["message"].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
			if nested, ok := data["error"].(map[string]any); ok {
				if text, ok := nested["message"].(string); ok && strings.TrimSpace(text) != "" {
					return text
				}
			}
		}
	}
	return "ImgBB request failed"
}
