package productivity

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const mondayAPIBaseURL = "https://api.monday.com/v2"

type MondayRoute struct {
	Method        string
	Path          string
	PathKeys      []string
	PathMap       map[string]string
	Query         []string
	QueryMap      map[string]string
	FixedQuery    map[string]string
	Body          []string
	BodyMap       map[string]string
	FixedBody     map[string]any
	BodyObject    string
	ExtraRequired []string
	OutputKey     string
	QueryJSON     []string
	QueryCSV      []string
	BodyCSV       []string
}

var mondayRequiredFields = map[string][]string{
	"monday.activate_form":                 []string{"formToken"},
	"monday.add_teams_to_board":            []string{"board_id", "team_ids"},
	"monday.add_users_to_board":            []string{"board_id", "user_ids"},
	"monday.archive_board":                 []string{"board_id"},
	"monday.archive_item":                  []string{"item_id"},
	"monday.assign_department_members":     []string{"department_id", "user_ids"},
	"monday.change_item_position":          []string{"item_id"},
	"monday.change_multiple_column_values": []string{"board_id", "item_id", "column_values"},
	"monday.change_simple_column_value":    []string{"board_id", "item_id", "column_id", "value"},
	"monday.clear_users_department":        []string{"user_ids"},
	"monday.create_board":                  []string{"board_name", "board_kind"},
	"monday.create_column":                 []string{"board_id", "title", "column_type"},
	"monday.create_dashboard":              []string{"name", "workspace_id", "board_ids"},
	"monday.create_department":             []string{"data"},
	"monday.create_doc":                    []string{"location", "name"},
	"monday.create_form":                   []string{"destination_workspace_id"},
	"monday.create_group":                  []string{"board_id", "group_name"},
	"monday.create_item":                   []string{"board_id", "item_name"},
	"monday.create_subitem":                []string{"parent_item_id", "item_name"},
	"monday.create_update":                 []string{"body"},
	"monday.create_workspace":              []string{"name", "kind"},
	"monday.deactivate_form":               []string{"formToken"},
	"monday.delete_board":                  []string{"board_id"},
	"monday.delete_column":                 []string{"board_id", "column_id"},
	"monday.delete_dashboard":              []string{"id"},
	"monday.delete_department":             []string{"department_id"},
	"monday.delete_doc":                    []string{"doc_id"},
	"monday.delete_group":                  []string{"board_id", "group_id"},
	"monday.delete_item":                   []string{"item_id"},
	"monday.delete_subscribers_from_board": []string{"board_id", "user_ids"},
	"monday.delete_teams_from_board":       []string{"board_id", "team_ids"},
	"monday.delete_update":                 []string{"update_id"},
	"monday.delete_workspace":              []string{"workspace_id"},
	"monday.duplicate_item":                []string{"board_id", "item_id"},
	"monday.edit_update":                   []string{"update_id", "body"},
	"monday.find_items_by_column_values":   []string{"board_id", "column_id", "column_values"},
	"monday.get_board_memberships":         []string{"board_id"},
	"monday.get_current_user":              nil,
	"monday.get_form":                      []string{"formToken"},
	"monday.get_items":                     []string{"ids"},
	"monday.get_items_page":                []string{"board_id"},
	"monday.get_next_items_page":           []string{"cursor"},
	"monday.list_activity_logs":            []string{"board_id"},
	"monday.list_assets":                   []string{"ids"},
	"monday.list_audit_logs":               nil,
	"monday.list_board_columns":            []string{"board_id"},
	"monday.list_boards":                   nil,
	"monday.list_departments":              nil,
	"monday.list_docs":                     nil,
	"monday.list_groups":                   []string{"board_id"},
	"monday.list_subitems_by_parent":       []string{"parent_item_ids"},
	"monday.list_team_members":             []string{"team_id"},
	"monday.list_teams":                    nil,
	"monday.list_update_replies":           []string{"board_ids"},
	"monday.list_updates":                  nil,
	"monday.list_users":                    nil,
	"monday.list_workspaces":               nil,
	"monday.move_item_to_board":            []string{"item_id", "board_id", "group_id"},
	"monday.move_item_to_group":            []string{"item_id", "group_id"},
	"monday.set_item_description_content":  []string{"item_id", "markdown"},
	"monday.update_board":                  []string{"board_id", "board_attribute", "new_value"},
	"monday.update_column":                 []string{"board_id", "id", "revision", "column_type"},
	"monday.update_dashboard":              []string{"id"},
	"monday.update_department":             []string{"department_id", "data"},
	"monday.update_doc_name":               []string{"doc_id", "name"},
	"monday.update_group":                  []string{"board_id", "group_id", "group_attribute", "new_value"},
	"monday.update_workspace":              []string{"workspace_id"},
}

