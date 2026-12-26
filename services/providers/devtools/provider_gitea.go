package devtools

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

type giteaExecutor struct {
	client          *http.Client
	allowPrivateNet bool
}

func NewGiteaExecutor() *giteaExecutor {
	return &giteaExecutor{client: http.DefaultClient, allowPrivateNet: providers.AllowPrivateNetwork()}
}

var giteaActionSpecs = map[string]providers.ActionSpec{
	"gitea.add_collaborator":                  {Method: http.MethodPut, Path: "/repos/{owner}/{repo}/collaborators/{collaborator}", Body: []providers.ActionField{{Name: "permission", Input: "permission"}}, NotFoundAsInvalidInput: true},
	"gitea.add_issue_labels":                  {Method: http.MethodPost, Path: "/repos/{owner}/{repo}/issues/{issueNumber:int}/labels", Body: []providers.ActionField{{Name: "labels", Input: "labels", Kind: providers.ActionIntSlice}}, NotFoundAsInvalidInput: true},
	"gitea.check_pull_request_merged":         {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/pulls/{pullRequestNumber:int}/merge"},
	"gitea.clear_issue_labels":                {Method: http.MethodDelete, Path: "/repos/{owner}/{repo}/issues/{issueNumber:int}/labels", NotFoundAsInvalidInput: true},
	"gitea.create_branch":                     {Method: http.MethodPost, Path: "/repos/{owner}/{repo}/branches", Body: []providers.ActionField{{Name: "new_branch_name", Input: "newBranchName", Required: true}, {Name: "old_ref_name", Input: "oldRefName"}}, NotFoundAsInvalidInput: true},
	"gitea.create_commit_status":              {Method: http.MethodPost, Path: "/repos/{owner}/{repo}/statuses/{sha:path}", Body: []providers.ActionField{{Name: "state", Input: "state", Required: true}, {Name: "context", Input: "context"}, {Name: "description", Input: "description"}, {Name: "target_url", Input: "targetUrl"}}, NotFoundAsInvalidInput: true},
	"gitea.create_file":                       {Method: http.MethodPost, Path: "/repos/{owner}/{repo}/contents/{filePath:path}", Body: []providers.ActionField{{Name: "content", Input: "content", Required: true}, {Name: "message", Input: "message"}, {Name: "branch", Input: "branch"}, {Name: "new_branch", Input: "newBranch"}, {Name: "author", Input: "__identity_author", Kind: providers.ActionObject}, {Name: "committer", Input: "__identity_committer", Kind: providers.ActionObject}, {Name: "signoff", Input: "signoff", Kind: providers.ActionBool}, {Name: "force_push", Input: "forcePush", Kind: providers.ActionBool}}, NotFoundAsInvalidInput: true},
	"gitea.create_issue":                      {Method: http.MethodPost, Path: "/repos/{owner}/{repo}/issues", Body: []providers.ActionField{{Name: "title", Input: "title", Required: true}, {Name: "body", Input: "body"}, {Name: "assignees", Input: "assignees", Kind: providers.ActionStringSlice}, {Name: "labels", Input: "labelIds", Kind: providers.ActionIntSlice}, {Name: "milestone", Input: "milestoneId", Kind: providers.ActionPositiveInt}, {Name: "ref", Input: "ref"}, {Name: "due_date", Input: "dueDate"}, {Name: "closed", Input: "closed", Kind: providers.ActionBool}}, NotFoundAsInvalidInput: true},
	"gitea.create_issue_comment":              {Method: http.MethodPost, Path: "/repos/{owner}/{repo}/issues/{issueNumber:int}/comments", Body: []providers.ActionField{{Name: "body", Input: "body", Required: true}}, NotFoundAsInvalidInput: true},
	"gitea.create_label":                      {Method: http.MethodPost, Path: "/repos/{owner}/{repo}/labels", Body: []providers.ActionField{{Name: "name", Input: "name", Required: true}, {Name: "color", Input: "color", Required: true}, {Name: "description", Input: "description"}, {Name: "exclusive", Input: "exclusive", Kind: providers.ActionBool}, {Name: "is_archived", Input: "isArchived", Kind: providers.ActionBool}}, NotFoundAsInvalidInput: true},
	"gitea.create_milestone":                  {Method: http.MethodPost, Path: "/repos/{owner}/{repo}/milestones", Body: []providers.ActionField{{Name: "title", Input: "title", Required: true}, {Name: "description", Input: "description"}, {Name: "state", Input: "state"}, {Name: "due_on", Input: "dueOn"}}, NotFoundAsInvalidInput: true},
	"gitea.create_pull_request":               {Method: http.MethodPost, Path: "/repos/{owner}/{repo}/pulls", Body: []providers.ActionField{{Name: "title", Input: "title", Required: true}, {Name: "body", Input: "body"}, {Name: "base", Input: "base", Required: true}, {Name: "head", Input: "head", Required: true}, {Name: "assignees", Input: "assignees", Kind: providers.ActionStringSlice}, {Name: "labels", Input: "labelIds", Kind: providers.ActionIntSlice}, {Name: "milestone", Input: "milestoneId", Kind: providers.ActionPositiveInt}, {Name: "reviewers", Input: "reviewers", Kind: providers.ActionStringSlice}, {Name: "team_reviewers", Input: "teamReviewers", Kind: providers.ActionStringSlice}, {Name: "allow_maintainer_edit", Input: "allowMaintainerEdit", Kind: providers.ActionBool}, {Name: "due_date", Input: "dueDate"}}, NotFoundAsInvalidInput: true},
	"gitea.create_pull_request_review":        {Method: http.MethodPost, Path: "/repos/{owner}/{repo}/pulls/{pullRequestNumber:int}/reviews", Body: []providers.ActionField{{Name: "body", Input: "body"}, {Name: "event", Input: "event"}, {Name: "commit_id", Input: "commitId"}}, NotFoundAsInvalidInput: true},
	"gitea.create_release":                    {Method: http.MethodPost, Path: "/repos/{owner}/{repo}/releases", Body: []providers.ActionField{{Name: "tag_name", Input: "tagName", Required: true}, {Name: "name", Input: "name"}, {Name: "body", Input: "body"}, {Name: "target_commitish", Input: "targetCommitish"}, {Name: "draft", Input: "draft", Kind: providers.ActionBool}, {Name: "prerelease", Input: "prerelease", Kind: providers.ActionBool}, {Name: "tag_message", Input: "tagMessage"}}, NotFoundAsInvalidInput: true},
	"gitea.create_repository":                 {Method: http.MethodPost, Path: "/user/repos", Body: []providers.ActionField{{Name: "name", Input: "name", Required: true}, {Name: "description", Input: "description"}, {Name: "private", Input: "private", Kind: providers.ActionBool}, {Name: "auto_init", Input: "autoInit", Kind: providers.ActionBool}, {Name: "default_branch", Input: "defaultBranch"}, {Name: "gitignores", Input: "gitignores"}, {Name: "license", Input: "license"}, {Name: "readme", Input: "readme"}, {Name: "issue_labels", Input: "issueLabels"}, {Name: "template", Input: "template", Kind: providers.ActionBool}, {Name: "object_format_name", Input: "objectFormatName"}, {Name: "trust_model", Input: "trustModel"}}, NotFoundAsInvalidInput: true},
	"gitea.create_repository_hook":            {Method: http.MethodPost, Path: "/repos/{owner}/{repo}/hooks", Body: []providers.ActionField{{Name: "type", Input: "type", Required: true}, {Name: "config", Input: "config", Kind: providers.ActionObject}, {Name: "events", Input: "events", Kind: providers.ActionStringSlice}, {Name: "active", Input: "active", Kind: providers.ActionBool}, {Name: "branch_filter", Input: "branchFilter"}, {Name: "authorization_header", Input: "authorizationHeader"}}, NotFoundAsInvalidInput: true},
	"gitea.create_repository_key":             {Method: http.MethodPost, Path: "/repos/{owner}/{repo}/keys", Body: []providers.ActionField{{Name: "title", Input: "title", Required: true}, {Name: "key", Input: "key", Required: true}, {Name: "read_only", Input: "readOnly", Kind: providers.ActionBool}}, NotFoundAsInvalidInput: true},
	"gitea.create_tag":                        {Method: http.MethodPost, Path: "/repos/{owner}/{repo}/tags", Body: []providers.ActionField{{Name: "tag_name", Input: "tagName", Required: true}, {Name: "target", Input: "target"}, {Name: "message", Input: "message"}}, NotFoundAsInvalidInput: true},
	"gitea.delete_branch":                     {Method: http.MethodDelete, Path: "/repos/{owner}/{repo}/branches/{branch:path}", NotFoundAsInvalidInput: true},
	"gitea.delete_file":                       {Method: http.MethodDelete, Path: "/repos/{owner}/{repo}/contents/{filePath:path}", Body: []providers.ActionField{{Name: "sha", Input: "sha", Required: true}, {Name: "message", Input: "message"}, {Name: "branch", Input: "branch"}, {Name: "new_branch", Input: "newBranch"}, {Name: "author", Input: "__identity_author", Kind: providers.ActionObject}, {Name: "committer", Input: "__identity_committer", Kind: providers.ActionObject}, {Name: "signoff", Input: "signoff", Kind: providers.ActionBool}}, NotFoundAsInvalidInput: true},
	"gitea.delete_issue_comment":              {Method: http.MethodDelete, Path: "/repos/{owner}/{repo}/issues/comments/{commentId:int}", NotFoundAsInvalidInput: true},
	"gitea.delete_label":                      {Method: http.MethodDelete, Path: "/repos/{owner}/{repo}/labels/{labelId:int}", NotFoundAsInvalidInput: true},
	"gitea.delete_milestone":                  {Method: http.MethodDelete, Path: "/repos/{owner}/{repo}/milestones/{milestoneId:int}", NotFoundAsInvalidInput: true},
	"gitea.delete_pull_request_review":        {Method: http.MethodDelete, Path: "/repos/{owner}/{repo}/pulls/{pullRequestNumber:int}/reviews/{reviewId:int}", NotFoundAsInvalidInput: true},
	"gitea.delete_release":                    {Method: http.MethodDelete, Path: "/repos/{owner}/{repo}/releases/{releaseId:int}", NotFoundAsInvalidInput: true},
	"gitea.delete_repository":                 {Method: http.MethodDelete, Path: "/repos/{owner}/{repo}", NotFoundAsInvalidInput: true},
	"gitea.delete_repository_hook":            {Method: http.MethodDelete, Path: "/repos/{owner}/{repo}/hooks/{hookId:int}", NotFoundAsInvalidInput: true},
	"gitea.delete_repository_key":             {Method: http.MethodDelete, Path: "/repos/{owner}/{repo}/keys/{keyId:int}", NotFoundAsInvalidInput: true},
	"gitea.delete_tag":                        {Method: http.MethodDelete, Path: "/repos/{owner}/{repo}/tags/{tag:path}", NotFoundAsInvalidInput: true},
	"gitea.dismiss_pull_request_review":       {Method: http.MethodPost, Path: "/repos/{owner}/{repo}/pulls/{pullRequestNumber:int}/reviews/{reviewId:int}/dismissals", Body: []providers.ActionField{{Name: "message", Input: "message", Required: true}, {Name: "priors", Input: "priors", Kind: providers.ActionBool}}, NotFoundAsInvalidInput: true},
	"gitea.fork_repository":                   {Method: http.MethodPost, Path: "/repos/{owner}/{repo}/forks", Body: []providers.ActionField{{Name: "name", Input: "name"}, {Name: "organization", Input: "organization"}}, NotFoundAsInvalidInput: true},
	"gitea.get_branch":                        {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/branches/{branch:path}", NotFoundAsInvalidInput: true},
	"gitea.get_collaborator_permission":       {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/collaborators/{collaborator}/permission", NotFoundAsInvalidInput: true},
	"gitea.get_commit":                        {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/git/commits/{sha:path}", NotFoundAsInvalidInput: true},
	"gitea.get_current_user":                  {Method: http.MethodGet, Path: "/user", NotFoundAsInvalidInput: true},
	"gitea.get_issue":                         {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/issues/{issueNumber:int}", NotFoundAsInvalidInput: true},
	"gitea.get_label":                         {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/labels/{labelId:int}", NotFoundAsInvalidInput: true},
	"gitea.get_milestone":                     {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/milestones/{milestoneId:int}", NotFoundAsInvalidInput: true},
	"gitea.get_organization":                  {Method: http.MethodGet, Path: "/orgs/{org}", NotFoundAsInvalidInput: true},
	"gitea.get_pull_request":                  {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/pulls/{pullRequestNumber:int}", NotFoundAsInvalidInput: true},
	"gitea.get_release":                       {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/releases/{releaseId:int}", NotFoundAsInvalidInput: true},
	"gitea.get_repository":                    {Method: http.MethodGet, Path: "/repos/{owner}/{repo}", NotFoundAsInvalidInput: true},
	"gitea.get_repository_contents":           {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/contents/{filePath:path}", Query: []providers.ActionField{{Name: "ref", Input: "ref"}}, NotFoundAsInvalidInput: true},
	"gitea.get_repository_hook":               {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/hooks/{hookId:int}", NotFoundAsInvalidInput: true},
	"gitea.get_repository_key":                {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/keys/{keyId:int}", NotFoundAsInvalidInput: true},
	"gitea.get_tag":                           {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/tags/{tag:path}", NotFoundAsInvalidInput: true},
	"gitea.list_branches":                     {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/branches", Query: []providers.ActionField{{Name: "page", Input: "page", Kind: providers.ActionPositiveInt}, {Name: "limit", Input: "limit", Kind: providers.ActionPositiveInt}}, NotFoundAsInvalidInput: true},
	"gitea.list_collaborators":                {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/collaborators", Query: []providers.ActionField{{Name: "page", Input: "page", Kind: providers.ActionPositiveInt}, {Name: "limit", Input: "limit", Kind: providers.ActionPositiveInt}}, NotFoundAsInvalidInput: true},
	"gitea.list_commit_statuses":              {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/commits/{ref:path}/statuses", Query: []providers.ActionField{{Name: "page", Input: "page", Kind: providers.ActionPositiveInt}, {Name: "limit", Input: "limit", Kind: providers.ActionPositiveInt}}, NotFoundAsInvalidInput: true},
	"gitea.list_commits":                      {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/commits", Query: []providers.ActionField{{Name: "sha", Input: "sha"}, {Name: "path", Input: "path"}, {Name: "since", Input: "since"}, {Name: "until", Input: "until"}, {Name: "page", Input: "page", Kind: providers.ActionPositiveInt}, {Name: "limit", Input: "limit", Kind: providers.ActionPositiveInt}}, NotFoundAsInvalidInput: true},
	"gitea.list_issue_assignees":              {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/assignees", NotFoundAsInvalidInput: true},
	"gitea.list_issue_comments":               {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/issues/{issueNumber:int}/comments", Query: []providers.ActionField{{Name: "since", Input: "since"}, {Name: "before", Input: "before"}}, NotFoundAsInvalidInput: true},
	"gitea.list_issue_labels":                 {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/issues/{issueNumber:int}/labels", NotFoundAsInvalidInput: true},
	"gitea.list_milestones":                   {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/milestones", Query: []providers.ActionField{{Name: "state", Input: "state"}, {Name: "name", Input: "name"}, {Name: "page", Input: "page", Kind: providers.ActionPositiveInt}, {Name: "limit", Input: "limit", Kind: providers.ActionPositiveInt}}, NotFoundAsInvalidInput: true},
	"gitea.list_my_organizations":             {Method: http.MethodGet, Path: "/user/orgs", Query: []providers.ActionField{{Name: "page", Input: "page", Kind: providers.ActionPositiveInt}, {Name: "limit", Input: "limit", Kind: providers.ActionPositiveInt}}, NotFoundAsInvalidInput: true},
	"gitea.list_my_repositories":              {Method: http.MethodGet, Path: "/user/repos", Query: []providers.ActionField{{Name: "page", Input: "page", Kind: providers.ActionPositiveInt}, {Name: "limit", Input: "limit", Kind: providers.ActionPositiveInt}}, NotFoundAsInvalidInput: true},
	"gitea.list_organization_members":         {Method: http.MethodGet, Path: "/orgs/{org}/members", Query: []providers.ActionField{{Name: "page", Input: "page", Kind: providers.ActionPositiveInt}, {Name: "limit", Input: "limit", Kind: providers.ActionPositiveInt}}, NotFoundAsInvalidInput: true},
	"gitea.list_organization_repositories":    {Method: http.MethodGet, Path: "/orgs/{org}/repos", Query: []providers.ActionField{{Name: "page", Input: "page", Kind: providers.ActionPositiveInt}, {Name: "limit", Input: "limit", Kind: providers.ActionPositiveInt}}, NotFoundAsInvalidInput: true},
	"gitea.list_pull_request_commits":         {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/pulls/{pullRequestNumber:int}/commits", Query: []providers.ActionField{{Name: "page", Input: "page", Kind: providers.ActionPositiveInt}, {Name: "limit", Input: "limit", Kind: providers.ActionPositiveInt}}, NotFoundAsInvalidInput: true},
	"gitea.list_pull_request_files":           {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/pulls/{pullRequestNumber:int}/files", Query: []providers.ActionField{{Name: "page", Input: "page", Kind: providers.ActionPositiveInt}, {Name: "limit", Input: "limit", Kind: providers.ActionPositiveInt}}, NotFoundAsInvalidInput: true},
	"gitea.list_pull_request_review_comments": {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/pulls/{pullRequestNumber:int}/reviews/{reviewId:int}/comments", NotFoundAsInvalidInput: true},
	"gitea.list_pull_request_reviews":         {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/pulls/{pullRequestNumber:int}/reviews", Query: []providers.ActionField{{Name: "page", Input: "page", Kind: providers.ActionPositiveInt}, {Name: "limit", Input: "limit", Kind: providers.ActionPositiveInt}}, NotFoundAsInvalidInput: true},
	"gitea.list_pull_requests":                {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/pulls", Query: []providers.ActionField{{Name: "state", Input: "state"}, {Name: "base_branch", Input: "baseBranch"}, {Name: "sort", Input: "sort"}, {Name: "milestone", Input: "milestone", Kind: providers.ActionPositiveInt}, {Name: "labels", Input: "labels", Kind: providers.ActionIntSlice}, {Name: "poster", Input: "poster"}, {Name: "page", Input: "page", Kind: providers.ActionPositiveInt}, {Name: "limit", Input: "limit", Kind: providers.ActionPositiveInt}}, NotFoundAsInvalidInput: true},
	"gitea.list_releases":                     {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/releases", Query: []providers.ActionField{{Name: "draft", Input: "draft", Kind: providers.ActionBool}, {Name: "pre-release", Input: "prerelease", Kind: providers.ActionBool}, {Name: "page", Input: "page", Kind: providers.ActionPositiveInt}, {Name: "limit", Input: "limit", Kind: providers.ActionPositiveInt}}, NotFoundAsInvalidInput: true},
	"gitea.list_repository_hooks":             {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/hooks", Query: []providers.ActionField{{Name: "page", Input: "page", Kind: providers.ActionPositiveInt}, {Name: "limit", Input: "limit", Kind: providers.ActionPositiveInt}}, NotFoundAsInvalidInput: true},
	"gitea.list_repository_issues":            {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/issues", Query: []providers.ActionField{{Name: "state", Input: "state"}, {Name: "labels", Input: "labels", Kind: providers.ActionCSV}, {Name: "q", Input: "query"}, {Name: "milestones", Input: "milestones", Kind: providers.ActionCSV}, {Name: "since", Input: "since"}, {Name: "before", Input: "before"}, {Name: "created_by", Input: "createdBy"}, {Name: "assigned_by", Input: "assignedBy"}, {Name: "mentioned_by", Input: "mentionedBy"}, {Name: "type", Const: "issues"}, {Name: "page", Input: "page", Kind: providers.ActionPositiveInt}, {Name: "limit", Input: "limit", Kind: providers.ActionPositiveInt}}, NotFoundAsInvalidInput: true},
	"gitea.list_repository_keys":              {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/keys", Query: []providers.ActionField{{Name: "page", Input: "page", Kind: providers.ActionPositiveInt}, {Name: "limit", Input: "limit", Kind: providers.ActionPositiveInt}}, NotFoundAsInvalidInput: true},
	"gitea.list_repository_labels":            {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/labels", Query: []providers.ActionField{{Name: "page", Input: "page", Kind: providers.ActionPositiveInt}, {Name: "limit", Input: "limit", Kind: providers.ActionPositiveInt}}, NotFoundAsInvalidInput: true},
	"gitea.list_repository_stargazers":        {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/stargazers", Query: []providers.ActionField{{Name: "page", Input: "page", Kind: providers.ActionPositiveInt}, {Name: "limit", Input: "limit", Kind: providers.ActionPositiveInt}}, NotFoundAsInvalidInput: true},
	"gitea.list_repository_topics":            {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/topics", NotFoundAsInvalidInput: true},
	"gitea.list_repository_watchers":          {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/subscribers", Query: []providers.ActionField{{Name: "page", Input: "page", Kind: providers.ActionPositiveInt}, {Name: "limit", Input: "limit", Kind: providers.ActionPositiveInt}}, NotFoundAsInvalidInput: true},
	"gitea.list_tags":                         {Method: http.MethodGet, Path: "/repos/{owner}/{repo}/tags", Query: []providers.ActionField{{Name: "page", Input: "page", Kind: providers.ActionPositiveInt}, {Name: "limit", Input: "limit", Kind: providers.ActionPositiveInt}}, NotFoundAsInvalidInput: true},
	"gitea.merge_pull_request":                {Method: http.MethodPost, Path: "/repos/{owner}/{repo}/pulls/{pullRequestNumber:int}/merge", Body: []providers.ActionField{{Name: "do", Input: "do", Required: true, Enum: []string{"merge", "rebase", "rebase-merge", "squash", "fast-forward-only", "manually-merged"}}, {Name: "merge_title_field", Input: "mergeTitle"}, {Name: "merge_message_field", Input: "mergeMessage"}, {Name: "delete_branch_after_merge", Input: "deleteBranchAfterMerge", Kind: providers.ActionBool}, {Name: "force_merge", Input: "forceMerge", Kind: providers.ActionBool}, {Name: "merge_when_checks_succeed", Input: "mergeWhenChecksSucceed", Kind: providers.ActionBool}, {Name: "head_commit_id", Input: "headCommitId"}}, NotFoundAsInvalidInput: true},
	"gitea.remove_collaborator":               {Method: http.MethodDelete, Path: "/repos/{owner}/{repo}/collaborators/{collaborator}", NotFoundAsInvalidInput: true},
	"gitea.remove_issue_label":                {Method: http.MethodDelete, Path: "/repos/{owner}/{repo}/issues/{issueNumber:int}/labels/{labelId:int}", NotFoundAsInvalidInput: true},
	"gitea.remove_pull_request_reviewers":     {Method: http.MethodDelete, Path: "/repos/{owner}/{repo}/pulls/{pullRequestNumber:int}/requested_reviewers", Body: []providers.ActionField{{Name: "reviewers", Input: "reviewers", Kind: providers.ActionStringSlice}, {Name: "team_reviewers", Input: "teamReviewers", Kind: providers.ActionStringSlice}}, NotFoundAsInvalidInput: true},
	"gitea.replace_issue_labels":              {Method: http.MethodPut, Path: "/repos/{owner}/{repo}/issues/{issueNumber:int}/labels", Body: []providers.ActionField{{Name: "labels", Input: "labels", Kind: providers.ActionIntSlice}}, NotFoundAsInvalidInput: true},
	"gitea.request_pull_request_reviewers":    {Method: http.MethodPost, Path: "/repos/{owner}/{repo}/pulls/{pullRequestNumber:int}/requested_reviewers", Body: []providers.ActionField{{Name: "reviewers", Input: "reviewers", Kind: providers.ActionStringSlice}, {Name: "team_reviewers", Input: "teamReviewers", Kind: providers.ActionStringSlice}}, NotFoundAsInvalidInput: true},
	"gitea.search_repositories":               {Method: http.MethodGet, Path: "/repos/search", Query: []providers.ActionField{{Name: "q", Input: "query", Required: true}, {Name: "topic", Input: "topic", Kind: providers.ActionBool}, {Name: "includeDesc", Input: "includeDescription", Kind: providers.ActionBool}, {Name: "uid", Input: "ownerId", Kind: providers.ActionPositiveInt}, {Name: "priority_owner_id", Input: "priorityOwnerId", Kind: providers.ActionPositiveInt}, {Name: "team_id", Input: "teamId", Kind: providers.ActionPositiveInt}, {Name: "starredBy", Input: "starredByUserId", Kind: providers.ActionPositiveInt}, {Name: "private", Input: "private", Kind: providers.ActionBool}, {Name: "template", Input: "template", Kind: providers.ActionBool}, {Name: "archived", Input: "archived", Kind: providers.ActionBool}, {Name: "mode", Input: "mode"}, {Name: "exclusive", Input: "exclusive", Kind: providers.ActionBool}, {Name: "sort", Input: "sort"}, {Name: "order", Input: "order"}, {Name: "page", Input: "page", Kind: providers.ActionPositiveInt}, {Name: "limit", Input: "limit", Kind: providers.ActionPositiveInt}}, NotFoundAsInvalidInput: true},
	"gitea.star_repository":                   {Method: http.MethodPut, Path: "/user/starred/{owner}/{repo}", NotFoundAsInvalidInput: true},
	"gitea.submit_pull_request_review":        {Method: http.MethodPost, Path: "/repos/{owner}/{repo}/pulls/{pullRequestNumber:int}/reviews/{reviewId:int}", Body: []providers.ActionField{{Name: "body", Input: "body"}, {Name: "event", Input: "event"}}, NotFoundAsInvalidInput: true},
	"gitea.unstar_repository":                 {Method: http.MethodDelete, Path: "/user/starred/{owner}/{repo}", NotFoundAsInvalidInput: true},
	"gitea.update_file":                       {Method: http.MethodPut, Path: "/repos/{owner}/{repo}/contents/{filePath:path}", Body: []providers.ActionField{{Name: "content", Input: "content", Required: true}, {Name: "sha", Input: "sha"}, {Name: "message", Input: "message"}, {Name: "branch", Input: "branch"}, {Name: "new_branch", Input: "newBranch"}, {Name: "from_path", Input: "fromPath"}, {Name: "author", Input: "__identity_author", Kind: providers.ActionObject}, {Name: "committer", Input: "__identity_committer", Kind: providers.ActionObject}, {Name: "signoff", Input: "signoff", Kind: providers.ActionBool}, {Name: "force_push", Input: "forcePush", Kind: providers.ActionBool}}, NotFoundAsInvalidInput: true},
	"gitea.update_issue":                      {Method: http.MethodPatch, Path: "/repos/{owner}/{repo}/issues/{issueNumber:int}", Body: []providers.ActionField{{Name: "title", Input: "title"}, {Name: "body", Input: "body"}, {Name: "state", Input: "state"}, {Name: "assignees", Input: "assignees", Kind: providers.ActionStringSlice}, {Name: "milestone", Input: "milestoneId", Kind: providers.ActionPositiveInt}, {Name: "ref", Input: "ref"}, {Name: "due_date", Input: "dueDate"}, {Name: "unset_due_date", Input: "unsetDueDate", Kind: providers.ActionBool}}, NotFoundAsInvalidInput: true},
	"gitea.update_issue_comment":              {Method: http.MethodPatch, Path: "/repos/{owner}/{repo}/issues/comments/{commentId:int}", Body: []providers.ActionField{{Name: "body", Input: "body", Required: true}}, NotFoundAsInvalidInput: true},
	"gitea.update_label":                      {Method: http.MethodPatch, Path: "/repos/{owner}/{repo}/labels/{labelId:int}", Body: []providers.ActionField{{Name: "name", Input: "name"}, {Name: "color", Input: "color"}, {Name: "description", Input: "description"}, {Name: "exclusive", Input: "exclusive", Kind: providers.ActionBool}, {Name: "is_archived", Input: "isArchived", Kind: providers.ActionBool}}, NotFoundAsInvalidInput: true},
	"gitea.update_milestone":                  {Method: http.MethodPatch, Path: "/repos/{owner}/{repo}/milestones/{milestoneId:int}", Body: []providers.ActionField{{Name: "title", Input: "title"}, {Name: "description", Input: "description"}, {Name: "state", Input: "state"}, {Name: "due_on", Input: "dueOn"}}, NotFoundAsInvalidInput: true},
	"gitea.update_pull_request":               {Method: http.MethodPatch, Path: "/repos/{owner}/{repo}/pulls/{pullRequestNumber:int}", Body: []providers.ActionField{{Name: "title", Input: "title"}, {Name: "body", Input: "body"}, {Name: "state", Input: "state"}, {Name: "base", Input: "base"}, {Name: "assignees", Input: "assignees", Kind: providers.ActionStringSlice}, {Name: "labels", Input: "labelIds", Kind: providers.ActionIntSlice}, {Name: "milestone", Input: "milestoneId", Kind: providers.ActionPositiveInt}, {Name: "allow_maintainer_edit", Input: "allowMaintainerEdit", Kind: providers.ActionBool}, {Name: "unset_due_date", Input: "unsetDueDate", Kind: providers.ActionBool}, {Name: "due_date", Input: "dueDate"}}, NotFoundAsInvalidInput: true},
	"gitea.update_pull_request_branch":        {Method: http.MethodPost, Path: "/repos/{owner}/{repo}/pulls/{pullRequestNumber:int}/update", Query: []providers.ActionField{{Name: "style", Input: "style"}}, NotFoundAsInvalidInput: true},
	"gitea.update_release":                    {Method: http.MethodPatch, Path: "/repos/{owner}/{repo}/releases/{releaseId:int}", Body: []providers.ActionField{{Name: "tag_name", Input: "tagName"}, {Name: "name", Input: "name"}, {Name: "body", Input: "body"}, {Name: "target_commitish", Input: "targetCommitish"}, {Name: "draft", Input: "draft", Kind: providers.ActionBool}, {Name: "prerelease", Input: "prerelease", Kind: providers.ActionBool}}, NotFoundAsInvalidInput: true},
	"gitea.update_repository":                 {Method: http.MethodPatch, Path: "/repos/{owner}/{repo}", Body: []providers.ActionField{{Name: "name", Input: "name"}, {Name: "description", Input: "description"}, {Name: "website", Input: "website"}, {Name: "private", Input: "private", Kind: providers.ActionBool}, {Name: "template", Input: "template", Kind: providers.ActionBool}, {Name: "archived", Input: "archived", Kind: providers.ActionBool}, {Name: "default_branch", Input: "defaultBranch"}, {Name: "default_merge_style", Input: "defaultMergeStyle"}, {Name: "default_delete_branch_after_merge", Input: "defaultDeleteBranchAfterMerge", Kind: providers.ActionBool}, {Name: "default_allow_maintainer_edit", Input: "defaultAllowMaintainerEdit", Kind: providers.ActionBool}, {Name: "has_issues", Input: "hasIssues", Kind: providers.ActionBool}, {Name: "has_pull_requests", Input: "hasPullRequests", Kind: providers.ActionBool}, {Name: "has_projects", Input: "hasProjects", Kind: providers.ActionBool}, {Name: "has_wiki", Input: "hasWiki", Kind: providers.ActionBool}, {Name: "has_actions", Input: "hasActions", Kind: providers.ActionBool}, {Name: "has_packages", Input: "hasPackages", Kind: providers.ActionBool}, {Name: "has_releases", Input: "hasReleases", Kind: providers.ActionBool}, {Name: "allow_merge_commits", Input: "allowMergeCommits", Kind: providers.ActionBool}, {Name: "allow_rebase", Input: "allowRebase", Kind: providers.ActionBool}, {Name: "allow_rebase_explicit", Input: "allowRebaseExplicit", Kind: providers.ActionBool}, {Name: "allow_rebase_update", Input: "allowRebaseUpdate", Kind: providers.ActionBool}, {Name: "allow_squash_merge", Input: "allowSquashMerge", Kind: providers.ActionBool}, {Name: "allow_fast_forward_only_merge", Input: "allowFastForwardOnlyMerge", Kind: providers.ActionBool}, {Name: "allow_manual_merge", Input: "allowManualMerge", Kind: providers.ActionBool}, {Name: "autodetect_manual_merge", Input: "autodetectManualMerge", Kind: providers.ActionBool}, {Name: "ignore_whitespace_conflicts", Input: "ignoreWhitespaceConflicts", Kind: providers.ActionBool}, {Name: "enable_prune", Input: "enablePrune", Kind: providers.ActionBool}, {Name: "mirror_interval", Input: "mirrorInterval"}}, NotFoundAsInvalidInput: true},
	"gitea.update_repository_hook":            {Method: http.MethodPatch, Path: "/repos/{owner}/{repo}/hooks/{hookId:int}", Body: []providers.ActionField{{Name: "config", Input: "config", Kind: providers.ActionObject}, {Name: "events", Input: "events", Kind: providers.ActionStringSlice}, {Name: "active", Input: "active", Kind: providers.ActionBool}, {Name: "branch_filter", Input: "branchFilter"}, {Name: "authorization_header", Input: "authorizationHeader"}}, NotFoundAsInvalidInput: true},
	"gitea.update_repository_topics":          {Method: http.MethodPut, Path: "/repos/{owner}/{repo}/topics", Body: []providers.ActionField{{Name: "topics", Input: "topics", Kind: providers.ActionStringSlice}}, NotFoundAsInvalidInput: true},
}

func (e *giteaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec, ok := giteaActionSpecs[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	var credential struct {
		providers.APIKeyCredential
		BaseURL string `json:"baseUrl"`
	}
	if err := json.Unmarshal([]byte(req.Credentials), &credential); err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "The Gitea Connection credential must be JSON with an apiKey and baseUrl.")
	}
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Gitea", providers.APIKeyHeader("Authorization", "token "))
	if err != nil {
		return nil, err
	}
	baseURL, err := giteaBaseURL(credential.BaseURL, e.allowPrivateNet)
	if err != nil {
		return nil, contract.Errorf(contract.ErrCredentialInvalid, "%s", err.Error())
	}
	input := make(map[string]any, len(req.Input)+8)
	for name, value := range req.Input {
		input[name] = value
	}
	for _, name := range []string{"owner", "repo", "org", "collaborator", "filePath", "branch", "ref", "tag", "sha", "labelId", "milestoneId", "releaseId", "hookId", "keyId"} {
		if text, ok := input[name].(string); ok {
			for _, segment := range strings.Split(text, "/") {
				if segment == ".." {
					return nil, contract.Errorf(contract.ErrInvalidInput, "%s must not contain parent directory segments.", name)
				}
			}
		}
	}
	switch req.ActionID {
	case "gitea.create_file", "gitea.update_file":
		content, err := providers.ProviderInputString(input, "content")
		if err != nil {
			return nil, err
		}
		input["content"] = base64.StdEncoding.EncodeToString([]byte(content))
	case "gitea.merge_pull_request":
		style, err := providers.ProviderInputString(input, "do")
		if err != nil {
			return nil, err
		}
		switch style {
		case "merge", "rebase", "rebase-merge", "squash", "fast-forward-only", "manually-merged":
		default:
			return nil, contract.Errorf(contract.ErrInvalidInput, "do must be one of merge, rebase, rebase-merge, squash, fast-forward-only, manually-merged.")
		}
	case "gitea.update_repository_topics":
		if _, ok := input["topics"]; !ok {
			input["topics"] = []any{}
		}
	case "gitea.check_pull_request_merged":
		if _, err := providers.ProviderInputString(input, "owner"); err != nil {
			return nil, err
		}
		if _, err := providers.ProviderInputString(input, "repo"); err != nil {
			return nil, err
		}
		if _, ok := providers.ProviderPositiveInt(input["pullRequestNumber"]); !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "pullRequestNumber must be a positive integer.")
		}
		path, _, err := renderGiteaPath("/repos/{owner}/{repo}/pulls/{pullRequestNumber:int}/merge", input)
		if err != nil {
			return nil, err
		}
		call := providers.ProviderCall{
			Method: http.MethodGet,
			URL:    strings.TrimRight(baseURL, "/") + path,
			Headers: map[string]string{
				"Authorization": "token " + secret,
				"Accept":        "application/json",
			},
		}
		_, status, err := providers.DoProviderCall(ctx, e.client, call)
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		switch status {
		case http.StatusNoContent:
			return map[string]any{"merged": true}, nil
		case http.StatusNotFound:
			return map[string]any{"merged": false}, nil
		default:
			return nil, providers.ProviderStatusError(status, "Gitea request failed with HTTP "+strconv.Itoa(status))
		}
	}
	for _, prefix := range []string{"author", "committer"} {
		if req.ActionID == "gitea.create_file" || req.ActionID == "gitea.update_file" || req.ActionID == "gitea.delete_file" {
			identity := map[string]any{}
			name := providers.ProviderOptionalString(input, prefix+"Name")
			email := providers.ProviderOptionalString(input, prefix+"Email")
			if name != "" {
				identity["name"] = name
			}
			if email != "" {
				identity["email"] = email
			}
			if len(identity) > 0 {
				input["__identity_"+prefix] = identity
			}
		}
	}
	return providers.ExecuteActionSpec(ctx, e.client, baseURL, spec, input,
		map[string]string{"Authorization": "token " + secret}, secret)
}

// giteaBaseURL normalizes a self-hosted Gitea base URL and appends /api/v1.
func giteaBaseURL(value string, allowPrivate bool) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(value))
	if err != nil || parsed.Host == "" || parsed.User != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return "", contract.Errorf(contract.ErrInvalidInput, "Gitea baseUrl must be an absolute http(s) URL without credentials.")
	}
	if parsed.Scheme == "http" && !allowPrivate {
		return "", contract.Errorf(contract.ErrInvalidInput, "Gitea baseUrl must use https unless private network access is enabled.")
	}
	if !allowPrivate {
		if err := providers.CheckPublicProviderTarget(parsed.Hostname()); err != nil {
			return "", contract.Errorf(contract.ErrInvalidInput, "Gitea baseUrl must target a public address.")
		}
	}
	parsed.RawQuery = ""
	parsed.Fragment = ""
	path := strings.TrimRight(parsed.Path, "/")
	if strings.HasSuffix(strings.ToLower(path), "/api/v1") {
		path = strings.TrimRight(path[:len(path)-len("/api/v1")], "/")
	}
	parsed.Path = path
	return strings.TrimRight(parsed.String(), "/") + "/api/v1", nil
}

func renderGiteaPath(template string, input map[string]any) (string, []string, error) {
	var out strings.Builder
	reserved := []string{}
	start := 0
	for {
		open := strings.IndexByte(template[start:], '{')
		if open < 0 {
			out.WriteString(template[start:])
			return out.String(), reserved, nil
		}
		open += start
		close := strings.IndexByte(template[open:], '}')
		if close < 0 {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "The provider action path is invalid.")
		}
		close += open
		out.WriteString(template[start:open])
		start = close + 1
		placeholder := template[open+1 : close]
		name, modifier, _ := strings.Cut(placeholder, ":")
		reserved = append(reserved, name)
		value, exists := input[name]
		if !exists || value == nil {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty value.", name)
		}
		switch modifier {
		case "int":
			n, ok := providers.ProviderPositiveInt(value)
			if !ok {
				return "", nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
			}
			out.WriteString(strconv.Itoa(n))
			continue
		case "path":
			text, ok := value.(string)
			if !ok || strings.TrimSpace(text) == "" {
				return "", nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", name)
			}
			segments := strings.Split(text, "/")
			for i, segment := range segments {
				if i > 0 {
					out.WriteByte('/')
				}
				out.WriteString(providers.JSEncode(segment))
			}
			continue
		}
		text, ok := value.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return "", nil, contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", name)
		}
		out.WriteString(providers.JSEncode(text))
	}
}
