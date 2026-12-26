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

const codaAPIBaseURL = "https://coda.io/apis/v1"

// CodaExecutor implements Coda doc, page, table, column, row and mutation actions.
type CodaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCodaExecutor() *CodaExecutor {
	return &CodaExecutor{client: http.DefaultClient, baseURL: codaAPIBaseURL}
}

func (e *CodaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	if limit, present, err := providers.ProviderOptionalInt(req.Input, "limit"); err != nil {
		return nil, err
	} else if present && limit < 1 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "limit must be a positive integer.")
	}

	var call providers.JSONAPIRequest
	call.Method = http.MethodGet
	call.NotFoundAsInvalidInput = true

	switch req.ActionID {
	case "coda.get_current_user":
		call.Path = "/whoami"
	case "coda.list_docs":
		call.Path = "/docs"
		call.Query = codaQuery(map[string]any{
			"isOwner": req.Input["isOwner"], "isPublished": req.Input["isPublished"],
			"query": req.Input["query"], "sourceDoc": req.Input["sourceDoc"],
			"isStarred": req.Input["isStarred"], "inGallery": req.Input["inGallery"],
			"workspaceId": req.Input["workspaceId"], "folderId": req.Input["folderId"],
			"limit": req.Input["limit"], "pageToken": req.Input["pageToken"],
		})
	case "coda.get_doc":
		docID, err := providers.ProviderInputString(req.Input, "docId")
		if err != nil {
			return nil, err
		}
		call.Path = "/docs/" + providers.JSEncode(docID)
	case "coda.list_pages", "coda.list_tables", "coda.create_page":
		docID, err := providers.ProviderInputString(req.Input, "docId")
		if err != nil {
			return nil, err
		}
		call.Path = "/docs/" + providers.JSEncode(docID) + "/pages"
		if req.ActionID == "coda.list_tables" {
			call.Path = "/docs/" + providers.JSEncode(docID) + "/tables"
			call.Query = codaQuery(map[string]any{
				"limit": req.Input["limit"], "pageToken": req.Input["pageToken"],
				"sortBy": req.Input["sortBy"], "tableTypes": req.Input["tableTypes"],
			})
		} else if req.ActionID == "coda.list_pages" {
			call.Query = codaQuery(map[string]any{"limit": req.Input["limit"], "pageToken": req.Input["pageToken"]})
		} else {
			call.Method = http.MethodPost
			name, err := providers.ProviderInputString(req.Input, "name")
			if err != nil {
				return nil, err
			}
			body := map[string]any{"name": name}
			for _, name := range []string{"subtitle", "iconName", "imageUrl", "parentPageId"} {
				if value := providers.ProviderOptionalString(req.Input, name); value != "" {
					body[name] = value
				}
			}
			if content, ok := req.Input["pageContent"].(map[string]any); ok {
				body["pageContent"] = content
			}
			call.Body = body
		}
	case "coda.get_table", "coda.list_columns", "coda.list_rows", "coda.upsert_rows":
		docID, err := providers.ProviderInputString(req.Input, "docId")
		if err != nil {
			return nil, err
		}
		table, err := providers.ProviderInputString(req.Input, "tableIdOrName")
		if err != nil {
			return nil, err
		}
		prefix := "/docs/" + providers.JSEncode(docID) + "/tables/" + providers.JSEncode(table)
		switch req.ActionID {
		case "coda.get_table":
			call.Path = prefix
			call.Query = codaQuery(map[string]any{"useUpdatedTableLayouts": req.Input["useUpdatedTableLayouts"]})
		case "coda.list_columns":
			call.Path = prefix + "/columns"
			call.Query = codaQuery(map[string]any{
				"limit": req.Input["limit"], "pageToken": req.Input["pageToken"],
				"visibleOnly": req.Input["visibleOnly"],
			})
		case "coda.list_rows":
			call.Path = prefix + "/rows"
			call.Query = codaQuery(map[string]any{
				"query": req.Input["query"], "sortBy": req.Input["sortBy"],
				"useColumnNames": req.Input["useColumnNames"], "valueFormat": req.Input["valueFormat"],
				"visibleOnly": req.Input["visibleOnly"], "limit": req.Input["limit"],
				"pageToken": req.Input["pageToken"], "syncToken": req.Input["syncToken"],
			})
		case "coda.upsert_rows":
			call.Path = prefix + "/rows"
			call.Method = http.MethodPost
			call.Query = codaQuery(map[string]any{"disableParsing": req.Input["disableParsing"]})
			rows, err := codaUpsertRows(req.Input["rows"])
			if err != nil {
				return nil, err
			}
			body := map[string]any{"rows": rows}
			if keys := codaStringList(req.Input["keyColumns"]); len(keys) > 0 {
				body["keyColumns"] = keys
			}
			call.Body = body
		}
	case "coda.get_mutation_status":
		requestID, err := providers.ProviderInputString(req.Input, "requestId")
		if err != nil {
			return nil, err
		}
		call.Path = "/mutationStatus/" + providers.JSEncode(requestID)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Coda", providers.APIKeyHeader("authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	call.BaseURL = e.baseURL
	payload, err := providers.DoJSONAPIRequest(ctx, e.client, auth, secret, "Coda", call)
	if err != nil {
		return nil, err
	}

	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Coda returned a non-object JSON response.")
	}
	switch req.ActionID {
	case "coda.get_current_user":
		return map[string]any{"user": record}, nil
	case "coda.get_doc":
		return map[string]any{"doc": record}, nil
	case "coda.get_table":
		return map[string]any{"table": record}, nil
	case "coda.list_pages", "coda.list_tables", "coda.list_docs", "coda.list_columns":
		return codaListResponse(record), nil
	case "coda.list_rows":
		out := codaListResponse(record)
		out["nextSyncToken"] = providers.ProviderNullableString(record["nextSyncToken"])
		return out, nil
	case "coda.create_page":
		return map[string]any{
			"requestId": providers.ProviderStringOrEmpty(record["requestId"]),
			"id":        providers.ProviderStringOrEmpty(record["id"]),
		}, nil
	case "coda.upsert_rows":
		out := map[string]any{"requestId": providers.ProviderStringOrEmpty(record["requestId"])}
		if ids := codaStringList(record["addedRowIds"]); len(ids) > 0 {
			out["addedRowIds"] = ids
		}
		return out, nil
	case "coda.get_mutation_status":
		return map[string]any{
			"completed": record["completed"] == true,
			"warning":   providers.ProviderNullableString(record["warning"]),
		}, nil
	default:
		return record, nil
	}
}