var mondayRoutes = map[string]MondayRoute{
	"monday.activate_form": {
		Method: "POST",
		Path:   "/",
	},
	"monday.add_teams_to_board": {
		Method: "POST",
		Path:   "/",
	},
	"monday.add_users_to_board": {
		Method: "POST",
		Path:   "/",
	},
	"monday.archive_board": {
		Method: "POST",
		Path:   "/",
	},
	"monday.archive_item": {
		Method: "POST",
		Path:   "/",
	},
	"monday.assign_department_members": {
		Method: "POST",
		Path:   "/",
	},
	"monday.change_item_position": {
		Method: "POST",
		Path:   "/",
	},
	"monday.change_multiple_column_values": {
		Method: "POST",
		Path:   "/",
	},
	"monday.change_simple_column_value": {
		Method: "POST",
		Path:   "/",
	},
	"monday.clear_users_department": {
		Method: "POST",
		Path:   "/",
	},
	"monday.create_board": {
		Method: "POST",
		Path:   "/",
	},
	"monday.create_column": {
		Method: "POST",
		Path:   "/",
	},
	"monday.create_dashboard": {
		Method: "POST",
		Path:   "/",
	},
	"monday.create_department": {
		Method: "POST",
		Path:   "/",
	},
	"monday.create_doc": {
		Method: "POST",
		Path:   "/",
	},
	"monday.create_form": {
		Method: "POST",
		Path:   "/",
	},
	"monday.create_group": {
		Method: "POST",
		Path:   "/",
	},
	"monday.create_item": {
		Method: "POST",
		Path:   "/",
	},
	"monday.create_subitem": {
		Method: "POST",
		Path:   "/",
	},
	"monday.create_update": {
		Method: "POST",
		Path:   "/",
	},
	"monday.create_workspace": {
		Method: "POST",
		Path:   "/",
	},
	"monday.deactivate_form": {
		Method: "POST",
		Path:   "/",
	},
	"monday.delete_board": {
		Method: "POST",
		Path:   "/",
	},
	"monday.delete_column": {
		Method: "POST",
		Path:   "/",
	},
	"monday.delete_dashboard": {
		Method: "POST",
		Path:   "/",
	},
	"monday.delete_department": {
		Method: "POST",
		Path:   "/",
	},
	"monday.delete_doc": {
		Method: "POST",
		Path:   "/",
	},
	"monday.delete_group": {
		Method: "POST",
		Path:   "/",
	},
	"monday.delete_item": {
		Method: "POST",
		Path:   "/",
	},
	"monday.delete_subscribers_from_board": {
		Method: "POST",
		Path:   "/",
	},
	"monday.delete_teams_from_board": {
		Method: "POST",
		Path:   "/",
	},
	"monday.delete_update": {
		Method: "POST",
		Path:   "/",
	},
	"monday.delete_workspace": {
		Method: "POST",
		Path:   "/",
	},
	"monday.duplicate_item": {
		Method: "POST",
		Path:   "/",
	},
	"monday.edit_update": {
		Method: "POST",
		Path:   "/",
	},
	"monday.find_items_by_column_values": {
		Method: "POST",
		Path:   "/",
	},
	"monday.get_board_memberships": {
		Method: "POST",
		Path:   "/",
	},
	"monday.get_current_user": {
		Method: "POST",
		Path:   "/",
	},
	"monday.get_form": {
		Method: "POST",
		Path:   "/",
	},
	"monday.get_items": {
		Method: "POST",
		Path:   "/",
	},
	"monday.get_items_page": {
		Method: "POST",
		Path:   "/",
	},
	"monday.get_next_items_page": {
		Method: "POST",
		Path:   "/",
	},
	"monday.list_activity_logs": {
		Method: "POST",
		Path:   "/",
	},
	"monday.list_assets": {
		Method: "POST",
		Path:   "/",
	},
	"monday.list_audit_logs": {
		Method: "POST",
		Path:   "/",
	},
	"monday.list_board_columns": {
		Method: "POST",
		Path:   "/",
	},
	"monday.list_boards": {
		Method: "POST",
		Path:   "/",
	},
	"monday.list_departments": {
		Method: "POST",
		Path:   "/",
	},
	"monday.list_docs": {
		Method: "POST",
		Path:   "/",
	},
	"monday.list_groups": {
		Method: "POST",
		Path:   "/",
	},
	"monday.list_subitems_by_parent": {
		Method: "POST",
		Path:   "/",
	},
	"monday.list_team_members": {
		Method: "POST",
		Path:   "/",
	},
	"monday.list_teams": {
		Method: "POST",
		Path:   "/",
	},
	"monday.list_update_replies": {
		Method: "POST",
		Path:   "/",
	},
	"monday.list_updates": {
		Method: "POST",
		Path:   "/",
	},
	"monday.list_users": {
		Method: "POST",
		Path:   "/",
	},
	"monday.list_workspaces": {
		Method: "POST",
		Path:   "/",
	},
	"monday.move_item_to_board": {
		Method: "POST",
		Path:   "/",
	},
	"monday.move_item_to_group": {
		Method: "POST",
		Path:   "/",
	},
	"monday.set_item_description_content": {
		Method: "POST",
		Path:   "/",
	},
	"monday.update_board": {
		Method: "POST",
		Path:   "/",
	},
	"monday.update_column": {
		Method: "POST",
		Path:   "/",
	},
	"monday.update_dashboard": {
		Method: "POST",
		Path:   "/",
	},
	"monday.update_department": {
		Method: "POST",
		Path:   "/",
	},
	"monday.update_doc_name": {
		Method: "POST",
		Path:   "/",
	},
	"monday.update_group": {
		Method: "POST",
		Path:   "/",
	},
	"monday.update_workspace": {
		Method: "POST",
		Path:   "/",
	},
}

type MondayExecutor struct {
	client  *http.Client
	baseURL string
}

func NewMondayExecutor() *MondayExecutor {
	return &MondayExecutor{client: http.DefaultClient, baseURL: mondayAPIBaseURL}
}

