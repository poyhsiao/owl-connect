package security

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const (
	virustotalAPIBaseURL         = "https://www.virustotal.com/api/v3"
	virustotalLargeFileThreshold = 32 * 1024 * 1024
)

type virustotalExecutor struct {
	client  *http.Client
	baseURL string
}

func NewVirustotalExecutor() *virustotalExecutor {
	return &virustotalExecutor{client: http.DefaultClient, baseURL: virustotalAPIBaseURL}
}

var virustotalRoutes = map[string]providers.RESTRoute{
	"virustotal.search": {
		Path:  "/search",
		Query: []string{"cursor"},
	},
	"virustotal.get_metadata": {Path: "/metadata"},
	"virustotal.get_analysis": {
		Path:       "/analyses/{analysisId}",
		PathParams: map[string]string{"analysisId": "analysisId"},
	},
	"virustotal.get_file_report": {
		Path:       "/files/{fileId}",
		PathParams: map[string]string{"fileId": "fileId"},
	},
	"virustotal.rescan_file": {
		Method:     http.MethodPost,
		Path:       "/files/{fileId}/analyse",
		PathParams: map[string]string{"fileId": "fileId"},
	},
	"virustotal.get_url_report": {},
	"virustotal.get_domain_relationships": {
		Query: []string{"limit", "cursor"},
	},
	"virustotal.get_ip_address_relationships": {
		Query: []string{"limit", "cursor"},
	},
	"virustotal.get_comments": {
		Query: []string{"limit", "cursor"},
	},
	"virustotal.get_votes": {
		Query: []string{"limit", "cursor"},
	},
	"virustotal.get_domain_report": {
		Path:       "/domains/{domain}",
		PathParams: map[string]string{"domain": "domain"},
	},
	"virustotal.get_ip_address_report": {
		Path:       "/ip_addresses/{ipAddress}",
		PathParams: map[string]string{"ipAddress": "ipAddress"},
	},
}

func (e *virustotalExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "virustotal.upload_file":
		return e.uploadFile(ctx, req)
	case "virustotal.scan_url", "virustotal.add_comment", "virustotal.add_vote":
		return e.executeCustom(ctx, req)
	}
	return providers.ExecuteREST(ctx, e.client, providers.RESTSpec{
		Label:       "VirusTotal",
		BaseURL:     e.baseURL,
		Auth:        providers.APIKeyHeader("x-apikey", ""),
		Routes:      virustotalRoutes,
		ResolvePath: virustotalResolvePath,
		ExtraQuery:  virustotalExtraQuery,
		Message:     virustotalErrorMessage,
	}, req)
}

