package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

type onlyofficeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewOnlyofficeExecutor() *onlyofficeExecutor {
	return &onlyofficeExecutor{client: http.DefaultClient}
}

func (e *onlyofficeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		APIKey    string `json:"apiKey"`
		PortalURL string `json:"portalUrl"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The ONLYOFFICE DocSpace Connection credential must be JSON with apiKey and portalUrl.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	if credential.APIKey == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The ONLYOFFICE DocSpace Connection needs an apiKey.")
	}
	baseURL := e.baseURL
	if baseURL == "" {
		portal, err := onlyofficeNormalizePortalURL(credential.PortalURL)
		if err != nil {
			return nil, err
		}
		baseURL = portal + "/api/2.0/"
	}
	if !strings.HasSuffix(baseURL, "/") {
		baseURL += "/"
	}

	path := ""
	query := url.Values{}
	input := req.Input
	switch req.ActionID {
	case "onlyoffice_docspace.get_current_user":
		path = "people/@self"
	case "onlyoffice_docspace.list_users":
		path = "people"
	case "onlyoffice_docspace.get_user":
		userID, err := providers.ProviderInputString(input, "userId")
		if err != nil {
			return nil, err
		}
		path = "people/" + providers.JSEncode(userID)
	case "onlyoffice_docspace.list_rooms":
		path = "files/rooms"
		if err := onlyofficePaging(input, query); err != nil {
			return nil, err
		}
		if search := providers.ProviderOptionalString(input, "search"); search != "" {
			query.Set("filterValue", search)
		}
	case "onlyoffice_docspace.get_room":
		roomID, err := onlyofficePositiveInt(input, "roomId", true)
		if err != nil {
			return nil, err
		}
		path = "files/rooms/" + strconv.Itoa(roomID)
	case "onlyoffice_docspace.get_folder_contents":
		folderID, err := onlyofficePositiveInt(input, "folderId", true)
		if err != nil {
			return nil, err
		}
		path = "files/" + strconv.Itoa(folderID)
		if err := onlyofficePaging(input, query); err != nil {
			return nil, err
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	target := baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"authorization": "Bearer " + credential.APIKey},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	object, err := providers.ProviderJSONObject(raw, "ONLYOFFICE DocSpace")
	if err != nil {
		return nil, providers.ProviderRedactError(err, credential.APIKey)
	}
	if status < http.StatusOK || status >= http.StatusMultipleChoices {
		message := onlyofficeErrorMessage(object)
		if message == "" {
			message = "ONLYOFFICE DocSpace request failed."
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), credential.APIKey)
	}
	if _, ok := object["response"]; !ok {
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "ONLYOFFICE DocSpace returned an invalid response envelope."), credential.APIKey)
	}
	pagination := map[string]any{
		"count":      onlyofficeNullableInt(object["count"]),
		"total":      onlyofficeNullableInt(object["total"]),
		"startIndex": nil,
	}
	response, responseObject := object["response"].(map[string]any)
	if responseObject {
		if value, ok, _ := providers.ProviderOptionalInt(response, "count"); ok {
			pagination["count"] = value
		}
		if value, ok, _ := providers.ProviderOptionalInt(response, "total"); ok {
			pagination["total"] = value
		}
		if value, ok, _ := providers.ProviderOptionalInt(response, "startIndex"); ok {
			pagination["startIndex"] = value
		}
	}

	switch req.ActionID {
	case "onlyoffice_docspace.get_current_user", "onlyoffice_docspace.get_user":
		if !responseObject {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "ONLYOFFICE DocSpace returned an invalid resource."), credential.APIKey)
		}
		return map[string]any{"user": response}, nil
	case "onlyoffice_docspace.get_room":
		if !responseObject {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "ONLYOFFICE DocSpace returned an invalid resource."), credential.APIKey)
		}
		return map[string]any{"room": response}, nil
	case "onlyoffice_docspace.get_folder_contents":
		if !responseObject {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "ONLYOFFICE DocSpace returned an invalid folder."), credential.APIKey)
		}
		files, _ := response["files"].([]any)
		folders, _ := response["folders"].([]any)
		if files == nil {
			files = []any{}
		}
		if folders == nil {
			folders = []any{}
		}
		return map[string]any{
			"files":      files,
			"folders":    folders,
			"current":    providers.ProviderNullableObject(response["current"]),
			"pagination": pagination,
		}, nil
	case "onlyoffice_docspace.list_users":
		items := onlyofficeListItems(object["response"], "employees")
		if items == nil {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "ONLYOFFICE DocSpace returned an invalid users list."), credential.APIKey)
		}
		return map[string]any{"users": items, "pagination": pagination}, nil
	default:
		items := onlyofficeListItems(object["response"], "folders")
		if items == nil {
			return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "ONLYOFFICE DocSpace returned an invalid rooms list."), credential.APIKey)
		}
		return map[string]any{"rooms": items, "pagination": pagination}, nil
	}
}

func onlyofficeNullableInt(value any) any {
	if number, ok := value.(float64); ok && number == float64(int(number)) {
		return int(number)
	}
	return nil
}

func onlyofficePaging(input map[string]any, query url.Values) error {
	if count, ok, err := providers.ProviderOptionalInt(input, "count"); err != nil || ok && (count < 1 || count > 100) {
		return contract.Errorf(contract.ErrInvalidInput, "count must be between 1 and 100.")
	} else if ok {
		query.Set("count", strconv.Itoa(count))
	}
	if startIndex, ok, err := providers.ProviderOptionalInt(input, "startIndex"); err != nil || ok && startIndex < 0 {
		return contract.Errorf(contract.ErrInvalidInput, "startIndex must be non-negative.")
	} else if ok {
		query.Set("startIndex", strconv.Itoa(startIndex))
	}
	return nil
}

func onlyofficePositiveInt(input map[string]any, field string, required bool) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, field)
	if err != nil || (required && (!ok || value < 1)) {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", field)
	}
	return value, nil
}

func onlyofficeNormalizePortalURL(raw string) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme != "https" || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "portalUrl must be a public HTTPS URL without credentials, query, or fragment.")
	}
	if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
		return "", contract.Errorf(contract.ErrInvalidInput, "portalUrl must target a public host.")
	}
	return parsed.Scheme + "://" + parsed.Host, nil
}

func onlyofficeListItems(value any, nestedKey string) []any {
	if items, ok := value.([]any); ok {
		return items
	}
	object, ok := value.(map[string]any)
	if !ok {
		return nil
	}
	items, ok := object[nestedKey].([]any)
	if !ok {
		return nil
	}
	return items
}

func onlyofficeErrorMessage(object map[string]any) string {
	if nested, ok := object["error"].(map[string]any); ok {
		if text := providers.ProviderOptionalString(nested, "message"); text != "" {
			return text
		}
	}
	return providers.ProviderOptionalString(object, "message")
}
