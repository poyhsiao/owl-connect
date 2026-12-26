package marketing

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const mailjetBaseURL = "https://api.mailjet.com/v3/REST"

type mailjetExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMailjetExecutor() *mailjetExecutor {
	return &mailjetExecutor{client: http.DefaultClient, baseURL: mailjetBaseURL}
}

type mailjetCredential struct {
	apiKey    string
	apiSecret string
}

func mailjetResolveCredential(credentials string) (mailjetCredential, error) {
	apiKey, err := providers.ParseAPIKeyCredential(credentials, "Mailjet")
	if err != nil {
		return mailjetCredential{}, err
	}
	var parsed struct {
		APISecret string `json:"apiSecret"`
	}
	if err := json.Unmarshal([]byte(credentials), &parsed); err != nil {
		return mailjetCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Mailjet Connection credential must be JSON with an apiKey and apiSecret.")
	}
	apiSecret := strings.TrimSpace(parsed.APISecret)
	if apiSecret == "" {
		return mailjetCredential{}, contract.Errorf(contract.ErrCredentialInvalid, "The Mailjet Connection credential needs an apiSecret.")
	}

	return mailjetCredential{apiKey: apiKey, apiSecret: apiSecret}, nil
}

func (c mailjetCredential) authorization() string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(c.apiKey+":"+c.apiSecret))
}

func (c mailjetCredential) redactError(err error) error {
	for _, secret := range []string{c.authorization(), c.apiKey + ":" + c.apiSecret, c.apiSecret, c.apiKey} {
		err = providers.ProviderRedactError(err, secret)
	}

	return err
}

func (e *mailjetExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	credential, err := mailjetResolveCredential(req.Credentials)
	if err != nil {
		return nil, err
	}

	call := providers.ProviderCall{
		Headers: map[string]string{"Authorization": credential.authorization()},
	}
	var query url.Values
	var notFoundAsInvalidInput bool
	switch req.ActionID {
	case "mailjet.list_contacts":
		call.Method, call.URL = http.MethodGet, e.baseURL+"/contact"
		query = url.Values{}
		setOptionalQuery(query, req.Input, map[string]string{
			"limit": "Limit", "offset": "Offset", "campaign": "Campaign", "contactsList": "ContactsList",
			"isExcludedFromCampaigns": "IsExcludedFromCampaigns", "sort": "Sort",
		})
	case "mailjet.get_contact":
		contactID, ok, err := providers.ProviderOptionalInt(req.Input, "contactId")
		if err != nil || !ok || contactID <= 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "contactId must be a positive integer.")
		}
		call.Method, call.URL = http.MethodGet, e.baseURL+"/contact/"+strconv.Itoa(contactID)
		notFoundAsInvalidInput = true
	case "mailjet.create_contact":
		call.Method, call.URL = http.MethodPost, e.baseURL+"/contact"
		call.Body = mailjetRenameBody(providers.ProviderPickMap(req.Input, "email", "name", "isExcludedFromCampaigns"), map[string]string{
			"email": "Email", "name": "Name", "isExcludedFromCampaigns": "IsExcludedFromCampaigns",
		})
	case "mailjet.update_contact":
		contactID, ok, err := providers.ProviderOptionalInt(req.Input, "contactId")
		if err != nil || !ok || contactID <= 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "contactId must be a positive integer.")
		}
		call.Method, call.URL = http.MethodPut, e.baseURL+"/contact/"+strconv.Itoa(contactID)
		call.Body = mailjetRenameBody(providers.ProviderPickMap(req.Input, "name", "isExcludedFromCampaigns"), map[string]string{
			"name": "Name", "isExcludedFromCampaigns": "IsExcludedFromCampaigns",
		})
		notFoundAsInvalidInput = true
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	if len(query) > 0 {
		call.URL += "?" + query.Encode()
	}

	raw, _, err := providers.ProviderRESTCall(ctx, e.client, call, "Mailjet", credential.apiSecret, notFoundAsInvalidInput)
	if err != nil {
		return nil, credential.redactError(err)
	}
	object, err := providers.ProviderJSONObject(raw, "Mailjet response")
	if err != nil {
		return nil, credential.redactError(err)
	}
	data, ok := object["Data"].([]any)
	if !ok || len(data) == 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Mailjet response did not include contact data.")
	}
	contacts := make([]any, 0, len(data))
	for _, item := range data {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Mailjet contact is not an object.")
		}
		contacts = append(contacts, mailjetNormalizeContact(record))
	}
	if req.ActionID == "mailjet.list_contacts" {
		return map[string]any{
			"count": object["Count"], "total": object["Total"], "contacts": contacts,
		}, nil
	}

	return map[string]any{"contact": contacts[0]}, nil
}

func mailjetRenameBody(input map[string]any, names map[string]string) map[string]any {
	result := make(map[string]any, len(input))
	for key, value := range input {
		if name, ok := names[key]; ok {
			result[name] = value
		}
	}

	return result
}

func mailjetNormalizeContact(record map[string]any) map[string]any {
	return map[string]any{
		"id": record["ID"], "email": record["Email"], "name": record["Name"],
		"isExcludedFromCampaigns": record["IsExcludedFromCampaigns"], "createdAt": record["CreatedAt"],
		"lastActivityAt": record["LastActivityAt"], "lastUpdateAt": record["LastUpdateAt"], "raw": record,
	}
}
