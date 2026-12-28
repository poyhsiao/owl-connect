package productivity

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const templatefoxBaseURL = "https://api.templatefox.com"

type templatefoxExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTemplatefoxExecutor() *templatefoxExecutor {
	return &templatefoxExecutor{client: http.DefaultClient, baseURL: templatefoxBaseURL}
}

func (e *templatefoxExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec := providers.RESTSpec{
		Label:   "TemplateFox",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("x-api-key", ""),
		Headers: map[string]string{"accept": "application/json", "content-type": "application/json"},
		Message: func(payload any, _ int) string { return providers.ProviderRESTPayloadMessage(payload) },
		Validate: func(action string, input map[string]any) error {
			switch action {
			case "templatefox.create_pdf", "templatefox.create_image":
				if _, err := providers.ProviderInputString(input, "templateId"); err != nil {
					return err
				}
			case "templatefox.merge_pdfs":
				if _, _, err := providers.ProviderOptionalStrings(input, "pdfUrls"); err != nil {
					return err
				}
			case "templatefox.extract_pdf_pages":
				if _, err := providers.ProviderInputString(input, "pdfUrl"); err != nil {
					return err
				}
			case "templatefox.get_template_fields":
				_, err := providers.ProviderInputString(input, "templateId")
				return err
			case "templatefox.rotate_pdf":
				return templatefoxValidateRotation(input)
			}
			return nil
		},
		ExtraQuery: func(action string, input map[string]any) map[string]string {
			if action != "templatefox.list_templates" {
				return nil
			}
			if kind := providers.ProviderOptionalString(input, "kind"); kind != "" {
				return map[string]string{"kind": kind}
			}
			return nil
		},
		Prepare: func(action string, input map[string]any) (map[string]any, error) {
			switch action {
			case "templatefox.create_pdf":
				body := providers.ProviderPickMap(input, "templateId", "data", "expiration", "filename", "pdfVariant", "version")
				templatefoxRemap(body, "templateId", "template_id")
				templatefoxRemap(body, "pdfVariant", "pdf_variant")
				body["export_type"] = "url"
				return body, nil
			case "templatefox.create_image":
				body := providers.ProviderPickMap(input, "templateId", "data", "format", "width", "quality", "expiration", "filename", "version")
				templatefoxRemap(body, "templateId", "template_id")
				body["export_type"] = "url"
				if value, ok := input["modifications"]; ok && value != nil {
					items, ok := value.([]any)
					if !ok {
						return nil, contract.Errorf(contract.ErrInvalidInput, "modifications must be an array.")
					}
					mods := make([]any, 0, len(items))
					for _, item := range items {
						record, ok := item.(map[string]any)
						if !ok {
							return nil, contract.Errorf(contract.ErrInvalidInput, "modifications must contain objects.")
						}
						if _, err := providers.ProviderInputString(record, "name"); err != nil {
							return nil, err
						}
						mod := providers.ProviderPickMap(record, "name", "text", "imageUrl", "color", "background", "hidden")
						templatefoxRemap(mod, "imageUrl", "image_url")
						mods = append(mods, mod)
					}
					body["modifications"] = mods
				}
				return body, nil
			case "templatefox.merge_pdfs":
				urls, _, _ := providers.ProviderOptionalStrings(input, "pdfUrls")
				pdfs := make([]any, 0, len(urls))
				for _, url := range urls {
					pdfs = append(pdfs, map[string]any{"pdf_url": url})
				}
				return templatefoxToolBody(input, map[string]any{"pdfs": pdfs}), nil
			case "templatefox.extract_pdf_pages":
				return templatefoxToolBody(input, providers.ProviderPickMap(input, "pdfUrl", "pages")), nil
			case "templatefox.rotate_pdf":
				body := templatefoxToolBody(input, providers.ProviderPickMap(input, "pdfUrl", "rotation"))
				if value, ok := input["pageRotations"]; ok {
					body["page_rotations"] = value
				}
				return body, nil
			}
			return input, nil
		},
		ResolvePath: func(_, path string, input map[string]any) (string, error) {
			if !strings.Contains(path, "__ID__") {
				return path, nil
			}
			id, err := providers.ProviderInputString(input, "templateId")
			if err != nil {
				return "", err
			}
			return strings.ReplaceAll(path, "__ID__", providers.JSEncode(id)), nil
		},
		Transform: func(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
			switch action {
			case "templatefox.get_account":
				record, err := templatefoxObject(payload, "account")
				if err != nil {
					return nil, err
				}
				return map[string]any{"account": map[string]any{
					"credits": record["credits"],
					"email":   record["email"],
				}}, nil
			case "templatefox.list_templates":
				record, err := templatefoxObject(payload, "templates response")
				if err != nil {
					return nil, err
				}
				items, ok := record["templates"].([]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "TemplateFox response missing templates.")
				}
				return map[string]any{"templates": items}, nil
			case "templatefox.get_template_fields":
				items, ok := payload.([]any)
				if !ok {
					return nil, contract.Errorf(contract.ErrProviderRequest, "TemplateFox response missing fields.")
				}
				return map[string]any{"fields": items}, nil
			case "templatefox.create_image", "templatefox.create_pdf", "templatefox.merge_pdfs", "templatefox.extract_pdf_pages", "templatefox.rotate_pdf":
				record, err := templatefoxObject(payload, "url result")
				if err != nil {
					return nil, err
				}
				return map[string]any{
					"url":              record["url"],
					"filename":         record["filename"],
					"creditsRemaining": record["credits_remaining"],
					"expiresIn":        record["expires_in"],
					"warnings":         record["warnings"],
				}, nil
			}
			return payload, nil
		},
		Routes: map[string]providers.RESTRoute{
			"templatefox.create_pdf":          {Method: http.MethodPost, Path: "/v1/pdf/create", ForwardInput: true},
			"templatefox.create_image":        {Method: http.MethodPost, Path: "/v1/image/create", ForwardInput: true},
			"templatefox.merge_pdfs":          {Method: http.MethodPost, Path: "/v1/pdf-tools/merge", ForwardInput: true},
			"templatefox.extract_pdf_pages":   {Method: http.MethodPost, Path: "/v1/pdf-tools/extract-pages", ForwardInput: true},
			"templatefox.rotate_pdf":          {Method: http.MethodPost, Path: "/v1/pdf-tools/rotate", ForwardInput: true},
			"templatefox.list_templates":      {Path: "/v1/templates"},
			"templatefox.get_template_fields": {Path: "/v1/templates/__ID__/fields", NotFoundAsInvalidInput: true},
			"templatefox.get_account":         {Path: "/v1/account"},
		},
	}

	return providers.ExecuteREST(ctx, e.client, spec, req)
}