func codaListResponse(record map[string]any) map[string]any {
	items := make([]any, 0)
	if raw, ok := record["items"].([]any); ok {
		for _, item := range raw {
			if object, ok := item.(map[string]any); ok {
				items = append(items, object)
			}
		}
	}

	return map[string]any{
		"items":         items,
		"nextPageToken": providers.ProviderNullableString(record["nextPageToken"]),
		"nextPageLink":  providers.ProviderNullableString(record["nextPageLink"]),
	}
}

func codaUpsertRows(value any) ([]any, error) {
	rows, ok := value.([]any)
	if !ok || len(rows) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "rows must be a non-empty array of objects.")
	}
	out := make([]any, 0, len(rows))
	for i, row := range rows {
		object, ok := row.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "rows[%d] must be an object.", i)
		}
		cells, ok := object["cells"].([]any)
		if !ok || len(cells) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "rows[%d].cells must be a non-empty array.", i)
		}
		parsedCells := make([]any, 0, len(cells))
		for j, cell := range cells {
			cellObject, ok := cell.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrInvalidInput, "rows[%d].cells[%d] must be an object.", i, j)
			}
			column, ok := cellObject["column"].(string)
			if !ok || strings.TrimSpace(column) == "" {
				return nil, contract.Errorf(contract.ErrInvalidInput, "rows[%d].cells[%d].column must be a non-empty string.", i, j)
			}
			parsedCells = append(parsedCells, map[string]any{"column": column, "value": cellObject["value"]})
		}
		out = append(out, map[string]any{"cells": parsedCells})
	}

	return out, nil
}

func codaStringList(value any) []string {
	items, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, providers.ProviderStringValue(item))
	}

	return out
}

func codaQuery(values map[string]any) url.Values {
	query := url.Values{}
	for key, value := range values {
		switch typed := value.(type) {
		case nil:
			continue
		case string:
			if typed != "" {
				query.Set(key, typed)
			}
		case float64:
			if typed < 1 || typed != float64(int(typed)) {
				continue
			}
			query.Set(key, strconv.Itoa(int(typed)))
		case bool:
			query.Set(key, strconv.FormatBool(typed))
		case []any:
			list := codaStringList(typed)
			if len(list) > 0 {
				query.Set(key, strings.Join(list, ","))
			}
		}
	}

	return query
}
