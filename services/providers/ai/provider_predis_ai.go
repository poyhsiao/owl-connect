package ai

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"unicode"

	"app/services/contract"
	"app/services/providers"
)

const predisAIAPIBaseURL = "https://brain.predis.ai/predis_api/v1"

type predisAIExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPredisAIExecutor() *predisAIExecutor {
	return &predisAIExecutor{client: http.DefaultClient, baseURL: predisAIAPIBaseURL}
}

func (e *predisAIExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Predis.ai", providers.APIKeyHeader("Authorization", ""))
	if err != nil {
		return nil, err
	}
	headers := map[string]string{"Authorization": auth.HeaderValue, "accept": "application/json", "user-agent": providers.ProviderUserAgent}

	switch req.ActionID {
	case "predis_ai.list_templates", "predis_ai.list_posts":
		brandID, err := providers.ProviderInputString(req.Input, "brandId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		query.Set("brand_id", brandID)
		for _, tc := range []struct{ queryKey, inputKey string }{{"media_type", "mediaType"}, {"post_type", "postType"}, {"aspect_ratio", "aspectRatio"}} {
			if value := providers.ProviderOptionalString(req.Input, tc.inputKey); value != "" {
				query.Set(tc.queryKey, value)
			}
		}
		for _, tc := range []struct{ queryKey, inputKey string }{{"page_n", "pageNumber"}, {"items_n", "itemsPerPage"}} {
			if value, ok, err := providers.ProviderOptionalInt(req.Input, tc.inputKey); err != nil {
				return nil, err
			} else if ok {
				query.Set(tc.queryKey, strconv.Itoa(value))
			}
		}
		path := "/get_posts/"
		if req.ActionID == "predis_ai.list_templates" {
			path = "/get_templates/"
		}
		call := providers.ProviderCall{Method: http.MethodGet, URL: e.baseURL + path + "?" + query.Encode(), Headers: headers}
		raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "Predis.ai", secret, false)
		if err != nil {
			return nil, err
		}
		object, err := providers.ProviderJSONObject(raw, "Predis.ai response")
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		if req.ActionID == "predis_ai.list_posts" {
			return predisAINormalizeList(object, "posts"), nil
		}
		return predisAINormalizeList(object, "templates"), nil

	case "predis_ai.create_content":
		form, err := predisAICreateForm(req.Input)
		if err != nil {
			return nil, err
		}
		call := providers.ProviderCall{Method: http.MethodPost, URL: e.baseURL + "/create_content/", Headers: headers, Multipart: form}
		raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "Predis.ai", secret, false)
		if err != nil {
			return nil, err
		}
		object, err := providers.ProviderJSONObject(raw, "Predis.ai response")
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		return map[string]any{
			"postIds":    predisAIStringList(object["post_ids"]),
			"postStatus": providers.ProviderNullableString(object["post_status"]),
			"errors":     predisAIErrorList(object["errors"]),
			"raw":        object,
		}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func predisAICreateForm(input map[string]any) (*providers.MultipartBody, error) {
	brandID, err := providers.ProviderInputString(input, "brandId")
	if err != nil {
		return nil, err
	}
	text, err := providers.ProviderInputString(input, "text")
	if err != nil {
		return nil, err
	}
	if predisAIWordCount(text) < 3 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "text must contain at least 3 words.")
	}
	mediaType := providers.ProviderOptionalString(input, "mediaType")
	templateIDs, hasTemplateIDs, err := providers.ProviderOptionalList(input, "templateIds")
	if err != nil {
		return nil, err
	}
	if mediaType == "" && (!hasTemplateIDs || len(templateIDs) == 0) {
		return nil, contract.Errorf(contract.ErrInvalidInput, "create_content requires mediaType or templateIds.")
	}
	form := &providers.MultipartBody{}
	add := func(name, value string) {
		form.Parts = append(form.Parts, providers.MultipartPart{Name: name, Content: []byte(value)})
	}
	add("brand_id", brandID)
	add("text", text)
	for _, tc := range []struct{ formKey, inputKey string }{
		{"post_type", "postType"}, {"model_version", "modelVersion"}, {"input_language", "inputLanguage"},
		{"output_language", "outputLanguage"}, {"media_type", "mediaType"}, {"video_duration", "videoDuration"},
		{"author", "author"}, {"color_palette_type", "colorPaletteType"},
	} {
		if value := providers.ProviderOptionalString(input, tc.inputKey); value != "" {
			add(tc.formKey, value)
		}
	}
	if value, ok, err := providers.ProviderOptionalInt(input, "postsCount"); err != nil {
		return nil, err
	} else if ok {
		add("n_posts", strconv.Itoa(value))
	}
	for _, tc := range []struct{ formKey, inputKey string }{
		{"template_ids", "templateIds"}, {"media_urls", "mediaUrls"}, {"brand_details", "brandDetails"}, {"headlines", "headlines"},
	} {
		if value := input[tc.inputKey]; value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s is invalid.", tc.inputKey)
			}
			add(tc.formKey, string(encoded))
		}
	}
	return form, nil
}

func predisAIWordCount(text string) int {
	count, inWord := 0, false
	for _, r := range text {
		if unicode.IsSpace(r) {
			inWord = false
		} else if !inWord {
			count++
			inWord = true
		}
	}
	return count
}

func predisAINormalizeList(object map[string]any, key string) map[string]any {
	items := []any{}
	for _, item := range predisAIObjectList(object[key]) {
		if key == "posts" {
			items = append(items, map[string]any{
				"postId":    providers.ProviderNullableString(item["post_id"]),
				"urls":      predisAIStringList(item["urls"]),
				"caption":   providers.ProviderNullableString(item["caption"]),
				"mediaType": providers.ProviderNullableString(item["media_type"]),
				"raw":       item,
			})
		} else {
			items = append(items, map[string]any{
				"templateId": providers.ProviderNullableString(item["template_id"]),
				"mediaType":  providers.ProviderNullableString(item["media_type"]),
				"raw":        item,
			})
		}
	}
	return map[string]any{
		key:          items,
		"totalPages": predisAINullableInt(object["total_pages"]),
		"errors":     predisAIErrorList(object["errors"]),
		"raw":        object,
	}
}

func predisAIObjectList(value any) []map[string]any {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	result := make([]map[string]any, 0, len(items))
	for _, item := range items {
		if object, ok := item.(map[string]any); ok {
			result = append(result, object)
		}
	}
	return result
}

func predisAIStringList(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return []string{}
	}
	result := make([]string, 0, len(items))
	for _, item := range items {
		if text, ok := item.(string); ok {
			result = append(result, text)
		}
	}
	return result
}

func predisAIErrorList(value any) []any {
	result := []any{}
	for _, item := range predisAIObjectList(value) {
		result = append(result, item)
	}
	return result
}

func predisAINullableInt(value any) any {
	if value == nil || value == "" {
		return nil
	}
	if n, ok, _ := providers.ProviderOptionalInt(map[string]any{"v": value}, "v"); ok {
		return n
	}
	return nil
}
