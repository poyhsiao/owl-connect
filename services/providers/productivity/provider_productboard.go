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

const productboardAPIBaseURL = "https://api.productboard.com/v2"

type productboardExecutor struct {
	client  *http.Client
	baseURL string
}

func NewProductboardExecutor() *productboardExecutor {
	return &productboardExecutor{client: http.DefaultClient, baseURL: productboardAPIBaseURL}
}

var productboardActionNames = map[string]bool{
	"productboard.get_entity":                 true,
	"productboard.get_entity_configuration":   true,
	"productboard.get_member":                 true,
	"productboard.get_note":                   true,
	"productboard.get_note_configuration":     true,
	"productboard.get_team":                   true,
	"productboard.list_entities":              true,
	"productboard.list_entity_configurations": true,
	"productboard.list_members":               true,
	"productboard.list_note_configurations":   true,
	"productboard.list_notes":                 true,
	"productboard.list_team_members":          true,
	"productboard.list_teams":                 true,
}

func (e *productboardExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if !productboardActionNames[req.ActionID] {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Productboard", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}

	if requiredField, ok := map[string]string{
		"productboard.get_entity":               "id",
		"productboard.get_entity_configuration": "type",
		"productboard.get_note":                 "id",
		"productboard.get_note_configuration":   "type",
		"productboard.get_member":               "id",
		"productboard.get_team":                 "id",
		"productboard.list_team_members":        "teamId",
	}[req.ActionID]; ok {
		if _, err := providers.ProviderInputString(req.Input, requiredField); err != nil {
			return nil, err
		}
	}
	path, query := productboardRequestSpec(req.ActionID, req.Input)
	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"accept": "application/json", "Authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := productboardErrorMessage(payload)
		if message == "" {
			message = providers.ProviderExtractErrorMessage(raw)
		}
		if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusUnprocessableEntity {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s", providers.ProviderRedactKey(message, secret))
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	if record, ok := payload.(map[string]any); ok {
		if strings.HasPrefix(req.ActionID, "productboard.list_") {
			if _, ok := record["data"].([]any); !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Productboard list response data must be an array.")
			}
		}
		return record, nil
	}
	return map[string]any{"data": payload}, nil
}

func productboardRequestSpec(action string, input map[string]any) (string, url.Values) {
	query := url.Values{}
	required := func(name string) (string, bool) {
		value := providers.ProviderOptionalString(input, name)
		return providers.JSEncode(value), strings.TrimSpace(value) != ""
	}
	switch action {
	case "productboard.list_entity_configurations":
		productboardArray(query, "type[]", input["types"])
		return "/entities/configurations", query
	case "productboard.get_entity_configuration":
		id, ok := required("type")
		if !ok {
			return "", query
		}
		return "/entities/configurations/" + id, query
	case "productboard.list_note_configurations":
		productboardArray(query, "type[]", input["types"])
		return "/notes/configurations", query
	case "productboard.get_note_configuration":
		id, ok := required("type")
		if !ok {
			return "", query
		}
		return "/notes/configurations/" + id, query
	case "productboard.list_entities":
		productboardFields(query, input, map[string]string{
			"pageCursor": "pageCursor", "name": "name", "ownerId": "owner[id]", "ownerEmail": "owner[email]",
			"statusId": "status[id]", "statusName": "status[name]", "metadataSourceSystem": "metadata[source][system]",
			"metadataSourceRecordId": "metadata[source][recordId]",
		})
		productboardArray(query, "type[]", input["types"])
		productboardArray(query, "fields[]", input["fields"])
		productboardBool(query, input, "archived", "archived")
		return "/entities", query
	case "productboard.get_entity":
		id, ok := required("id")
		if !ok {
			return "", query
		}
		productboardArray(query, "fields[]", input["fields"])
		return "/entities/" + id, query
	case "productboard.list_notes":
		productboardFields(query, input, map[string]string{
			"pageCursor": "pageCursor", "ownerId": "owner[id]", "ownerEmail": "owner[email]",
			"creatorId": "creator[id]", "creatorEmail": "creator[email]",
			"metadataSourceSystem": "metadata[source][system]", "metadataSourceRecordId": "metadata[source][recordId]",
			"createdFrom": "createdFrom", "createdTo": "createdTo", "updatedFrom": "updatedFrom", "updatedTo": "updatedTo",
		})
		productboardArray(query, "type[]", input["types"])
		productboardArray(query, "fields[]", input["fields"])
		productboardBool(query, input, "archived", "archived")
		productboardBool(query, input, "processed", "processed")
		return "/notes", query
	case "productboard.get_note":
		id, ok := required("id")
		if !ok {
			return "", query
		}
		productboardArray(query, "fields[]", input["fields"])
		return "/notes/" + id, query
	case "productboard.list_members":
		productboardFields(query, input, map[string]string{"pageCursor": "pageCursor", "query": "query"})
		productboardArray(query, "roles[]", input["roles"])
		productboardBool(query, input, "includeDisabled", "includeDisabled")
		productboardBool(query, input, "includeInvitationPending", "includeInvitationPending")
		return "/members", query
	case "productboard.get_member":
		id, ok := required("id")
		if !ok {
			return "", query
		}
		return "/members/" + id, query
	case "productboard.list_teams":
		productboardFields(query, input, map[string]string{"pageCursor": "pageCursor", "name": "name", "handle": "handle", "query": "query"})
		return "/teams", query
	case "productboard.get_team":
		id, ok := required("id")
		if !ok {
			return "", query
		}
		return "/teams/" + id, query
	case "productboard.list_team_members":
		teamID, ok := required("teamId")
		if !ok {
			return "", query
		}
		productboardFields(query, input, map[string]string{"pageCursor": "pageCursor"})
		return "/teams/" + teamID + "/members", query
	}
	return "", query
}

func productboardFields(query url.Values, input map[string]any, fields map[string]string) {
	for inputKey, queryKey := range fields {
		if value := providers.ProviderOptionalString(input, inputKey); value != "" {
			query.Set(queryKey, value)
		}
	}
}

func productboardArray(query url.Values, key string, value any) {
	items, ok := value.([]any)
	if !ok {
		return
	}
	for _, item := range items {
		if text, ok := item.(string); ok && text != "" {
			query.Add(key, text)
		}
	}
}

func productboardBool(query url.Values, input map[string]any, inputKey, queryKey string) {
	if value, ok, err := providers.ProviderOptionalBool(input, inputKey); err == nil && ok {
		query.Set(queryKey, strconv.FormatBool(value))
	}
}

func productboardErrorMessage(payload any) string {
	record, ok := payload.(map[string]any)
	if !ok {
		return ""
	}
	if errors, ok := record["errors"].([]any); ok {
		for _, item := range errors {
			if text, ok := item.(string); ok && text != "" {
				return text
			}
			if entry, ok := item.(map[string]any); ok {
				parts := []string{}
				for _, key := range []string{"title", "detail", "message"} {
					if text, ok := entry[key].(string); ok && text != "" {
						parts = append(parts, text)
					}
				}
				if len(parts) > 0 {
					return strings.Join(parts, ": ")
				}
			}
		}
	}
	for _, key := range []string{"message", "detail", "title", "error"} {
		if text, ok := record[key].(string); ok && text != "" {
			return text
		}
	}
	return ""
}