func (e *virustotalExecutor) executeCustom(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "VirusTotal", providers.APIKeyHeader("x-apikey", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	var path string
	var call providers.ProviderCall
	call.Method = http.MethodPost
	call.Headers = map[string]string{auth.HeaderName: auth.HeaderValue}
	switch req.ActionID {
	case "virustotal.scan_url":
		target, err := providers.ProviderInputString(input, "url")
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		path = "/urls"
		call.Form = url.Values{"url": {target}}
		call.Headers["content-type"] = "application/x-www-form-urlencoded"
	case "virustotal.add_comment", "virustotal.add_vote":
		resource, err := virustotalResourcePath(input)
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		field, attr, suffix := "text", "comment", "comments"
		if req.ActionID == "virustotal.add_vote" {
			field, attr, suffix = "verdict", "vote", "votes"
		}
		value, err := providers.ProviderInputString(input, field)
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		path = resource + "/" + suffix
		call.Body = map[string]any{"data": map[string]any{
			"type": attr, "attributes": map[string]any{field: value},
		}}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	call.URL = strings.TrimRight(e.baseURL, "/") + path
	return providers.ProviderCallJSON(ctx, e.client, call, "VirusTotal", secret)
}

func virustotalResolvePath(action, path string, input map[string]any) (string, error) {
	switch action {
	case "virustotal.get_url_report":
		id, err := virustotalURLID(input)
		if err != nil {
			return "", err
		}
		return "/urls/" + providers.JSEncode(id), nil
	case "virustotal.get_domain_relationships", "virustotal.get_ip_address_relationships":
		collection, idKey := "domains", "domain"
		if action == "virustotal.get_ip_address_relationships" {
			collection, idKey = "ip_addresses", "ipAddress"
		}
		id, err := providers.ProviderInputString(input, idKey)
		if err != nil {
			return "", err
		}
		relationship, err := providers.ProviderInputString(input, "relationship")
		if err != nil {
			return "", err
		}
		descriptors, _, err := providers.ProviderOptionalBool(input, "descriptorsOnly")
		if err != nil {
			return "", err
		}
		segment := "/" + providers.JSEncode(relationship)
		if descriptors {
			segment = "/relationships/" + providers.JSEncode(relationship)
		}
		return fmt.Sprintf("/%s/%s%s", collection, providers.JSEncode(id), segment), nil
	case "virustotal.get_comments", "virustotal.get_votes":
		resource, err := virustotalResourcePath(input)
		if err != nil {
			return "", err
		}
		suffix := "/comments"
		if action == "virustotal.get_votes" {
			suffix = "/votes"
		}
		return resource + suffix, nil
	}
	return path, nil
}

func virustotalExtraQuery(action string, input map[string]any) map[string]string {
	switch action {
	case "virustotal.search", "virustotal.get_comments", "virustotal.get_votes",
		"virustotal.get_domain_relationships", "virustotal.get_ip_address_relationships":
		query := map[string]string{}
		if action == "virustotal.search" {
			if text := providers.ProviderOptionalString(input, "query"); text != "" {
				query["query"] = text
			}
		}
		if limit, ok, _ := providers.ProviderOptionalInt(input, "limit"); ok && limit > 0 {
			query["limit"] = fmt.Sprintf("%d", limit)
		}
		if cursor := providers.ProviderOptionalString(input, "cursor"); cursor != "" {
			query["cursor"] = cursor
		}
		return query
	}
	return nil
}

func (e *virustotalExecutor) uploadFile(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "VirusTotal", providers.APIKeyHeader("x-apikey", ""))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	encoded, err := providers.ProviderInputString(input, "contentBase64")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	content, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrInvalidInput, "contentBase64 must be valid base64."), secret)
	}
	fileName := providers.ProviderOptionalString(input, "fileName")
	if fileName == "" {
		fileName = "sample.bin"
	}
	parts := []providers.MultipartPart{{Name: "file", FileName: fileName, Content: content}}
	if password := providers.ProviderOptionalString(input, "password"); password != "" {
		parts = append(parts, providers.MultipartPart{Name: "password", Content: []byte(password)})
	}
	uploadURL := strings.TrimRight(e.baseURL, "/") + "/files"
	if len(content) > virustotalLargeFileThreshold {
		payload, err := providers.ProviderCallJSON(ctx, e.client, providers.ProviderCall{
			Method:  http.MethodGet,
			URL:     uploadURL + "/upload_url",
			Headers: map[string]string{auth.HeaderName: auth.HeaderValue},
		}, "VirusTotal", secret)
		if err != nil {
			return nil, err
		}
		object, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "VirusTotal did not return a large-file upload URL.")
		}
		uploadURL, ok = object["data"].(string)
		if !ok || uploadURL == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "VirusTotal did not return a large-file upload URL.")
		}
	}
	return providers.ProviderCallJSON(ctx, e.client, providers.ProviderCall{
		Method:    http.MethodPost,
		URL:       uploadURL,
		Multipart: &providers.MultipartBody{Parts: parts},
		Headers:   map[string]string{auth.HeaderName: auth.HeaderValue},
	}, "VirusTotal", secret)
}

func virustotalURLID(input map[string]any) (string, error) {
	if url := providers.ProviderOptionalString(input, "url"); url != "" {
		return base64.RawURLEncoding.EncodeToString([]byte(url)), nil
	}
	if id := providers.ProviderOptionalString(input, "urlId"); id != "" {
		return id, nil
	}
	return "", contract.Errorf(contract.ErrInvalidInput, "exactly one of url or urlId is required.")
}

func virustotalResourcePath(input map[string]any) (string, error) {
	if id := providers.ProviderOptionalString(input, "fileId"); id != "" {
		return "/files/" + providers.JSEncode(id), nil
	}
	if url := providers.ProviderOptionalString(input, "url"); url != "" {
		return "/urls/" + providers.JSEncode(base64.RawURLEncoding.EncodeToString([]byte(url))), nil
	}
	if id := providers.ProviderOptionalString(input, "urlId"); id != "" {
		return "/urls/" + providers.JSEncode(id), nil
	}
	if domain := providers.ProviderOptionalString(input, "domain"); domain != "" {
		return "/domains/" + providers.JSEncode(domain), nil
	}
	if ip := providers.ProviderOptionalString(input, "ipAddress"); ip != "" {
		return "/ip_addresses/" + providers.JSEncode(ip), nil
	}
	return "", contract.Errorf(contract.ErrInvalidInput, "exactly one of fileId, url, urlId, domain, or ipAddress is required.")
}

func virustotalErrorMessage(payload any, status int) string {
	if object, ok := payload.(map[string]any); ok {
		if errObj, ok := object["error"].(map[string]any); ok {
			if message, ok := errObj["message"].(string); ok && message != "" {
				return message
			}
		}
	}
	return fmt.Sprintf("VirusTotal request failed with %d", status)
}
