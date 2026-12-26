package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const imgixBaseURL = "https://api.imgix.com/api/v1/"

// imgixExecutor implements Imgix JSON:API source and purge actions.
type imgixExecutor struct {
	client  *http.Client
	baseURL string
}

func NewImgixExecutor() *imgixExecutor {
	return &imgixExecutor{client: http.DefaultClient, baseURL: imgixBaseURL}
}

func (e *imgixExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var method, path string
	var body any
	query := url.Values{}
	input := req.Input
	switch req.ActionID {
	case "imgix.list_sources":
		path = "sources"
		if err := imgixListQuery(input, query); err != nil {
			return nil, err
		}
	case "imgix.get_source":
		id, err := providers.ProviderInputString(input, "sourceId")
		if err != nil {
			return nil, err
		}
		path = "sources/" + providers.JSEncode(id)
		if fields := providers.ProviderOptionalString(input, "fieldsSources"); fields != "" {
			query.Set("fields[sources]", fields)
		}
	case "imgix.update_source":
		id, err := providers.ProviderInputString(input, "sourceId")
		if err != nil {
			return nil, err
		}
		attributes, ok := input["attributes"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "attributes must be an object.")
		}
		method, path = http.MethodPatch, "sources/"+providers.JSEncode(id)
		body = map[string]any{"data": map[string]any{"type": "sources", "id": id, "attributes": attributes}}
	case "imgix.purge_asset":
		target, err := providers.ProviderInputString(input, "url")
		if err != nil {
			return nil, err
		}
		attributes := map[string]any{"url": target}
		if sourceID := providers.ProviderOptionalString(input, "sourceId"); sourceID != "" {
			attributes["source_id"] = sourceID
		}
		if subImage, ok := input["subImage"].(bool); ok {
			attributes["sub_image"] = subImage
		}
		method, path = http.MethodPost, "purges"
		body = map[string]any{"data": map[string]any{"type": "purges", "attributes": attributes}}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Imgix", providers.APIKeyHeader("authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	target := strings.TrimRight(e.baseURL, "/") + "/" + strings.TrimLeft(path, "/")
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	headers := map[string]string{
		"authorization": auth.HeaderValue,
		"accept":        "application/vnd.api+json, application/json",
	}
	if body != nil {
		headers["content-type"] = "application/vnd.api+json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: headers,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := imgixPayload(raw)
	if status < 200 || status >= 300 {
		mapped := status
		switch status {
		case http.StatusBadRequest, http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity:
			mapped = http.StatusBadRequest
		case http.StatusUnauthorized, http.StatusForbidden:
			mapped = http.StatusBadGateway
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(mapped, imgixMessage(payload)), secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Imgix returned an invalid JSON:API response.")
	}
	switch req.ActionID {
	case "imgix.list_sources":
		data, ok := record["data"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Imgix list sources response missing data array.")
		}
		meta, jsonapi := record["meta"], record["jsonapi"]
		if _, ok := meta.(map[string]any); !ok {
			meta = nil
		}
		if _, ok := jsonapi.(map[string]any); !ok {
			jsonapi = nil
		}
		return map[string]any{"sources": data, "meta": meta, "jsonapi": jsonapi}, nil
	case "imgix.purge_asset":
		purge, ok := record["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Imgix purge response missing data object.")
		}
		jsonapi := record["jsonapi"]
		if _, ok := jsonapi.(map[string]any); !ok {
			jsonapi = nil
		}
		return map[string]any{"purge": purge, "jsonapi": jsonapi}, nil
	default:
		source, ok := record["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Imgix source response missing data object.")
		}
		meta, jsonapi := record["meta"], record["jsonapi"]
		if _, ok := meta.(map[string]any); !ok {
			meta = nil
		}
		if _, ok := jsonapi.(map[string]any); !ok {
			jsonapi = nil
		}
		return map[string]any{"source": source, "meta": meta, "jsonapi": jsonapi}, nil
	}
}

func imgixListQuery(input map[string]any, query url.Values) error {
	if text := providers.ProviderOptionalString(input, "sort"); text != "" {
		query.Set("sort", text)
	}
	if text := providers.ProviderOptionalString(input, "fieldsSources"); text != "" {
		query.Set("fields[sources]", text)
	}
	if text := providers.ProviderOptionalString(input, "filterName"); text != "" {
		query.Set("filter[name]", text)
	}
	if value, ok := input["filterEnabled"].(bool); ok {
		query.Set("filter[enabled]", strconv.FormatBool(value))
	}
	deploymentFilters := []struct{ field, key string }{
		{"filterDeploymentType", "filter[deployment.type]"},
		{"filterDeploymentRegion", "filter[deployment.region]"},
		{"filterDeploymentS3Bucket", "filter[deployment.s3_bucket]"},
		{"filterDeploymentGcsBucket", "filter[deployment.gcs_bucket]"},
		{"filterDeploymentBucketName", "filter[deployment.bucket_name]"},
		{"filterDeploymentAzureBucket", "filter[deployment.azure_bucket]"},
		{"filterDeploymentCustomDomains", "filter[deployment.custom_domains]"},
		{"filterDeploymentImgixSubdomains", "filter[deployment.imgix_subdomains]"},
		{"filterDeploymentStorageProvider", "filter[deployment.storage_provider]"},
		{"filterDeploymentWebfolderBaseUrl", "filter[deployment.webfolder_base_url]"},
	}
	for _, filter := range deploymentFilters {
		text := providers.ProviderOptionalString(input, filter.field)
		if text == "" {
			continue
		}
		if filter.field == "filterDeploymentType" {
			switch text {
			case "azure", "gcs", "s3", "webfolder", "webproxy", "s3_compatible":
			default:
				return contract.Errorf(contract.ErrInvalidInput, "filterDeploymentType is not a valid deployment type.")
			}
		}
		query.Set(filter.key, text)
	}
	if pageSize, ok, err := providers.ProviderOptionalInt(input, "pageSize"); err != nil {
		return err
	} else if ok {
		if pageSize < 1 {
			return contract.Errorf(contract.ErrInvalidInput, "pageSize must be at least 1.")
		}
		query.Set("page[size]", strconv.Itoa(pageSize))
	}
	if pageNumber, ok, err := providers.ProviderOptionalInt(input, "pageNumber"); err != nil {
		return err
	} else if ok {
		if pageNumber < 0 {
			return contract.Errorf(contract.ErrInvalidInput, "pageNumber must be at least 0.")
		}
		query.Set("page[number]", strconv.Itoa(pageNumber))
	}
	return nil
}

func imgixPayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return map[string]any{}
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	return payload
}

func imgixMessage(payload any) string {
	switch value := payload.(type) {
	case string:
		return value
	case map[string]any:
		if errors, ok := value["errors"].([]any); ok {
			for _, item := range errors {
				if record, ok := item.(map[string]any); ok {
					for _, key := range []string{"detail", "title"} {
						if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
							return text
						}
					}
				}
			}
		}
		for _, key := range []string{"detail", "title", "message", "error"} {
			if text, ok := value[key].(string); ok && strings.TrimSpace(text) != "" {
				return text
			}
		}
	}
	return "Imgix request failed"
}
