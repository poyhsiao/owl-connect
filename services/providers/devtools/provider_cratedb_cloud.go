package devtools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const cratedbCloudAPIBaseURL = "https://console.cratedb.cloud"

type cratedbCloudExecutor struct {
	client  *http.Client
	baseURL string
}

func NewCratedbCloudExecutor() *cratedbCloudExecutor {
	return &cratedbCloudExecutor{client: http.DefaultClient, baseURL: cratedbCloudAPIBaseURL}
}

func (e *cratedbCloudExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "cratedb_cloud.get_current_user", "cratedb_cloud.list_organizations", "cratedb_cloud.get_organization",
		"cratedb_cloud.list_projects", "cratedb_cloud.get_project", "cratedb_cloud.list_clusters",
		"cratedb_cloud.get_cluster", "cratedb_cloud.list_regions", "cratedb_cloud.list_products":
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, key, err := cratedbCloudCredentials(req.Credentials)
	if err != nil {
		return nil, err
	}
	encoded := base64.StdEncoding.EncodeToString([]byte(key + ":" + secret))
	redact := func(err error) error {
		err = providers.ProviderRedactError(err, secret)
		err = providers.ProviderRedactError(err, key)
		return providers.ProviderRedactError(err, encoded)
	}
	redactMsg := func(message string) string {
		return providers.ProviderRedactKey(providers.ProviderRedactKey(providers.ProviderRedactKey(message, secret), key), encoded)
	}

	path := ""
	query := url.Values{}
	orgID := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "organizationId"))
	switch req.ActionID {
	case "cratedb_cloud.get_current_user":
		path = "/api/v2/users/me/"
	case "cratedb_cloud.list_organizations":
		path = "/api/v2/organizations/"
	case "cratedb_cloud.get_organization":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path = "/api/v2/organizations/" + providers.JSEncode(id) + "/"
	case "cratedb_cloud.list_projects":
		if orgID != "" {
			path = "/api/v2/organizations/" + providers.JSEncode(orgID) + "/projects/"
		} else {
			path = "/api/v2/projects/"
		}
	case "cratedb_cloud.get_project":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path = "/api/v2/projects/" + providers.JSEncode(id) + "/"
	case "cratedb_cloud.list_clusters":
		if orgID != "" {
			path = "/api/v2/organizations/" + providers.JSEncode(orgID) + "/clusters/"
		} else {
			path = "/api/v2/clusters/"
		}
		if projectID := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "projectId")); projectID != "" {
			query.Set("project_id", projectID)
		}
	case "cratedb_cloud.get_cluster":
		id, err := providers.ProviderInputString(req.Input, "id")
		if err != nil {
			return nil, err
		}
		path = "/api/v2/clusters/" + providers.JSEncode(id) + "/"
	case "cratedb_cloud.list_regions":
		if orgID != "" {
			path = "/api/v2/organizations/" + providers.JSEncode(orgID) + "/regions/"
		} else {
			path = "/api/v2/regions/"
		}
	case "cratedb_cloud.list_products":
		path = "/api/v2/products/"
		if kind := strings.TrimSpace(providers.ProviderOptionalString(req.Input, "kind")); kind != "" {
			query.Set("kind", kind)
		}
	}

	target := strings.TrimRight(e.baseURL, "/") + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     target,
		Headers: map[string]string{"Authorization": "Basic " + encoded},
	})
	if err != nil {
		return nil, redact(err)
	}
	payload, message := cratedbCloudDecode(raw, status)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, redactMsg(message))
	}

	normalizer := map[string]func(any) (map[string]any, error){
		"cratedb_cloud.get_current_user": cratedbCloudNormalizeUser,
		"cratedb_cloud.get_organization": cratedbCloudNormalizeOrganization,
		"cratedb_cloud.get_project":      cratedbCloudNormalizeProject,
		"cratedb_cloud.get_cluster":      cratedbCloudNormalizeCluster,
	}[req.ActionID]
	if normalizer != nil {
		record, err := normalizer(payload)
		if err != nil {
			return nil, err
		}
		key := map[string]string{
			"cratedb_cloud.get_current_user": "user",
			"cratedb_cloud.get_organization": "organization",
			"cratedb_cloud.get_project":      "project",
			"cratedb_cloud.get_cluster":      "cluster",
		}[req.ActionID]
		return map[string]any{key: record}, nil
	}

	items, ok := payload.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "CrateDB Cloud response must be an array.")
	}
	listNormalizer := map[string]func(any) (map[string]any, error){
		"cratedb_cloud.list_organizations": cratedbCloudNormalizeOrganization,
		"cratedb_cloud.list_projects":      cratedbCloudNormalizeProject,
		"cratedb_cloud.list_clusters":      cratedbCloudNormalizeCluster,
		"cratedb_cloud.list_regions":       cratedbCloudNormalizeRegion,
		"cratedb_cloud.list_products":      cratedbCloudNormalizeProduct,
	}[req.ActionID]
	out := make([]any, 0, len(items))
	for _, item := range items {
		record, err := listNormalizer(item)
		if err != nil {
			return nil, err
		}
		if req.ActionID == "cratedb_cloud.list_products" && record["deprecated"] == true {
			continue
		}
		out = append(out, record)
	}
	field := map[string]string{
		"cratedb_cloud.list_organizations": "organizations",
		"cratedb_cloud.list_projects":      "projects",
		"cratedb_cloud.list_clusters":      "clusters",
		"cratedb_cloud.list_regions":       "regions",
		"cratedb_cloud.list_products":      "products",
	}[req.ActionID]
	return map[string]any{field: out}, nil
}

