package knowledge

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const usptoAPIBaseURL = "https://tsdrapi.uspto.gov"

type usptoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewUsptoExecutor() *usptoExecutor {
	return &usptoExecutor{client: http.DefaultClient, baseURL: usptoAPIBaseURL}
}

func (e *usptoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	secret, err := providers.ProviderAPIKey(req.Credentials, "USPTO", true)
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	var path, accept string
	query := url.Values{}
	switch strings.TrimPrefix(req.ActionID, "uspto.") {
	case "get_trademark_case_status":
		serial, err := usptoSerialNumber(input)
		if err != nil {
			return nil, err
		}
		path, accept = "/ts/cd/casestatus/sn"+serial+"/info.xml", "application/xml"
	case "get_trademark_documents_metadata":
		serial, err := usptoSerialNumber(input)
		if err != nil {
			return nil, err
		}
		query.Set("sn", serial)
		for _, key := range []string{"fromDate", "toDate"} {
			if text := providers.ProviderOptionalString(input, key); text != "" {
				query.Set(key, text)
			}
		}
		if sort := providers.ProviderOptionalString(input, "sort"); sort != "" {
			if sort == "asc" {
				query.Set("sort", "date:A")
			} else {
				query.Set("sort", "date:D")
			}
		}
		path, accept = "/ts/cd/casedocs/bundle.xml", "application/xml"
	case "get_trademark_case_last_update":
		serial, err := usptoSerialNumber(input)
		if err != nil {
			return nil, err
		}
		query.Set("sn", serial)
		path, accept = "/last-update/info.json", "application/json"
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	target := strings.TrimRight(e.baseURL, "/") + path
	if encoded := query.Encode(); encoded != "" {
		target += "?" + encoded
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"accept": accept, "USPTO-API-KEY": secret},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(providers.ProviderRESTMessage(raw), secret)
		if status >= 400 && status < 500 && (status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if status == http.StatusNoContent || len(strings.TrimSpace(string(raw))) == 0 {
		return nil, nil
	}
	if accept == "application/xml" {
		return map[string]any{"xml": string(raw)}, nil
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	record, _ := payload.(map[string]any)
	update := map[string]any{}
	if list, ok := record["caseUpdateInfo"].([]any); ok && len(list) > 0 {
		update, _ = list[0].(map[string]any)
	}
	serial := providers.ProviderStringValue(update["serialNumber"])
	if serial == "" {
		serial = providers.ProviderStringValue(input["serialNumber"])
	}
	return map[string]any{
		"serialNumber":                serial,
		"lastModifiedDate":            nil,
		"statusLastModifiedDate":      nil,
		"prosecutionLastModifiedDate": nil,
		"documentsLastModifiedDate":   nil,
		"raw":                         update,
	}, nil
}

func usptoSerialNumber(input map[string]any) (string, error) {
	return providers.ProviderInputString(input, "serialNumber")
}
