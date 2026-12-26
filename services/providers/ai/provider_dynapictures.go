package ai

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const dynapicturesBaseURL = "https://api.dynapictures.com"

// DynapicturesExecutor implements DynaPictures template and image generation actions.
type DynapicturesExecutor struct {
	Client  *http.Client
	BaseURL string
}

func NewDynapicturesExecutor() *DynapicturesExecutor { return &DynapicturesExecutor{} }

func (e *DynapicturesExecutor) baseURL() string {
	if e.BaseURL != "" {
		return e.BaseURL
	}

	return dynapicturesBaseURL
}

func (e *DynapicturesExecutor) client() *http.Client {
	if e.Client != nil {
		return e.Client
	}

	return http.DefaultClient
}

func (e *DynapicturesExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "dynapictures.list_templates", "dynapictures.get_template", "dynapictures.generate_images":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "DynaPictures", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "dynapictures.list_templates":
		payload, err := e.request(ctx, auth, secret, "/templates", http.MethodGet, nil)
		if err != nil {
			return nil, err
		}
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "DynaPictures returned an invalid templates list")
		}
		templates := make([]any, 0, len(items))
		for _, item := range items {
			record, err := dynapicturesObject(item, "template")
			if err != nil {
				return nil, err
			}
			templates = append(templates, dynapicturesTemplate(record))
		}

		return map[string]any{"templates": templates}, nil
	case "dynapictures.get_template":
		templateID, err := providers.ProviderInputString(req.Input, "templateId")
		if err != nil {
			return nil, err
		}
		payload, err := e.request(ctx, auth, secret, "/templates/"+url.PathEscape(templateID), http.MethodGet, nil)
		if err != nil {
			return nil, err
		}
		record, err := dynapicturesObject(payload, "template")
		if err != nil {
			return nil, err
		}

		return map[string]any{"template": dynapicturesTemplate(record)}, nil
	default:
		templateID, err := providers.ProviderInputString(req.Input, "templateId")
		if err != nil {
			return nil, err
		}
		if _, hasParams := req.Input["params"]; hasParams {
			if _, hasPages := req.Input["pages"]; hasPages {
				return nil, contract.Errorf(contract.ErrInvalidInput, "params and pages cannot be used together")
			}
		}
		body := map[string]any{}
		if format := providers.ProviderOptionalString(req.Input, "format"); format != "" {
			body["format"] = format
		}
		if metadata := providers.ProviderOptionalString(req.Input, "metadata"); metadata != "" {
			body["metadata"] = metadata
		}
		if value, ok := req.Input["params"]; ok {
			body["params"] = value
		}
		if value, ok := req.Input["pages"]; ok {
			body["pages"] = value
		}
		payload, err := e.request(ctx, auth, secret, "/designs/"+url.PathEscape(templateID), http.MethodPost, body)
		if err != nil {
			return nil, err
		}
		record, err := dynapicturesObject(payload, "generation result")
		if err != nil {
			return nil, err
		}
		resolvedID := dynapicturesOptionalString(record, "templateId")
		if resolvedID == "" {
			resolvedID = dynapicturesOptionalString(record, "templateUid")
		}
		if resolvedID == "" {
			resolvedID = templateID
		}
		out := map[string]any{
			"templateId": resolvedID, "templateName": dynapicturesNullableString(record, "templateName"), "raw": record,
		}
		if pages, ok := record["pages"].([]any); ok {
			images := make([]any, 0, len(pages))
			for _, page := range pages {
				image, err := dynapicturesObject(page, "generated page")
				if err != nil {
					return nil, err
				}
				images = append(images, dynapicturesImage(image))
			}
			out["images"] = images
		} else {
			out["images"] = []any{dynapicturesImage(record)}
		}

		return out, nil
	}
}

func (e *DynapicturesExecutor) request(ctx context.Context, auth providers.APIKeyAuth, secret, path, method string, body any) (any, error) {
	raw, status, err := providers.DoProviderCall(ctx, e.client(), providers.ProviderCall{
		Method: method, URL: e.baseURL() + path, Body: body,
		Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := dynapicturesErrorMessage(payload)
		if message == "" {
			message = fmt.Sprintf("DynaPictures request failed with HTTP %d", status)
		}

		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}

	return payload, nil
}

func dynapicturesObject(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "DynaPictures returned an invalid %s", label)
	}

	return record, nil
}

func dynapicturesOptionalString(record map[string]any, key string) string {
	text, _ := record[key].(string)

	return text
}

func dynapicturesNullableString(record map[string]any, key string) any {
	if text := dynapicturesOptionalString(record, key); text != "" {
		return text
	}

	return nil
}

func dynapicturesRequiredString(record map[string]any, key string) (string, error) {
	text := dynapicturesOptionalString(record, key)
	if text == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "DynaPictures response missing %s", key)
	}

	return text, nil
}

func dynapicturesRequiredInt(record map[string]any, key string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(map[string]any{"v": record[key]}, "v")
	if err != nil || !ok {
		return 0, contract.Errorf(contract.ErrProviderRequest, "DynaPictures response missing integer %s", key)
	}

	return value, nil
}

func dynapicturesErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		if text, ok := payload.(string); ok {
			return strings.TrimSpace(text)
		}

		return ""
	}
	if text := dynapicturesOptionalString(record, "message"); text != "" {
		return text
	}

	return ""
}

func dynapicturesTemplate(record map[string]any) map[string]any {
	id, _ := dynapicturesRequiredString(record, "id")
	name, _ := dynapicturesRequiredString(record, "name")
	thumbnail, _ := dynapicturesRequiredString(record, "thumbnail")
	created, _ := dynapicturesRequiredString(record, "dateCreated")
	updated, _ := dynapicturesRequiredString(record, "dateUpdated")
	layers, _ := record["layers"].([]any)
	if layers == nil {
		layers = []any{}
	}

	return map[string]any{
		"id": id, "name": name, "thumbnail": thumbnail, "dateCreated": created, "dateUpdated": updated,
		"layers": layers, "raw": record,
	}
}

func dynapicturesImage(record map[string]any) map[string]any {
	id, _ := dynapicturesRequiredString(record, "id")
	imageURL, _ := dynapicturesRequiredString(record, "imageUrl")
	thumbnailURL, _ := dynapicturesRequiredString(record, "thumbnailUrl")
	width, _ := dynapicturesRequiredInt(record, "width")
	height, _ := dynapicturesRequiredInt(record, "height")
	pageIndex, _, _ := providers.ProviderOptionalInt(map[string]any{"v": record["pageIndex"]}, "v")

	return map[string]any{
		"id": id, "imageUrl": imageURL, "thumbnailUrl": thumbnailURL,
		"retinaThumbnailUrl": dynapicturesNullableString(record, "retinaThumbnailUrl"),
		"metadata":           dynapicturesNullableString(record, "metadata"),
		"width":              width, "height": height, "pageIndex": pageIndex, "raw": record,
	}
}