func templatefoxRemap(body map[string]any, from, to string) {
	if value, ok := body[from]; ok {
		delete(body, from)
		body[to] = value
	}
}

func templatefoxToolBody(input map[string]any, values map[string]any) map[string]any {
	body := map[string]any{"export_type": "url"}
	for key, value := range values {
		body[key] = value
	}
	templatefoxRemap(body, "pdfUrl", "pdf_url")
	for _, key := range []string{"expiration", "filename"} {
		if value := input[key]; value != nil {
			body[key] = value
		}
	}
	return body
}

func templatefoxValidateRotation(input map[string]any) error {
	rotation, hasRotation := input["rotation"]
	pageRotations, hasPageRotations := input["pageRotations"]
	if hasRotation && rotation != nil {
		value, ok := templatefoxRotationValue(rotation)
		if !ok {
			return contract.Errorf(contract.ErrInvalidInput, "rotation must be one of 0, 90, 180, or 270.")
		}
		if float64(int(value)) != value {
			return contract.Errorf(contract.ErrInvalidInput, "rotation must be one of 0, 90, 180, or 270.")
		}
	}
	if hasPageRotations && pageRotations != nil {
		object, ok := pageRotations.(map[string]any)
		if !ok {
			return contract.Errorf(contract.ErrInvalidInput, "pageRotations must be an object.")
		}
		for page, value := range object {
			pageNumber, err := strconv.Atoi(page)
			if err != nil || pageNumber < 1 || strconv.Itoa(pageNumber) != page {
				return contract.Errorf(contract.ErrInvalidInput, "pageRotations must map positive page numbers to rotations.")
			}
			if _, ok := templatefoxRotationValue(value); !ok {
				return contract.Errorf(contract.ErrInvalidInput, "pageRotations values must be 0, 90, 180, or 270.")
			}
		}
	}
	if !hasRotation && !hasPageRotations {
		return contract.Errorf(contract.ErrInvalidInput, "Either rotation or pageRotations is required.")
	}
	if hasRotation && hasPageRotations && rotation != nil && pageRotations != nil {
		return contract.Errorf(contract.ErrInvalidInput, "Use either rotation or pageRotations, not both.")
	}
	return nil
}

func templatefoxRotationValue(value any) (float64, bool) {
	number, ok := value.(float64)
	return number, ok && (number == 0 || number == 90 || number == 180 || number == 270)
}

func templatefoxObject(payload any, label string) (map[string]any, error) {
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "TemplateFox returned an unexpected %s.", label)
	}
	return record, nil
}
