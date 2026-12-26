package productivity

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const trelloBaseURL = "https://api.trello.com/1"

type trelloCredential struct {
	APIKey   string `json:"apiKey"`
	APIToken string `json:"apiToken"`
}

type trelloAction struct {
	Method   string
	Path     string
	Required []string
	Fields   []string
	Query    []string
	Wrap     string
	List     bool
	Default  map[string]string
}

var trelloActions = map[string]trelloAction{
	"trello.get_member":              {Path: "/members/{memberId}", Fields: []string{"fields"}, Wrap: "member"},
	"trello.list_member_boards":      {Path: "/members/{memberId}/boards", Fields: []string{"fields", "filter"}, Wrap: "boards", List: true},
	"trello.get_board":               {Path: "/boards/{boardId}", Required: []string{"boardId"}, Fields: []string{"fields"}, Wrap: "board"},
	"trello.create_board":            {Method: http.MethodPost, Path: "/boards", Required: []string{"name"}, Fields: []string{"description", "defaultLists", "permissionLevel"}, Wrap: "board"},
	"trello.list_board_lists":        {Path: "/boards/{boardId}/lists", Required: []string{"boardId"}, Fields: []string{"filter"}, Wrap: "lists", List: true},
	"trello.create_list":             {Method: http.MethodPost, Path: "/lists", Required: []string{"boardId", "name"}, Fields: []string{"position"}, Wrap: "list"},
	"trello.update_list":             {Method: http.MethodPut, Path: "/lists/{listId}", Required: []string{"listId"}, Fields: []string{"name", "position"}, Wrap: "list"},
	"trello.archive_list":            {Method: http.MethodPut, Path: "/lists/{listId}", Required: []string{"listId"}, Wrap: "list", Default: map[string]string{"closed": "true"}},
	"trello.list_board_cards":        {Path: "/boards/{boardId}/cards/{filter}", Required: []string{"boardId"}, Fields: []string{"fields"}, Wrap: "cards", List: true, Default: map[string]string{"filter": "visible"}},
	"trello.list_board_members":      {Path: "/boards/{boardId}/members", Required: []string{"boardId"}, Fields: []string{"fields"}, Wrap: "members", List: true},
	"trello.list_board_labels":       {Path: "/boards/{boardId}/labels", Required: []string{"boardId"}, Wrap: "labels", List: true},
	"trello.get_card":                {Path: "/cards/{cardId}", Required: []string{"cardId"}, Fields: []string{"fields"}, Wrap: "card"},
	"trello.create_card":             {Method: http.MethodPost, Path: "/cards", Required: []string{"listId", "name"}, Fields: []string{"description", "position", "due", "dueComplete", "idLabels", "idMembers"}, Wrap: "card"},
	"trello.move_card":               {Method: http.MethodPut, Path: "/cards/{cardId}", Required: []string{"cardId", "listId"}, Fields: []string{"position"}, Wrap: "card"},
	"trello.archive_card":            {Method: http.MethodPut, Path: "/cards/{cardId}", Required: []string{"cardId"}, Wrap: "card", Default: map[string]string{"closed": "true"}},
	"trello.update_card":             {Method: http.MethodPut, Path: "/cards/{cardId}", Required: []string{"cardId"}, Fields: []string{"name", "description", "due", "dueComplete", "idList", "position", "closed"}, Wrap: "card"},
	"trello.add_card_comment":        {Method: http.MethodPost, Path: "/cards/{cardId}/actions/comments", Required: []string{"cardId", "text"}, Wrap: "action"},
	"trello.list_card_comments":      {Path: "/cards/{cardId}/actions", Required: []string{"cardId"}, Query: []string{"limit"}, Wrap: "comments", List: true, Default: map[string]string{"filter": "commentCard"}},
	"trello.add_card_member":         {Method: http.MethodPost, Path: "/cards/{cardId}/idMembers", Required: []string{"cardId", "memberId"}},
	"trello.remove_card_member":      {Method: http.MethodDelete, Path: "/cards/{cardId}/idMembers/{memberId}", Required: []string{"cardId", "memberId"}},
	"trello.add_card_label":          {Method: http.MethodPost, Path: "/cards/{cardId}/idLabels", Required: []string{"cardId", "labelId"}},
	"trello.remove_card_label":       {Method: http.MethodDelete, Path: "/cards/{cardId}/idLabels/{labelId}", Required: []string{"cardId", "labelId"}},
	"trello.create_checklist":        {Method: http.MethodPost, Path: "/cards/{cardId}/checklists", Required: []string{"cardId", "name"}, Fields: []string{"position"}, Wrap: "checklist"},
	"trello.list_card_checklists":    {Path: "/cards/{cardId}/checklists", Required: []string{"cardId"}, Wrap: "checklists", List: true},
	"trello.add_checkitem":           {Method: http.MethodPost, Path: "/checklists/{checklistId}/checkItems", Required: []string{"checklistId", "name"}, Wrap: "checkitem"},
	"trello.update_checkitem_state":  {Method: http.MethodPut, Path: "/cards/{cardId}/checkItem/{checkItemId}", Required: []string{"cardId", "checkItemId", "state"}, Wrap: "checkitem"},
	"trello.add_card_attachment_url": {Method: http.MethodPost, Path: "/cards/{cardId}/attachments", Required: []string{"cardId", "url"}, Wrap: "attachment"},
	"trello.search":                  {Path: "/search", Required: []string{"query"}, Fields: []string{"modelTypes", "cardsLimit", "boardsLimit", "membersLimit"}, Wrap: "results", List: true},
}

