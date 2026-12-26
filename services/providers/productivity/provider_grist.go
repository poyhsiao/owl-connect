package productivity

import (
	"app/services/contract"
	"app/services/providers"
	"context"
	"encoding/json"
	"net/http"
)

const gristAPIBaseURL = "https://api.getgrist.com/api"

type gristExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGristExecutor() *gristExecutor {
	return &gristExecutor{client: http.DefaultClient, baseURL: gristAPIBaseURL}
}

var gristActionSpecs = map[string]providers.ActionSpec{
	"grist.add_records":     {Method: http.MethodPost, Path: "/docs/{docId}/tables/{tableId}/records", Body: []providers.ActionField{{Name: "noparse", Input: "noparse", Kind: providers.ActionBool}, {Name: "records", Input: "records", Kind: providers.ActionRaw, Required: true}}, NotFoundAsInvalidInput: true},
	"grist.delete_records":  {Method: http.MethodPost, Path: "/docs/{docId}/tables/{tableId}/records/delete", NotFoundAsInvalidInput: true},
	"grist.get_document":    {Method: http.MethodGet, Path: "/docs/{docId}", NotFoundAsInvalidInput: true},
	"grist.list_columns":    {Method: http.MethodGet, Path: "/docs/{docId}/tables/{tableId}/columns", Query: []providers.ActionField{{Name: "hidden", Input: "hidden", Kind: providers.ActionBool}}, NotFoundAsInvalidInput: true},
	"grist.list_records":    {Method: http.MethodGet, Path: "/docs/{docId}/tables/{tableId}/records", Query: []providers.ActionField{{Name: "hidden", Input: "hidden", Kind: providers.ActionBool}, {Name: "sort", Input: "sort"}, {Name: "filter", Input: "filter"}, {Name: "limit", Input: "limit", Kind: providers.ActionNumber}}, NotFoundAsInvalidInput: true},
	"grist.list_tables":     {Method: http.MethodGet, Path: "/docs/{docId}/tables", NotFoundAsInvalidInput: true},
	"grist.list_workspaces": {Method: http.MethodGet, Path: "/orgs"},
	"grist.update_records":  {Method: http.MethodPatch, Path: "/docs/{docId}/tables/{tableId}/records", Body: []providers.ActionField{{Name: "noparse", Input: "noparse", Kind: providers.ActionBool}, {Name: "records", Input: "records", Kind: providers.ActionRaw, Required: true}}, NotFoundAsInvalidInput: true},
}

func (e *gristExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec, ok := gristActionSpecs[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Grist", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	headers := map[string]string{auth.HeaderName: auth.HeaderValue}
	specCopy := spec
	switch req.ActionID {
	case "grist.add_records":
		records, err := gristRecords(req.Input["records"], false)
		if err != nil {
			return nil, err
		}
		specCopy.Body = append(specCopy.Body, providers.ActionField{Name: "records", Kind: providers.ActionConst, Const: records})
	case "grist.update_records":
		records, err := gristRecords(req.Input["records"], true)
		if err != nil {
			return nil, err
		}
		specCopy.Body = append(specCopy.Body, providers.ActionField{Name: "records", Kind: providers.ActionConst, Const: records})
	case "grist.delete_records":
		ids, err := gristRowIDs(req.Input["rowIds"])
		if err != nil {
			return nil, err
		}
		raw, err := json.Marshal(ids)
		if err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "rowIds are not JSON serializable.")
		}
		specCopy.Body = nil
		specCopy.RawBody = string(raw)
	}
	out, _, err := providers.ExecuteActionSpecDetailed(ctx, e.client, e.baseURL, specCopy, req.Input, headers, secret)
	if err != nil {
		return nil, err
	}
	switch req.ActionID {
	case "grist.add_records":
		ids, ok := out.([]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Grist returned an invalid record creation response.")
		}
		records := make([]any, 0, len(ids))
		for _, id := range ids {
			records = append(records, map[string]any{"id": id})
		}
		return map[string]any{"records": records}, nil
	case "grist.update_records":
		return map[string]any{"ok": true, "updatedCount": len(specCopy.Body) - 1}, nil
	case "grist.delete_records":
		var ids []int
		if err := json.Unmarshal([]byte(specCopy.RawBody), &ids); err != nil {
			return nil, contract.Errorf(contract.ErrInvalidInput, "rowIds are invalid.")
		}
		return map[string]any{"ok": true, "deletedRowIds": ids}, nil
	}
	return out, nil

}

func gristRecords(value any, requireID bool) ([]any, error) {
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "records must be a non-empty array.")
	}
	out := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "records must contain objects.")
		}
		fields, ok := record["fields"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "record.fields must be an object.")
		}
		entry := map[string]any{"fields": fields}
		if requireID {
			id, ok := providers.ProviderInteger(record["id"])
			if !ok || id <= 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "record id must be a positive integer.")
			}
			entry["id"] = id
		}
		out = append(out, entry)
	}
	return out, nil
}

func gristRowIDs(value any) ([]int, error) {
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "rowIds must be a non-empty array.")
	}
	out := make([]int, 0, len(items))
	for _, item := range items {
		id, ok := providers.ProviderInteger(item)
		if !ok || id <= 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "rowIds must contain positive integers.")
		}
		out = append(out, id)
	}
	return out, nil
}
