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

const googledriveAPIBaseURL = "https://www.googleapis.com/drive/v3"

type GoogledriveRoute struct {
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

var googledriveRequiredFields = map[string][]string{
	"googledrive.about.get":                 nil,
	"googledrive.accessproposals.list":      nil,
	"googledrive.approvals.list":            nil,
	"googledrive.apps.get":                  []string{"appId"},
	"googledrive.changes.getStartPageToken": nil,
	"googledrive.changes.list":              nil,
	"googledrive.comments.create":           []string{"content"},
	"googledrive.comments.delete":           nil,
	"googledrive.comments.get":              nil,
	"googledrive.comments.list":             nil,
	"googledrive.comments.update":           nil,
	"googledrive.drives.create":             []string{"name"},
	"googledrive.drives.delete":             nil,
	"googledrive.drives.get":                nil,
	"googledrive.drives.hide":               nil,
	"googledrive.drives.list":               nil,
	"googledrive.drives.unhide":             nil,
	"googledrive.drives.update":             nil,
	"googledrive.files.copy":                nil,
	"googledrive.files.create":              nil,
	"googledrive.files.delete":              nil,
	"googledrive.files.emptyTrash":          nil,
	"googledrive.files.export":              nil,
	"googledrive.files.generateIds":         nil,
	"googledrive.files.get":                 []string{"fileId"},
	"googledrive.files.list":                nil,
	"googledrive.files.listLabels":          nil,
	"googledrive.files.modifyLabels":        []string{"labelModifications"},
	"googledrive.files.update":              nil,
	"googledrive.permissions.create":        []string{"role", "type"},
	"googledrive.permissions.delete":        nil,
	"googledrive.permissions.get":           nil,
	"googledrive.permissions.list":          nil,
	"googledrive.permissions.update":        nil,
	"googledrive.replies.create":            nil,
	"googledrive.replies.delete":            nil,
	"googledrive.replies.get":               nil,
	"googledrive.replies.list":              nil,
	"googledrive.replies.update":            []string{"content"},
	"googledrive.revisions.delete":          nil,
	"googledrive.revisions.get":             nil,
	"googledrive.revisions.list":            nil,
	"googledrive.revisions.update":          nil,
}

var googledriveRoutes = map[string]GoogledriveRoute{
	"googledrive.about.get": {
		Method: "GET",
		Path:   "/about",
		Query:  []string{"fields"},
	},
	"googledrive.accessproposals.list": {
		Method: "GET",
		Path:   "/files/{fileId}/accessproposals",
		PathMap: map[string]string{
			"{fileId}": "fileId",
		},
		Query: []string{"includeSharedDrives", "pageSize", "pageToken"},
	},
	"googledrive.approvals.list": {
		Method: "GET",
		Path:   "/files/{fileId}/approvals",
		PathMap: map[string]string{
			"{fileId}": "fileId",
		},
		Query: []string{"includeSharedDrives", "pageSize", "pageToken"},
	},
	"googledrive.apps.get": {
		Method: "GET",
		Path:   "/apps/{appId}",
		PathMap: map[string]string{
			"{appId}": "appId",
		},
	},
	"googledrive.changes.getStartPageToken": {
		Method: "GET",
		Path:   "/changes/startPageToken",
		Query:  []string{"driveId", "supportsAllDrives", "includeItemsFromAllDrives"},
	},
	"googledrive.changes.list": {
		Method: "GET",
		Path:   "/changes",
		Query:  []string{"pageToken", "pageSize", "driveId", "spaces", "includeLabels", "includeRemoved", "restrictToMyDrive", "supportsAllDrives", "includeCorpusRemovals", "includeItemsFromAllDrives", "includePermissionsForView"},
	},
	"googledrive.comments.create": {
		Method: "POST",
		Path:   "/files/{fileId}/comments",
		PathMap: map[string]string{
			"{fileId}": "fileId",
		},
		Body: []string{"content", "anchor", "quoted_file_content_value", "quoted_file_content_mime_type"},
	},
	"googledrive.comments.delete": {
		Method: "DELETE",
		Path:   "/files/{fileId}/comments/{commentId}",
		PathMap: map[string]string{
			"{commentId}": "commentId",
			"{fileId}":    "fileId",
		},
	},
	"googledrive.comments.get": {
		Method: "GET",
		Path:   "/files/{fileId}/comments/{commentId}",
		PathMap: map[string]string{
			"{commentId}": "commentId",
			"{fileId}":    "fileId",
		},
		Query: []string{"includeDeleted"},
	},
	"googledrive.comments.list": {
		Method: "GET",
		Path:   "/files/{fileId}/comments",
		PathMap: map[string]string{
			"{fileId}": "fileId",
		},
		Query: []string{"fields", "pageSize", "pageToken", "includeDeleted", "startModifiedTime"},
	},
	"googledrive.comments.update": {
		Method: "PATCH",
		Path:   "/files/{fileId}/comments/{commentId}",
		PathMap: map[string]string{
			"{commentId}": "commentId",
			"{fileId}":    "fileId",
		},
		Body: []string{"fields", "content", "resolved"},
	},
	"googledrive.drives.create": {
		Method: "POST",
		Path:   "/drives",
		Body:   []string{"name", "requestId", "hidden", "themeId", "colorRgb", "backgroundImageFile"},
	},
	"googledrive.drives.delete": {
		Method: "DELETE",
		Path:   "/drives/{driveId}",
		PathMap: map[string]string{
			"{driveId}": "driveId",
		},
		Query: []string{"useDomainAdminAccess", "allowItemDeletion"},
	},
	"googledrive.drives.get": {
		Method: "GET",
		Path:   "/drives/{driveId}",
		PathMap: map[string]string{
			"{driveId}": "driveId",
		},
		Query: []string{"useDomainAdminAccess"},
	},
	"googledrive.drives.hide": {
		Method: "POST",
		Path:   "/drives/{driveId}/hide",
		PathMap: map[string]string{
			"{driveId}": "driveId",
		},
		Body: []string{"useDomainAdminAccess"},
	},
	"googledrive.drives.list": {
		Method: "GET",
		Path:   "/drives",
		Query:  []string{"q", "pageSize", "pageToken", "useDomainAdminAccess"},
	},
	"googledrive.drives.unhide": {
		Method: "POST",
		Path:   "/drives/{driveId}/unhide",
		PathMap: map[string]string{
			"{driveId}": "driveId",
		},
		Body: []string{"useDomainAdminAccess"},
	},
	"googledrive.drives.update": {
		Method: "PATCH",
		Path:   "/drives/{driveId}",
		PathMap: map[string]string{
			"{driveId}": "driveId",
		},
		Body: []string{"useDomainAdminAccess", "name", "hidden", "themeId", "colorRgb", "restrictions", "backgroundImageFile"},
	},
	"googledrive.files.copy": {
		Method: "POST",
		Path:   "/files/{fileId}/copy",
		PathMap: map[string]string{
			"{fileId}": "fileId",
		},
		Body: []string{"name", "parents", "description", "mimeType", "starred", "appProperties", "properties"},
	},
	"googledrive.files.create": {
		Method: "POST",
		Path:   "/files",
		Body:   []string{"name", "mimeType", "description", "parents", "starred", "appProperties", "properties", "contentBase64", "text"},
	},
	"googledrive.files.delete": {
		Method: "DELETE",
		Path:   "/files/{fileId}",
		PathMap: map[string]string{
			"{fileId}": "fileId",
		},
		Query: []string{"includeSharedDrives"},
	},
	"googledrive.files.emptyTrash": {
		Method: "DELETE",
		Path:   "/files/trash",
		Query:  []string{"driveId"},
	},
	"googledrive.files.export": {
		Method: "GET",
		Path:   "/files/{fileId}/export",
		PathMap: map[string]string{
			"{fileId}": "fileId",
		},
		Query: []string{"includeSharedDrives", "mimeType"},
	},
	"googledrive.files.generateIds": {
		Method: "GET",
		Path:   "/files/generateIds",
		Query:  []string{"count", "space", "type"},
	},
	"googledrive.files.get": {
		Method: "GET",
		Path:   "/files/{fileId}",
		PathMap: map[string]string{
			"{fileId}": "fileId",
		},
		Query: []string{"includeSharedDrives", "alt", "acknowledgeAbuse"},
	},
	"googledrive.files.list": {
		Method: "GET",
		Path:   "/files",
		Query:  []string{"corpora", "corpus", "driveId", "includeItemsFromAllDrives", "includeLabels", "includePermissionsForView", "orderBy", "pageSize", "pageToken", "q", "spaces", "supportsAllDrives", "teamDriveId"},
	},
	"googledrive.files.listLabels": {
		Method: "GET",
		Path:   "/files/{fileId}/listLabels",
		PathMap: map[string]string{
			"{fileId}": "fileId",
		},
		Query: []string{"pageToken", "maxResults"},
	},
	"googledrive.files.modifyLabels": {
		Method: "POST",
		Path:   "/files/{fileId}/modifyLabels",
		PathMap: map[string]string{
			"{fileId}": "fileId",
		},
		Body: []string{"kind", "labelModifications"},
	},
	"googledrive.files.update": {
		Method: "PATCH",
		Path:   "/files/{fileId}",
		PathMap: map[string]string{
			"{fileId}": "fileId",
		},
		Body: []string{"name", "mimeType", "description", "addParents", "removeParents", "starred", "trashed", "appProperties", "properties", "contentBase64", "text"},
	},
	"googledrive.permissions.create": {
		Method: "POST",
		Path:   "/files/{fileId}/permissions",
		PathMap: map[string]string{
			"{fileId}": "fileId",
		},
		Body: []string{"role", "type", "domain", "emailAddress", "email_message", "expiration_time", "transfer_ownership", "supportsAllDrives", "allow_file_discovery", "move_to_new_owners_root", "send_notification_email", "useDomainAdminAccess"},
	},
	"googledrive.permissions.delete": {
		Method: "DELETE",
		Path:   "/files/{fileId}/permissions/{permissionId}",
		PathMap: map[string]string{
			"{fileId}":       "fileId",
			"{permissionId}": "permissionId",
		},
		Query: []string{"supportsAllDrives", "useDomainAdminAccess"},
	},
	"googledrive.permissions.get": {
		Method: "GET",
		Path:   "/files/{fileId}/permissions/{permissionId}",
		PathMap: map[string]string{
			"{fileId}":       "fileId",
			"{permissionId}": "permissionId",
		},
		Query: []string{"fields", "supportsAllDrives", "useDomainAdminAccess"},
	},
	"googledrive.permissions.list": {
		Method: "GET",
		Path:   "/files/{fileId}/permissions",
		PathMap: map[string]string{
			"{fileId}": "fileId",
		},
		Query: []string{"fields", "pageSize", "pageToken", "supportsAllDrives", "useDomainAdminAccess", "includePermissionsForView"},
	},
	"googledrive.permissions.update": {
		Method: "PATCH",
		Path:   "/files/{fileId}/permissions/{permissionId}",
		PathMap: map[string]string{
			"{fileId}":       "fileId",
			"{permissionId}": "permissionId",
		},
		Body: []string{"permission", "removeExpiration", "transferOwnership", "supportsAllDrives", "useDomainAdminAccess", "enforceExpansiveAccess"},
	},
	"googledrive.replies.create": {
		Method: "POST",
		Path:   "/files/{fileId}/comments/{commentId}/replies",
		PathMap: map[string]string{
			"{commentId}": "commentId",
			"{fileId}":    "fileId",
		},
		Body: []string{"fields", "content", "action"},
	},
	"googledrive.replies.delete": {
		Method: "DELETE",
		Path:   "/files/{fileId}/comments/{commentId}/replies/{replyId}",
		PathMap: map[string]string{
			"{commentId}": "commentId",
			"{fileId}":    "fileId",
			"{replyId}":   "replyId",
		},
	},
	"googledrive.replies.get": {
		Method: "GET",
		Path:   "/files/{fileId}/comments/{commentId}/replies/{replyId}",
		PathMap: map[string]string{
			"{commentId}": "commentId",
			"{fileId}":    "fileId",
			"{replyId}":   "replyId",
		},
		Query: []string{"includeDeleted"},
	},
	"googledrive.replies.list": {
		Method: "GET",
		Path:   "/files/{fileId}/comments/{commentId}/replies",
		PathMap: map[string]string{
			"{commentId}": "commentId",
			"{fileId}":    "fileId",
		},
		Query: []string{"fields", "pageSize", "pageToken", "includeDeleted"},
	},
	"googledrive.replies.update": {
		Method: "PATCH",
		Path:   "/files/{fileId}/comments/{commentId}/replies/{replyId}",
		PathMap: map[string]string{
			"{commentId}": "commentId",
			"{fileId}":    "fileId",
			"{replyId}":   "replyId",
		},
		Body: []string{"fields", "content"},
	},
	"googledrive.revisions.delete": {
		Method: "DELETE",
		Path:   "/files/{fileId}/revisions/{revisionId}",
		PathMap: map[string]string{
			"{fileId}":     "fileId",
			"{revisionId}": "revisionId",
		},
	},
	"googledrive.revisions.get": {
		Method: "GET",
		Path:   "/files/{fileId}/revisions/{revisionId}",
		PathMap: map[string]string{
			"{fileId}":     "fileId",
			"{revisionId}": "revisionId",
		},
		Query: []string{"acknowledgeAbuse"},
	},
	"googledrive.revisions.list": {
		Method: "GET",
		Path:   "/files/{fileId}/revisions",
		PathMap: map[string]string{
			"{fileId}": "fileId",
		},
		Query: []string{"pageSize", "pageToken", "supportsAllDrives"},
	},
	"googledrive.revisions.update": {
		Method: "PATCH",
		Path:   "/files/{fileId}/revisions/{revisionId}",
		PathMap: map[string]string{
			"{fileId}":     "fileId",
			"{revisionId}": "revisionId",
		},
		Body: []string{"published", "publishAuto", "keepForever", "publishedOutsideDomain"},
	},
}

type GoogledriveExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGoogledriveExecutor() *GoogledriveExecutor {
	return &GoogledriveExecutor{client: http.DefaultClient, baseURL: googledriveAPIBaseURL}
}

func (e *GoogledriveExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := googledriveRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	credential, err := providers.ReadOAuth2Credential(req.Credentials, "Google Drive")
	if err != nil {
		return nil, err
	}
	secrets := credential.Secrets()
	tokenEndpoint := ""
	if credential.TokenURL != "" {
		tokenEndpoint = credential.TokenURL
	}
	token, err := providers.OAuth2AccessToken(ctx, e.client, "Google Drive", providers.OAuth2TokenExchange{
		URL: tokenEndpoint,
	}, credential)
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range googledriveRequiredFields[req.ActionID] {
		if err := googledriveRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := googledriveRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := googledrivePathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := googledrivePathValue(input, key)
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
	headers := map[string]string{"accept": "application/json", "authorization": "Bearer " + token}

	body, err := googledriveBuildBody(input, route)
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactAll(err, secrets...)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactAll(providers.ProviderUpstreamError(raw, status, "", "Google Drive"), secrets...)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactAll(contract.Errorf(contract.ErrProviderRequest, "Google Drive"+" returned invalid JSON."), secrets...)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactAll(providers.ProviderStatusError(http.StatusBadGateway, "Google Drive"+" returned invalid JSON."), secrets...)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func googledriveBuildBody(input map[string]any, route GoogledriveRoute) (any, error) {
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

func googledriveRequireField(input map[string]any, name string) error {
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

func googledrivePathValue(input map[string]any, name string) (string, error) {
	if err := googledriveRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}
