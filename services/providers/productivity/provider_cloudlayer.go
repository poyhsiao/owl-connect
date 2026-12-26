package productivity

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const cloudlayerAPIBaseURL = "https://api.cloudlayer.io"

// CloudlayerExecutor implements cloudlayer.io PDF job, asset and account actions.
type CloudlayerExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCloudlayerExecutor() *CloudlayerExecutor {
	return &CloudlayerExecutor{client: http.DefaultClient, baseURL: cloudlayerAPIBaseURL}
}

func (e *CloudlayerExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var call providers.JSONAPIRequest
	switch req.ActionID {
	case "cloudlayer.get_account":
		call = providers.JSONAPIRequest{Method: http.MethodGet, Path: "/v2/account"}
	case "cloudlayer.create_html_pdf_job", "cloudlayer.create_url_pdf_job", "cloudlayer.create_template_pdf_job":
		body, err := cloudlayerCreateJobBody(req.ActionID, req.Input)
		if err != nil {
			return nil, err
		}
		path := "/v2/html/pdf"
		switch req.ActionID {
		case "cloudlayer.create_url_pdf_job":
			path = "/v2/url/pdf"
		case "cloudlayer.create_template_pdf_job":
			path = "/v2/template/pdf"
		}
		call = providers.JSONAPIRequest{Method: http.MethodPost, Path: path, Body: body}
	case "cloudlayer.get_job":
		id, err := providers.ProviderInputString(req.Input, "jobId")
		if err != nil {
			return nil, err
		}
		call = providers.JSONAPIRequest{Method: http.MethodGet, Path: "/v2/jobs/" + providers.JSEncode(id)}
	case "cloudlayer.get_asset":
		id, err := providers.ProviderInputString(req.Input, "assetId")
		if err != nil {
			return nil, err
		}
		call = providers.JSONAPIRequest{Method: http.MethodGet, Path: "/v2/assets/" + providers.JSEncode(id)}
	case "cloudlayer.list_jobs", "cloudlayer.list_assets":
		query, err := cloudlayerListQuery(req.Input)
		if err != nil {
			return nil, err
		}
		path := "/v2/jobs"
		if req.ActionID == "cloudlayer.list_assets" {
			path = "/v2/assets"
		}
		call = providers.JSONAPIRequest{Method: http.MethodGet, Path: path, Query: query}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "cloudlayer.io", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	call.BaseURL = e.baseURL
	call.Headers = map[string]string{"accept": "application/json"}

	payload, err := providers.DoJSONAPIRequest(ctx, e.client, auth, secret, "cloudlayer.io", call)
	if err != nil {
		return nil, err
	}

	switch req.ActionID {
	case "cloudlayer.get_account":
		return map[string]any{"account": payload}, nil
	case "cloudlayer.get_job":
		return map[string]any{"job": payload}, nil
	case "cloudlayer.get_asset":
		return map[string]any{"asset": payload}, nil
	case "cloudlayer.list_jobs":
		items, err := cloudlayerListItems(payload, "jobs")
		if err != nil {
			return nil, err
		}
		return map[string]any{"jobs": items}, nil
	case "cloudlayer.list_assets":
		items, err := cloudlayerListItems(payload, "assets")
		if err != nil {
			return nil, err
		}
		return map[string]any{"assets": items}, nil
	default:
		return payload, nil
	}
}

func cloudlayerCreateJobBody(actionID string, input map[string]any) (map[string]any, error) {
	body := map[string]any{}
	switch actionID {
	case "cloudlayer.create_html_pdf_job":
		html, err := providers.ProviderInputString(input, "html")
		if err != nil {
			return nil, err
		}
		body["html"] = html
	case "cloudlayer.create_template_pdf_job":
		template, err := providers.ProviderInputString(input, "template")
		if err != nil {
			return nil, err
		}
		data, ok := input["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "data must be an object.")
		}
		body["template"] = template
		body["data"] = data
	case "cloudlayer.create_url_pdf_job":
		urlText, err := providers.ProviderInputString(input, "url")
		if err != nil {
			return nil, err
		}
		parsed, err := url.Parse(urlText)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" ||
			strings.EqualFold(parsed.Hostname(), "localhost") || isPrivateCloudlayerIP(parsed.Hostname()) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "url must be a public HTTP(S) URL.")
		}
		body["url"] = parsed.String()
	}
	for _, name := range []string{"html", "template", "format", "waitUntil", "filename"} {
		if value := providers.ProviderOptionalString(input, name); value != "" {
			body[name] = value
		}
	}
	if data, ok := input["data"].(map[string]any); ok {
		body["data"] = data
	}
	if margin, ok := input["margin"].(map[string]any); ok {
		body["margin"] = margin
	}
	if value, ok := input["printBackground"].(bool); ok {
		body["printBackground"] = value
	}
	if value, present, err := providers.ProviderOptionalInt(input, "timeout"); err != nil {
		return nil, err
	} else if present {
		if value < 1 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "timeout must be a positive integer.")
		}
		body["timeout"] = value
	}
	return body, nil
}

func isPrivateCloudlayerIP(host string) bool {
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}

	return ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsUnspecified()
}

func cloudlayerListQuery(input map[string]any) (url.Values, error) {
	query := url.Values{}
	if limit, present, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return nil, err
	} else if present {
		if limit < 1 || limit > 100 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be between 1 and 100.")
		}
		query.Set("limit", strconv.Itoa(limit))
	}
	if startAfter := providers.ProviderOptionalString(input, "startAfterId"); startAfter != "" {
		query.Set("startAfterId", startAfter)
	}

	return query, nil
}

func cloudlayerListItems(payload any, label string) ([]any, error) {
	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "cloudlayer %s response must be an array.", strings.TrimSuffix(label, "s"))
	}

	return items, nil
}
