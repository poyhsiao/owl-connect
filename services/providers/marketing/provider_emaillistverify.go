package marketing

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const emailListVerifyAPIBaseURL = "https://apps.emaillistverify.com"

type emaillistverifyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewEmailListVerifyExecutor() *emaillistverifyExecutor {
	return &emaillistverifyExecutor{client: http.DefaultClient, baseURL: emailListVerifyAPIBaseURL}
}

func (e *emaillistverifyExecutor) redact(err error, apiKey string) error {
	return providers.ProviderRedactError(err, apiKey)
}

func (e *emaillistverifyExecutor) request(ctx context.Context, apiKey, method, path string, query url.Values, body any, multipart *providers.MultipartBody) ([]byte, int, http.Header, error) {
	params := url.Values{"secret": {apiKey}}
	for key, values := range query {
		params[key] = values
	}
	call := providers.ProviderCall{
		Method: method, URL: e.baseURL + path + "?" + params.Encode(),
		Body: body, Multipart: multipart,
	}
	var responseHeader http.Header
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: call.Method, URL: call.URL, Body: call.Body, Multipart: call.Multipart,
		ResponseHeader: &responseHeader,
	})
	if err != nil {
		return nil, status, responseHeader, e.redact(err, apiKey)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "error", "result")
		if message == "" {
			message = strings.TrimSpace(string(raw))
		}
		return nil, status, responseHeader, e.redact(providers.ProviderStatusError(status, message), apiKey)
	}

	return raw, status, responseHeader, nil
}

func (e *emaillistverifyExecutor) jsonRequest(ctx context.Context, apiKey, method, path string, query url.Values, multipart *providers.MultipartBody) (any, error) {
	raw, _, _, err := e.request(ctx, apiKey, method, path, query, nil, multipart)
	if err != nil {
		return nil, err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return "", nil
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return strings.TrimSpace(string(raw)), nil
	}

	return value, nil
}

func (e *emaillistverifyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "EmailListVerify", providers.APIKeyQuery("secret"))
	if err != nil {
		return nil, err
	}
	apiKey := auth.QueryValue
	input := req.Input

	switch req.ActionID {
	case "emaillistverify.verify_email":
		email, err := providers.ProviderInputString(input, "email")
		if err != nil {
			return nil, err
		}
		status, err := e.jsonRequest(ctx, apiKey, http.MethodGet, "/api/verifyEmail", url.Values{"email": {email}}, nil)
		if err != nil {
			return nil, err
		}
		text, _ := status.(string)
		text = strings.TrimSpace(text)
		if text == "error_credit" {
			return nil, e.redact(&contract.RuntimeError{Code: "provider_error", Status: 502, Message: "EmailListVerify rejected the API key."}, apiKey)
		}
		if text == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "EmailListVerify verifyEmail response was empty.")
		}

		return map[string]any{"email": email, "status": text}, nil
	case "emaillistverify.verify_email_detailed":
		email, err := providers.ProviderInputString(input, "email")
		if err != nil {
			return nil, err
		}
		result, err := e.jsonRequest(ctx, apiKey, http.MethodGet, "/api/verifyEmailDetailed", url.Values{"email": {email}}, nil)
		if err != nil {
			return nil, err
		}
		record, ok := result.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "EmailListVerify response was not a JSON object.")
		}
		if record["result"] == "error_credit" {
			return nil, e.redact(&contract.RuntimeError{Code: "provider_error", Status: 502, Message: "EmailListVerify rejected the API key."}, apiKey)
		}

		return record, nil
	case "emaillistverify.get_credits":
		result, err := e.jsonRequest(ctx, apiKey, http.MethodGet, "/api/credits", nil, nil)
		if err != nil {
			return nil, err
		}
		if _, ok := result.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "EmailListVerify response for /api/credits was not a JSON object.")
		}

		return result, nil
	case "emaillistverify.upload_email_list":
		fileName, err := providers.ProviderInputString(input, "fileName")
		if err != nil {
			return nil, err
		}
		contentText, hasText := input["contentText"]
		contentBase64, hasBase64 := input["contentBase64"]
		if hasText == hasBase64 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "exactly one of contentText or contentBase64 must be provided.")
		}
		var content []byte
		if hasText {
			text, ok := contentText.(string)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "contentText must be a string.")
			}
			content = []byte(text)
		} else {
			text, ok := contentBase64.(string)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "contentBase64 must be a string.")
			}
			decoded, err := base64.StdEncoding.DecodeString(text)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "contentBase64 is not valid base64.")
			}
			content = decoded
		}
		mime := "application/octet-stream"
		lower := strings.ToLower(fileName)
		if strings.HasSuffix(lower, ".csv") {
			mime = "text/csv"
		} else if strings.HasSuffix(lower, ".txt") {
			mime = "text/plain"
		} else if strings.HasSuffix(lower, ".xlsx") {
			mime = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
		}
		parts := []providers.MultipartPart{{Name: "file_contents", FileName: fileName, ContentType: mime, Content: content}}
		if quality := providers.ProviderOptionalString(input, "quality"); quality != "" {
			parts = append(parts, providers.MultipartPart{Name: "quality", Content: []byte(quality)})
		}
		result, err := e.jsonRequest(ctx, apiKey, http.MethodPost, "/api/verifyApiFile", nil, &providers.MultipartBody{Parts: parts})
		if err != nil {
			return nil, err
		}
		id := strings.TrimSpace(providers.ProviderStringValue(result))
		if id == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "EmailListVerify upload response was empty.")
		}

		return map[string]any{"emailListId": id}, nil
	case "emaillistverify.check_disposable":
		domain, err := providers.ProviderInputString(input, "domain")
		if err != nil {
			return nil, err
		}
		result, err := e.jsonRequest(ctx, apiKey, http.MethodPost, "/api/checkDisposable", url.Values{"domain": {domain}}, nil)
		if err != nil {
			return nil, err
		}
		if _, ok := result.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "EmailListVerify response was not a JSON object.")
		}

		return result, nil
	case "emaillistverify.get_email_list_progress":
		id, err := providers.ProviderInputString(input, "emailListId")
		if err != nil {
			return nil, err
		}
		result, err := e.jsonRequest(ctx, apiKey, http.MethodGet, "/api/maillists/"+providers.JSEncode(id)+"/progress", nil, nil)
		if err != nil {
			return nil, err
		}
		if _, ok := result.(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "EmailListVerify response was not a JSON object.")
		}

		return result, nil
	case "emaillistverify.download_email_list":
		id, err := providers.ProviderInputString(input, "emailListId")
		if err != nil {
			return nil, err
		}
		query := url.Values{}
		if format := providers.ProviderOptionalString(input, "format"); format != "" {
			query.Set("format", format)
		}
		if results, ok, err := providers.ProviderStringList(input, "results"); err != nil {
			return nil, err
		} else if ok {
			query.Set("results", strings.Join(results, ","))
		}
		raw, _, header, err := e.request(ctx, apiKey, http.MethodGet, "/api/maillists/"+providers.JSEncode(id), query, nil, nil)
		if err != nil {
			return nil, err
		}
		contentType := header.Get("Content-Type")
		if contentType == "" {
			contentType = "application/octet-stream"
		}
		fileName := emailListVerifyDownloadName(header.Get("Content-Disposition"), id, providers.ProviderOptionalString(input, "format"), contentType)

		return map[string]any{
			"fileName": fileName, "contentType": contentType,
			"contentBase64": base64.StdEncoding.EncodeToString(raw),
		}, nil
	case "emaillistverify.delete_email_list":
		id, err := providers.ProviderInputString(input, "emailListId")
		if err != nil {
			return nil, err
		}
		if _, _, _, err := e.request(ctx, apiKey, http.MethodDelete, "/api/maillists/"+providers.JSEncode(id), nil, nil, nil); err != nil {
			return nil, err
		}

		return map[string]any{"deleted": true, "emailListId": id}, nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Unknown EmailListVerify action %q.", req.ActionID)
	}
}

