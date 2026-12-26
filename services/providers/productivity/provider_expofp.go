package productivity

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const expofpBaseURL = "https://app.expofp.com/api/v1"

type expofpExecutor struct {
	client  *http.Client
	baseURL string
}

func NewExpofpExecutor() *expofpExecutor {
	return &expofpExecutor{client: http.DefaultClient, baseURL: expofpBaseURL}
}

var expofpActions = map[string]string{
	"expofp.list_expos":       "/list-events",
	"expofp.list_exhibitors":  "/list-exhibitors",
	"expofp.get_exhibitor":    "/get-exhibitor",
	"expofp.get_exhibitor_id": "/get-exhibitor-id",
	"expofp.add_exhibitor":    "/add-exhibitor",
	"expofp.update_exhibitor": "/update-exhibitor",
	"expofp.delete_exhibitor": "/delete-exhibitor",
}

var expofpExhibitorFields = []string{
	"address", "address2", "adminNotes", "advertised", "autoLoginUrl", "categories", "city",
	"contactName", "contactPhone", "country", "description", "externalId", "facebook", "featured",
	"googlePlus", "instagram", "linkedin", "metadata", "name", "phone1", "phone2", "privateEmail",
	"publicEmail", "state", "tags", "twitter", "vatNumber", "videoUrl", "website", "xing", "youtube", "zip",
}

func (e *expofpExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	path, ok := expofpActions[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "ExpoFP", providers.APIKeyJSONBody("token"))
	if err != nil {
		return nil, err
	}

	body := map[string]any{"token": auth.BodyValue}
	switch req.ActionID {
	case "expofp.list_expos":
	case "expofp.list_exhibitors":
		eventID, err := expofpPositiveInt(req.Input, "eventId")
		if err != nil {
			return nil, err
		}
		body["eventId"] = eventID
	case "expofp.get_exhibitor", "expofp.delete_exhibitor":
		id, err := expofpPositiveInt(req.Input, "id")
		if err != nil {
			return nil, err
		}
		body["id"] = id
	case "expofp.get_exhibitor_id":
		eventID, err := expofpPositiveInt(req.Input, "eventId")
		if err != nil {
			return nil, err
		}
		externalID, err := providers.ProviderInputString(req.Input, "externalId")
		if err != nil {
			return nil, err
		}
		body["eventId"] = eventID
		body["externalId"] = externalID
	case "expofp.add_exhibitor", "expofp.update_exhibitor":
		idField := "eventId"
		if req.ActionID == "expofp.update_exhibitor" {
			idField = "id"
		}
		id, err := expofpPositiveInt(req.Input, idField)
		if err != nil {
			return nil, err
		}
		body[idField] = id
		for _, field := range expofpExhibitorFields {
			if value, present := req.Input[field]; present && value != nil {
				body[field] = value
			}
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost,
		URL:    strings.TrimRight(e.baseURL, "/") + path,
		Body:   body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, expofpErrorMessage(raw)), secret)
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "ExpoFP returned invalid JSON."), secret)
	}
	switch req.ActionID {
	case "expofp.list_expos":
		return map[string]any{"expos": value}, nil
	case "expofp.list_exhibitors":
		return map[string]any{"exhibitors": value}, nil
	case "expofp.get_exhibitor":
		return map[string]any{"exhibitor": value}, nil
	case "expofp.get_exhibitor_id", "expofp.add_exhibitor":
		return value, nil
	default:
		return map[string]any{"success": true}, nil
	}
}

func expofpPositiveInt(input map[string]any, field string) (int, error) {
	number, ok := providers.ProviderInteger(input[field])
	if !ok || number <= 0 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", field)
	}
	return number, nil
}

func expofpErrorMessage(raw []byte) string {
	object, err := providers.ProviderJSONObject(raw, "")
	if err != nil {
		return ""
	}
	for _, key := range []string{"message", "error", "error_message", "status"} {
		if message := providers.ProviderOptionalString(object, key); message != "" {
			return message
		}
	}
	return ""
}
