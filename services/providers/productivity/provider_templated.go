package productivity

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const templatedBaseURL = "https://api.templated.io/v1"

type templatedExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTemplatedExecutor() *templatedExecutor {
	return &templatedExecutor{client: http.DefaultClient, baseURL: templatedBaseURL}
}

func (e *templatedExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "Templated",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("Authorization", "Bearer "),
		Headers: map[string]string{"accept": "application/json", "content-type": "application/json"},
		Message: func(payload any, _ int) string { return providers.ProviderRESTPayloadMessage(payload) },
		Validate: func(action string, input map[string]any) error {
			switch action {
			case "templated.get_template", "templated.create_render":
				if _, err := providers.ProviderInputString(input, "templateId"); err != nil {
					return err
				}
				if action == "templated.create_render" {
					if value, ok := input["layers"]; ok && value != nil {
						if _, ok := value.(map[string]any); !ok {
							return contract.Errorf(contract.ErrInvalidInput, "layers must be an object.")
						}
					}
				}
			case "templated.get_render", "templated.delete_render":
				_, err := providers.ProviderInputString(input, "renderId")
				return err
			case "templated.list_templates":
				if value, ok := input["tags"]; ok && value != nil {
					if _, _, err := providers.ProviderOptionalStrings(input, "tags"); err != nil {
						return err
					}
				}
			}
			return nil
		},
		ExtraQuery: func(action string, input map[string]any) map[string]string {
			if action != "templated.list_templates" {
				return nil
			}
			query := map[string]string{}
			for _, key := range []string{"query", "page", "limit", "width", "height", "externalId", "includeLayers", "includePages"} {
				if value := input[key]; value != nil {
					query[key] = providers.ProviderQueryString(value)
				}
			}
			if tags, _, _ := providers.ProviderOptionalStrings(input, "tags"); len(tags) > 0 {
				query["tags"] = strings.Join(tags, ",")
			}
			return query
		},
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			if action != "templated.create_render" {
				return input, nil
			}
			mapping := map[string]string{
				"templateId": "template", "format": "format", "transparent": "transparent", "flatten": "flatten",
				"cmyk": "cmyk", "name": "name", "background": "background", "width": "width", "height": "height",
				"scale": "scale", "externalId": "external_id", "async": "async", "webhookUrl": "webhook_url", "layers": "layers",
			}
			body := map[string]any{}
			for src, dst := range mapping {
				if value, ok := input[src]; ok && value != nil {
					body[dst] = value
				}
			}
			return body, nil
		},
		ResolvePath: func(_, path string, input map[string]any) (string, error) {
			if !strings.Contains(path, "__ID__") {
				return path, nil
			}
			key := "templateId"
			if strings.HasPrefix(path, "/render/") {
				key = "renderId"
			}
			id, err := providers.ProviderInputString(input, key)
			if err != nil {
				return "", err
			}
			return strings.ReplaceAll(path, "__ID__", providers.JSEncode(id)), nil
		},
		Transform: func(action string, payload any, _ http.Header, input map[string]any) (any, error) {
			switch action {
			case "templated.get_account":
				return map[string]any{"account": templatedNormalize(payload, map[string]string{
					"id": "id", "name": "name", "email": "email", "plan": "plan",
					"watermark": "watermark", "createdAt": "createdAt",
				})}, nil
			case "templated.get_template":
				return map[string]any{"template": templatedNormalize(payload, templatedTemplateFields)}, nil
			case "templated.list_templates":
				items, err := templatedCollection(payload, "templates", "template")
				if err != nil {
					return nil, err
				}
				out := make([]any, 0, len(items))
				for _, item := range items {
					out = append(out, templatedNormalize(item, templatedTemplateFields))
				}
				return map[string]any{"templates": out}, nil
			case "templated.get_render":
				return map[string]any{"render": templatedNormalize(payload, templatedRenderFields)}, nil
			case "templated.list_renders":
				items, err := templatedCollection(payload, "renders", "render")
				if err != nil {
					return nil, err
				}
				out := make([]any, 0, len(items))
				for _, item := range items {
					out = append(out, templatedNormalize(item, templatedRenderFields))
				}
				return map[string]any{"renders": out}, nil
			case "templated.create_render":
				record, ok := payload.(map[string]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "Templated response must be an object.")
				}
				items := []any{record}
				if list, ok := record["data"].([]any); ok {
					items = list
				}
				out := make([]any, 0, len(items))
				for _, item := range items {
					out = append(out, templatedNormalize(item, templatedRenderFields))
				}
				return map[string]any{"renders": out}, nil
			case "templated.delete_render":
				return map[string]any{"deleted": true, "renderId": providers.ProviderOptionalString(input, "renderId")}, nil
			}
			return payload, nil
		},
		Routes: map[string]providers.RESTRoute{
			"templated.get_account":    {Path: "/account"},
			"templated.list_templates": {Path: "/templates"},
			"templated.get_template":   {Path: "/template/__ID__", Query: []string{"includeLayers", "includePages"}, NotFoundAsInvalidInput: true},
			"templated.create_render":  {Method: http.MethodPost, Path: "/render", ForwardInput: true},
			"templated.list_renders":   {Path: "/renders"},
			"templated.get_render":     {Path: "/render/__ID__", NotFoundAsInvalidInput: true},
			"templated.delete_render":  {Method: http.MethodDelete, Path: "/render/__ID__", NotFoundAsInvalidInput: true},
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

var templatedTemplateFields = map[string]string{
	"id": "id", "name": "name", "description": "description", "width": "width", "height": "height",
	"thumbnail": "thumbnail", "background": "background", "layersCount": "layersCount",
	"folderId": "folderId", "externalId": "externalId", "user": "user", "layers": "layers",
	"pages": "pages", "tags": "tags",
}

var templatedRenderFields = map[string]string{
	"id": "id", "url": "url", "width": "width", "height": "height", "name": "name",
	"status": "status", "format": "format", "templateId": "templateId",
	"templateName": "templateName", "createdAt": "createdAt", "externalId": "externalId",
}

func templatedNormalize(payload any, fields map[string]string) map[string]any {
	record, ok := payload.(map[string]any)
	if !ok {
		record = map[string]any{}
	}
	out := map[string]any{}
	for dst, src := range fields {
		if value, ok := record[src]; ok {
			out[dst] = value
		}
	}
	for _, key := range []string{"user", "layers", "pages"} {
		if _, ok := out[key]; ok {
			if nested, ok := out[key].(map[string]any); ok && key == "user" {
				out[key] = providers.ProviderPickMap(nested, "id", "name")
			}
		}
	}
	return out
}

func templatedCollection(payload any, plural, singular string) ([]any, error) {
	switch typed := payload.(type) {
	case []any:
		return typed, nil
	case map[string]any:
		for _, key := range []string{"data", plural, singular} {
			if items, ok := typed[key].([]any); ok {
				return items, nil
			}
		}
	}
	return nil, contract.Errorf(contract.ErrProviderRequest, "Templated returned an unexpected %s payload.", plural)
}
