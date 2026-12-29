package runtime

import (
	"encoding/json"
	"net/http"
	"strings"

	"go.laravel.com/web"

	"app/models"
	"app/services"
	"app/services/contract"
	runtimesvc "app/services/runtime"
)

type proxyRequest struct {
	Connection     string            `json:"connection"`
	ConnectionName string            `json:"connectionName"`
	Alias          string            `json:"alias"`
	ConnectionID   string            `json:"connectionId"`
	Endpoint       string            `json:"endpoint"`
	Method         string            `json:"method"`
	Query          map[string]string `json:"query"`
	Headers        map[string]string `json:"headers"`
	Body           json.RawMessage   `json:"body"`
	FileID         int64             `json:"fileId"`
}

// Proxy handles POST /v1/proxy/{service}: it forwards one request to the
// provider API with the resolved Connection credential and returns the
// upstream status, content type and body.
func Proxy(r *web.Request) *web.Response {
	token := r.User[models.RuntimeToken]()
	body, err := r.JSON[proxyRequest]()
	if err != nil {
		return failRuntime(&contract.RuntimeError{Code: "invalid_input", Status: 422, Message: "Request body must be a JSON object."})
	}

	payload, contentType := proxyBody(body.Body)
	if ct := headerValue(body.Headers, "content-type"); ct != "" {
		contentType = ct
	}

	result, err := services.From(r).Runtime.ExecuteProxy(r, token, runtimesvc.ProxyInput{
		Service:        r.PathValue("service"),
		ConnectionName: connectionNameFromRequest(r, firstNonEmpty(body.Connection, body.ConnectionName), body.Alias),
		ConnectionID:   firstNonEmpty(r.Header.Get("x-oo-connector-app-id"), body.ConnectionID),
		Endpoint:       body.Endpoint,
		Method:         body.Method,
		Query:          multiValues(body.Query),
		Headers:        multiValues(body.Headers),
		Body:           payload,
		ContentType:    contentType,
		FileID:         body.FileID,
		Caller:         models.CallerHTTP,
	})
	if err != nil {
		return failRuntime(err)
	}

	resp := &web.Response{Status: result.Status, Body: result.Body, Header: http.Header{}}
	if result.ContentType != "" {
		resp.Header.Set("Content-Type", result.ContentType)
	} else {
		resp.Header.Set("Content-Type", "application/octet-stream")
	}

	return resp
}

// proxyBody keeps a string body as its raw text and any other JSON value as
// its encoded bytes.
func proxyBody(raw json.RawMessage) ([]byte, string) {
	if len(raw) == 0 || string(raw) == "null" {
		return nil, ""
	}
	var text string
	if err := json.Unmarshal(raw, &text); err == nil {
		return []byte(text), "text/plain; charset=utf-8"
	}

	return []byte(raw), "application/json"
}

func multiValues(in map[string]string) map[string][]string {
	if len(in) == 0 {
		return nil
	}
	out := make(map[string][]string, len(in))
	for key, value := range in {
		out[key] = []string{value}
	}

	return out
}

func headerValue(headers map[string]string, name string) string {
	for key, value := range headers {
		if strings.EqualFold(key, name) {
			return value
		}
	}

	return ""
}
