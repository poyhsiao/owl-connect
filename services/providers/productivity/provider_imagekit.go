package productivity

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const imagekitBaseURL = "https://api.imagekit.io"

// imagekitExecutor implements ImageKit asset, metadata and cache-purge actions.
type imagekitExecutor struct {
	client  *http.Client
	baseURL string
}

func NewImagekitExecutor() *imagekitExecutor {
	return &imagekitExecutor{client: http.DefaultClient, baseURL: imagekitBaseURL}
}

func (e *imagekitExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "imagekit.list_assets", "imagekit.get_file_details", "imagekit.get_uploaded_file_metadata",
		"imagekit.get_remote_file_metadata", "imagekit.delete_file", "imagekit.purge_cache", "imagekit.get_purge_status":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "ImageKit", providers.APIKeyBasic(":"))
	if err != nil {
		return nil, err
	}
	method, path := http.MethodGet, ""
	var body any
	query := url.Values{}
	input := req.Input
	switch req.ActionID {
	case "imagekit.list_assets":
		path = "/v1/files"
		if err := imagekitListQuery(input, query); err != nil {
			return nil, err
		}
	case "imagekit.get_file_details":
		id, err := providers.ProviderInputString(input, "fileId")
		if err != nil {
			return nil, err
		}
		path = "/v1/files/" + providers.JSEncode(id) + "/details"
	case "imagekit.get_uploaded_file_metadata":
		id, err := providers.ProviderInputString(input, "fileId")
		if err != nil {
			return nil, err
		}
		path = "/v1/files/" + providers.JSEncode(id) + "/metadata"
	case "imagekit.get_remote_file_metadata":
		target, err := providers.ProviderInputString(input, "url")
		if err != nil {
			return nil, err
		}
		path = "/v1/metadata"
		query.Set("url", target)
	case "imagekit.delete_file":
		id, err := providers.ProviderInputString(input, "fileId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodDelete, "/v1/files/"+providers.JSEncode(id)
	case "imagekit.purge_cache":
		target, err := providers.ProviderInputString(input, "url")
		if err != nil {
			return nil, err
		}
		method, path, body = http.MethodPost, "/v1/files/purge", map[string]any{"url": target}
	case "imagekit.get_purge_status":
		id, err := providers.ProviderInputString(input, "requestId")
		if err != nil {
			return nil, err
		}
		path = "/v1/files/purge/" + providers.JSEncode(id)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     target,
		Body:    body,
		Headers: map[string]string{"authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload := imagekitPayload(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, "ImageKit request failed: "+imagekitMessage(payload)), secret)
	}
	switch req.ActionID {
	case "imagekit.list_assets":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ImageKit list assets response must be an array.")
		}
		return map[string]any{"assets": items}, nil
	case "imagekit.get_file_details":
		asset, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ImageKit file details response must be an object.")
		}
		return map[string]any{"asset": asset}, nil
	case "imagekit.get_uploaded_file_metadata", "imagekit.get_remote_file_metadata":
		metadata, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ImageKit metadata response must be an object.")
		}
		return map[string]any{"metadata": metadata}, nil
	case "imagekit.delete_file":
		return map[string]any{"deleted": true}, nil
	case "imagekit.purge_cache":
		record, ok := payload.(map[string]any)
		if !ok || providers.ProviderOptionalString(record, "requestId") == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ImageKit purge cache response did not include requestId.")
		}
		return map[string]any{"requestId": record["requestId"]}, nil
	default:
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ImageKit purge status response must be an object.")
		}
		purgeStatus := providers.ProviderOptionalString(record, "status")
		if purgeStatus != "Pending" && purgeStatus != "Completed" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ImageKit purge status response did not include a valid status.")
		}
		return map[string]any{"status": purgeStatus}, nil
	}
}

func imagekitListQuery(input map[string]any, query url.Values) error {
	for _, field := range []string{"path", "searchQuery", "sort"} {
		if text := providers.ProviderOptionalString(input, field); text != "" {
			query.Set(field, text)
		}
	}
	if fileType := providers.ProviderOptionalString(input, "fileType"); fileType != "" {
		switch fileType {
		case "all", "image", "non-image":
		default:
			return contract.Errorf(contract.ErrInvalidInput, "fileType must be all, image or non-image.")
		}
		query.Set("fileType", fileType)
	}
	if sort := providers.ProviderOptionalString(input, "sort"); sort != "" {
		valid := map[string]bool{
			"ASC_NAME": true, "DESC_NAME": true, "ASC_CREATED": true, "DESC_CREATED": true,
			"ASC_UPDATED": true, "DESC_UPDATED": true, "ASC_HEIGHT": true, "DESC_HEIGHT": true,
			"ASC_WIDTH": true, "DESC_WIDTH": true, "ASC_SIZE": true, "DESC_SIZE": true,
			"ASC_RELEVANCE": true, "DESC_RELEVANCE": true,
		}
		if !valid[sort] {
			return contract.Errorf(contract.ErrInvalidInput, "sort is not a valid ImageKit sort order.")
		}
	}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return err
	} else if ok {
		if limit < 1 || limit > 1000 {
			return contract.Errorf(contract.ErrInvalidInput, "limit must be from 1 to 1000.")
		}
		query.Set("limit", strconv.Itoa(limit))
	}
	if skip, ok, err := providers.ProviderOptionalInt(input, "skip"); err != nil {
		return err
	} else if ok {
		if skip < 0 {
			return contract.Errorf(contract.ErrInvalidInput, "skip must be at least 0.")
		}
		query.Set("skip", strconv.Itoa(skip))
	}
	return nil
}

func imagekitPayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return map[string]any{}
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	return payload
}

func imagekitMessage(payload any) string {
	if record, ok := payload.(map[string]any); ok {
		if text, ok := record["message"].(string); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	return "request failed"
}
