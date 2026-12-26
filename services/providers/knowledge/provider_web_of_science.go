package knowledge

import (
	"context"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const webOfScienceDefaultBaseURL = "https://api.clarivate.com/apis/wos-starter/v1"

type webOfScienceExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWebOfScienceExecutor() *webOfScienceExecutor {
	return &webOfScienceExecutor{client: http.DefaultClient, baseURL: webOfScienceDefaultBaseURL}
}

func (e *webOfScienceExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	return providers.ExecuteREST(ctx, e.client, providers.RESTSpec{
		Label:   "Web of Science",
		BaseURL: e.baseURL,
		Auth:    providers.APIKeyHeader("X-ApiKey", ""),
		Validate: func(action string, input map[string]any) error {
			if action != "web_of_science.search_documents" {
				return nil
			}
			modified := providers.ProviderOptionalString(input, "modifiedTimeSpan")
			published := providers.ProviderOptionalString(input, "publishTimeSpan")
			if modified != "" && published != "" {
				return contract.Errorf(contract.ErrInvalidInput, "publishTimeSpan cannot be combined with modifiedTimeSpan.")
			}
			if providers.ProviderOptionalString(input, "database") == "WOK" &&
				(modified != "" || providers.ProviderOptionalString(input, "timesCitedModifiedTimeSpan") != "") {
				return contract.Errorf(contract.ErrInvalidInput, "database WOK cannot be combined with modifiedTimeSpan or timesCitedModifiedTimeSpan.")
			}
			return nil
		},
		Prepare: func(_ string, input map[string]any) (map[string]any, error) {
			prepared := make(map[string]any, len(input)+3)
			for key, value := range input {
				prepared[key] = value
			}
			if value, ok := input["query"]; ok {
				prepared["q"] = value
			}
			if value, ok := input["timesCitedModifiedTimeSpan"]; ok {
				prepared["tcModifiedTimeSpan"] = value
			}
			if input["detail"] == "short" {
				prepared["detail"] = "short"
			} else {
				delete(prepared, "detail")
			}
			return prepared, nil
		},
		Routes: map[string]providers.RESTRoute{
			"web_of_science.search_documents": {
				Method:   http.MethodGet,
				Path:     "/documents",
				Required: []string{"q"},
				Query: []string{
					"q", "db", "limit", "page", "sortField", "modifiedTimeSpan",
					"publishTimeSpan", "tcModifiedTimeSpan", "detail", "edition",
				},
			},
			"web_of_science.get_document": {
				Method:     http.MethodGet,
				Path:       "/documents/{uid}",
				PathParams: map[string]string{"uid": "uid"},
				Required:   []string{"uid"},
				Query:      []string{"detail"},
			},
			"web_of_science.search_journals": {
				Method: http.MethodGet,
				Path:   "/journals",
				Query:  []string{"issn"},
			},
			"web_of_science.get_journal": {
				Method:     http.MethodGet,
				Path:       "/journals/{id}",
				PathParams: map[string]string{"id": "id"},
				Required:   []string{"id"},
			},
		},
		Message: func(payload any, _ int) string {
			record, _ := payload.(map[string]any)
			if errorRecord, ok := record["error"].(map[string]any); ok {
				for _, key := range []string{"details", "title", "message"} {
					if text, ok := errorRecord[key].(string); ok && text != "" {
						return text
					}
				}
			}
			return providers.ProviderRESTPayloadMessage(payload)
		},
		Transform: webOfScienceTransform,
	}, req)
}

func wosRecord(value any) map[string]any {
	record, _ := value.(map[string]any)
	return record
}

func wosRecordArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	records := []any{}
	for _, item := range items {
		if record := wosRecord(item); record != nil {
			records = append(records, record)
		}
	}
	return records
}

func wosStringArray(value any) []any {
	items, ok := value.([]any)
	if !ok {
		return []any{}
	}
	strings := []any{}
	for _, item := range items {
		if text, ok := item.(string); ok {
			strings = append(strings, text)
		}
	}
	return strings
}

func wosMetadata(value any) map[string]any {
	metadata := wosRecord(value)
	return map[string]any{
		"total": wosRecord(metadata)["total"],
		"page":  wosRecord(metadata)["page"],
		"limit": wosRecord(metadata)["limit"],
	}
}

func wosDocument(value any) (any, error) {
	document := wosRecord(value)
	if document == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Web of Science returned an invalid document.")
	}
	uid := providers.ProviderStringValue(document["uid"])
	if uid == "" {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Web of Science document response is missing uid.")
	}
	return map[string]any{
		"uid":         uid,
		"title":       providers.ProviderNullableString(document["title"]),
		"types":       wosStringArray(document["types"]),
		"sourceTypes": wosStringArray(document["sourceTypes"]),
		"source":      providers.ProviderNullableObject(document["source"]),
		"names":       providers.ProviderNullableObject(document["names"]),
		"links":       providers.ProviderNullableObject(document["links"]),
		"citations":   wosRecordArray(document["citations"]),
		"identifiers": providers.ProviderNullableObject(document["identifiers"]),
		"keywords":    providers.ProviderNullableObject(document["keywords"]),
		"raw":         document,
	}, nil
}

func wosJournal(value any) (any, error) {
	journal := wosRecord(value)
	if journal == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Web of Science returned an invalid journal.")
	}
	return map[string]any{
		"id":           providers.ProviderNullableString(journal["id"]),
		"name":         providers.ProviderNullableString(journal["name"]),
		"jcrTitle":     providers.ProviderNullableString(journal["jcrTitle"]),
		"isoTitle":     providers.ProviderNullableString(journal["isoTitle"]),
		"issn":         providers.ProviderNullableString(journal["issn"]),
		"eIssn":        providers.ProviderNullableString(journal["eIssn"]),
		"previousIssn": wosStringArray(journal["previousIssn"]),
		"links":        wosRecordArray(journal["links"]),
		"raw":          journal,
	}, nil
}

func webOfScienceTransform(action string, payload any, _ http.Header, _ map[string]any) (any, error) {
	record := wosRecord(payload)
	if record == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Web of Science returned an invalid payload.")
	}
	switch action {
	case "web_of_science.search_documents":
		documents := []any{}
		for _, item := range wosRecordArray(record["hits"]) {
			document, err := wosDocument(item)
			if err != nil {
				return nil, err
			}
			documents = append(documents, document)
		}
		return map[string]any{"metadata": wosMetadata(record["metadata"]), "documents": documents, "raw": record}, nil
	case "web_of_science.get_document":
		document, err := wosDocument(record)
		if err != nil {
			return nil, err
		}
		return map[string]any{"document": document}, nil
	case "web_of_science.search_journals":
		journals := []any{}
		for _, item := range wosRecordArray(record["hits"]) {
			journal, err := wosJournal(item)
			if err != nil {
				return nil, err
			}
			journals = append(journals, journal)
		}
		return map[string]any{"metadata": wosMetadata(record["metadata"]), "journals": journals, "raw": record}, nil
	default:
		journal, err := wosJournal(record)
		if err != nil {
			return nil, err
		}
		return map[string]any{"journal": journal}, nil
	}
}