func (e *MondayExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := mondayRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "Monday")
	if err != nil {
		return nil, err
	}
	_, _ = tokenType, oauthValues

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range mondayRequiredFields[req.ActionID] {
		if err := mondayRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := mondayRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := mondayPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := mondayPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+segment+"}", value)
	}
	query := url.Values{}
	for key, value := range route.FixedQuery {
		query.Set(key, value)
	}
	for _, key := range route.Query {
		if value, ok := input[key]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for key, field := range route.QueryMap {
		if value, ok := input[field]; ok && value != nil {
			query.Set(key, providers.ProviderStringValue(value))
		}
	}
	for _, key := range route.QueryJSON {
		if value, ok := input[key]; ok && value != nil {
			encoded, err := json.Marshal(value)
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be JSON-serializable.", key)
			}
			query.Set(key, string(encoded))
		}
	}

	for _, key := range route.QueryCSV {
		if value, ok := input[key]; ok && value != nil {
			if items, ok := value.([]any); ok {
				parts := make([]string, 0, len(items))
				for _, item := range items {
					parts = append(parts, providers.ProviderStringValue(item))
				}
				query.Set(key, strings.Join(parts, ","))
			} else {
				query.Set(key, providers.ProviderStringValue(value))
			}
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	method := route.Method
	if method == "" {
		method = http.MethodGet
	}
	headers := map[string]string{"accept": "application/json", "authorization": secret, "api-version": "2026-04"}

	body, err := mondayBody(req.ActionID, input)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(mondayStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Monday"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Monday"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}
	if record, ok := payload.(map[string]any); ok {
		if _, hasOK := record["ok"]; !hasOK {
			if errs, ok := record["errors"].([]any); ok && len(errs) > 0 {
				message := providers.ProviderErrorMessage(errs)
				if message == "" {
					message = "Monday GraphQL request failed."
				}
				return nil, providers.ProviderRedactError(mondayStatusError(status, message), secret)
			}
			if data, ok := record["data"]; ok {
				payload = data
			}
		}
	}

	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func mondayBuildBody(input map[string]any, route MondayRoute, secret string) (any, error) {
	var payload map[string]any
	if route.BodyObject != "" {
		value, ok := input[route.BodyObject].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an object.", route.BodyObject)
		}
		payload = map[string]any{}
		for k, v := range value {
			payload[k] = v
		}
	} else {
		payload = map[string]any{}
	}
	for key, value := range route.FixedBody {
		payload[key] = value
	}
	for _, key := range route.Body {
		if value, ok := input[key]; ok && value != nil {
			payload[key] = value
		}
	}
	for key, field := range route.BodyMap {
		if value, ok := input[field]; ok && value != nil {
			payload[key] = value
		}
	}
	for _, key := range route.BodyCSV {
		if value, ok := payload[key].([]any); ok {
			parts := make([]string, 0, len(value))
			for _, item := range value {
				parts = append(parts, providers.ProviderStringValue(item))
			}
			payload[key] = strings.Join(parts, ",")
		}
	}

	if len(payload) == 0 {
		return nil, nil
	}
	return payload, nil
}

func mondayRequireField(input map[string]any, name string) error {
	value, ok := input[name]
	if !ok || value == nil {
		return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
	}
	switch typed := value.(type) {
	case string:
		if strings.TrimSpace(typed) == "" {
			return contract.Errorf(contract.ErrInvalidInput, "%s is required.", name)
		}
	case []any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	case map[string]any:
		if len(typed) == 0 {
			return contract.Errorf(contract.ErrInvalidInput, "%s must not be empty.", name)
		}
	}
	return nil
}

func mondayPathValue(input map[string]any, name string) (string, error) {
	if err := mondayRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func mondayStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func mondaySet(target map[string]any, key string, value any) {
	if value != nil {
		target[key] = value
	}
}

func mondaySerializeJSON(value any) any {
	if value == nil {
		return nil
	}
	if _, isString := value.(string); isString {
		return value
	}
	encoded, err := json.Marshal(value)
	if err != nil {
		return value
	}
	return string(encoded)
}

func mondayBody(action string, input map[string]any) (any, error) {
	switch action {
	case "monday.activate_form":
		query := "mutation ActivateForm($formToken: String!) { activate_form(formToken: $formToken) }"
		variables := map[string]any{}
		mondaySet(variables, "formToken", input["formToken"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.add_teams_to_board":
		query := "mutation AddTeamsToBoard( $board_id: ID! $kind: BoardSubscriberKind $team_ids: [ID!]! ) { add_teams_to_board(board_id: $board_id, kind: $kind, team_ids: $team_ids) { id name picture_url } }"
		variables := map[string]any{}
		mondaySet(variables, "board_id", input["board_id"])
		mondaySet(variables, "kind", input["kind"])
		mondaySet(variables, "team_ids", input["team_ids"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.add_users_to_board":
		query := "mutation AddUsersToBoard( $board_id: ID! $kind: BoardSubscriberKind $user_ids: [ID!]! ) { add_users_to_board(board_id: $board_id, kind: $kind, user_ids: $user_ids) { id name email } }"
		variables := map[string]any{}
		mondaySet(variables, "board_id", input["board_id"])
		mondaySet(variables, "kind", input["kind"])
		mondaySet(variables, "user_ids", input["user_ids"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.archive_board":
		query := "mutation ArchiveBoard($board_id: ID!) { archive_board(board_id: $board_id) { id } }"
		variables := map[string]any{}
		mondaySet(variables, "board_id", input["board_id"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.archive_item":
		query := "mutation ArchiveItem($item_id: ID!) { archive_item(item_id: $item_id) { id } }"
		variables := map[string]any{}
		mondaySet(variables, "item_id", input["item_id"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.assign_department_members":
		query := "mutation AssignDepartmentMembers($department_id: ID!, $user_ids: [ID!]!) { assign_department_members(department_id: $department_id, user_ids: $user_ids) { successful_users { id name email } failed_users { id name email } } }"
		variables := map[string]any{}
		mondaySet(variables, "department_id", input["department_id"])
		mondaySet(variables, "user_ids", input["user_ids"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.change_item_position":
		query := "mutation ChangeItemPosition( $item_id: ID! $group_id: ID $group_top: Boolean $relative_to: ID $position_relative_method: PositionRelative ) { change_item_position( item_id: $item_id group_id: $group_id group_top: $group_top relative_to: $relative_to position_relative_method: $position_relative_method ) { id name state url created_at updated_at group { id title } board { id name } creator { id name email } column_values { id text type value } } }"
		variables := map[string]any{}
		mondaySet(variables, "item_id", input["item_id"])
		mondaySet(variables, "group_id", input["group_id"])
		mondaySet(variables, "group_top", input["group_top"])
		mondaySet(variables, "relative_to", input["relative_to"])
		mondaySet(variables, "position_relative_method", input["position_relative_method"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.change_multiple_column_values":
		query := "mutation ChangeMultipleColumnValues( $board_id: ID! $item_id: ID! $column_values: JSON! $create_labels_if_missing: Boolean ) { change_multiple_column_values( board_id: $board_id item_id: $item_id column_values: $column_values create_labels_if_missing: $create_labels_if_missing ) { id name state url created_at updated_at group { id title } board { id name } creator { id name email } column_values { id text type value } } }"
		variables := map[string]any{}
		mondaySet(variables, "board_id", input["board_id"])
		mondaySet(variables, "item_id", input["item_id"])
		mondaySet(variables, "column_values", mondaySerializeJSON(input["column_values"]))
		mondaySet(variables, "create_labels_if_missing", input["create_labels_if_missing"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.change_simple_column_value":
		query := "mutation ChangeSimpleColumnValue( $board_id: ID! $item_id: ID! $column_id: String! $value: String! $create_labels_if_missing: Boolean ) { change_simple_column_value( board_id: $board_id item_id: $item_id column_id: $column_id value: $value create_labels_if_missing: $create_labels_if_missing ) { id name state url created_at updated_at group { id title } board { id name } creator { id name email } column_values { id text type value } } }"
		variables := map[string]any{}
		mondaySet(variables, "board_id", input["board_id"])
		mondaySet(variables, "item_id", input["item_id"])
		mondaySet(variables, "column_id", input["column_id"])
		mondaySet(variables, "value", input["value"])
		mondaySet(variables, "create_labels_if_missing", input["create_labels_if_missing"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.clear_users_department":
		query := "mutation ClearUsersDepartment($user_ids: [ID!]!) { clear_users_department(user_ids: $user_ids) { cleared_users { id name email } } }"
		variables := map[string]any{}
		mondaySet(variables, "user_ids", input["user_ids"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.create_board":
		query := "mutation CreateBoard( $board_name: String! $board_kind: BoardKind! $workspace_id: ID $empty: Boolean ) { create_board( board_name: $board_name board_kind: $board_kind workspace_id: $workspace_id empty: $empty ) { id name board_kind state } }"
		variables := map[string]any{}
		mondaySet(variables, "board_name", input["board_name"])
		mondaySet(variables, "board_kind", input["board_kind"])
		mondaySet(variables, "workspace_id", input["workspace_id"])
		mondaySet(variables, "empty", input["empty"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.create_column":
		query := "mutation CreateColumn( $board_id: ID! $title: String! $column_type: ColumnType! $id: String $description: String ) { create_column( board_id: $board_id title: $title column_type: $column_type id: $id description: $description ) { id title type description } }"
		variables := map[string]any{}
		mondaySet(variables, "board_id", input["board_id"])
		mondaySet(variables, "title", input["title"])
		mondaySet(variables, "column_type", input["column_type"])
		mondaySet(variables, "id", input["id"])
		mondaySet(variables, "description", input["description"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.create_dashboard":
		query := "mutation CreateDashboard( $name: String! $workspace_id: ID! $board_ids: [ID!]! $kind: DashboardKind $board_folder_id: ID ) { create_dashboard( name: $name workspace_id: $workspace_id board_ids: $board_ids kind: $kind board_folder_id: $board_folder_id ) { id name workspace_id kind board_folder_id } }"
		variables := map[string]any{}
		mondaySet(variables, "name", input["name"])
		mondaySet(variables, "workspace_id", input["workspace_id"])
		mondaySet(variables, "board_ids", input["board_ids"])
		mondaySet(variables, "kind", input["kind"])
		mondaySet(variables, "board_folder_id", input["board_folder_id"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.create_department":
		query := "mutation CreateDepartment($data: CreateDepartmentDataInput!) { create_department(data: $data) { id name reserved_seats assigned_seats members { id name email } owners { id name email } } }"
		variables := map[string]any{}
		mondaySet(variables, "data", input["data"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.create_doc":
		query := "mutation CreateDoc($location: CreateDocInput!) { create_doc(location: $location) { id object_id name doc_kind url } }"
		variables := map[string]any{}
		mondaySet(variables, "location", input["location"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.create_form":
		query := "mutation CreateForm( $destination_workspace_id: ID! $destination_folder_id: ID $destination_folder_name: String $board_kind: BoardKind $destination_name: String $board_owner_ids: [ID!] $board_owner_team_ids: [ID!] $board_subscriber_ids: [ID!] $board_subscriber_teams_ids: [ID!] ) { create_form( destination_workspace_id: $destination_workspace_id destination_folder_id: $destination_folder_id destination_folder_name: $destination_folder_name board_kind: $board_kind destination_name: $destination_name board_owner_ids: $board_owner_ids board_owner_team_ids: $board_owner_team_ids board_subscriber_ids: $board_subscriber_ids board_subscriber_teams_ids: $board_subscriber_teams_ids ) { boardId token } }"
		variables := map[string]any{}
		mondaySet(variables, "destination_workspace_id", input["destination_workspace_id"])
		mondaySet(variables, "destination_folder_id", input["destination_folder_id"])
		mondaySet(variables, "destination_folder_name", input["destination_folder_name"])
		mondaySet(variables, "board_kind", input["board_kind"])
		mondaySet(variables, "destination_name", input["destination_name"])
		mondaySet(variables, "board_owner_ids", input["board_owner_ids"])
		mondaySet(variables, "board_owner_team_ids", input["board_owner_team_ids"])
		mondaySet(variables, "board_subscriber_ids", input["board_subscriber_ids"])
		mondaySet(variables, "board_subscriber_teams_ids", input["board_subscriber_teams_ids"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.create_group":
		query := "mutation CreateGroup($board_id: ID!, $group_name: String!) { create_group(board_id: $board_id, group_name: $group_name) { id title color position } }"
		variables := map[string]any{}
		mondaySet(variables, "board_id", input["board_id"])
		mondaySet(variables, "group_name", input["group_name"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.create_item":
		query := "mutation CreateItem( $board_id: ID! $group_id: String $item_name: String! $column_values: JSON $create_labels_if_missing: Boolean $relative_to: ID $position_relative_method: PositionRelative ) { create_item( board_id: $board_id group_id: $group_id item_name: $item_name column_values: $column_values create_labels_if_missing: $create_labels_if_missing relative_to: $relative_to position_relative_method: $position_relative_method ) { id name state url created_at updated_at group { id title } board { id name } creator { id name email } column_values { id text type value } } }"
		variables := map[string]any{}
		mondaySet(variables, "board_id", input["board_id"])
		mondaySet(variables, "group_id", input["group_id"])
		mondaySet(variables, "item_name", input["item_name"])
		mondaySet(variables, "column_values", mondaySerializeJSON(input["column_values"]))
		mondaySet(variables, "create_labels_if_missing", input["create_labels_if_missing"])
		mondaySet(variables, "relative_to", input["relative_to"])
		mondaySet(variables, "position_relative_method", input["position_relative_method"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.create_subitem":
		query := "mutation CreateSubitem( $parent_item_id: ID! $item_name: String! $column_values: JSON $create_labels_if_missing: Boolean ) { create_subitem( parent_item_id: $parent_item_id item_name: $item_name column_values: $column_values create_labels_if_missing: $create_labels_if_missing ) { id name state url created_at updated_at group { id title } board { id name } creator { id name email } column_values { id text type value } } }"
		variables := map[string]any{}
		mondaySet(variables, "parent_item_id", input["parent_item_id"])
		mondaySet(variables, "item_name", input["item_name"])
		mondaySet(variables, "column_values", mondaySerializeJSON(input["column_values"]))
		mondaySet(variables, "create_labels_if_missing", input["create_labels_if_missing"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.create_update":
		query := "mutation CreateUpdate($item_id: ID, $parent_id: ID, $body: String!) { create_update(item_id: $item_id, parent_id: $parent_id, body: $body) { id body created_at updated_at } }"
		variables := map[string]any{}
		mondaySet(variables, "item_id", input["item_id"])
		mondaySet(variables, "parent_id", input["parent_id"])
		mondaySet(variables, "body", input["body"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.create_workspace":
		query := "mutation CreateWorkspace( $name: String! $kind: WorkspaceKind! $description: String $account_product_id: ID ) { create_workspace( name: $name kind: $kind description: $description account_product_id: $account_product_id ) { id name kind state description } }"
		variables := map[string]any{}
		mondaySet(variables, "name", input["name"])
		mondaySet(variables, "kind", input["kind"])
		mondaySet(variables, "description", input["description"])
		mondaySet(variables, "account_product_id", input["account_product_id"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.deactivate_form":
		query := "mutation DeactivateForm($formToken: String!) { deactivate_form(formToken: $formToken) }"
		variables := map[string]any{}
		mondaySet(variables, "formToken", input["formToken"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.delete_board":
		query := "mutation DeleteBoard($board_id: ID!) { delete_board(board_id: $board_id) { id } }"
		variables := map[string]any{}
		mondaySet(variables, "board_id", input["board_id"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.delete_column":
		query := "mutation DeleteColumn($board_id: ID!, $column_id: String!) { delete_column(board_id: $board_id, column_id: $column_id) { id } }"
		variables := map[string]any{}
		mondaySet(variables, "board_id", input["board_id"])
		mondaySet(variables, "column_id", input["column_id"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.delete_dashboard":
		query := "mutation DeleteDashboard($id: ID!) { delete_dashboard(id: $id) }"
		variables := map[string]any{}
		mondaySet(variables, "id", input["id"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.delete_department":
		query := "mutation DeleteDepartment($department_id: ID!) { delete_department(department_id: $department_id) { id } }"
		variables := map[string]any{}
		mondaySet(variables, "department_id", input["department_id"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.delete_doc":
		query := "mutation DeleteDoc($docId: ID!) { delete_doc(docId: $docId) }"
		variables := map[string]any{}
		mondaySet(variables, "docId", input["docId"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.delete_group":
		query := "mutation DeleteGroup($board_id: ID!, $group_id: String!) { delete_group(board_id: $board_id, group_id: $group_id) { id } }"
		variables := map[string]any{}
		mondaySet(variables, "board_id", input["board_id"])
		mondaySet(variables, "group_id", input["group_id"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.delete_item":
		query := "mutation DeleteItem($item_id: ID!) { delete_item(item_id: $item_id) { id } }"
		variables := map[string]any{}
		mondaySet(variables, "item_id", input["item_id"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.delete_subscribers_from_board":
		query := "mutation DeleteSubscribersFromBoard($board_id: ID!, $user_ids: [ID!]!) { delete_subscribers_from_board(board_id: $board_id, user_ids: $user_ids) { id name email } }"
		variables := map[string]any{}
		mondaySet(variables, "board_id", input["board_id"])
		mondaySet(variables, "user_ids", input["user_ids"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.delete_teams_from_board":
		query := "mutation DeleteTeamsFromBoard($board_id: ID!, $team_ids: [ID!]!) { delete_teams_from_board(board_id: $board_id, team_ids: $team_ids) { id name picture_url } }"
		variables := map[string]any{}
		mondaySet(variables, "board_id", input["board_id"])
		mondaySet(variables, "team_ids", input["team_ids"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.delete_update":
		query := "mutation DeleteUpdate($id: ID!) { delete_update(id: $id) { id } }"
		variables := map[string]any{}
		mondaySet(variables, "id", input["id"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.delete_workspace":
		query := "mutation DeleteWorkspace($workspace_id: ID!) { delete_workspace(workspace_id: $workspace_id) { id } }"
		variables := map[string]any{}
		mondaySet(variables, "workspace_id", input["workspace_id"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.duplicate_item":
		query := "mutation DuplicateItem($board_id: ID!, $item_id: ID!, $with_updates: Boolean) { duplicate_item(board_id: $board_id, item_id: $item_id, with_updates: $with_updates) { id name state url created_at updated_at group { id title } board { id name } creator { id name email } column_values { id text type value } } }"
		variables := map[string]any{}
		mondaySet(variables, "board_id", input["board_id"])
		mondaySet(variables, "item_id", input["item_id"])
		mondaySet(variables, "with_updates", input["with_updates"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.edit_update":
		query := "mutation EditUpdate($id: ID!, $body: String!) { edit_update(id: $id, body: $body) { id body created_at edited_at updated_at } }"
		variables := map[string]any{}
		mondaySet(variables, "id", input["id"])
		mondaySet(variables, "body", input["body"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.find_items_by_column_values":
		query := "query FindItemsByColumnValues( $board_id: ID! $columns: [ItemsPageByColumnValuesQuery!] $cursor: String $hierarchy_scope_config: String $limit: Int! ) { items_page_by_column_values( board_id: $board_id columns: $columns cursor: $cursor hierarchy_scope_config: $hierarchy_scope_config limit: $limit ) { cursor items { id name state url created_at updated_at group { id title } board { id name } creator { id name email } column_values { id text type value } } } }"
		variables := map[string]any{}
		mondaySet(variables, "board_id", input["board_id"])
		mondaySet(variables, "columns", input["columns"])
		mondaySet(variables, "cursor", input["cursor"])
		mondaySet(variables, "hierarchy_scope_config", input["hierarchy_scope_config"])
		mondaySet(variables, "limit", input["limit"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.get_board_memberships":
		query := "query GetBoardMemberships($board_ids: [ID!], $limit: Int, $page: Int) { boards(ids: $board_ids) { id name owners { id name email } subscribers { id name email } team_owners(limit: $limit, page: $page) { id name picture_url } team_subscribers(limit: $limit, page: $page) { id name picture_url } } }"
		variables := map[string]any{}
		mondaySet(variables, "board_ids", []any{input["board_id"]})
		mondaySet(variables, "limit", input["limit"])
		mondaySet(variables, "page", input["page"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.get_current_user":
		query := "query GetCurrentUser { me { id name email enabled is_guest created_at account { id name slug tier } } }"
		variables := map[string]any{}
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.get_form":
		query := "query GetForm($formToken: String!) { form(formToken: $formToken) { id token active title ownerId builtWithAI description isAnonymous type features { isInternal reCaptchaChallenge shortenedLink { enabled url } password { enabled } draftSubmission { enabled } requireLogin { enabled redirectToLogin } responseLimit { enabled limit } closeDate { enabled date } preSubmissionView { enabled title description startButton { text } } afterSubmissionView { title description redirectAfterSubmission { enabled redirectUrl } allowResubmit showSuccessImage allowEditSubmission allowViewSubmission } monday { itemGroupId includeNameQuestion includeUpdateQuestion syncQuestionAndColumnsTitles } } appearance { hideBranding showProgressBar primaryColor layout { format alignment direction } background { type value } text { font color size } logo { position url size } submitButton { text } } accessibility { language logoAltText } tags { id name value columnId } questions { id type visible title description required settings { prefill { enabled source lookup } prefixAutofilled prefixPredefined { enabled prefix } checkedByDefault defaultCurrentDate includeTime display optionsOrder locationAutofilled limit skipValidation } options { label } showIfRules } } }"
		variables := map[string]any{}
		mondaySet(variables, "formToken", input["formToken"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.get_items":
		query := "query GetItems( $ids: [ID!]! $limit: Int $page: Int $newest_first: Boolean $exclude_nonactive: Boolean ) { items( ids: $ids limit: $limit page: $page newest_first: $newest_first exclude_nonactive: $exclude_nonactive ) { id name state url created_at updated_at group { id title } board { id name } creator { id name email } column_values { id text type value } } }"
		variables := map[string]any{}
		mondaySet(variables, "ids", input["ids"])
		mondaySet(variables, "limit", input["limit"])
		mondaySet(variables, "page", input["page"])
		mondaySet(variables, "newest_first", input["newest_first"])
		mondaySet(variables, "exclude_nonactive", input["exclude_nonactive"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.get_items_page":
		query := "query GetItemsPage( $board_id: ID! $limit: Int! $cursor: String $hierarchy_scope_config: String $query_params: ItemsQuery ) { boards(ids: [$board_id]) { items_page( limit: $limit cursor: $cursor hierarchy_scope_config: $hierarchy_scope_config query_params: $query_params ) { cursor items { id name state url created_at updated_at group { id title } board { id name } creator { id name email } column_values { id text type value } } } } }"
		variables := map[string]any{}
		mondaySet(variables, "board_id", input["board_id"])
		mondaySet(variables, "limit", input["limit"])
		mondaySet(variables, "cursor", input["cursor"])
		mondaySet(variables, "hierarchy_scope_config", input["hierarchy_scope_config"])
		mondaySet(variables, "query_params", input["query_params"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.get_next_items_page":
		query := "query GetNextItemsPage($cursor: String!, $limit: Int!) { next_items_page(cursor: $cursor, limit: $limit) { cursor items { id name state url created_at updated_at group { id title } board { id name } creator { id name email } column_values { id text type value } } } }"
		variables := map[string]any{}
		mondaySet(variables, "cursor", input["cursor"])
		mondaySet(variables, "limit", input["limit"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.list_activity_logs":
		query := "query ListActivityLogs( $board_ids: [ID!] $column_ids: [String] $from: ISO8601DateTime $group_ids: [String] $item_ids: [ID!] $limit: Int $page: Int $to: ISO8601DateTime $user_ids: [ID!] ) { boards(ids: $board_ids) { id activity_logs( column_ids: $column_ids from: $from group_ids: $group_ids item_ids: $item_ids limit: $limit page: $page to: $to user_ids: $user_ids ) { id event entity data user_id account_id created_at } } }"
		variables := map[string]any{}
		mondaySet(variables, "board_ids", []any{input["board_id"]})
		mondaySet(variables, "column_ids", input["column_ids"])
		mondaySet(variables, "from", input["from"])
		mondaySet(variables, "group_ids", input["group_ids"])
		mondaySet(variables, "item_ids", input["item_ids"])
		mondaySet(variables, "limit", input["limit"])
		mondaySet(variables, "page", input["page"])
		mondaySet(variables, "to", input["to"])
		mondaySet(variables, "user_ids", input["user_ids"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.list_assets":
		query := "query ListAssets($ids: [ID!]!) { assets(ids: $ids) { id name url public_url file_extension file_size created_at url_thumbnail uploaded_by { id name email } } }"
		variables := map[string]any{}
		mondaySet(variables, "ids", input["ids"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.list_audit_logs":
		query := "query ListAuditLogs( $limit: Int $page: Int $events: [String!] $user_id: ID $ip_address: String $start_time: ISO8601DateTime $end_time: ISO8601DateTime ) { audit_logs( limit: $limit page: $page events: $events user_id: $user_id ip_address: $ip_address start_time: $start_time end_time: $end_time ) { logs { timestamp account_id event slug ip_address user_agent client_name client_version os_name os_version device_name device_type user { id name email } activity_metadata } pagination { page page_size has_more_pages next_page_number } } }"
		variables := map[string]any{}
		mondaySet(variables, "limit", input["limit"])
		mondaySet(variables, "page", input["page"])
		mondaySet(variables, "events", input["events"])
		mondaySet(variables, "user_id", input["user_id"])
		mondaySet(variables, "ip_address", input["ip_address"])
		mondaySet(variables, "start_time", input["start_time"])
		mondaySet(variables, "end_time", input["end_time"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.list_board_columns":
		query := "query ListBoardColumns($board_id: ID!) { boards(ids: [$board_id]) { columns { id title type description archived settings } } }"
		variables := map[string]any{}
		mondaySet(variables, "board_id", input["board_id"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.list_boards":
		query := "query ListBoards( $ids: [ID!] $limit: Int $page: Int $state: State $board_kind: BoardKind $workspace_ids: [ID] ) { boards( ids: $ids limit: $limit page: $page state: $state board_kind: $board_kind workspace_ids: $workspace_ids ) { id name state board_kind permissions description url workspace { id name } } }"
		variables := map[string]any{}
		mondaySet(variables, "ids", input["ids"])
		mondaySet(variables, "limit", input["limit"])
		mondaySet(variables, "page", input["page"])
		mondaySet(variables, "state", input["state"])
		mondaySet(variables, "board_kind", input["board_kind"])
		mondaySet(variables, "workspace_ids", input["workspace_ids"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.list_departments":
		query := "query ListDepartments($ids: [ID!]) { departments(ids: $ids) { id name reserved_seats assigned_seats members { id name email } owners { id name email } } }"
		variables := map[string]any{}
		mondaySet(variables, "ids", input["ids"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.list_docs":
		query := "query ListDocs( $ids: [ID!] $object_ids: [ID!] $workspace_ids: [ID] $limit: Int $page: Int $order_by: DocsOrderBy ) { docs( ids: $ids object_ids: $object_ids workspace_ids: $workspace_ids limit: $limit page: $page order_by: $order_by ) { id object_id name doc_kind created_at updated_at url relative_url doc_folder_id settings created_by { id name email } } }"
		variables := map[string]any{}
		mondaySet(variables, "ids", input["ids"])
		mondaySet(variables, "object_ids", input["object_ids"])
		mondaySet(variables, "workspace_ids", input["workspace_ids"])
		mondaySet(variables, "limit", input["limit"])
		mondaySet(variables, "page", input["page"])
		mondaySet(variables, "order_by", input["order_by"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.list_groups":
		query := "query ListGroups($board_id: ID!, $group_ids: [String!]) { boards(ids: [$board_id]) { groups(ids: $group_ids) { id title color position } } }"
		variables := map[string]any{}
		mondaySet(variables, "board_id", input["board_id"])
		mondaySet(variables, "group_ids", input["group_ids"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.list_subitems_by_parent":
		query := "query ListSubitemsByParent($parent_item_ids: [ID!]!) { items(ids: $parent_item_ids) { id name subitems { id name state url created_at updated_at group { id title } board { id name } creator { id name email } column_values { id text type value } parent_item { id name } } } }"
		variables := map[string]any{}
		mondaySet(variables, "parent_item_ids", input["parent_item_ids"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.list_team_members":
		query := "query ListTeamMembers($team_id: ID!) { teams(ids: [$team_id]) { users { id name email enabled is_guest created_at } } }"
		variables := map[string]any{}
		mondaySet(variables, "team_id", input["team_id"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.list_teams":
		query := "query ListTeams($ids: [ID!]) { teams(ids: $ids) { id name picture_url } }"
		variables := map[string]any{}
		mondaySet(variables, "ids", input["ids"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.list_update_replies":
		query := "query ListUpdateReplies( $board_ids: [ID!]! $created_at_from: String $created_at_to: String $limit: Int $page: Int ) { replies( board_ids: $board_ids created_at_from: $created_at_from created_at_to: $created_at_to limit: $limit page: $page ) { id body created_at edited_at kind creator { id name email } } }"
		variables := map[string]any{}
		mondaySet(variables, "board_ids", input["board_ids"])
		mondaySet(variables, "created_at_from", input["created_at_from"])
		mondaySet(variables, "created_at_to", input["created_at_to"])
		mondaySet(variables, "limit", input["limit"])
		mondaySet(variables, "page", input["page"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.list_updates":
		query := "query ListUpdates($limit: Int, $page: Int, $from_date: String, $to_date: String) { updates(limit: $limit, page: $page, from_date: $from_date, to_date: $to_date) { id body created_at updated_at creator { id name email } } }"
		if (input["since"] != nil) != (input["until"] != nil) {
			return nil, contract.Errorf(contract.ErrInvalidInput, "since and until must be supplied together.")
		}
		variables := map[string]any{}
		mondaySet(variables, "limit", input["limit"])
		mondaySet(variables, "page", input["page"])
		mondaySet(variables, "from_date", input["since"])
		mondaySet(variables, "to_date", input["until"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.list_users":
		query := "query ListUsers( $ids: [ID!] $emails: [String] $name: String $limit: Int $page: Int ) { users(ids: $ids, emails: $emails, name: $name, limit: $limit, page: $page) { id name email enabled is_guest created_at account { id name slug tier } } }"
		variables := map[string]any{}
		mondaySet(variables, "ids", input["ids"])
		mondaySet(variables, "emails", input["emails"])
		mondaySet(variables, "name", input["name"])
		mondaySet(variables, "limit", input["limit"])
		mondaySet(variables, "page", input["page"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.list_workspaces":
		query := "query ListWorkspaces( $ids: [ID!] $kind: WorkspaceKind $limit: Int $page: Int $state: State $order_by: WorkspacesOrderBy ) { workspaces( ids: $ids kind: $kind limit: $limit page: $page state: $state order_by: $order_by ) { id name kind state description } }"
		variables := map[string]any{}
		mondaySet(variables, "ids", input["ids"])
		mondaySet(variables, "kind", input["kind"])
		mondaySet(variables, "limit", input["limit"])
		mondaySet(variables, "page", input["page"])
		mondaySet(variables, "state", input["state"])
		mondaySet(variables, "order_by", input["order_by"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.move_item_to_board":
		query := "mutation MoveItemToBoard( $item_id: ID! $board_id: ID! $group_id: ID! $columns_mapping: [ColumnMappingInput!] $subitems_columns_mapping: [ColumnMappingInput!] ) { move_item_to_board( item_id: $item_id board_id: $board_id group_id: $group_id columns_mapping: $columns_mapping subitems_columns_mapping: $subitems_columns_mapping ) { id name state url created_at updated_at group { id title } board { id name } creator { id name email } column_values { id text type value } } }"
		variables := map[string]any{}
		mondaySet(variables, "item_id", input["item_id"])
		mondaySet(variables, "board_id", input["board_id"])
		mondaySet(variables, "group_id", input["group_id"])
		mondaySet(variables, "columns_mapping", input["columns_mapping"])
		mondaySet(variables, "subitems_columns_mapping", input["subitems_columns_mapping"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.move_item_to_group":
		query := "mutation MoveItemToGroup($item_id: ID!, $group_id: String!) { move_item_to_group(item_id: $item_id, group_id: $group_id) { id name state url created_at updated_at group { id title } board { id name } creator { id name email } column_values { id text type value } } }"
		variables := map[string]any{}
		mondaySet(variables, "item_id", input["item_id"])
		mondaySet(variables, "group_id", input["group_id"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.set_item_description_content":
		query := "mutation SetItemDescriptionContent($item_id: ID!, $markdown: String!) { set_item_description_content(item_id: $item_id, markdown: $markdown) { success error block_ids } }"
		variables := map[string]any{}
		mondaySet(variables, "item_id", input["item_id"])
		mondaySet(variables, "markdown", input["markdown"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.update_board":
		query := "mutation UpdateBoard( $board_id: ID! $board_attribute: BoardAttributes! $new_value: String! ) { update_board( board_id: $board_id board_attribute: $board_attribute new_value: $new_value ) }"
		variables := map[string]any{}
		mondaySet(variables, "board_id", input["board_id"])
		mondaySet(variables, "board_attribute", input["board_attribute"])
		mondaySet(variables, "new_value", input["new_value"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.update_column":
		query := "mutation UpdateColumn( $board_id: ID! $id: String! $revision: String! $column_type: ColumnType! $title: String $description: String $width: Int ) { update_column( board_id: $board_id id: $id revision: $revision title: $title description: $description column_type: $column_type width: $width ) { id title type description archived revision width } }"
		variables := map[string]any{}
		mondaySet(variables, "board_id", input["board_id"])
		mondaySet(variables, "id", input["id"])
		mondaySet(variables, "revision", input["revision"])
		mondaySet(variables, "column_type", input["column_type"])
		mondaySet(variables, "title", input["title"])
		mondaySet(variables, "description", input["description"])
		mondaySet(variables, "width", input["width"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.update_dashboard":
		query := "mutation UpdateDashboard( $id: ID! $name: String $workspace_id: ID $kind: DashboardKind $board_folder_id: ID ) { update_dashboard( id: $id name: $name workspace_id: $workspace_id kind: $kind board_folder_id: $board_folder_id ) { id name workspace_id kind board_folder_id } }"
		variables := map[string]any{}
		mondaySet(variables, "id", input["id"])
		mondaySet(variables, "name", input["name"])
		mondaySet(variables, "workspace_id", input["workspace_id"])
		mondaySet(variables, "kind", input["kind"])
		mondaySet(variables, "board_folder_id", input["board_folder_id"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.update_department":
		query := "mutation UpdateDepartment($department_id: ID!, $data: UpdateDepartmentOptionsInput) { update_department(department_id: $department_id, data: $data) { id name reserved_seats assigned_seats members { id name email } owners { id name email } } }"
		variables := map[string]any{}
		mondaySet(variables, "department_id", input["department_id"])
		mondaySet(variables, "data", input["data"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.update_doc_name":
		query := "mutation UpdateDocName($docId: ID!, $name: String!) { update_doc_name(docId: $docId, name: $name) }"
		variables := map[string]any{}
		mondaySet(variables, "docId", input["docId"])
		mondaySet(variables, "name", input["name"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.update_group":
		query := "mutation UpdateGroup( $board_id: ID! $group_id: String! $group_attribute: GroupAttributes! $new_value: String! ) { update_group( board_id: $board_id group_id: $group_id group_attribute: $group_attribute new_value: $new_value ) { id title color position archived deleted } }"
		variables := map[string]any{}
		mondaySet(variables, "board_id", input["board_id"])
		mondaySet(variables, "group_id", input["group_id"])
		mondaySet(variables, "group_attribute", input["group_attribute"])
		mondaySet(variables, "new_value", input["new_value"])
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	case "monday.update_workspace":
		query := "mutation UpdateWorkspace( $workspace_id: ID! $attributes: UpdateWorkspaceAttributesInput! ) { update_workspace(id: $workspace_id, attributes: $attributes) { id name kind state description } }"
		variables := map[string]any{}
		mondaySet(variables, "workspace_id", input["workspace_id"])
		mondaySet(variables, "attributes", func() map[string]any {
			m := map[string]any{}
			mondaySet(m, "name", input["name"])
			mondaySet(m, "description", input["description"])
			mondaySet(m, "kind", input["kind"])
			mondaySet(m, "account_product_id", input["account_product_id"])
			return m
		}())
		if len(variables) == 0 {
			return map[string]any{"query": query}, nil
		}
		return map[string]any{"query": query, "variables": variables}, nil
	default:
		return nil, nil
	}
}
