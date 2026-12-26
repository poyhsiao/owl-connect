package devtools

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode"

	"app/services/contract"
	"app/services/providers"
)

const (
	postmanAPIBaseURL    = "https://api.getpostman.com"
	postmanDefaultAccept = "application/json"
	postmanV10Accept     = "application/vnd.api.v10+json"
)

type postmanExecutor struct {
	client  *http.Client
	baseURL string
}

func NewPostmanExecutor() *postmanExecutor {
	return &postmanExecutor{client: http.DefaultClient, baseURL: postmanAPIBaseURL}
}

type postmanSpec struct {
	method       string
	path         string
	pathParams   map[string]string
	queryParams  map[string]string
	headers      map[string]string
	v10          bool
	noContent    bool
	bodyModeNone bool
}

var postmanSpecs = map[string]postmanSpec{
	"postman.get_authenticated_user":                  {method: "GET", path: "/me", pathParams: nil, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.get_accounts":                            {method: "GET", path: "/accounts", pathParams: nil, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.list_account_invoices":                   {method: "GET", path: "/accounts/{accountId}/invoices", pathParams: map[string]string{"accountId": "account_id"}, queryParams: map[string]string{"status": "status"}, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.get_all_team_users":                      {method: "GET", path: "/users", pathParams: nil, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.get_a_team_user":                         {method: "GET", path: "/users/{userId}", pathParams: map[string]string{"userId": "user_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.get_all_groups":                          {method: "GET", path: "/groups", pathParams: nil, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.get_resource_types":                      {method: "GET", path: "/scim/v2/ResourceTypes", pathParams: nil, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.get_service_provider_configuration":      {method: "GET", path: "/scim/v2/ServiceProviderConfig", pathParams: nil, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.create_a_workspace":                      {method: "POST", path: "/workspaces", pathParams: nil, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.get_all_workspaces":                      {method: "GET", path: "/workspaces", pathParams: nil, queryParams: map[string]string{"type": "type"}, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.get_a_workspace":                         {method: "GET", path: "/workspaces/{workspaceId}", pathParams: map[string]string{"workspaceId": "workspace_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.update_a_workspace":                      {method: "PUT", path: "/workspaces/{workspaceId}", pathParams: map[string]string{"workspaceId": "workspace_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.delete_a_workspace":                      {method: "DELETE", path: "/workspaces/{workspaceId}", pathParams: map[string]string{"workspaceId": "workspace_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.get_global_variables":                    {method: "GET", path: "/workspaces/{workspaceId}/globals", pathParams: map[string]string{"workspaceId": "workspace_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.update_global_variables":                 {method: "PUT", path: "/workspaces/{workspaceId}/globals", pathParams: map[string]string{"workspaceId": "workspace_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.get_a_workspaces_activity_feed":          {method: "GET", path: "/workspaces/{workspaceId}/activities", pathParams: map[string]string{"workspaceId": "workspace_id"}, queryParams: map[string]string{"limit": "limit", "cursor": "cursor"}, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.get_a_workspaces_roles":                  {method: "GET", path: "/workspaces/{workspaceId}/roles", pathParams: map[string]string{"workspaceId": "workspace_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.create_a_collection":                     {method: "POST", path: "/collections", pathParams: nil, queryParams: map[string]string{"workspace": "workspace"}, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.get_all_collections2":                    {method: "GET", path: "/collections", pathParams: nil, queryParams: map[string]string{"workspace": "workspace"}, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.delete_a_collection":                     {method: "DELETE", path: "/collections/{collectionId}", pathParams: map[string]string{"collectionId": "collection_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.duplicate_a_collection":                  {method: "POST", path: "/collections/{collectionId}/duplicates", pathParams: map[string]string{"collectionId": "collection_id"}, queryParams: map[string]string{"workspace": "workspace"}, headers: map[string]string{"prefer": "respond-async"}, v10: false, noContent: false, bodyModeNone: false},
	"postman.get_duplication_task_status":             {method: "GET", path: "/collections/duplicates/{taskId}", pathParams: map[string]string{"taskId": "task_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.replace_collections_data_asynchronously": {method: "PUT", path: "/collections/{collectionId}", pathParams: map[string]string{"collectionId": "collection_id"}, queryParams: nil, headers: map[string]string{"prefer": "respond-async"}, v10: false, noContent: false, bodyModeNone: false},
	"postman.get_async_collection_update_status":      {method: "GET", path: "/collections/tasks/{taskId}", pathParams: map[string]string{"taskId": "task_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.update_part_of_a_collection":             {method: "PATCH", path: "/collections/{collectionId}", pathParams: map[string]string{"collectionId": "collection_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.get_all_forked_collections":              {method: "GET", path: "/collections/forks", pathParams: nil, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.get_a_collections_forks":                 {method: "GET", path: "/collections/{collectionId}/forks", pathParams: map[string]string{"collectionId": "collection_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.fork_collection":                         {method: "POST", path: "/collections/fork/{collectionId}", pathParams: map[string]string{"collectionId": "collection_id"}, queryParams: map[string]string{"workspace": "workspace"}, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.merge_a_fork":                            {method: "POST", path: "/collections/merge/{destination}", pathParams: map[string]string{"destination": "destination"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.get_source_collections_status":           {method: "GET", path: "/collections/{collectionId}/fork", pathParams: map[string]string{"collectionId": "collection_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.pull_source_changes2":                    {method: "POST", path: "/collections/{collectionId}/pull-changes", pathParams: map[string]string{"collectionId": "collection_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.get_collection_access_keys":              {method: "GET", path: "/collections/access-keys", pathParams: nil, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.get_a_collections_pull_requests":         {method: "GET", path: "/collections/{collectionUid}/pull-requests", pathParams: map[string]string{"collectionUid": "collection_uid"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.create_a_pull_request":                   {method: "POST", path: "/collections/{collectionUid}/pull-requests", pathParams: map[string]string{"collectionUid": "collection_uid"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.update_a_pull_request":                   {method: "PUT", path: "/pull-requests/{pullRequestId}", pathParams: map[string]string{"pullRequestId": "pull_request_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.review_a_pull_request":                   {method: "PUT", path: "/pull-requests/{pullRequestId}/review", pathParams: map[string]string{"pullRequestId": "pull_request_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.get_a_collections_roles":                 {method: "GET", path: "/collections/{collectionId}/roles", pathParams: map[string]string{"collectionId": "collection_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.create_a_folder":                         {method: "POST", path: "/collections/{collectionId}/folders", pathParams: map[string]string{"collectionId": "collection_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.get_a_folder":                            {method: "GET", path: "/collections/{collectionId}/folders/{folderId}", pathParams: map[string]string{"collectionId": "collection_id", "folderId": "folder_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.update_a_folder":                         {method: "PUT", path: "/collections/{collectionId}/folders/{folderId}", pathParams: map[string]string{"collectionId": "collection_id", "folderId": "folder_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.delete_a_folder":                         {method: "DELETE", path: "/collections/{collectionId}/folders/{folderId}", pathParams: map[string]string{"collectionId": "collection_id", "folderId": "folder_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.transfer_folders":                        {method: "POST", path: "/collection-folders-transfers", pathParams: nil, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.create_a_request":                        {method: "POST", path: "/collections/{collectionId}/requests", pathParams: map[string]string{"collectionId": "collection_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.get_a_request":                           {method: "GET", path: "/collections/{collectionId}/requests/{requestId}", pathParams: map[string]string{"collectionId": "collection_id", "requestId": "request_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.update_a_request":                        {method: "PUT", path: "/collections/{collectionId}/requests/{requestId}", pathParams: map[string]string{"collectionId": "collection_id", "requestId": "request_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.create_a_response":                       {method: "POST", path: "/collections/{collectionId}/responses", pathParams: map[string]string{"collectionId": "collection_id"}, queryParams: map[string]string{"request": "parent_request_id"}, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.get_a_response":                          {method: "GET", path: "/collections/{collectionId}/responses/{responseId}", pathParams: map[string]string{"collectionId": "collection_id", "responseId": "response_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.update_a_response":                       {method: "PUT", path: "/collections/{collectionId}/responses/{responseId}", pathParams: map[string]string{"collectionId": "collection_id", "responseId": "response_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.delete_a_response":                       {method: "DELETE", path: "/collections/{collectionId}/responses/{responseId}", pathParams: map[string]string{"collectionId": "collection_id", "responseId": "response_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.create_a_folder_comment":                 {method: "POST", path: "/collections/{collectionUid}/folders/{folderUid}/comments", pathParams: map[string]string{"collectionUid": "collection_uid", "folderUid": "folder_uid"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.get_a_folders_comments":                  {method: "GET", path: "/collections/{collectionUid}/folders/{folderUid}/comments", pathParams: map[string]string{"collectionUid": "collection_uid", "folderUid": "folder_uid"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.update_a_folders_comment":                {method: "PUT", path: "/collections/{collectionUid}/folders/{folderUid}/comments/{commentId}", pathParams: map[string]string{"collectionUid": "collection_uid", "folderUid": "folder_uid", "commentId": "comment_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.delete_a_folders_comment":                {method: "DELETE", path: "/collections/{collectionUid}/folders/{folderUid}/comments/{commentId}", pathParams: map[string]string{"collectionUid": "collection_uid", "folderUid": "folder_uid", "commentId": "comment_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.create_a_request_comment":                {method: "POST", path: "/collections/{collectionUid}/requests/{requestUid}/comments", pathParams: map[string]string{"collectionUid": "collection_uid", "requestUid": "request_uid"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.get_a_requests_comments":                 {method: "GET", path: "/collections/{collectionUid}/requests/{requestUid}/comments", pathParams: map[string]string{"collectionUid": "collection_uid", "requestUid": "request_uid"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.update_a_requests_comment":               {method: "PUT", path: "/collections/{collectionUid}/requests/{requestUid}/comments/{commentId}", pathParams: map[string]string{"collectionUid": "collection_uid", "requestUid": "request_uid", "commentId": "comment_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.delete_a_requests_comment":               {method: "DELETE", path: "/collections/{collectionUid}/requests/{requestUid}/comments/{commentId}", pathParams: map[string]string{"collectionUid": "collection_uid", "requestUid": "request_uid", "commentId": "comment_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.create_a_response_comment":               {method: "POST", path: "/collections/{collectionUid}/responses/{responseUid}/comments", pathParams: map[string]string{"collectionUid": "collection_uid", "responseUid": "response_uid"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.get_a_responses_comments":                {method: "GET", path: "/collections/{collectionUid}/responses/{responseUid}/comments", pathParams: map[string]string{"collectionUid": "collection_uid", "responseUid": "response_uid"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.update_a_responses_comment":              {method: "PUT", path: "/collections/{collectionUid}/responses/{responseUid}/comments/{commentId}", pathParams: map[string]string{"collectionUid": "collection_uid", "responseUid": "response_uid", "commentId": "comment_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.delete_a_responses_comment":              {method: "DELETE", path: "/collections/{collectionUid}/responses/{responseUid}/comments/{commentId}", pathParams: map[string]string{"collectionUid": "collection_uid", "responseUid": "response_uid", "commentId": "comment_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.resolve_a_comment_thread":                {method: "PUT", path: "/comments/{threadId}/resolve", pathParams: map[string]string{"threadId": "thread_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.create_an_environment":                   {method: "POST", path: "/environments", pathParams: nil, queryParams: map[string]string{"workspace": "workspace_id"}, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.get_all_environments":                    {method: "GET", path: "/environments", pathParams: nil, queryParams: map[string]string{"workspace": "workspace"}, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.get_an_environment":                      {method: "GET", path: "/environments/{environmentId}", pathParams: map[string]string{"environmentId": "environment_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.update_an_environment":                   {method: "PATCH", path: "/environments/{environmentId}", pathParams: map[string]string{"environmentId": "environment_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.replace_an_environments_data":            {method: "PUT", path: "/environments/{environmentId}", pathParams: map[string]string{"environmentId": "environment_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.delete_an_environment":                   {method: "DELETE", path: "/environments/{environmentId}", pathParams: map[string]string{"environmentId": "environment_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.create_a_fork2":                          {method: "POST", path: "/environments/{environmentUid}/forks", pathParams: map[string]string{"environmentUid": "environment_uid"}, queryParams: map[string]string{"workspace": "workspace"}, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.get_an_environments_forks":               {method: "GET", path: "/environments/{environmentUid}/forks", pathParams: map[string]string{"environmentUid": "environment_uid"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.merge_a_fork2":                           {method: "POST", path: "/environments/{environmentUid}/merge", pathParams: map[string]string{"environmentUid": "environment_uid"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.create_an_api":                           {method: "POST", path: "/apis", pathParams: nil, queryParams: map[string]string{"workspaceId": "workspace_id"}, headers: nil, v10: true, noContent: false, bodyModeNone: false},
	"postman.get_all_apis":                            {method: "GET", path: "/apis", pathParams: nil, queryParams: map[string]string{"workspaceId": "workspace"}, headers: nil, v10: true, noContent: false, bodyModeNone: true},
	"postman.get_an_api":                              {method: "GET", path: "/apis/{apiId}", pathParams: map[string]string{"apiId": "api_id"}, queryParams: nil, headers: nil, v10: true, noContent: false, bodyModeNone: true},
	"postman.update_an_api":                           {method: "PUT", path: "/apis/{apiId}", pathParams: map[string]string{"apiId": "api_id"}, queryParams: nil, headers: nil, v10: true, noContent: false, bodyModeNone: false},
	"postman.delete_an_api":                           {method: "DELETE", path: "/apis/{apiId}", pathParams: map[string]string{"apiId": "api_id"}, queryParams: nil, headers: nil, v10: true, noContent: true, bodyModeNone: true},
	"postman.get_all_versions":                        {method: "GET", path: "/apis/{apiId}/versions", pathParams: map[string]string{"apiId": "api_id"}, queryParams: nil, headers: nil, v10: true, noContent: false, bodyModeNone: true},
	"postman.get_an_api_version":                      {method: "GET", path: "/apis/{apiId}/versions/{apiVersionId}", pathParams: map[string]string{"apiId": "api_id", "apiVersionId": "api_version_id"}, queryParams: nil, headers: nil, v10: true, noContent: false, bodyModeNone: true},
	"postman.get_all_api_releases":                    {method: "GET", path: "/apis/{apiId}/versions/{apiVersionId}/releases", pathParams: map[string]string{"apiId": "api_id", "apiVersionId": "api_version_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.get_an_apis_comments":                    {method: "GET", path: "/apis/{apiId}/comments", pathParams: map[string]string{"apiId": "api_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.update_an_apis_comment":                  {method: "PUT", path: "/apis/{apiId}/comments/{commentId}", pathParams: map[string]string{"apiId": "api_id", "commentId": "comment_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.delete_an_apis_comment":                  {method: "DELETE", path: "/apis/{apiId}/comments/{commentId}", pathParams: map[string]string{"apiId": "api_id", "commentId": "comment_id"}, queryParams: nil, headers: nil, v10: false, noContent: true, bodyModeNone: true},
	"postman.create_a_collection_comment":             {method: "POST", path: "/apis/{apiId}/collections/{collectionId}/comments", pathParams: map[string]string{"apiId": "api_id", "collectionId": "collection_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.get_a_collections_comments":              {method: "GET", path: "/apis/{apiId}/collections/{collectionId}/comments", pathParams: map[string]string{"apiId": "api_id", "collectionId": "collection_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.delete_a_collections_comment":            {method: "DELETE", path: "/apis/{apiId}/collections/{collectionId}/comments/{commentId}", pathParams: map[string]string{"apiId": "api_id", "collectionId": "collection_id", "commentId": "comment_id"}, queryParams: nil, headers: nil, v10: false, noContent: true, bodyModeNone: true},
	"postman.create_relations":                        {method: "POST", path: "/apis/{apiId}/versions/{apiVersionId}/relations", pathParams: map[string]string{"apiId": "api_id", "apiVersionId": "api_version_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.get_all_linked_relations":                {method: "GET", path: "/apis/{apiId}/versions/{apiVersionId}/relations", pathParams: map[string]string{"apiId": "api_id", "apiVersionId": "api_version_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.get_all_test_relations":                  {method: "GET", path: "/apis/{apiId}/versions/{apiVersionId}/relations/test", pathParams: map[string]string{"apiId": "api_id", "apiVersionId": "api_version_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.get_contract_test_relations":             {method: "GET", path: "/apis/{apiId}/versions/{apiVersionId}/relations/contracttest", pathParams: map[string]string{"apiId": "api_id", "apiVersionId": "api_version_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.get_documentation_relations":             {method: "GET", path: "/apis/{apiId}/versions/{apiVersionId}/relations/documentation", pathParams: map[string]string{"apiId": "api_id", "apiVersionId": "api_version_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.get_environment_relations":               {method: "GET", path: "/apis/{apiId}/versions/{apiVersionId}/relations/environment", pathParams: map[string]string{"apiId": "api_id", "apiVersionId": "api_version_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.get_integration_test_relations":          {method: "GET", path: "/apis/{apiId}/versions/{apiVersionId}/relations/integrationtest", pathParams: map[string]string{"apiId": "api_id", "apiVersionId": "api_version_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.get_test_suite_relations":                {method: "GET", path: "/apis/{apiId}/versions/{apiVersionId}/relations/testsuite", pathParams: map[string]string{"apiId": "api_id", "apiVersionId": "api_version_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.get_unclassified_relations":              {method: "GET", path: "/apis/{apiId}/versions/{apiVersionId}/relations/unclassified", pathParams: map[string]string{"apiId": "api_id", "apiVersionId": "api_version_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.create_a_schema":                         {method: "POST", path: "/apis/{apiId}/schemas", pathParams: map[string]string{"apiId": "api_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.get_a_schema":                            {method: "GET", path: "/apis/{apiId}/schemas/{schemaId}", pathParams: map[string]string{"apiId": "api_id", "schemaId": "schema_id"}, queryParams: map[string]string{"versionId": "version_id"}, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.get_schema_files":                        {method: "GET", path: "/apis/{apiId}/schemas/{schemaId}/files", pathParams: map[string]string{"apiId": "api_id", "schemaId": "schema_id"}, queryParams: map[string]string{"versionId": "version_id"}, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.get_schema_file_contents":                {method: "GET", path: "/apis/{apiId}/schemas/{schemaId}/files/{filePath}", pathParams: map[string]string{"apiId": "api_id", "schemaId": "schema_id", "filePath": "file_path"}, queryParams: map[string]string{"versionId": "version_id"}, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.create_or_update_a_schema_file":          {method: "PUT", path: "/apis/{apiId}/schemas/{schemaId}/files/{filePath}", pathParams: map[string]string{"apiId": "api_id", "schemaId": "schema_id", "filePath": "file_path"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.delete_a_schema_file":                    {method: "DELETE", path: "/apis/{apiId}/schemas/{schemaId}/files/{filePath}", pathParams: map[string]string{"apiId": "api_id", "schemaId": "schema_id", "filePath": "file_path"}, queryParams: nil, headers: nil, v10: false, noContent: true, bodyModeNone: true},
	"postman.create_a_collection_from_a_schema":       {method: "POST", path: "/apis/{apiId}/versions/{apiVersionId}/schemas/{schemaId}/collections", pathParams: map[string]string{"apiId": "api_id", "apiVersionId": "api_version_id", "schemaId": "schema_id"}, queryParams: map[string]string{"workspaceId": "workspace"}, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.sync_collection_with_schema":             {method: "POST", path: "/apis/{apiId}/collections/{collectionUid}/sync", pathParams: map[string]string{"apiId": "api_id", "collectionUid": "collection_uid"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.create_a_spec":                           {method: "POST", path: "/specs", pathParams: nil, queryParams: map[string]string{"workspaceId": "workspace_id"}, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.get_all_specs":                           {method: "GET", path: "/specs", pathParams: nil, queryParams: map[string]string{"workspaceId": "workspace_id"}, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.get_a_spec":                              {method: "GET", path: "/specs/{specId}", pathParams: map[string]string{"specId": "spec_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.update_a_specs_properties":               {method: "PATCH", path: "/specs/{specId}", pathParams: map[string]string{"specId": "spec_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.delete_a_spec":                           {method: "DELETE", path: "/specs/{specId}", pathParams: map[string]string{"specId": "spec_id"}, queryParams: nil, headers: nil, v10: false, noContent: true, bodyModeNone: true},
	"postman.get_a_specs_definition":                  {method: "GET", path: "/specs/{specId}/definition", pathParams: map[string]string{"specId": "spec_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.get_a_specs_files":                       {method: "GET", path: "/specs/{specId}/files", pathParams: map[string]string{"specId": "spec_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.get_a_spec_file":                         {method: "GET", path: "/specs/{specId}/files/{filePath}", pathParams: map[string]string{"specId": "spec_id", "filePath": "file_path"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.create_a_spec_file":                      {method: "POST", path: "/specs/{specId}/files", pathParams: map[string]string{"specId": "spec_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.update_a_spec_file":                      {method: "PUT", path: "/specs/{specId}/files/{filePath}", pathParams: map[string]string{"specId": "spec_id", "filePath": "file_path"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.delete_a_spec_file":                      {method: "DELETE", path: "/specs/{specId}/files/{filePath}", pathParams: map[string]string{"specId": "spec_id", "filePath": "file_path"}, queryParams: nil, headers: nil, v10: false, noContent: true, bodyModeNone: true},
	"postman.get_a_specs_generated_collections":       {method: "GET", path: "/specs/{specId}/generations/collection", pathParams: map[string]string{"specId": "spec_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.generate_a_collection_from_spec":         {method: "POST", path: "/specs/{specId}/generations/collection", pathParams: map[string]string{"specId": "spec_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.sync_collection_with_spec":               {method: "PUT", path: "/collections/{collectionUid}/synchronizations", pathParams: map[string]string{"collectionUid": "collection_uid"}, queryParams: map[string]string{"specId": "spec_id"}, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.sync_spec_with_collection":               {method: "PUT", path: "/specs/{specId}/synchronizations", pathParams: map[string]string{"specId": "spec_id"}, queryParams: map[string]string{"collectionUid": "collection_uid"}, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.generate_spec_from_collection":           {method: "POST", path: "/collections/{collectionUid}/generations/spec", pathParams: map[string]string{"collectionUid": "collection_uid"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.get_generated_spec":                      {method: "GET", path: "/collections/{collectionUid}/generations/spec", pathParams: map[string]string{"collectionUid": "collection_uid"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.import_openapi":                          {method: "POST", path: "/import/openapi", pathParams: nil, queryParams: map[string]string{"workspace": "workspace"}, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.transform_collection_to_openapi":         {method: "POST", path: "/collections/{collectionId}/transformations", pathParams: map[string]string{"collectionId": "collection_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.create_a_mock_server":                    {method: "POST", path: "/mocks", pathParams: nil, queryParams: map[string]string{"workspace": "workspace"}, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.get_all_mock_servers":                    {method: "GET", path: "/mocks", pathParams: nil, queryParams: map[string]string{"workspace": "workspace"}, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.update_a_mock_server":                    {method: "PUT", path: "/mocks/{mockId}", pathParams: map[string]string{"mockId": "mock_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.publish_a_mock_server":                   {method: "POST", path: "/mocks/{mockId}/publish", pathParams: map[string]string{"mockId": "mock_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.create_a_server_response":                {method: "POST", path: "/mocks/{mockId}/server-responses", pathParams: map[string]string{"mockId": "mock_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.update_a_server_response":                {method: "PUT", path: "/mocks/{mockId}/server-responses/{serverResponseId}", pathParams: map[string]string{"mockId": "mock_id", "serverResponseId": "server_response_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.delete_a_server_response":                {method: "DELETE", path: "/mocks/{mockId}/server-responses/{serverResponseId}", pathParams: map[string]string{"mockId": "mock_id", "serverResponseId": "server_response_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.create_a_monitor":                        {method: "POST", path: "/monitors", pathParams: nil, queryParams: map[string]string{"workspace": "workspace"}, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.get_all_monitors":                        {method: "GET", path: "/monitors", pathParams: nil, queryParams: map[string]string{"workspace": "workspace"}, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.get_a_monitor":                           {method: "GET", path: "/monitors/{monitorId}", pathParams: map[string]string{"monitorId": "monitor_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.update_a_monitor":                        {method: "PUT", path: "/monitors/{monitorId}", pathParams: map[string]string{"monitorId": "monitor_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: false},
	"postman.delete_monitor":                          {method: "DELETE", path: "/monitors/{monitorId}", pathParams: map[string]string{"monitorId": "monitor_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.run_a_monitor":                           {method: "POST", path: "/monitors/{monitorId}/run", pathParams: map[string]string{"monitorId": "monitor_id"}, queryParams: nil, headers: nil, v10: false, noContent: false, bodyModeNone: true},
	"postman.create_a_webhook":                        {method: "POST", path: "/webhooks", pathParams: nil, queryParams: map[string]string{"workspace": "workspace"}, headers: nil, v10: false, noContent: false, bodyModeNone: false},
}

func (e *postmanExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Postman", providers.APIKeyHeader("x-api-key", ""))
	if err != nil {
		return nil, err
	}
	if req.ActionID == "postman.import_openapi" {
		if typ, _ := req.Input["type"].(string); typ == "file" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "import_openapi does not support file uploads in the current connector runtime.")
		}
	}
	spec, ok := postmanSpecs[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}

	used := map[string]bool{}
	path := spec.path
	for target, source := range spec.pathParams {
		value := postmanRawString(req.Input[source])
		if value == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s is required.", source)
		}
		used[source] = true
		encoded := providers.JSEncode(value)
		if strings.Contains(strings.ToLower(target), "path") {
			segments := make([]string, 0)
			for _, segment := range strings.Split(value, "/") {
				if segment != "" {
					segments = append(segments, providers.JSEncode(segment))
				}
			}
			encoded = strings.Join(segments, "/")
		}
		path = strings.ReplaceAll(path, "{"+target+"}", encoded)
	}
	query := url.Values{}
	for target, source := range spec.queryParams {
		used[source] = true
		postmanAppendQuery(query, target, req.Input[source])
	}
	var body any
	if !spec.bodyModeNone && spec.method != http.MethodGet && spec.method != http.MethodDelete {
		payload := map[string]any{}
		for key, value := range req.Input {
			if !used[key] && value != nil {
				payload[postmanToRequestKey(key)] = postmanToRequestValue(value)
			}
		}
		if len(payload) > 0 {
			body = payload
		}
	}
	accept := postmanDefaultAccept
	if spec.v10 {
		accept = postmanV10Accept
	}
	headers := map[string]string{
		"accept": accept, "user-agent": providers.ProviderUserAgent, "x-api-key": auth.HeaderValue,
	}
	for key, value := range spec.headers {
		headers[key] = value
	}
	if body != nil {
		headers["Content-Type"] = "application/json"
	}
	target := e.baseURL + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	call := providers.ProviderCall{Method: spec.method, URL: target, Headers: headers, Body: body}
	raw, status, err := providers.ProviderRESTCall(ctx, e.client, call, "Postman", secret, false)
	if err != nil {
		return nil, err
	}
	if status == http.StatusNoContent && spec.noContent {
		return map[string]any{"success": true}, nil
	}
	value, err := providers.ProviderJSONValue(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if value == nil {
		return map[string]any{}, nil
	}
	return value, nil
}

func postmanRawString(value any) string {
	switch typed := value.(type) {
	case string:
		return strings.TrimSpace(typed)
	case float64:
		if typed == float64(int(typed)) {
			return strconv.Itoa(int(typed))
		}
	case int:
		return strconv.Itoa(typed)
	}
	return ""
}

func postmanAppendQuery(query url.Values, key string, value any) {
	if value == nil {
		return
	}
	if items, ok := value.([]any); ok {
		for _, item := range items {
			postmanAppendQuery(query, key, item)
		}
		return
	}
	if text, ok := value.(string); ok && text == "" {
		return
	}
	query.Add(key, providers.ProviderQueryString(value))
}

func postmanToRequestKey(key string) string {
	if strings.HasPrefix(key, "_") {
		return key
	}
	var result strings.Builder
	runes := []rune(key)
	for i := 0; i < len(runes); i++ {
		if runes[i] == '_' && i+1 < len(runes) && runes[i+1] >= 'a' && runes[i+1] <= 'z' {
			result.WriteRune(unicode.ToUpper(runes[i+1]))
			i++
			continue
		}
		result.WriteRune(runes[i])
	}
	return result.String()
}

func postmanToRequestValue(value any) any {
	switch typed := value.(type) {
	case []any:
		items := make([]any, 0, len(typed))
		for _, item := range typed {
			items = append(items, postmanToRequestValue(item))
		}
		return items
	case map[string]any:
		fields := make(map[string]any, len(typed))
		for key, child := range typed {
			fields[postmanToRequestKey(key)] = postmanToRequestValue(child)
		}
		return fields
	default:
		return value
	}
}
