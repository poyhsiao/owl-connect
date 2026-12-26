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

const coderpadAPIBaseURL = "https://app.coderpad.io"

// CoderpadExecutor implements CoderPad pad, question, event and organization actions.
type CoderpadExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCoderpadExecutor() *CoderpadExecutor {
	return &CoderpadExecutor{client: http.DefaultClient, baseURL: coderpadAPIBaseURL}
}

func (e *CoderpadExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "CoderPad")
	if err != nil {
		return nil, err
	}
	auth := providers.APIKeyAuth{HeaderName: "authorization", HeaderValue: `Token token="` + secret + `"`}

	var method, path string
	var query url.Values
	var multipart *providers.MultipartBody
	switch req.ActionID {
	case "coderpad.list_pads":
		method, path, query = http.MethodGet, "/api/pads/", coderpadPagination(req.Input)
	case "coderpad.get_pad":
		padID, err := providers.ProviderInputString(req.Input, "padId")
		if err != nil {
			return nil, err
		}
		method, path = http.MethodGet, "/api/pads/"+providers.JSEncode(padID)
	case "coderpad.create_pad":
		method, path = http.MethodPost, "/api/pads/"
		multipart = &providers.MultipartBody{}
		for _, name := range []string{"title", "language", "contents", "notes"} {
			if value := providers.ProviderOptionalString(req.Input, name); value != "" {
				multipart.Parts = append(multipart.Parts, providers.MultipartPart{Name: name, Content: []byte(value)})
			}
		}
	case "coderpad.list_pad_events":
		padID, err := providers.ProviderInputString(req.Input, "padId")
		if err != nil {
			return nil, err
		}
		method, path, query = http.MethodGet, "/api/pads/"+providers.JSEncode(padID)+"/events", coderpadPagination(req.Input)
	case "coderpad.list_questions":
		method, path, query = http.MethodGet, "/api/questions/", coderpadPagination(req.Input)
	case "coderpad.get_question":
		questionID, present, err := providers.ProviderOptionalInt(req.Input, "questionId")
		if err != nil || !present {
			return nil, contract.Errorf(contract.ErrInvalidInput, "questionId must be an integer.")
		}
		method, path = http.MethodGet, "/api/questions/"+strconv.Itoa(questionID)
	case "coderpad.get_organization":
		method, path = http.MethodGet, "/api/organization"
	case "coderpad.get_organization_stats":
		start := providers.ProviderOptionalString(req.Input, "startTime")
		end := providers.ProviderOptionalString(req.Input, "endTime")
		if (start == "") != (end == "") {
			return nil, contract.Errorf(contract.ErrInvalidInput, "startTime and endTime must be provided together.")
		}
		method, path = http.MethodGet, "/api/organization/stats"
		query = url.Values{}
		if start != "" {
			query.Set("start_time", start)
			query.Set("end_time", end)
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{Method: method, URL: target, Headers: map[string]string{auth.HeaderName: auth.HeaderValue}}
	if multipart != nil {
		call.Multipart = multipart
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, call)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(providers.JSONAPIErrorMessage(payload, status, "CoderPad", []string{"message"}), secret)
		return nil, providers.ProviderStatusError(status, message)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "CoderPad returned a non-object JSON response.")
	}
	if statusText, ok := record["status"].(string); !ok || statusText != "OK" {
		message := providers.ProviderRedactKey(providers.ProviderStringOrEmpty(record["message"]), secret)
		if message == "" {
			message = "CoderPad response did not include status OK."
		}
		return nil, providers.ProviderStatusError(http.StatusBadGateway, message)
	}

	return record, nil
}

func coderpadPagination(input map[string]any) url.Values {
	query := url.Values{}
	if sort := providers.ProviderOptionalString(input, "sort"); sort != "" {
		query.Set("sort", sort)
	}
	if page, present, err := providers.ProviderOptionalInt(input, "page"); err == nil && present {
		query.Set("page", strconv.Itoa(page))
	}

	return query
}