func emailListVerifyDownloadName(disposition, id, format, contentType string) string {
	if disposition != "" {
		if start := strings.Index(disposition, "filename="); start >= 0 {
			raw := strings.TrimSpace(disposition[start+len("filename="):])
			if idx := strings.Index(raw, ";"); idx >= 0 {
				raw = raw[:idx]
			}
			raw = strings.Trim(raw, `"'`)
			if raw != "" {
				if unescaped, err := url.PathUnescape(raw); err == nil {
					return unescaped
				}
				return raw
			}
		}
	}
	lower := strings.ToLower(contentType)
	if strings.Contains(lower, "spreadsheet") || strings.Contains(lower, "xlsx") || format == "xlsx" {
		return id + ".xlsx"
	}

	return id + ".csv"
}

type emaillistverifyProxy struct {
	forward *providers.HTTPProxyExecutor
	baseURL string
}

func NewEmailListVerifyProxy() *emaillistverifyProxy {
	return &emaillistverifyProxy{
		forward: &providers.HTTPProxyExecutor{MaxResponseBytes: contract.DefaultProxyMaxResponseBytes},
		baseURL: emailListVerifyAPIBaseURL,
	}
}

func (p *emaillistverifyProxy) Proxy(ctx context.Context, req contract.ProxyRequest) (*contract.ProxyResponse, error) {
	auth, err := providers.ResolveAPIKey(req.Credentials, "EmailListVerify", providers.APIKeyQuery("secret"))
	if err != nil {
		return nil, err
	}
	apiKey := auth.QueryValue
	forward := *p.forward
	forward.Authorize = nil
	forward.Headers = func(string) map[string]string { return map[string]string{"accept": "application/json, text/plain"} }
	raw, _ := json.Marshal(map[string]string{"baseUrl": p.baseURL, "apiKey": apiKey})
	req.Credentials = string(raw)
	// HTTPProxyExecutor does not inject query parameters; the caller's path
	// carries them, and redaction below scrubs the key from responses.
	if len(req.Query) == 0 || req.Query["secret"] == nil {
		if req.Query == nil {
			req.Query = map[string][]string{}
		}
		req.Query["secret"] = []string{apiKey}
	}
	response, err := forward.Proxy(ctx, req)
	if err != nil {
		return nil, providers.ProviderRedactError(err, apiKey)
	}
	response.Body = []byte(providers.ProviderRedactKey(string(response.Body), apiKey))

	return response, nil
}
