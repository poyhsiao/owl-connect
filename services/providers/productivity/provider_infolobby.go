package productivity

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const infoLobbyBaseURL = "https://infolobby.com/api"

// infolobbyExecutor implements InfoLobby spaces, tables and records actions.
type infolobbyExecutor struct {
	client  *http.Client
	baseURL string
}

func NewInfoLobbyExecutor() *infolobbyExecutor {
	return &infolobbyExecutor{client: http.DefaultClient, baseURL: infoLobbyBaseURL}
}

func (e *infolobbyExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	method, path := http.MethodGet, ""
	var body any
	input := req.Input
	tableID, tableErr := infolobbyPositiveID(input, "tableId")
	recordID, recordErr := infolobbyPositiveID(input, "recordId")
	switch req.ActionID {
	case "infolobby.list_spaces":
		path = "/spaces/list"
	case "infolobby.get_space":
		id, err := infolobbyPositiveID(input, "spaceId")
		if err != nil {
			return nil, err
		}
		path = "/space/" + strconv.Itoa(id) + "/get"
	case "infolobby.list_tables":
		id, err := infolobbyPositiveID(input, "spaceId")
		if err != nil {
			return nil, err
		}
		path = "/space/" + strconv.Itoa(id) + "/tables/list"
	case "infolobby.get_table":
		if tableErr != nil {
			return nil, tableErr
		}
		path = "/table/" + strconv.Itoa(tableID) + "/get"
	case "infolobby.create_record":
		if tableErr != nil {
			return nil, tableErr
		}
		if _, ok := input["data"].(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "data must be an object.")
		}
		method, path, body = http.MethodPost, "/table/"+strconv.Itoa(tableID)+"/records/create", map[string]any{"data": input["data"]}
	case "infolobby.get_record":
		if tableErr != nil {
			return nil, tableErr
		}
		if recordErr != nil {
			return nil, recordErr
		}
		path = "/table/" + strconv.Itoa(tableID) + "/record/" + strconv.Itoa(recordID) + "/get"
	case "infolobby.update_record":
		if tableErr != nil {
			return nil, tableErr
		}
		if recordErr != nil {
			return nil, recordErr
		}
		if _, ok := input["data"].(map[string]any); !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "data must be an object.")
		}
		method, path, body = http.MethodPost, "/table/"+strconv.Itoa(tableID)+"/record/"+strconv.Itoa(recordID)+"/update", map[string]any{"data": input["data"]}
	case "infolobby.delete_record":
		if tableErr != nil {
			return nil, tableErr
		}
		if recordErr != nil {
			return nil, recordErr
		}
		method, path, body = http.MethodPost, "/table/"+strconv.Itoa(tableID)+"/record/"+strconv.Itoa(recordID)+"/delete", map[string]any{}
	case "infolobby.query_records", "infolobby.count_records":
		if tableErr != nil {
			return nil, tableErr
		}
		counting := req.ActionID == "infolobby.count_records"
		queryBody, err := infolobbyQueryBody(input, !counting)
		if err != nil {
			return nil, err
		}
		method, body = http.MethodPost, queryBody
		if counting {
			path = "/table/" + strconv.Itoa(tableID) + "/records/count"
		} else {
			path = "/table/" + strconv.Itoa(tableID) + "/records/query"
		}
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "InfoLobby", providers.APIKeyHeader("authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  method,
		URL:     e.baseURL + path,
		Body:    body,
		Headers: map[string]string{"authorization": auth.HeaderValue},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	message := strings.TrimSpace(string(raw))
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(infolobbyStatusError(status, message), secret)
	}
	payload := infolobbyPayload(raw)
	switch req.ActionID {
	case "infolobby.list_spaces", "infolobby.list_tables", "infolobby.query_records":
		items, ok := payload.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "InfoLobby returned an invalid array.")
		}
		key := "spaces"
		if req.ActionID == "infolobby.list_tables" {
			key = "tables"
		} else if req.ActionID == "infolobby.query_records" {
			key = "records"
		}
		return map[string]any{key: items}, nil
	case "infolobby.count_records":
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "InfoLobby returned an invalid object.")
		}
		return map[string]any{
			"count": record["count"], "total": record["total"],
			"totalApprox": record["total_approx"], "restricted": record["restricted"],
		}, nil
	case "infolobby.delete_record":
		return map[string]any{"result": payload}, nil
	default:
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "InfoLobby returned an invalid object.")
		}
		key := "record"
		if req.ActionID == "infolobby.get_space" {
			key = "space"
		} else if req.ActionID == "infolobby.get_table" {
			key = "table"
		}
		return map[string]any{key: record}, nil
	}
}

