package devtools

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const githubAPIBaseURL = "https://api.github.com"

type GithubRoute struct {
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

var githubRequiredFields = map[string][]string{
	"github.add_issue_assignees":                       []string{"owner", "repo", "issueNumber", "assignees"},
	"github.add_issue_labels":                          []string{"owner", "repo", "issueNumber", "labels"},
	"github.add_repository_collaborator":               []string{"owner", "repo", "username"},
	"github.cancel_workflow_run":                       []string{"owner", "repo", "runId"},
	"github.check_pull_request_merged":                 []string{"owner", "repo", "pullNumber"},
	"github.check_repository_starred":                  []string{"owner", "repo"},
	"github.clear_issue_labels":                        []string{"owner", "repo", "issueNumber"},
	"github.compare_commits":                           []string{"owner", "repo", "basehead"},
	"github.create_commit_comment":                     []string{"owner", "repo", "commitSha", "body"},
	"github.create_commit_status":                      []string{"owner", "repo", "sha", "state"},
	"github.create_issue":                              []string{"owner", "repo", "title"},
	"github.create_issue_comment":                      []string{"owner", "repo", "issueNumber", "body"},
	"github.create_issue_comment_reaction":             []string{"owner", "repo", "commentId", "content"},
	"github.create_issue_reaction":                     []string{"owner", "repo", "issueNumber", "content"},
	"github.create_label":                              []string{"owner", "repo", "name", "color"},
	"github.create_milestone":                          []string{"owner", "repo", "title"},
	"github.create_or_update_file":                     []string{"owner", "repo", "path", "message"},
	"github.create_pull_request":                       []string{"owner", "repo", "title", "head", "base"},
	"github.create_pull_request_review":                []string{"owner", "repo", "pullNumber"},
	"github.create_pull_request_review_comment":        nil,
	"github.create_ref":                                []string{"owner", "repo", "ref", "sha"},
	"github.create_release":                            []string{"owner", "repo", "tagName"},
	"github.create_repository":                         []string{"name"},
	"github.delete_file":                               []string{"owner", "repo", "path", "message", "sha"},
	"github.delete_issue_comment":                      []string{"owner", "repo", "commentId"},
	"github.delete_label":                              []string{"owner", "repo", "name"},
	"github.delete_milestone":                          []string{"owner", "repo", "milestoneNumber"},
	"github.delete_pending_pull_request_review":        []string{"owner", "repo", "pullNumber", "reviewId"},
	"github.delete_pull_request_review_comment":        []string{"owner", "repo", "commentId"},
	"github.delete_ref":                                []string{"owner", "repo", "ref"},
	"github.delete_release":                            []string{"owner", "repo", "releaseId"},
	"github.delete_release_asset":                      []string{"owner", "repo", "assetId"},
	"github.delete_repository":                         []string{"owner", "repo"},
	"github.disable_workflow":                          []string{"owner", "repo", "workflowId"},
	"github.dismiss_pull_request_review":               []string{"owner", "repo", "pullNumber", "reviewId", "message"},
	"github.dispatch_workflow":                         []string{"owner", "repo", "workflowId", "ref"},
	"github.download_workflow_artifact":                nil,
	"github.enable_workflow":                           []string{"owner", "repo", "workflowId"},
	"github.fork_repository":                           []string{"owner", "repo"},
	"github.generate_release_notes":                    []string{"owner", "repo", "tagName"},
	"github.get_branch":                                []string{"owner", "repo", "branch"},
	"github.get_commit":                                []string{"owner", "repo", "ref"},
	"github.get_commit_statuses":                       []string{"owner", "repo", "ref"},
	"github.get_current_user":                          nil,
	"github.get_file_contents":                         []string{"owner", "repo", "path"},
	"github.get_issue":                                 []string{"owner", "repo", "issueNumber"},
	"github.get_issue_comment":                         []string{"owner", "repo", "commentId"},
	"github.get_label":                                 []string{"owner", "repo", "name"},
	"github.get_latest_release":                        []string{"owner", "repo"},
	"github.get_milestone":                             []string{"owner", "repo", "milestoneNumber"},
	"github.get_pull_request":                          []string{"owner", "repo", "pullNumber"},
	"github.get_pull_request_review":                   []string{"owner", "repo", "pullNumber", "reviewId"},
	"github.get_ref":                                   []string{"owner", "repo", "ref"},
	"github.get_release":                               []string{"owner", "repo", "releaseId"},
	"github.get_release_asset":                         []string{"owner", "repo", "assetId"},
	"github.get_release_by_tag":                        []string{"owner", "repo", "tag"},
	"github.get_repository":                            []string{"owner", "repo"},
	"github.get_repository_permission_for_user":        []string{"owner", "repo", "username"},
	"github.get_repository_readme":                     []string{"owner", "repo"},
	"github.get_user":                                  []string{"username"},
	"github.get_workflow":                              []string{"owner", "repo", "workflowId"},
	"github.get_workflow_job_logs":                     []string{"owner", "repo", "jobId"},
	"github.get_workflow_run":                          []string{"owner", "repo", "runId"},
	"github.list_assignees":                            []string{"owner", "repo"},
	"github.list_authenticated_user_events":            []string{"username"},
	"github.list_authenticated_user_received_events":   []string{"username"},
	"github.list_branches":                             []string{"owner", "repo"},
	"github.list_check_runs_for_ref":                   []string{"owner", "repo", "ref"},
	"github.list_commit_comments":                      []string{"owner", "repo", "commitSha"},
	"github.list_commits":                              []string{"owner", "repo"},
	"github.list_directory_contents":                   []string{"owner", "repo"},
	"github.list_issue_comments":                       []string{"owner", "repo", "issueNumber"},
	"github.list_issue_events":                         []string{"owner", "repo", "issueNumber"},
	"github.list_issue_labels":                         []string{"owner", "repo", "issueNumber"},
	"github.list_issue_timeline_events":                []string{"owner", "repo", "issueNumber"},
	"github.list_matching_refs":                        []string{"owner", "repo", "ref"},
	"github.list_milestones":                           []string{"owner", "repo"},
	"github.list_my_repositories":                      nil,
	"github.list_my_starred_repositories":              nil,
	"github.list_organization_repositories":            []string{"org"},
	"github.list_public_events":                        nil,
	"github.list_pull_request_commits":                 []string{"owner", "repo", "pullNumber"},
	"github.list_pull_request_files":                   []string{"owner", "repo", "pullNumber"},
	"github.list_pull_request_requested_reviewers":     []string{"owner", "repo", "pullNumber"},
	"github.list_pull_request_review_comments":         []string{"owner", "repo", "pullNumber"},
	"github.list_pull_request_reviews":                 []string{"owner", "repo", "pullNumber"},
	"github.list_pull_requests":                        []string{"owner", "repo"},
	"github.list_pull_requests_associated_with_commit": []string{"owner", "repo", "commitSha"},
	"github.list_release_assets":                       []string{"owner", "repo", "releaseId"},
	"github.list_releases":                             []string{"owner", "repo"},
	"github.list_repository_collaborators":             []string{"owner", "repo"},
	"github.list_repository_contributors":              []string{"owner", "repo"},
	"github.list_repository_events":                    []string{"owner", "repo"},
	"github.list_repository_forks":                     []string{"owner", "repo"},
	"github.list_repository_issue_events":              []string{"owner", "repo"},
	"github.list_repository_issues":                    []string{"owner", "repo"},
	"github.list_repository_labels":                    []string{"owner", "repo"},
	"github.list_repository_languages":                 []string{"owner", "repo"},
	"github.list_repository_stargazers":                []string{"owner", "repo"},
	"github.list_repository_tags":                      []string{"owner", "repo"},
	"github.list_repository_topics":                    []string{"owner", "repo"},
	"github.list_repository_watchers":                  []string{"owner", "repo"},
	"github.list_repository_workflows":                 []string{"owner", "repo"},
	"github.list_user_public_events":                   []string{"username"},
	"github.list_user_received_public_events":          []string{"username"},
	"github.list_user_repositories":                    []string{"username"},
	"github.list_workflow_run_artifacts":               []string{"owner", "repo", "runId"},
	"github.list_workflow_run_jobs":                    []string{"owner", "repo", "runId"},
	"github.list_workflow_runs":                        []string{"owner", "repo"},
	"github.lock_issue":                                []string{"owner", "repo", "issueNumber"},
	"github.merge_branch":                              []string{"owner", "repo", "base", "head"},
	"github.merge_pull_request":                        []string{"owner", "repo", "pullNumber"},
	"github.remove_issue_assignees":                    []string{"owner", "repo", "issueNumber", "assignees"},
	"github.remove_issue_label":                        []string{"owner", "repo", "issueNumber", "label"},
	"github.remove_pull_request_reviewers":             []string{"owner", "repo", "pullNumber"},
	"github.remove_repository_collaborator":            []string{"owner", "repo", "username"},
	"github.rename_branch":                             []string{"owner", "repo", "branch", "newName"},
	"github.replace_repository_topics":                 []string{"owner", "repo", "names"},
	"github.reply_pull_request_review_comment":         []string{"owner", "repo", "pullNumber", "commentId", "body"},
	"github.request_pull_request_reviewers":            []string{"owner", "repo", "pullNumber"},
	"github.rerequest_check_run":                       []string{"owner", "repo", "checkRunId"},
	"github.rerequest_check_suite":                     []string{"owner", "repo", "checkSuiteId"},
	"github.rerun_failed_jobs":                         []string{"owner", "repo", "runId"},
	"github.rerun_workflow":                            []string{"owner", "repo", "runId"},
	"github.search_code":                               []string{"query"},
	"github.search_commits":                            []string{"query"},
	"github.search_issues_and_pull_requests":           nil,
	"github.search_labels":                             []string{"repositoryId", "query"},
	"github.search_repositories":                       []string{"query"},
	"github.search_topics":                             []string{"query"},
	"github.search_users":                              []string{"query"},
	"github.set_issue_labels":                          []string{"owner", "repo", "issueNumber", "labels"},
	"github.star_repository":                           []string{"owner", "repo"},
	"github.submit_pull_request_review":                []string{"owner", "repo", "pullNumber", "reviewId", "event"},
	"github.sync_fork_branch_with_upstream":            []string{"owner", "repo", "branch"},
	"github.unlock_issue":                              []string{"owner", "repo", "issueNumber"},
	"github.unstar_repository":                         []string{"owner", "repo"},
	"github.update_issue":                              []string{"owner", "repo", "issueNumber"},
	"github.update_issue_comment":                      []string{"owner", "repo", "commentId", "body"},
	"github.update_label":                              []string{"owner", "repo", "name"},
	"github.update_milestone":                          []string{"owner", "repo", "milestoneNumber"},
	"github.update_pull_request":                       []string{"owner", "repo", "pullNumber"},
	"github.update_pull_request_branch":                []string{"owner", "repo", "pullNumber"},
	"github.update_pull_request_review_comment":        []string{"owner", "repo", "commentId", "body"},
	"github.update_ref":                                []string{"owner", "repo", "ref", "sha"},
	"github.update_release":                            []string{"owner", "repo", "releaseId"},
	"github.update_repository":                         []string{"owner", "repo"},
}

var githubRoutes = map[string]GithubRoute{
	"github.add_issue_assignees": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/issues/{issueNumber}/assignees",
		PathMap: map[string]string{
			"{issueNumber}": "issueNumber",
			"{owner}":       "owner",
			"{repo}":        "repo",
		},
		Body: []string{"assignees"},
	},
	"github.add_issue_labels": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/issues/{issueNumber}/labels",
		PathMap: map[string]string{
			"{issueNumber}": "issueNumber",
			"{owner}":       "owner",
			"{repo}":        "repo",
		},
		Body: []string{"labels"},
	},
	"github.add_repository_collaborator": {
		Method: "POST",
		Path:   "/github/add_repository_collaborator",
		Body:   []string{"owner", "repo", "username", "permission"},
	},
	"github.cancel_workflow_run": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/actions/runs/{runId}/cancel",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
			"{runId}": "runId",
		},
	},
	"github.check_pull_request_merged": {
		Method: "GET",
		Path:   "/github/check_pull_request_merged",
		Query:  []string{"owner", "repo", "pullNumber"},
	},
	"github.check_repository_starred": {
		Method: "GET",
		Path:   "/github/check_repository_starred",
		Query:  []string{"owner", "repo"},
	},
	"github.clear_issue_labels": {
		Method: "DELETE",
		Path:   "/repos/{owner}/{repo}/issues/{issueNumber}/labels",
		PathMap: map[string]string{
			"{issueNumber}": "issueNumber",
			"{owner}":       "owner",
			"{repo}":        "repo",
		},
	},
	"github.compare_commits": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/compare/{basehead}",
		PathMap: map[string]string{
			"{basehead}": "basehead",
			"{owner}":    "owner",
			"{repo}":     "repo",
		},
		Body: []string{"perPage", "page"},
	},
	"github.create_commit_comment": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/commits/{commitSha}/comments",
		PathMap: map[string]string{
			"{commitSha}": "commitSha",
			"{owner}":     "owner",
			"{repo}":      "repo",
		},
		Body: []string{"body", "path", "position"},
	},
	"github.create_commit_status": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/statuses/{sha}",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
			"{sha}":   "sha",
		},
		Body: []string{"state", "context", "targetUrl", "description"},
	},
	"github.create_issue": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/issues",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"title", "body", "assignees", "labels", "milestone"},
	},
	"github.create_issue_comment": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/issues/{issueNumber}/comments",
		PathMap: map[string]string{
			"{issueNumber}": "issueNumber",
			"{owner}":       "owner",
			"{repo}":        "repo",
		},
		Body: []string{"body"},
	},
	"github.create_issue_comment_reaction": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/issues/comments/{commentId}/reactions",
		PathMap: map[string]string{
			"{commentId}": "commentId",
			"{owner}":     "owner",
			"{repo}":      "repo",
		},
		Body: []string{"content"},
	},
	"github.create_issue_reaction": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/issues/{issueNumber}/reactions",
		PathMap: map[string]string{
			"{issueNumber}": "issueNumber",
			"{owner}":       "owner",
			"{repo}":        "repo",
		},
		Body: []string{"content"},
	},
	"github.create_label": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/labels",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"name", "color", "description"},
	},
	"github.create_milestone": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/milestones",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"title", "state", "description", "dueOn"},
	},
	"github.create_or_update_file": {
		Method: "POST",
		Path:   "/github/create_or_update_file",
		Body:   []string{"owner", "repo", "path", "message", "content", "contentBase64", "sha", "branch"},
	},
	"github.create_pull_request": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/pulls",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"title", "head", "base", "body", "draft", "maintainerCanModify"},
	},
	"github.create_pull_request_review": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/pulls/{pullNumber}/reviews",
		PathMap: map[string]string{
			"{owner}":      "owner",
			"{pullNumber}": "pullNumber",
			"{repo}":       "repo",
		},
		Body: []string{"body", "event", "commitId", "comments"},
	},
	"github.create_pull_request_review_comment": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/pulls/{pullNumber}/comments",
		PathMap: map[string]string{
			"{owner}":      "owner",
			"{pullNumber}": "pullNumber",
			"{repo}":       "repo",
		},
		Body: []string{"body", "commitId", "path", "line", "side", "startLine", "startSide"},
	},
	"github.create_ref": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/git/refs",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"ref", "sha"},
	},
	"github.create_release": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/releases",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"tagName", "targetCommitish", "name", "body", "draft", "prerelease", "generateReleaseNotes", "makeLatest"},
	},
	"github.create_repository": {
		Method: "POST",
		Path:   "/user/repos",
		Body:   []string{"name", "description", "homepage", "private", "autoInit", "hasIssues", "hasProjects", "hasWiki", "hasDiscussions", "gitignoreTemplate", "licenseTemplate"},
	},
	"github.delete_file": {
		Method: "POST",
		Path:   "/github/delete_file",
		Body:   []string{"owner", "repo", "path", "message", "sha", "branch"},
	},
	"github.delete_issue_comment": {
		Method: "DELETE",
		Path:   "/repos/{owner}/{repo}/issues/comments/{commentId}",
		PathMap: map[string]string{
			"{commentId}": "commentId",
			"{owner}":     "owner",
			"{repo}":      "repo",
		},
	},
	"github.delete_label": {
		Method: "DELETE",
		Path:   "/repos/{owner}/{repo}/labels/{name}",
		PathMap: map[string]string{
			"{name}":  "name",
			"{owner}": "owner",
			"{repo}":  "repo",
		},
	},
	"github.delete_milestone": {
		Method: "DELETE",
		Path:   "/repos/{owner}/{repo}/milestones/{milestoneNumber}",
		PathMap: map[string]string{
			"{milestoneNumber}": "milestoneNumber",
			"{owner}":           "owner",
			"{repo}":            "repo",
		},
	},
	"github.delete_pending_pull_request_review": {
		Method: "DELETE",
		Path:   "/repos/{owner}/{repo}/pulls/{pullNumber}/reviews/{reviewId}",
		PathMap: map[string]string{
			"{owner}":      "owner",
			"{pullNumber}": "pullNumber",
			"{repo}":       "repo",
			"{reviewId}":   "reviewId",
		},
	},
	"github.delete_pull_request_review_comment": {
		Method: "DELETE",
		Path:   "/repos/{owner}/{repo}/pulls/comments/{commentId}",
		PathMap: map[string]string{
			"{commentId}": "commentId",
			"{owner}":     "owner",
			"{repo}":      "repo",
		},
	},
	"github.delete_ref": {
		Method: "DELETE",
		Path:   "/repos/{owner}/{repo}/git/refs",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"ref"},
	},
	"github.delete_release": {
		Method: "DELETE",
		Path:   "/repos/{owner}/{repo}/releases/{releaseId}",
		PathMap: map[string]string{
			"{owner}":     "owner",
			"{releaseId}": "releaseId",
			"{repo}":      "repo",
		},
	},
	"github.delete_release_asset": {
		Method: "DELETE",
		Path:   "/repos/{owner}/{repo}/releases/assets/{assetId}",
		PathMap: map[string]string{
			"{assetId}": "assetId",
			"{owner}":   "owner",
			"{repo}":    "repo",
		},
	},
	"github.delete_repository": {
		Method: "DELETE",
		Path:   "/repos/{owner}/{repo}",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
	},
	"github.disable_workflow": {
		Method: "PUT",
		Path:   "/repos/{owner}/{repo}/actions/workflows/{workflowId}/disable",
		PathMap: map[string]string{
			"{owner}":      "owner",
			"{repo}":       "repo",
			"{workflowId}": "workflowId",
		},
	},
	"github.dismiss_pull_request_review": {
		Method: "PUT",
		Path:   "/repos/{owner}/{repo}/pulls/{pullNumber}/reviews/{reviewId}/dismissals",
		PathMap: map[string]string{
			"{owner}":      "owner",
			"{pullNumber}": "pullNumber",
			"{repo}":       "repo",
			"{reviewId}":   "reviewId",
		},
		Body: []string{"message"},
	},
	"github.dispatch_workflow": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/actions/workflows/{workflowId}/dispatches",
		PathMap: map[string]string{
			"{owner}":      "owner",
			"{repo}":       "repo",
			"{workflowId}": "workflowId",
		},
		Body: []string{"ref", "inputs"},
	},
	"github.download_workflow_artifact": {
		Method: "GET",
		Path:   "/github/download_workflow_artifact",
		Query:  []string{"owner", "repo", "artifactId", "fileName"},
	},
	"github.enable_workflow": {
		Method: "PUT",
		Path:   "/repos/{owner}/{repo}/actions/workflows/{workflowId}/enable",
		PathMap: map[string]string{
			"{owner}":      "owner",
			"{repo}":       "repo",
			"{workflowId}": "workflowId",
		},
	},
	"github.fork_repository": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/forks",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"organization", "name", "defaultBranchOnly"},
	},
	"github.generate_release_notes": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/releases/generate-notes",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"tagName", "targetCommitish", "previousTagName", "configurationFilePath"},
	},
	"github.get_branch": {
		Method: "GET",
		Path:   "/repos/{owner}/{repo}/branches/{branch}",
		PathMap: map[string]string{
			"{branch}": "branch",
			"{owner}":  "owner",
			"{repo}":   "repo",
		},
	},
	"github.get_commit": {
		Method: "GET",
		Path:   "/repos/{owner}/{repo}/commits/{ref}",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{ref}":   "ref",
			"{repo}":  "repo",
		},
	},
	"github.get_commit_statuses": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/commits/{ref}/statuses",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{ref}":   "ref",
			"{repo}":  "repo",
		},
		Body: []string{"perPage", "page"},
	},
	"github.get_current_user": {
		Method: "GET",
		Path:   "/user",
	},
	"github.get_file_contents": {
		Method: "GET",
		Path:   "/github/get_file_contents",
		Query:  []string{"owner", "repo", "path", "ref"},
	},
	"github.get_issue": {
		Method: "GET",
		Path:   "/repos/{owner}/{repo}/issues/{issueNumber}",
		PathMap: map[string]string{
			"{issueNumber}": "issueNumber",
			"{owner}":       "owner",
			"{repo}":        "repo",
		},
	},
	"github.get_issue_comment": {
		Method: "GET",
		Path:   "/repos/{owner}/{repo}/issues/comments/{commentId}",
		PathMap: map[string]string{
			"{commentId}": "commentId",
			"{owner}":     "owner",
			"{repo}":      "repo",
		},
	},
	"github.get_label": {
		Method: "GET",
		Path:   "/repos/{owner}/{repo}/labels/{name}",
		PathMap: map[string]string{
			"{name}":  "name",
			"{owner}": "owner",
			"{repo}":  "repo",
		},
	},
	"github.get_latest_release": {
		Method: "GET",
		Path:   "/repos/{owner}/{repo}/releases/latest",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
	},
	"github.get_milestone": {
		Method: "GET",
		Path:   "/repos/{owner}/{repo}/milestones/{milestoneNumber}",
		PathMap: map[string]string{
			"{milestoneNumber}": "milestoneNumber",
			"{owner}":           "owner",
			"{repo}":            "repo",
		},
	},
	"github.get_pull_request": {
		Method: "GET",
		Path:   "/repos/{owner}/{repo}/pulls/{pullNumber}",
		PathMap: map[string]string{
			"{owner}":      "owner",
			"{pullNumber}": "pullNumber",
			"{repo}":       "repo",
		},
	},
	"github.get_pull_request_review": {
		Method: "GET",
		Path:   "/repos/{owner}/{repo}/pulls/{pullNumber}/reviews/{reviewId}",
		PathMap: map[string]string{
			"{owner}":      "owner",
			"{pullNumber}": "pullNumber",
			"{repo}":       "repo",
			"{reviewId}":   "reviewId",
		},
	},
	"github.get_ref": {
		Method: "GET",
		Path:   "/repos/{owner}/{repo}/git/ref",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Query: []string{"ref"},
	},
	"github.get_release": {
		Method: "GET",
		Path:   "/repos/{owner}/{repo}/releases/{releaseId}",
		PathMap: map[string]string{
			"{owner}":     "owner",
			"{releaseId}": "releaseId",
			"{repo}":      "repo",
		},
	},
	"github.get_release_asset": {
		Method: "GET",
		Path:   "/repos/{owner}/{repo}/releases/assets/{assetId}",
		PathMap: map[string]string{
			"{assetId}": "assetId",
			"{owner}":   "owner",
			"{repo}":    "repo",
		},
	},
	"github.get_release_by_tag": {
		Method: "GET",
		Path:   "/repos/{owner}/{repo}/releases/tags/{tag}",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
			"{tag}":   "tag",
		},
	},
	"github.get_repository": {
		Method: "GET",
		Path:   "/repos/{owner}/{repo}",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
	},
	"github.get_repository_permission_for_user": {
		Method: "GET",
		Path:   "/repos/{owner}/{repo}/collaborators/{username}/permission",
		PathMap: map[string]string{
			"{owner}":    "owner",
			"{repo}":     "repo",
			"{username}": "username",
		},
	},
	"github.get_repository_readme": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/readme",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"ref"},
	},
	"github.get_user": {
		Method: "GET",
		Path:   "/users/{username}",
		PathMap: map[string]string{
			"{username}": "username",
		},
	},
	"github.get_workflow": {
		Method: "GET",
		Path:   "/repos/{owner}/{repo}/actions/workflows/{workflowId}",
		PathMap: map[string]string{
			"{owner}":      "owner",
			"{repo}":       "repo",
			"{workflowId}": "workflowId",
		},
	},
	"github.get_workflow_job_logs": {
		Method: "GET",
		Path:   "/repos/{owner}/{repo}/actions/jobs/{jobId}/logs",
		PathMap: map[string]string{
			"{jobId}": "jobId",
			"{owner}": "owner",
			"{repo}":  "repo",
		},
	},
	"github.get_workflow_run": {
		Method: "GET",
		Path:   "/repos/{owner}/{repo}/actions/runs/{runId}",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
			"{runId}": "runId",
		},
	},
	"github.list_assignees": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/assignees",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"perPage", "page"},
	},
	"github.list_authenticated_user_events": {
		Method: "GET",
		Path:   "/github/list_authenticated_user_events",
		Query:  []string{"username", "perPage", "page"},
	},
	"github.list_authenticated_user_received_events": {
		Method: "GET",
		Path:   "/github/list_authenticated_user_received_events",
		Query:  []string{"username", "perPage", "page"},
	},
	"github.list_branches": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/branches",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"protectedOnly", "perPage", "page"},
	},
	"github.list_check_runs_for_ref": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/commits/{ref}/check-runs",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{ref}":   "ref",
			"{repo}":  "repo",
		},
		Body: []string{"appId", "checkName", "filter", "status", "perPage", "page"},
	},
	"github.list_commit_comments": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/commits/{commitSha}/comments",
		PathMap: map[string]string{
			"{commitSha}": "commitSha",
			"{owner}":     "owner",
			"{repo}":      "repo",
		},
		Body: []string{"perPage", "page"},
	},
	"github.list_commits": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/commits",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"sha", "path", "author", "committer", "since", "until", "perPage", "page"},
	},
	"github.list_directory_contents": {
		Method: "GET",
		Path:   "/github/list_directory_contents",
		Query:  []string{"owner", "repo", "path", "ref"},
	},
	"github.list_issue_comments": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/issues/{issueNumber}/comments",
		PathMap: map[string]string{
			"{issueNumber}": "issueNumber",
			"{owner}":       "owner",
			"{repo}":        "repo",
		},
		Body: []string{"perPage", "page"},
	},
	"github.list_issue_events": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/issues/{issueNumber}/events",
		PathMap: map[string]string{
			"{issueNumber}": "issueNumber",
			"{owner}":       "owner",
			"{repo}":        "repo",
		},
		Body: []string{"perPage", "page"},
	},
	"github.list_issue_labels": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/issues/{issueNumber}/labels",
		PathMap: map[string]string{
			"{issueNumber}": "issueNumber",
			"{owner}":       "owner",
			"{repo}":        "repo",
		},
		Body: []string{"perPage", "page"},
	},
	"github.list_issue_timeline_events": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/issues/{issueNumber}/timeline",
		PathMap: map[string]string{
			"{issueNumber}": "issueNumber",
			"{owner}":       "owner",
			"{repo}":        "repo",
		},
		Body: []string{"perPage", "page"},
	},
	"github.list_matching_refs": {
		Method: "GET",
		Path:   "/repos/{owner}/{repo}/git/matching-refs/{ref}",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{ref}":   "ref",
			"{repo}":  "repo",
		},
	},
	"github.list_milestones": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/milestones",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"state", "sort", "direction", "perPage", "page"},
	},
	"github.list_my_repositories": {
		Method: "POST",
		Path:   "/installation/repositories",
		Body:   []string{"visibility", "sort", "direction", "perPage", "page"},
	},
	"github.list_my_starred_repositories": {
		Method: "POST",
		Path:   "/user/starred",
		Body:   []string{"sort", "direction", "perPage", "page"},
	},
	"github.list_organization_repositories": {
		Method: "POST",
		Path:   "/orgs/{org}/repos",
		PathMap: map[string]string{
			"{org}": "org",
		},
		Body: []string{"type", "sort", "direction", "perPage", "page"},
	},
	"github.list_public_events": {
		Method: "GET",
		Path:   "/github/list_public_events",
		Query:  []string{"perPage", "page"},
	},
	"github.list_pull_request_commits": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/pulls/{pullNumber}/commits",
		PathMap: map[string]string{
			"{owner}":      "owner",
			"{pullNumber}": "pullNumber",
			"{repo}":       "repo",
		},
		Body: []string{"perPage", "page"},
	},
	"github.list_pull_request_files": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/pulls/{pullNumber}/files",
		PathMap: map[string]string{
			"{owner}":      "owner",
			"{pullNumber}": "pullNumber",
			"{repo}":       "repo",
		},
		Body: []string{"perPage", "page"},
	},
	"github.list_pull_request_requested_reviewers": {
		Method: "GET",
		Path:   "/repos/{owner}/{repo}/pulls/{pullNumber}/requested_reviewers",
		PathMap: map[string]string{
			"{owner}":      "owner",
			"{pullNumber}": "pullNumber",
			"{repo}":       "repo",
		},
	},
	"github.list_pull_request_review_comments": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/pulls/{pullNumber}/comments",
		PathMap: map[string]string{
			"{owner}":      "owner",
			"{pullNumber}": "pullNumber",
			"{repo}":       "repo",
		},
		Body: []string{"sort", "direction", "since", "perPage", "page"},
	},
	"github.list_pull_request_reviews": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/pulls/{pullNumber}/reviews",
		PathMap: map[string]string{
			"{owner}":      "owner",
			"{pullNumber}": "pullNumber",
			"{repo}":       "repo",
		},
		Body: []string{"perPage", "page"},
	},
	"github.list_pull_requests": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/pulls",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"state", "head", "base", "sort", "direction", "perPage", "page"},
	},
	"github.list_pull_requests_associated_with_commit": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/commits/{commitSha}/pulls",
		PathMap: map[string]string{
			"{commitSha}": "commitSha",
			"{owner}":     "owner",
			"{repo}":      "repo",
		},
		Body: []string{"perPage", "page"},
	},
	"github.list_release_assets": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/releases/{releaseId}/assets",
		PathMap: map[string]string{
			"{owner}":     "owner",
			"{releaseId}": "releaseId",
			"{repo}":      "repo",
		},
		Body: []string{"perPage", "page"},
	},
	"github.list_releases": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/releases",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"perPage", "page"},
	},
	"github.list_repository_collaborators": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/collaborators",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"affiliation", "permission", "perPage", "page"},
	},
	"github.list_repository_contributors": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/contributors",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"anon", "perPage", "page"},
	},
	"github.list_repository_events": {
		Method: "GET",
		Path:   "/github/list_repository_events",
		Query:  []string{"owner", "repo", "perPage", "page"},
	},
	"github.list_repository_forks": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/forks",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"sort", "perPage", "page"},
	},
	"github.list_repository_issue_events": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/issues/events",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"perPage", "page"},
	},
	"github.list_repository_issues": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/issues",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"state", "labels", "sort", "direction", "since", "perPage", "page"},
	},
	"github.list_repository_labels": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/labels",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"perPage", "page"},
	},
	"github.list_repository_languages": {
		Method: "GET",
		Path:   "/repos/{owner}/{repo}/languages",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
	},
	"github.list_repository_stargazers": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/stargazers",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"perPage", "page"},
	},
	"github.list_repository_tags": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/tags",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"perPage", "page"},
	},
	"github.list_repository_topics": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/topics",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"perPage", "page"},
	},
	"github.list_repository_watchers": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/subscribers",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"perPage", "page"},
	},
	"github.list_repository_workflows": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/actions/workflows",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"perPage", "page"},
	},
	"github.list_user_public_events": {
		Method: "GET",
		Path:   "/github/list_user_public_events",
		Query:  []string{"username", "perPage", "page"},
	},
	"github.list_user_received_public_events": {
		Method: "GET",
		Path:   "/github/list_user_received_public_events",
		Query:  []string{"username", "perPage", "page"},
	},
	"github.list_user_repositories": {
		Method: "POST",
		Path:   "/users/{username}/repos",
		PathMap: map[string]string{
			"{username}": "username",
		},
		Body: []string{"type", "sort", "direction", "perPage", "page"},
	},
	"github.list_workflow_run_artifacts": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/actions/runs/{runId}/artifacts",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
			"{runId}": "runId",
		},
		Body: []string{"name", "perPage", "page"},
	},
	"github.list_workflow_run_jobs": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/actions/runs/{runId}/jobs",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
			"{runId}": "runId",
		},
		Body: []string{"filter", "perPage", "page"},
	},
	"github.list_workflow_runs": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/actions/runs",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"actor", "branch", "created", "checkSuiteId", "event", "headSha", "status", "excludePullRequests", "perPage", "page"},
	},
	"github.lock_issue": {
		Method: "PUT",
		Path:   "/repos/{owner}/{repo}/issues/{issueNumber}/lock",
		PathMap: map[string]string{
			"{issueNumber}": "issueNumber",
			"{owner}":       "owner",
			"{repo}":        "repo",
		},
		Body: []string{"lockReason"},
	},
	"github.merge_branch": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/merges",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"base", "head", "commitMessage"},
	},
	"github.merge_pull_request": {
		Method: "PUT",
		Path:   "/repos/{owner}/{repo}/pulls/{pullNumber}/merge",
		PathMap: map[string]string{
			"{owner}":      "owner",
			"{pullNumber}": "pullNumber",
			"{repo}":       "repo",
		},
		Body: []string{"commitTitle", "commitMessage", "sha", "mergeMethod"},
	},
	"github.remove_issue_assignees": {
		Method: "DELETE",
		Path:   "/repos/{owner}/{repo}/issues/{issueNumber}/assignees",
		PathMap: map[string]string{
			"{issueNumber}": "issueNumber",
			"{owner}":       "owner",
			"{repo}":        "repo",
		},
		Body: []string{"assignees"},
	},
	"github.remove_issue_label": {
		Method: "DELETE",
		Path:   "/repos/{owner}/{repo}/issues/{issueNumber}/labels/{label}",
		PathMap: map[string]string{
			"{issueNumber}": "issueNumber",
			"{label}":       "label",
			"{owner}":       "owner",
			"{repo}":        "repo",
		},
	},
	"github.remove_pull_request_reviewers": {
		Method: "DELETE",
		Path:   "/repos/{owner}/{repo}/pulls/{pullNumber}/requested_reviewers",
		PathMap: map[string]string{
			"{owner}":      "owner",
			"{pullNumber}": "pullNumber",
			"{repo}":       "repo",
		},
		Body: []string{"reviewers", "teamReviewers"},
	},
	"github.remove_repository_collaborator": {
		Method: "DELETE",
		Path:   "/repos/{owner}/{repo}/collaborators/{username}",
		PathMap: map[string]string{
			"{owner}":    "owner",
			"{repo}":     "repo",
			"{username}": "username",
		},
	},
	"github.rename_branch": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/branches/{branch}/rename",
		PathMap: map[string]string{
			"{branch}": "branch",
			"{owner}":  "owner",
			"{repo}":   "repo",
		},
		Body: []string{"newName"},
	},
	"github.replace_repository_topics": {
		Method: "PUT",
		Path:   "/repos/{owner}/{repo}/topics",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"names"},
	},
	"github.reply_pull_request_review_comment": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/pulls/{pullNumber}/comments/{commentId}/replies",
		PathMap: map[string]string{
			"{commentId}":  "commentId",
			"{owner}":      "owner",
			"{pullNumber}": "pullNumber",
			"{repo}":       "repo",
		},
		Body: []string{"body"},
	},
	"github.request_pull_request_reviewers": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/pulls/{pullNumber}/requested_reviewers",
		PathMap: map[string]string{
			"{owner}":      "owner",
			"{pullNumber}": "pullNumber",
			"{repo}":       "repo",
		},
		Body: []string{"reviewers", "teamReviewers"},
	},
	"github.rerequest_check_run": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/check-runs/{checkRunId}/rerequest",
		PathMap: map[string]string{
			"{checkRunId}": "checkRunId",
			"{owner}":      "owner",
			"{repo}":       "repo",
		},
	},
	"github.rerequest_check_suite": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/check-suites/{checkSuiteId}/rerequest",
		PathMap: map[string]string{
			"{checkSuiteId}": "checkSuiteId",
			"{owner}":        "owner",
			"{repo}":         "repo",
		},
	},
	"github.rerun_failed_jobs": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/actions/runs/{runId}/rerun-failed-jobs",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
			"{runId}": "runId",
		},
		Body: []string{"enableDebugLogging"},
	},
	"github.rerun_workflow": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/actions/runs/{runId}/rerun",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
			"{runId}": "runId",
		},
		Body: []string{"enableDebugLogging"},
	},
	"github.search_code": {
		Method: "POST",
		Path:   "/search/code",
		Query:  []string{"perPage", "page"},
		Body:   []string{"query", "sort", "order"},
	},
	"github.search_commits": {
		Method: "POST",
		Path:   "/search/commits",
		Query:  []string{"perPage", "page"},
		Body:   []string{"query", "sort", "order"},
	},
	"github.search_issues_and_pull_requests": {
		Method: "POST",
		Path:   "/search/issues",
		Query:  []string{"q", "perPage", "page"},
		Body:   []string{"query", "owner", "repo", "state", "label", "author", "assignee", "mentions", "language", "baseBranch", "headBranch", "isMerged", "type", "sort", "order"},
	},
	"github.search_labels": {
		Method: "POST",
		Path:   "/search/labels",
		Query:  []string{"perPage", "page"},
		Body:   []string{"repositoryId", "query", "sort", "order"},
	},
	"github.search_repositories": {
		Method: "POST",
		Path:   "/search/repositories",
		Query:  []string{"perPage", "page"},
		Body:   []string{"query", "sort", "order"},
	},
	"github.search_topics": {
		Method: "POST",
		Path:   "/search/topics",
		Query:  []string{"perPage", "page"},
		Body:   []string{"query"},
	},
	"github.search_users": {
		Method: "POST",
		Path:   "/search/users",
		Query:  []string{"perPage", "page"},
		Body:   []string{"query", "sort", "order"},
	},
	"github.set_issue_labels": {
		Method: "PUT",
		Path:   "/repos/{owner}/{repo}/issues/{issueNumber}/labels",
		PathMap: map[string]string{
			"{issueNumber}": "issueNumber",
			"{owner}":       "owner",
			"{repo}":        "repo",
		},
		Body: []string{"labels"},
	},
	"github.star_repository": {
		Method: "PUT",
		Path:   "/user/starred/{owner}/{repo}",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
	},
	"github.submit_pull_request_review": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/pulls/{pullNumber}/reviews/{reviewId}/events",
		PathMap: map[string]string{
			"{owner}":      "owner",
			"{pullNumber}": "pullNumber",
			"{repo}":       "repo",
			"{reviewId}":   "reviewId",
		},
		Body: []string{"event", "body"},
	},
	"github.sync_fork_branch_with_upstream": {
		Method: "POST",
		Path:   "/repos/{owner}/{repo}/merge-upstream",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"branch"},
	},
	"github.unlock_issue": {
		Method: "DELETE",
		Path:   "/repos/{owner}/{repo}/issues/{issueNumber}/lock",
		PathMap: map[string]string{
			"{issueNumber}": "issueNumber",
			"{owner}":       "owner",
			"{repo}":        "repo",
		},
	},
	"github.unstar_repository": {
		Method: "DELETE",
		Path:   "/user/starred/{owner}/{repo}",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
	},
	"github.update_issue": {
		Method: "PATCH",
		Path:   "/repos/{owner}/{repo}/issues/{issueNumber}",
		PathMap: map[string]string{
			"{issueNumber}": "issueNumber",
			"{owner}":       "owner",
			"{repo}":        "repo",
		},
		Body: []string{"title", "body", "state", "assignees", "labels", "milestone"},
	},
	"github.update_issue_comment": {
		Method: "PATCH",
		Path:   "/repos/{owner}/{repo}/issues/comments/{commentId}",
		PathMap: map[string]string{
			"{commentId}": "commentId",
			"{owner}":     "owner",
			"{repo}":      "repo",
		},
		Body: []string{"body"},
	},
	"github.update_label": {
		Method: "PATCH",
		Path:   "/repos/{owner}/{repo}/labels/{name}",
		PathMap: map[string]string{
			"{name}":  "name",
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"newName", "color", "description"},
	},
	"github.update_milestone": {
		Method: "PATCH",
		Path:   "/repos/{owner}/{repo}/milestones/{milestoneNumber}",
		PathMap: map[string]string{
			"{milestoneNumber}": "milestoneNumber",
			"{owner}":           "owner",
			"{repo}":            "repo",
		},
		Body: []string{"title", "state", "description", "dueOn"},
	},
	"github.update_pull_request": {
		Method: "PATCH",
		Path:   "/repos/{owner}/{repo}/pulls/{pullNumber}",
		PathMap: map[string]string{
			"{owner}":      "owner",
			"{pullNumber}": "pullNumber",
			"{repo}":       "repo",
		},
		Body: []string{"title", "body", "state", "base", "maintainerCanModify"},
	},
	"github.update_pull_request_branch": {
		Method: "PUT",
		Path:   "/repos/{owner}/{repo}/pulls/{pullNumber}/update-branch",
		PathMap: map[string]string{
			"{owner}":      "owner",
			"{pullNumber}": "pullNumber",
			"{repo}":       "repo",
		},
		Body: []string{"expectedHeadSha"},
	},
	"github.update_pull_request_review_comment": {
		Method: "PATCH",
		Path:   "/repos/{owner}/{repo}/pulls/comments/{commentId}",
		PathMap: map[string]string{
			"{commentId}": "commentId",
			"{owner}":     "owner",
			"{repo}":      "repo",
		},
		Body: []string{"body"},
	},
	"github.update_ref": {
		Method: "PATCH",
		Path:   "/repos/{owner}/{repo}/git/refs",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"ref", "sha", "force"},
	},
	"github.update_release": {
		Method: "PATCH",
		Path:   "/repos/{owner}/{repo}/releases/{releaseId}",
		PathMap: map[string]string{
			"{owner}":     "owner",
			"{releaseId}": "releaseId",
			"{repo}":      "repo",
		},
		Body: []string{"tagName", "targetCommitish", "name", "body", "draft", "prerelease", "makeLatest"},
	},
	"github.update_repository": {
		Method: "PATCH",
		Path:   "/repos/{owner}/{repo}",
		PathMap: map[string]string{
			"{owner}": "owner",
			"{repo}":  "repo",
		},
		Body: []string{"name", "description", "homepage", "private", "visibility", "defaultBranch", "hasIssues", "hasProjects", "hasWiki", "hasDiscussions", "allowSquashMerge", "allowMergeCommit", "allowRebaseMerge", "allowAutoMerge", "deleteBranchOnMerge", "archived"},
	},
}

type GithubExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGithubExecutor() *GithubExecutor {
	return &GithubExecutor{client: http.DefaultClient, baseURL: githubAPIBaseURL}
}

func (e *GithubExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := githubRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, _, err := providers.ProviderOAuthCredential(req.Credentials, "GitHub")
	if err != nil {
		return nil, err
	}

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range githubRequiredFields[req.ActionID] {
		if err := githubRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := githubRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := githubPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := githubPathValue(input, key)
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
	headers := map[string]string{"accept": "application/json", "authorization": tokenType + " " + secret}
	headers["accept"] = "application/vnd.github+json"
	headers["x-github-api-version"] = "2022-11-28"

	body, err := githubBuildBody(input, route, secret)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}

	if body != nil {
		headers["content-type"] = "application/json"
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: method, URL: target, Headers: headers, Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderRedactError(githubStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "GitHub"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "GitHub"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	return payload, nil
}

func githubBuildBody(input map[string]any, route GithubRoute, secret string) (any, error) {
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

func githubRequireField(input map[string]any, name string) error {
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

func githubPathValue(input map[string]any, name string) (string, error) {
	if err := githubRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func githubStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