func cratedbCloudCredentials(credentials string) (string, string, error) {
	secret, err := providers.ParseAPIKeyCredential(credentials, "CrateDB Cloud")
	if err != nil {
		return "", "", err
	}
	var extra struct {
		Key string `json:"key"`
	}
	if err := json.Unmarshal([]byte(credentials), &extra); err != nil {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The CrateDB Cloud Connection credential must be JSON with apiKey and key.")
	}
	key := strings.TrimSpace(extra.Key)
	if key == "" {
		return "", "", contract.Errorf(contract.ErrCredentialInvalid, "The CrateDB Cloud Connection credential needs a key.")
	}
	return secret, key, nil
}

func cratedbCloudRecord(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "CrateDB Cloud %s must be an object.", label)
	}
	return record, nil
}

func cratedbCloudRequiredString(record map[string]any, key, label string) (string, error) {
	value, ok := record[key].(string)
	if !ok || strings.TrimSpace(value) == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "CrateDB Cloud %s is missing %s.", label, key)
	}
	return strings.TrimSpace(value), nil
}

func cratedbCloudNormalizeUser(value any) (map[string]any, error) {
	record, err := cratedbCloudRecord(value, "user")
	if err != nil {
		return nil, err
	}
	uid := cratedbCloudTrimmed(record["uid"])
	if uid == "" {
		uid = cratedbCloudTrimmed(record["id"])
	}
	return map[string]any{
		"uid": uid, "email": cratedbCloudTrimmed(record["email"]), "username": cratedbCloudTrimmed(record["username"]),
		"name": cratedbCloudTrimmed(record["name"]), "organizationId": cratedbCloudTrimmed(record["organization_id"]),
		"status": cratedbCloudTrimmed(record["status"]), "isSuperuser": record["is_superuser"],
		"idp": cratedbCloudTrimmed(record["idp"]), "raw": record,
	}, nil
}

func cratedbCloudNormalizeOrganization(value any) (map[string]any, error) {
	record, err := cratedbCloudRecord(value, "organization")
	if err != nil {
		return nil, err
	}
	id, err := cratedbCloudRequiredString(record, "id", "organization")
	if err != nil {
		return nil, err
	}
	return map[string]any{"id": id, "name": cratedbCloudTrimmed(record["name"]), "planType": cratedbCloudTrimmed(record["plan_type"]), "raw": record}, nil
}

func cratedbCloudNormalizeProject(value any) (map[string]any, error) {
	record, err := cratedbCloudRecord(value, "project")
	if err != nil {
		return nil, err
	}
	id, err := cratedbCloudRequiredString(record, "id", "project")
	if err != nil {
		return nil, err
	}
	backup, exists := record["backup_location"]
	if !exists {
		backup = nil
	}
	return map[string]any{
		"id": id, "name": cratedbCloudTrimmed(record["name"]), "region": cratedbCloudTrimmed(record["region"]),
		"organizationId": cratedbCloudTrimmed(record["organization_id"]), "backupLocation": backup, "raw": record,
	}, nil
}

func cratedbCloudNormalizeCluster(value any) (map[string]any, error) {
	record, err := cratedbCloudRecord(value, "cluster")
	if err != nil {
		return nil, err
	}
	id, err := cratedbCloudRequiredString(record, "id", "cluster")
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"id": id, "name": cratedbCloudTrimmed(record["name"]), "numNodes": record["num_nodes"],
		"crateVersion": cratedbCloudTrimmed(record["crate_version"]), "projectId": cratedbCloudTrimmed(record["project_id"]),
		"username": cratedbCloudTrimmed(record["username"]), "suspended": record["suspended"],
		"fqdn": cratedbCloudTrimmed(record["fqdn"]), "url": cratedbCloudTrimmed(record["url"]),
		"channel": cratedbCloudTrimmed(record["channel"]), "raw": record,
	}, nil
}

func cratedbCloudNormalizeRegion(value any) (map[string]any, error) {
	record, err := cratedbCloudRecord(value, "region")
	if err != nil {
		return nil, err
	}
	name, err := cratedbCloudRequiredString(record, "name", "region")
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"name": name, "description": cratedbCloudTrimmed(record["description"]),
		"organizationId": cratedbCloudTrimmed(record["organization_id"]), "isEdgeRegion": record["is_edge_region"],
		"status": cratedbCloudTrimmed(record["status"]), "raw": record,
	}, nil
}

func cratedbCloudNormalizeProduct(value any) (map[string]any, error) {
	record, err := cratedbCloudRecord(value, "product")
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"id": record["id"], "name": cratedbCloudTrimmed(record["name"]),
		"specs": record["specs"], "deprecated": record["deprecated"], "raw": record,
	}, nil
}

func cratedbCloudTrimmed(value any) any {
	text, ok := value.(string)
	if !ok {
		return nil
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	return text
}

func cratedbCloudDecode(raw []byte, status int) (any, string) {
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		if status < 200 || status >= 300 {
			return nil, strings.TrimSpace(string(raw))
		}
		return nil, "CrateDB Cloud returned invalid JSON."
	}
	if record, ok := value.(map[string]any); ok {
		for _, key := range []string{"message", "error", "detail"} {
			if text, ok := record[key].(string); ok && strings.TrimSpace(text) != "" {
				return value, strings.TrimSpace(text)
			}
		}
		return value, ""
	}
	if text, ok := value.(string); ok {
		return value, strings.TrimSpace(text)
	}
	return value, ""
}
