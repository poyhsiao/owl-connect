package marketing

import (
	"context"
	"net/http"
	"net/url"

	"app/services/contract"
	"app/services/providers"
)

const mailsSoBaseURL = "https://api.mails.so"

type mailsSoExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMailsSoExecutor() *mailsSoExecutor {
	return &mailsSoExecutor{client: http.DefaultClient, baseURL: mailsSoBaseURL}
}

func (e *mailsSoExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Mails", providers.APIKeyHeader("x-mails-api-key", ""))
	if err != nil {
		return nil, err
	}

	var call providers.ProviderCall
	call.Headers = map[string]string{"x-mails-api-key": auth.HeaderValue}
	switch req.ActionID {
	case "mails_so.validate_email":
		email, err := providers.ProviderInputString(req.Input, "email")
		if err != nil {
			return nil, err
		}
		call.Method = http.MethodGet
		call.URL = e.baseURL + "/v1/validate?" + url.Values{"email": {email}}.Encode()
	case "mails_so.create_validation_batch":
		emails, err := providers.ProviderStringSlice(req.Input["emails"], "emails")
		if err != nil {
			return nil, err
		}
		if len(emails) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "emails must contain at least one address.")
		}
		call.Method = http.MethodPost
		call.URL = e.baseURL + "/v1/batch"
		call.Body = map[string]any{"emails": emails}
	case "mails_so.get_validation_batch":
		batchID, err := providers.ProviderInputString(req.Input, "batchId")
		if err != nil {
			return nil, err
		}
		call.Method = http.MethodGet
		call.URL = e.baseURL + "/v1/batch/" + providers.JSEncode(batchID)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "Mails", secret, true)
	if err != nil {
		return nil, err
	}
	object, err := providers.ProviderJSONObject(raw, "Mails response")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if req.ActionID == "mails_so.validate_email" {
		data, ok := object["data"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Mails validation response is missing data.")
		}
		return mailsSoNormalizeResult(data)
	}
	result, err := mailsSoNormalizeBatch(object)
	if err != nil {
		return nil, err
	}
	if req.ActionID == "mails_so.get_validation_batch" {
		items, ok := object["emails"].([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Mails batch response is missing emails.")
		}
		emails := make([]any, 0, len(items))
		for _, item := range items {
			record, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Mails batch email result is not an object.")
			}
			normalized, err := mailsSoNormalizeResult(record)
			if err != nil {
				return nil, err
			}
			emails = append(emails, normalized)
		}
		result["emails"] = emails
	}

	return result, nil
}

func mailsSoNormalizeBatch(record map[string]any) (map[string]any, error) {
	for _, field := range []string{"id", "created_at", "updated_at", "user_id", "size"} {
		if record[field] == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Mails batch response is missing %s.", field)
		}
	}

	return map[string]any{
		"id":         record["id"],
		"name":       record["name"],
		"createdAt":  record["created_at"],
		"updatedAt":  record["updated_at"],
		"deletedAt":  record["deleted_at"],
		"finishedAt": record["finished_at"],
		"userId":     record["user_id"],
		"size":       record["size"],
	}, nil
}

func mailsSoNormalizeResult(record map[string]any) (map[string]any, error) {
	for _, field := range []string{
		"id", "email", "score", "isv_format", "isv_domain", "isv_noblock",
		"isv_nocatchall", "isv_nogeneric", "is_free", "result", "reason",
	} {
		if record[field] == nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Mails validation response is missing %s.", field)
		}
	}

	return map[string]any{
		"id":             record["id"],
		"email":          record["email"],
		"username":       record["username"],
		"domain":         record["domain"],
		"mxRecord":       record["mx_record"],
		"score":          record["score"],
		"isValidFormat":  record["isv_format"],
		"isValidDomain":  record["isv_domain"],
		"isValidMx":      record["isv_mx"],
		"hasNoBlocklist": record["isv_noblock"],
		"hasNoCatchall":  record["isv_nocatchall"],
		"hasNoGeneric":   record["isv_nogeneric"],
		"isFree":         record["is_free"],
		"result":         record["result"],
		"reason":         record["reason"],
	}, nil
}
