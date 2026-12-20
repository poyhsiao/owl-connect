package migrations

import "go.laravel.com/db"

var All = []db.Migration{
	{Name: "0001_01_01_000000_create_users_table", Run: createUsersTable},
	{Name: "0001_01_01_000001_create_cache_table", Run: createCacheTable},
	{Name: "0001_01_01_000002_create_jobs_table", Run: createJobsTable},
	{Name: "0001_01_01_000003_create_workspaces_table", Run: createWorkspacesTable},
	{Name: "0001_01_01_000004_add_status_to_users", Run: addStatusToUsers},
	{Name: "0001_01_01_000005_create_permissions_table", Run: createPermissionsTable},
	{Name: "0001_01_01_000006_create_roles_table", Run: createRolesTable},
	{Name: "0001_01_01_000007_create_workspace_members_table", Run: createWorkspaceMembersTable},
	{Name: "0001_01_01_000008_create_role_permission_table", Run: createRolePermissionTable},
	{Name: "0001_01_01_000009_create_oauth_apps_table", Run: createOauthAppsTable},
	{Name: "0001_01_01_000010_create_connections_table", Run: createConnectionsTable},
	{Name: "0001_01_01_000011_create_runtime_tokens_table", Run: createRuntimeTokensTable},
	{Name: "0001_01_01_000012_create_runs_table", Run: createRunsTable},
	{Name: "0001_01_01_000013_create_runtime_policies_table", Run: createRuntimePoliciesTable},
	{Name: "0001_01_01_000014_create_triggers_table", Run: createTriggersTable},
	{Name: "0001_01_01_000015_create_idempotency_records_table", Run: createIdempotencyRecordsTable},
	{Name: "0001_01_01_000016_create_files_table", Run: createFilesTable},
	{Name: "0001_01_01_000017_add_super_admin_to_users", Run: addSuperAdminToUsers},
	{Name: "0001_01_01_000018_create_marketplace_config_table", Run: createMarketplaceConfigTable},
	{Name: "0001_01_01_000019_create_provider_preferences_table", Run: createProviderPreferencesTable},
	{Name: "0001_01_01_000020_add_revision_to_connections", Run: addRevisionToConnections},
	{Name: "0001_01_01_000021_create_connection_requests_table", Run: createConnectionRequestsTable},
	{Name: "0001_01_01_000022_create_connection_retirements_table", Run: createConnectionRetirementsTable},
	{Name: "0001_01_01_000023_create_run_connection_references_table", Run: createRunConnectionReferencesTable},
	{Name: "0001_01_01_000024_add_provider_account_id_to_connections", Run: addProviderAccountIDToConnections},
	{Name: "0001_01_01_000025_add_subscription_ownership_to_triggers", Run: addSubscriptionOwnershipToTriggers},
	{Name: "2026_12_18_085006_add_run_audit_columns_to_runs", Run: addRunAuditColumnsToRuns},
	{Name: "2026_12_20_000000_add_transit_expiry_to_files", Run: addTransitExpiryToFiles},
}
