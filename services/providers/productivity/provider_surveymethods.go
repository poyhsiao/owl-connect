package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const surveymethodsDefaultBaseURL = "https://api.surveymethods.com/v1"

type surveymethodsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSurveyMethodsExecutor() *surveymethodsExecutor {
	return &surveymethodsExecutor{client: http.DefaultClient, baseURL: surveymethodsDefaultBaseURL}
}

type surveymethodsRequest struct {
	method string
	path   string
	body   map[string]any
}

func (e *surveymethodsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	var credential struct {
		APIKey  string `json:"apiKey"`
		LoginID string `json:"loginId"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil ||
		strings.TrimSpace(credential.APIKey) == "" || strings.TrimSpace(credential.LoginID) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The SurveyMethods Connection credential must be JSON with an apiKey and loginId.")
	}
	apiKey, loginID := strings.TrimSpace(credential.APIKey), strings.TrimSpace(credential.LoginID)
	secret := apiKey
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	request, err := surveymethodsBuildRequest(req.ActionID, input)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	target := strings.TrimRight(e.baseURL, "/") + "/" + surveymethodsURIEncode(loginID) + "/" + surveymethodsURIEncode(apiKey) + request.path
	headers := map[string]string{"accept": "application/json", "content-type": "application/json"}
	var rawBody string
	if request.body != nil {
		encoded, err := json.Marshal(request.body)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "SurveyMethods request body is invalid.")
		}
		rawBody = string(encoded)
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: request.method, URL: target, Headers: headers, RawBody: rawBody,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, apiKey, loginID)
	}
	payload, err := providers.ProviderJSONObject(raw, "SurveyMethods")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status == http.StatusUnauthorized {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", providers.ProviderRedactKey(surveymethodsErrorMessage(payload, status), apiKey, loginID))
	}
	if status == http.StatusTooManyRequests {
		return nil, providers.ProviderRedactAll(&contract.RuntimeError{Code: "rate_limited", Status: status, Message: surveymethodsErrorMessage(payload, status)}, apiKey, loginID)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderRedactKey(surveymethodsErrorMessage(payload, status), apiKey, loginID)
		if status >= 400 && status < 500 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", message)
		}
		return nil, providers.ProviderRedactAll(providers.ProviderStatusError(status, message), apiKey, loginID)
	}
	out, err := surveymethodsNormalize(req.ActionID, payload)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	return out, nil
}

func surveymethodsBuildRequest(action string, input map[string]any) (surveymethodsRequest, error) {
	switch action {
	case "surveymethods.get_account":
		return surveymethodsRequest{method: http.MethodGet, path: "/users/details/"}, nil
	case "surveymethods.list_surveys":
		path := "/surveys/details/"
		_, hasPerPage := input["recordsPerPage"]
		_, hasStart := input["startPage"]
		if hasPerPage || hasStart {
			perPage, _, err := providers.ProviderOptionalInt(input, "recordsPerPage")
			if err != nil {
				return surveymethodsRequest{}, err
			}
			start, _, err := providers.ProviderOptionalInt(input, "startPage")
			if err != nil {
				return surveymethodsRequest{}, err
			}
			if !hasPerPage {
				perPage = 20
			}
			if !hasStart {
				start = 1
			}
			path += itoa(perPage) + "/" + itoa(start) + "/"
		}
		return surveymethodsRequest{method: http.MethodGet, path: path}, nil
	case "surveymethods.get_survey":
		code, err := providers.ProviderInputString(input, "surveyCode")
		if err != nil {
			return surveymethodsRequest{}, err
		}
		return surveymethodsRequest{method: http.MethodGet, path: "/surveys/" + surveymethodsURIEncode(code) + "/"}, nil
	case "surveymethods.list_email_lists":
		return surveymethodsRequest{method: http.MethodGet, path: "/emaillists/codes/"}, nil
	case "surveymethods.create_email_list":
		listType, err := providers.ProviderInputString(input, "emailListType")
		if err != nil {
			return surveymethodsRequest{}, err
		}
		listName, err := providers.ProviderInputString(input, "emailListName")
		if err != nil {
			return surveymethodsRequest{}, err
		}
		labels := ""
		if value, ok, err := providers.ProviderStringList(input, "customFieldLabels"); err != nil {
			return surveymethodsRequest{}, err
		} else if ok {
			labels = strings.Join(value, ",")
		}
		return surveymethodsRequest{
			method: http.MethodPost, path: "/emaillists/create/",
			body: map[string]any{"email_list_type": listType, "email_list_name": listName, "custom_field_labels": labels},
		}, nil
	case "surveymethods.add_email_list_contact":
		listCode, err := providers.ProviderInputString(input, "emailListCode")
		if err != nil {
			return surveymethodsRequest{}, err
		}
		email, err := providers.ProviderInputString(input, "email")
		if err != nil {
			return surveymethodsRequest{}, err
		}
		request := surveymethodsRequest{
			method: http.MethodPost,
			path:   "/emaillists/" + surveymethodsURIEncode(listCode) + "/append/" + surveymethodsURIEncode(email) + "/",
		}
		if values, ok, err := providers.ProviderStringList(input, "customFieldValues"); err != nil {
			return surveymethodsRequest{}, err
		} else if ok && len(values) > 0 {
			request.body = map[string]any{"custom_fields_values": strings.Join(values, ",")}
		}
		return request, nil
	case "surveymethods.list_email_list_contacts":
		listCode, err := providers.ProviderInputString(input, "emailListCode")
		if err != nil {
			return surveymethodsRequest{}, err
		}
		return surveymethodsRequest{method: http.MethodGet, path: "/emaillists/" + surveymethodsURIEncode(listCode) + "/"}, nil
	default:
		return surveymethodsRequest{}, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func surveymethodsErrorMessage(payload map[string]any, status int) string {
	if text, ok := payload["status"].(string); ok && strings.TrimSpace(text) != "" {
		return strings.TrimSpace(text)
	}
	return "SurveyMethods request failed with HTTP " + itoa(status)
}

func surveymethodsNormalize(action string, payload map[string]any) (any, error) {
	status := providers.ProviderOptionalString(payload, "status")
	requireObject := func(value any, field string) (map[string]any, error) {
		object, ok := value.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "SurveyMethods %s must be an object.", field)
		}
		return object, nil
	}
	requireArray := func(value any, field string) ([]any, error) {
		items, ok := value.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "SurveyMethods %s must be an array.", field)
		}
		return items, nil
	}
	requireString := func(record map[string]any, field string) string {
		return providers.ProviderOptionalString(record, field)
	}
	requireInt := func(record map[string]any, field string) int {
		value, _ := providers.ProviderInteger(record[field])
		return value
	}
	normalizeRecord := func(value any) (map[string]any, error) {
		object, ok := value.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "SurveyMethods response item must be an object.")
		}
		out := make(map[string]any, len(object))
		for key, item := range object {
			out[key] = item
		}
		return out, nil
	}

	switch action {
	case "surveymethods.get_account":
		user, err := requireObject(payload["user"], "user")
		if err != nil {
			return nil, err
		}
		account := map[string]any{
			"accountType":        requireString(user, "account_type"),
			"memberSince":        requireString(user, "member_since"),
			"expiresOn":          requireString(user, "expires_on"),
			"subscriptionStatus": requireString(user, "subscription_status"),
			"license":            nil,
		}
		if license, ok := user["license"].(map[string]any); ok {
			account["license"] = map[string]any{
				"licenseExpiresOn": requireString(license, "license_expires_on"),
				"totalLicenses":    requireInt(license, "total_licenses"),
				"usedLicenses":     requireInt(license, "used_licenses"),
			}
		}
		return map[string]any{"status": status, "account": account}, nil
	case "surveymethods.list_surveys":
		pages, err := requireArray(payload["pages"], "pages")
		if err != nil || len(pages) == 0 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "SurveyMethods pages must be a non-empty array.")
		}
		page, err := requireObject(pages[0], "pages[0]")
		if err != nil {
			return nil, err
		}
		surveys, err := requireArray(page["surveys"], "pages[0].surveys")
		if err != nil {
			return nil, err
		}
		out := make([]any, 0, len(surveys))
		for _, item := range surveys {
			survey, err := normalizeRecord(item)
			if err != nil {
				return nil, err
			}
			out = append(out, map[string]any{
				"code":             requireString(survey, "code"),
				"title":            requireString(survey, "title"),
				"status":           requireString(survey, "status"),
				"createdDate":      requireString(survey, "created_date"),
				"latestLaunchDate": requireString(survey, "latest_launch_date"),
				"closedDate":       requireString(survey, "closed_date"),
				"webLaunchUrl":     requireString(survey, "web_launch_url"),
			})
		}
		return map[string]any{
			"status": status, "rowCount": requireInt(payload, "rowcount"),
			"pageNumber": requireInt(page, "number"), "surveys": out,
		}, nil
	case "surveymethods.get_survey":
		survey, err := requireObject(payload["survey"], "survey")
		if err != nil {
			return nil, err
		}
		ssl, _ := survey["ssl"].(map[string]any)
		if ssl == nil {
			ssl = map[string]any{}
		}
		return map[string]any{
			"status": status,
			"survey": map[string]any{
				"code":              requireString(survey, "code"),
				"title":             requireString(survey, "title"),
				"folderName":        requireString(survey, "folder_name"),
				"pageCount":         requireInt(survey, "page_count"),
				"questionCount":     requireInt(survey, "question_count"),
				"status":            requireString(survey, "status"),
				"ssl":               map[string]any{"surveyLink": requireString(ssl, "survey_link"), "publishedReports": requireString(ssl, "published_reports")},
				"anonymous":         requireString(survey, "anonymous"),
				"attempts":          requireString(survey, "attempts"),
				"width":             requireString(survey, "width"),
				"collaborated":      requireString(survey, "collaborated"),
				"createdDate":       requireString(survey, "created_date"),
				"latestLaunchDate":  requireString(survey, "latest_launch_date"),
				"closedDate":        requireString(survey, "closed_date"),
				"webLaunchUrl":      requireString(survey, "web_launch_url"),
				"defaultPublishUrl": requireString(survey, "default_publish_url"),
				"responseCount":     requireInt(survey, "response_count"),
			},
		}, nil
	case "surveymethods.list_email_lists":
		lists, err := requireArray(payload["email_lists"], "email_lists")
		if err != nil {
			return nil, err
		}
		out := make([]any, 0, len(lists))
		for _, item := range lists {
			list, err := normalizeRecord(item)
			if err != nil {
				return nil, err
			}
			out = append(out, map[string]any{
				"code": requireString(list, "code"), "name": requireString(list, "name"), "type": requireString(list, "type"),
			})
		}
		return map[string]any{"status": status, "rowCount": requireInt(payload, "rowcount"), "emailLists": out}, nil
	case "surveymethods.create_email_list":
		list, err := requireObject(payload["email_list"], "email_list")
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"status":    status,
			"emailList": map[string]any{"code": requireString(list, "code"), "name": requireString(list, "name")},
		}, nil
	case "surveymethods.add_email_list_contact":
		return map[string]any{"status": status}, nil
	case "surveymethods.list_email_list_contacts":
		contacts, err := requireArray(payload["email_list"], "email_list")
		if err != nil {
			return nil, err
		}
		out := make([]any, 0, len(contacts))
		for _, item := range contacts {
			contact, err := normalizeRecord(item)
			if err != nil {
				return nil, err
			}
			out = append(out, map[string]any{
				"email":             requireString(contact, "email"),
				"customFieldValues": contact["custom_field_values"],
			})
		}
		return map[string]any{
			"status": status, "rowCount": requireInt(payload, "rowcount"),
			"listType":          requireString(payload, "list_type"),
			"customFieldLabels": payload["custom_field_labels"], "contacts": out,
		}, nil
	default:
		return payload, nil
	}
}

func itoa(value int) string {
	return providers.ProviderStringValue(value)
}

// encodeURIComponent leaves @ unescaped, unlike JSEncode.
func surveymethodsURIEncode(value string) string {
	return strings.ReplaceAll(providers.JSEncode(value), "%40", "@")
}
