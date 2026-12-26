package security

// Generated from _reference/src/providers/doppler/runtime.*.ts: one descriptor
// per Doppler API action.
type dopplerOperation struct {
	name, method, path    string
	query, body, required []string
}

var dopplerOperations = []dopplerOperation{
	{"list_change_requests", "GET", "/v3/workplace/change_requests", []string{"page", "perPage", "status", "title"}, []string{}, []string{}},
	{"create_change_request", "POST", "/v3/workplace/change_requests", []string{}, []string{"title", "description", "assigned", "units"}, []string{"title"}},
	{"get_change_request", "GET", "/v3/workplace/change_requests/change_request/{changeRequestId}", []string{}, []string{}, []string{"changeRequestId"}},
	{"update_change_request", "POST", "/v3/workplace/change_requests/change_request/{changeRequestId}", []string{}, []string{"title", "description", "assigned", "units"}, []string{"changeRequestId"}},
	{"update_change_request_assignees", "PUT", "/v3/workplace/change_requests/change_request/{changeRequestId}/assignees", []string{}, []string{"assigned"}, []string{"changeRequestId"}},
	{"update_change_request_unit_status", "PUT", "/v3/workplace/change_requests/change_request/{changeRequestId}/units/unit/{unitId}/status", []string{}, []string{"status"}, []string{"changeRequestId", "unitId", "status"}},
	{"review_change_request_unit", "POST", "/v3/workplace/change_requests/change_request/{changeRequestId}/units/unit/{unitId}/review", []string{}, []string{}, []string{"changeRequestId", "unitId"}},
	{"list_integrations", "GET", "/v3/integrations", []string{}, []string{}, []string{}},
	{"get_integration", "GET", "/v3/integrations/integration", []string{"integration"}, []string{}, []string{"integration"}},
	{"get_sync", "GET", "/v3/configs/config/syncs/sync", []string{"project", "config", "sync"}, []string{}, []string{"project", "config", "sync"}},
	{"create_sync", "POST", "/v3/configs/config/syncs", []string{"project", "config"}, []string{"integration", "data", "importOption", "awaitInitialSync"}, []string{"project", "config", "integration", "data"}},
	{"delete_sync", "DELETE", "/v3/configs/config/syncs/sync", []string{"project", "config", "sync", "deleteFromTarget"}, []string{}, []string{"project", "config", "sync", "deleteFromTarget"}},
	{"list_config_logs", "GET", "/v3/configs/config/logs", []string{"project", "config", "page", "perPage"}, []string{}, []string{"project", "config"}},
	{"get_config_log", "GET", "/v3/configs/config/log", []string{"project", "config", "log"}, []string{}, []string{"project", "config", "log"}},
	{"list_projects", "GET", "/v3/projects", []string{"page", "perPage"}, []string{}, []string{}},
	{"get_project", "GET", "/v3/projects/{project}", []string{}, []string{}, []string{"project"}},
	{"create_project", "POST", "/v3/projects", []string{}, []string{"name", "description"}, []string{"name"}},
	{"update_project", "POST", "/v3/projects/project", []string{}, []string{"project", "name", "description"}, []string{"project", "name"}},
	{"delete_project", "DELETE", "/v3/projects/project", []string{}, []string{"project"}, []string{"project"}},
	{"list_environments", "GET", "/v3/environments", []string{"project"}, []string{}, []string{"project"}},
	{"get_environment", "GET", "/v3/environments/environment", []string{"project", "environment"}, []string{}, []string{"project", "environment"}},
	{"create_environment", "POST", "/v3/environments", []string{"project"}, []string{"name", "slug", "personalConfigs"}, []string{"project", "name", "slug"}},
	{"update_environment", "PUT", "/v3/environments/environment", []string{"project", "environment"}, []string{"name", "slug", "personalConfigs"}, []string{"project", "environment"}},
	{"delete_environment", "DELETE", "/v3/environments/environment", []string{"project", "environment"}, []string{}, []string{"project", "environment"}},
	{"list_configs", "GET", "/v3/configs", []string{"project", "environment", "page", "perPage"}, []string{}, []string{"project"}},
	{"get_config", "GET", "/v3/configs/{config}", []string{"project"}, []string{}, []string{"config", "project"}},
	{"create_config", "POST", "/v3/configs", []string{}, []string{"project", "environment", "name"}, []string{"project", "environment", "name"}},
	{"update_config", "POST", "/v3/configs/config", []string{}, []string{"project", "config", "name"}, []string{"project", "config", "name"}},
	{"delete_config", "DELETE", "/v3/configs/config", []string{"project", "config"}, []string{}, []string{"project", "config"}},
	{"clone_config", "POST", "/v3/configs/config/clone", []string{}, []string{"project", "config", "name"}, []string{"project", "config", "name"}},
	{"set_config_inheritable", "POST", "/v3/configs/config/inheritable", []string{}, []string{"project", "config", "inheritable"}, []string{"project", "config", "inheritable"}},
	{"list_secrets", "GET", "/v3/configs/config/secrets", []string{"project", "config", "includeManagedSecrets", "includeDynamicSecrets", "dynamicSecretsTtlSec"}, []string{}, []string{"project", "config"}},
	{"get_secret", "GET", "/v3/configs/config/secret", []string{"project", "config", "name"}, []string{}, []string{"project", "config", "name"}},
	{"list_secret_names", "GET", "/v3/configs/config/secrets/names", []string{"project", "config", "includeManagedSecrets", "includeDynamicSecrets"}, []string{}, []string{"project", "config"}},
	{"download_secrets", "GET", "/v3/configs/config/secrets/download", []string{"project", "config", "secrets", "nameTransformer", "includeDynamicSecrets", "dynamicSecretsTtlSec"}, []string{}, []string{}},
	{"update_secrets", "POST", "/v3/configs/config/secrets", []string{}, []string{"project", "config", "secrets"}, []string{"project", "config"}},
	{"delete_secret", "DELETE", "/v3/configs/config/secret", []string{"project", "config", "name"}, []string{}, []string{"project", "config", "name"}},
	{"update_secret_note", "POST", "/v3/projects/project/note", []string{"project"}, []string{"secret", "note"}, []string{"project", "secret", "note"}},
	{"issue_dynamic_secret_lease", "POST", "/v3/configs/config/dynamic_secrets/dynamic_secret/leases", []string{}, []string{"project", "config", "dynamicSecret", "ttlSec"}, []string{"project", "config", "dynamicSecret", "ttlSec"}},
	{"revoke_dynamic_secret_lease", "DELETE", "/v3/configs/config/dynamic_secrets/dynamic_secret/leases/lease", []string{}, []string{"project", "config", "dynamicSecret", "slug"}, []string{"project", "config", "dynamicSecret", "slug"}},
	{"list_service_tokens", "GET", "/v3/configs/config/tokens", []string{"project", "config"}, []string{}, []string{"project", "config"}},
	{"create_service_token", "POST", "/v3/configs/config/tokens", []string{}, []string{"project", "config", "name", "access", "expireAt"}, []string{"project", "config", "name"}},
	{"delete_service_token", "DELETE", "/v3/configs/config/tokens/token", []string{}, []string{"project", "config", "slug", "token"}, []string{"project", "config"}},
	{"get_auth_me", "GET", "/v3/me", []string{}, []string{}, []string{}},
}