func infolobbyPositiveID(input map[string]any, field string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, field)
	if err != nil {
		return 0, err
	}
	if !ok || value < 1 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", field)
	}
	return value, nil
}

func infolobbyQueryBody(input map[string]any, includePage bool) (map[string]any, error) {
	if filters, ok := input["filters"].([]any); ok {
		for _, item := range filters {
			filter, ok := item.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "filters must contain objects.")
			}
			if _, hasColumn := filter["column"]; !hasColumn {
				if _, hasField := filter["field"]; !hasField {
					return nil, contract.Errorf(contract.ErrInvalidInput, "a filter requires column or field.")
				}
			}
		}
	}
	body := map[string]any{}
	for _, name := range []string{"fields", "where", "filters"} {
		if input[name] != nil {
			body[name] = input[name]
		}
	}
	if text := providers.ProviderOptionalString(input, "search"); text != "" {
		body["search"] = text
	}
	if viewID, ok, err := providers.ProviderOptionalInt(input, "viewId"); err != nil {
		return nil, err
	} else if ok {
		if viewID < 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "viewId must be at least 0.")
		}
		body["view_id"] = viewID
	}
	if !includePage {
		return body, nil
	}
	if orderBy := providers.ProviderOptionalString(input, "orderBy"); orderBy != "" {
		body["order_by"] = orderBy
	}
	if orderDir := providers.ProviderOptionalString(input, "orderDir"); orderDir != "" {
		if orderDir != "A" && orderDir != "D" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "orderDir must be A or D.")
		}
		body["order_dir"] = orderDir
	}
	if limit, ok, err := providers.ProviderOptionalInt(input, "limit"); err != nil {
		return nil, err
	} else if ok {
		if limit < 1 || limit > 1000 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be from 1 to 1000.")
		}
		body["limit"] = limit
	}
	if offset, ok, err := providers.ProviderOptionalInt(input, "offset"); err != nil {
		return nil, err
	} else if ok {
		if offset < 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "offset must be at least 0.")
		}
		body["offset"] = offset
	}
	return body, nil
}

func infolobbyPayload(raw []byte) any {
	if strings.TrimSpace(string(raw)) == "" {
		return map[string]any{}
	}
	payload, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	return payload
}

func infolobbyStatusError(status int, message string) error {
	if message == "" {
		message = "InfoLobby API request failed with status " + strconv.Itoa(status)
	}
	if status == http.StatusTooManyRequests {
		return providers.ProviderStatusError(status, message)
	}
	if status == http.StatusForbidden || status == http.StatusMethodNotAllowed {
		return providers.ProviderStatusError(http.StatusBadRequest, message)
	}
	if status == http.StatusInternalServerError && infolobbyDocumentedClientError(message) {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}

func infolobbyDocumentedClientError(message string) bool {
	for _, exact := range []string{
		"Invalid Table", "Record not found", "Invalid parameters", "Invalid filter",
		"Missing title", "Already subscribed", "Not subscribed",
	} {
		if message == exact {
			return true
		}
	}
	for _, prefix := range []string{
		"Invalid field for where:", "Invalid compare for where:", "Invalid Option ",
		"Unassignable - cannot set computed field:", "Unauthorized - no field edit permissions for field:",
	} {
		if strings.HasPrefix(message, prefix) {
			return true
		}
	}
	return false
}