type trelloExecutor struct {
	client  *http.Client
	baseURL string
}

func NewTrelloExecutor() *trelloExecutor {
	return &trelloExecutor{client: http.DefaultClient, baseURL: trelloBaseURL}
}

func (e *trelloExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	action, ok := trelloActions[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential trelloCredential
	if strings.TrimSpace(req.Credentials) == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Trello Connection credential is required.")
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Trello Connection credential must be a JSON object.")
	}
	credential.APIKey = strings.TrimSpace(credential.APIKey)
	credential.APIToken = strings.TrimSpace(credential.APIToken)
	if credential.APIKey == "" || credential.APIToken == "" {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "apiKey and apiToken are required.")
	}

	path := action.Path
	for _, field := range []string{"memberId", "boardId", "listId", "cardId", "checklistId", "checkItemId", "labelId", "filter"} {
		if !strings.Contains(path, "{"+field+"}") {
			continue
		}
		value := ""
		if field == "memberId" || field == "filter" {
			value = providers.ProviderOptionalString(req.Input, field)
			if value == "" && field == "memberId" {
				value = "me"
			}
			if value == "" && field == "filter" {
				value = "visible"
			}
		} else {
			var err error
			value, err = providers.ProviderInputString(req.Input, field)
			if err != nil {
				return nil, err
			}
		}
		path = strings.ReplaceAll(path, "{"+field+"}", url.PathEscape(value))
	}
	for _, field := range action.Required {
		if strings.Contains(trelloActions[req.ActionID].Path, "{"+field+"}") || field == "memberId" || field == "filter" {
			continue
		}
		if req.Input[field] == nil || req.Input[field] == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", field)
		}
	}

	method := action.Method
	if method == "" {
		method = http.MethodGet
	}
	query := url.Values{}
	query.Set("key", credential.APIKey)
	query.Set("token", credential.APIToken)
	for name, value := range action.Default {
		query.Set(name, value)
	}
	body := map[string]any{}
	for _, field := range action.Fields {
		value, exists := req.Input[field]
		if !exists || value == nil {
			continue
		}
		if method == http.MethodGet {
			query.Set(trelloQueryField(field), trelloFieldString(value))
		} else {
			body[trelloBodyField(field)] = value
		}
	}
	for _, field := range action.Query {
		if value, exists := req.Input[field]; exists && value != nil {
			query.Set(field, providers.ProviderStringValue(value))
		}
	}
	if method != http.MethodGet {
		for _, field := range action.Required {
			if strings.Contains(action.Path, "{"+field+"}") {
				continue
			}
			if value, exists := req.Input[field]; exists && value != nil {
				if _, already := body[trelloBodyField(field)]; !already {
					body[trelloBodyField(field)] = value
				}
			}
		}
	}
	if len(body) == 0 {
		body = nil
	}

	base := strings.TrimRight(e.baseURL, "/")
	if base == "" {
		base = trelloBaseURL
	}
	client := e.client
	if client == nil {
		client = http.DefaultClient
	}
	call := providers.ProviderCall{Method: method, URL: base + path + "?" + query.Encode()}
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "Trello input could not be encoded.")
		}
		call.RawBody = string(encoded)
	}
	raw, status, err := providers.DoProviderCall(ctx, client, call)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, credential.APIKey, credential.APIToken)
	}
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "message", "error")
		if message == "" {
			message = fmt.Sprintf("Trello request failed with status %d", status)
		}
		return nil, providers.ProviderRedactAll(providers.ProviderStatusError(status, message), credential.APIKey, credential.APIToken)
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		if action.Wrap != "" && action.List {
			return map[string]any{action.Wrap: []any{}}, nil
		}
		return map[string]any{}, nil
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Trello returned an invalid JSON response."), credential.APIKey, credential.APIToken)
	}
	if action.Wrap == "" {
		if value == nil {
			return map[string]any{}, nil
		}
		if record, ok := value.(map[string]any); ok {
			return record, nil
		}
		return map[string]any{"value": value}, nil
	}
	if action.List {
		if list, ok := value.([]any); ok {
			return map[string]any{action.Wrap: list}, nil
		}
		return map[string]any{action.Wrap: []any{}}, nil
	}
	if record, ok := value.(map[string]any); ok {
		return map[string]any{action.Wrap: record}, nil
	}

	return map[string]any{action.Wrap: value}, nil
}

func trelloQueryField(field string) string {
	switch field {
	case "description":
		return "desc"
	case "position":
		return "pos"
	case "cardsLimit":
		return "cards_limit"
	case "boardsLimit":
		return "boards_limit"
	case "membersLimit":
		return "members_limit"
	}

	return field
}

func trelloBodyField(field string) string {
	switch field {
	case "listId":
		return "idList"
	case "description":
		return "desc"
	case "position":
		return "pos"
	case "permissionLevel":
		return "prefs_permissionLevel"
	}

	return field
}

func trelloFieldString(value any) string {
	switch typed := value.(type) {
	case []any:
		parts := make([]string, 0, len(typed))
		for _, item := range typed {
			parts = append(parts, providers.ProviderStringValue(item))
		}
		return strings.Join(parts, ",")
	}

	return providers.ProviderStringValue(value)
}
