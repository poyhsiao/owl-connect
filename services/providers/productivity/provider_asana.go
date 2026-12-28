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

const asanaAPIBaseURL = "https://app.asana.com/api/1.0"

type AsanaRoute struct {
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

var asanaRequiredFields = map[string][]string{
	"asana.add_project_custom_field":           []string{"projectId", "customFieldId"},
	"asana.add_project_followers":              []string{"projectId", "followers"},
	"asana.add_project_members":                []string{"projectId", "members"},
	"asana.add_section_task":                   []string{"sectionId", "taskId"},
	"asana.add_task_dependencies":              []string{"taskId", "dependencyIds"},
	"asana.add_task_dependents":                []string{"taskId", "dependentIds"},
	"asana.add_task_followers":                 []string{"taskId", "followerIds"},
	"asana.add_task_project":                   []string{"taskId", "projectId"},
	"asana.add_task_tag":                       []string{"taskId", "tagId"},
	"asana.add_team_user":                      []string{"teamId", "user"},
	"asana.add_workspace_user":                 []string{"workspaceId", "user"},
	"asana.create_attachment":                  []string{"parentId"},
	"asana.create_custom_field":                []string{"workspaceId", "resourceSubtype", "name"},
	"asana.create_custom_field_enum_option":    []string{"customFieldId", "name"},
	"asana.create_project":                     []string{"name"},
	"asana.create_project_section":             []string{"projectId", "name"},
	"asana.create_subtask":                     []string{"taskId", "name"},
	"asana.create_tag":                         []string{"workspaceId", "name"},
	"asana.create_task":                        []string{"name"},
	"asana.create_task_story":                  []string{"taskId"},
	"asana.create_team":                        []string{"organizationId", "name"},
	"asana.create_team_project":                []string{"teamId", "name"},
	"asana.create_workspace_project":           []string{"workspaceId", "name"},
	"asana.create_workspace_tag":               []string{"workspaceId", "name"},
	"asana.delete_attachment":                  []string{"attachmentId"},
	"asana.delete_custom_field":                []string{"customFieldId"},
	"asana.delete_project":                     []string{"projectId"},
	"asana.delete_section":                     []string{"sectionId"},
	"asana.delete_story":                       []string{"storyId"},
	"asana.delete_tag":                         []string{"tagId"},
	"asana.delete_task":                        []string{"taskId"},
	"asana.duplicate_project":                  []string{"projectId", "name"},
	"asana.duplicate_task":                     []string{"taskId"},
	"asana.get_attachment":                     []string{"attachmentId"},
	"asana.get_custom_field":                   []string{"customFieldId"},
	"asana.get_project":                        []string{"projectId"},
	"asana.get_project_task_counts":            []string{"projectId"},
	"asana.get_section":                        []string{"sectionId"},
	"asana.get_story":                          []string{"storyId"},
	"asana.get_tag":                            []string{"tagId"},
	"asana.get_task":                           []string{"taskId"},
	"asana.get_task_by_custom_id":              []string{"workspaceId", "customId"},
	"asana.get_team":                           []string{"teamId"},
	"asana.get_user":                           []string{"userId"},
	"asana.get_workspace":                      []string{"workspaceId"},
	"asana.get_workspace_events":               []string{"workspaceId"},
	"asana.get_workspace_user":                 []string{"workspaceId", "userId"},
	"asana.insert_custom_field_enum_option":    []string{"customFieldId", "enumOptionId"},
	"asana.insert_project_section":             []string{"projectId", "sectionId"},
	"asana.list_attachments":                   []string{"parentId"},
	"asana.list_project_custom_field_settings": []string{"projectId"},
	"asana.list_project_sections":              []string{"projectId"},
	"asana.list_project_tasks":                 []string{"projectId"},
	"asana.list_projects":                      nil,
	"asana.list_section_tasks":                 []string{"sectionId"},
	"asana.list_subtasks":                      []string{"taskId"},
	"asana.list_tag_tasks":                     []string{"tagId"},
	"asana.list_tags":                          nil,
	"asana.list_task_dependencies":             []string{"taskId"},
	"asana.list_task_dependents":               []string{"taskId"},
	"asana.list_task_projects":                 []string{"taskId"},
	"asana.list_task_stories":                  []string{"taskId"},
	"asana.list_task_tags":                     []string{"taskId"},
	"asana.list_tasks":                         nil,
	"asana.list_team_custom_field_settings":    []string{"teamId"},
	"asana.list_team_projects":                 []string{"teamId"},
	"asana.list_team_users":                    []string{"teamId"},
	"asana.list_user_favorites":                []string{"userId", "workspaceId", "resourceType"},
	"asana.list_user_task_list_tasks":          []string{"userTaskListId"},
	"asana.list_user_teams":                    []string{"userId", "organizationId"},
	"asana.list_users":                         nil,
	"asana.list_workspace_custom_fields":       []string{"workspaceId"},
	"asana.list_workspace_projects":            []string{"workspaceId"},
	"asana.list_workspace_tags":                []string{"workspaceId"},
	"asana.list_workspace_teams":               []string{"workspaceId"},
	"asana.list_workspace_users":               []string{"workspaceId"},
	"asana.list_workspaces":                    nil,
	"asana.remove_project_custom_field":        []string{"projectId", "customFieldId"},
	"asana.remove_project_followers":           []string{"projectId", "followers"},
	"asana.remove_project_members":             []string{"projectId", "members"},
	"asana.remove_task_dependencies":           []string{"taskId", "dependencyIds"},
	"asana.remove_task_dependents":             []string{"taskId", "dependentIds"},
	"asana.remove_task_followers":              []string{"taskId", "followerIds"},
	"asana.remove_task_project":                []string{"taskId", "projectId"},
	"asana.remove_task_tag":                    []string{"taskId", "tagId"},
	"asana.remove_team_user":                   []string{"teamId", "user"},
	"asana.remove_workspace_user":              []string{"workspaceId", "user"},
	"asana.search_workspace_projects":          []string{"workspaceId"},
	"asana.search_workspace_tasks":             []string{"workspaceId"},
	"asana.set_task_parent":                    []string{"taskId", "parentId"},
	"asana.update_custom_field":                []string{"customFieldId"},
	"asana.update_custom_field_enum_option":    []string{"enumOptionId"},
	"asana.update_project":                     []string{"projectId"},
	"asana.update_section":                     []string{"sectionId", "name"},
	"asana.update_story":                       []string{"storyId"},
	"asana.update_tag":                         []string{"tagId"},
	"asana.update_task":                        []string{"taskId"},
	"asana.update_team":                        []string{"teamId"},
	"asana.update_user":                        []string{"userId"},
	"asana.update_workspace":                   []string{"workspaceId", "name"},
	"asana.update_workspace_user":              []string{"workspaceId", "userId"},
}

var asanaRoutes = map[string]AsanaRoute{
	"asana.add_project_custom_field": {
		Method:   "POST",
		Path:     "/projects/{projectId}/addCustomFieldSetting",
		PathKeys: []string{"projectId"},
		Body:     []string{"customFieldId", "isImportant", "insertBefore", "insertAfter"},
	},
	"asana.add_project_followers": {
		Method:   "POST",
		Path:     "/projects/{projectId}/addFollowers",
		PathKeys: []string{"projectId"},
		Body:     []string{"followers"},
		QueryCSV: []string{"followers"},
	},
	"asana.add_project_members": {
		Method:   "POST",
		Path:     "/projects/{projectId}/addMembers",
		PathKeys: []string{"projectId"},
		Body:     []string{"members"},
		QueryCSV: []string{"members"},
	},
	"asana.add_section_task": {
		Method:   "POST",
		Path:     "/sections/{sectionId}/addTask",
		PathKeys: []string{"sectionId"},
		Body:     []string{"taskId", "insertBefore", "insertAfter"},
	},
	"asana.add_task_dependencies": {
		Method:   "POST",
		Path:     "/tasks/{taskId}/addDependencies",
		PathKeys: []string{"taskId"},
		Body:     []string{"dependencyIds"},
		QueryCSV: []string{"dependencyIds"},
	},
	"asana.add_task_dependents": {
		Method:   "POST",
		Path:     "/tasks/{taskId}/addDependents",
		PathKeys: []string{"taskId"},
		Body:     []string{"dependentIds"},
		QueryCSV: []string{"dependentIds"},
	},
	"asana.add_task_followers": {
		Method:   "POST",
		Path:     "/tasks/{taskId}/addFollowers",
		PathKeys: []string{"taskId"},
		Body:     []string{"followerIds"},
		QueryCSV: []string{"followerIds"},
	},
	"asana.add_task_project": {
		Method:   "POST",
		Path:     "/tasks/{taskId}/addProject",
		PathKeys: []string{"taskId"},
		Body:     []string{"projectId", "sectionId", "insertBefore", "insertAfter"},
	},
	"asana.add_task_tag": {
		Method:   "POST",
		Path:     "/tasks/{taskId}/addTag",
		PathKeys: []string{"taskId"},
		Body:     []string{"tagId"},
	},
	"asana.add_team_user": {
		Method:   "POST",
		Path:     "/teams/{teamId}/addUser",
		PathKeys: []string{"teamId"},
		Body:     []string{"user"},
	},
	"asana.add_workspace_user": {
		Method:   "POST",
		Path:     "/workspaces/{workspaceId}/addUser",
		PathKeys: []string{"workspaceId"},
		Body:     []string{"user"},
	},
	"asana.create_attachment": {
		Method: "POST",
		Path:   "/attachments",
		Body:   []string{"parentId", "externalUrl", "name"},
	},
	"asana.create_custom_field": {
		Method: "POST",
		Path:   "/custom_fields",
		Body:   []string{"name", "description", "precision", "format", "currencyCode", "customLabel", "customLabelPosition", "hasNotificationsEnabled", "inputRestrictions", "workspaceId", "resourceSubtype", "enumOptions", "ownedByApp"},
	},
	"asana.create_custom_field_enum_option": {
		Method:   "POST",
		Path:     "/custom_fields/{customFieldId}/enum_options",
		PathKeys: []string{"customFieldId"},
		Body:     []string{"name", "color", "enabled", "insertBeforeId", "insertAfterId"},
	},
	"asana.create_project": {
		Method: "POST",
		Path:   "/projects",
		Body:   []string{"name", "archived", "color", "icon", "notes", "htmlNotes", "dueOn", "startOn", "defaultView", "privacySetting", "defaultAccessLevel", "minimumAccessLevelForCustomization", "minimumAccessLevelForSharing", "customFields", "owner", "followers", "workspaceId", "teamId"},
	},
	"asana.create_project_section": {
		Method:   "POST",
		Path:     "/projects/{projectId}/sections",
		PathKeys: []string{"projectId"},
		Body:     []string{"name", "insertBefore", "insertAfter"},
	},
	"asana.create_subtask": {
		Method:   "POST",
		Path:     "/tasks/{taskId}/subtasks",
		PathKeys: []string{"taskId"},
		Body:     []string{"name", "notes", "htmlNotes", "assignee", "assigneeSectionId", "completed", "dueOn", "dueAt", "startOn", "startAt", "approvalStatus", "resourceSubtype", "customFields", "liked", "followerIds", "tagIds"},
	},
	"asana.create_tag": {
		Method: "POST",
		Path:   "/tags",
		Body:   []string{"workspaceId", "name", "color", "notes", "followerIds"},
	},
	"asana.create_task": {
		Method: "POST",
		Path:   "/tasks",
		Body:   []string{"name", "notes", "htmlNotes", "assignee", "assigneeSectionId", "completed", "dueOn", "dueAt", "startOn", "startAt", "approvalStatus", "resourceSubtype", "customFields", "liked", "projectId", "projectIds", "workspaceId", "parentId", "followerIds", "tagIds"},
	},
	"asana.create_task_story": {
		Method:   "POST",
		Path:     "/tasks/{taskId}/stories",
		PathKeys: []string{"taskId"},
		Body:     []string{"text", "htmlText", "isPinned", "stickerName"},
	},
	"asana.create_team": {
		Method:   "POST",
		Path:     "/organizations/{organizationId}/teams",
		PathKeys: []string{"organizationId"},
		Body:     []string{"name", "description", "htmlDescription", "visibility", "editTeamNameOrDescriptionAccessLevel", "editTeamVisibilityOrTrashTeamAccessLevel", "memberInviteManagementAccessLevel", "guestInviteManagementAccessLevel", "joinRequestManagementAccessLevel", "teamMemberRemovalAccessLevel", "teamContentManagementAccessLevel", "endorsed"},
	},
	"asana.create_team_project": {
		Method:   "POST",
		Path:     "/teams/{teamId}/projects",
		PathKeys: []string{"teamId"},
		Body:     []string{"name", "archived", "color", "icon", "notes", "htmlNotes", "dueOn", "startOn", "defaultView", "privacySetting", "defaultAccessLevel", "minimumAccessLevelForCustomization", "minimumAccessLevelForSharing", "customFields", "owner", "followers"},
	},
	"asana.create_workspace_project": {
		Method:   "POST",
		Path:     "/workspaces/{workspaceId}/projects",
		PathKeys: []string{"workspaceId"},
		Body:     []string{"name", "archived", "color", "icon", "notes", "htmlNotes", "dueOn", "startOn", "defaultView", "privacySetting", "defaultAccessLevel", "minimumAccessLevelForCustomization", "minimumAccessLevelForSharing", "customFields", "owner", "followers"},
	},
	"asana.create_workspace_tag": {
		Method:   "POST",
		Path:     "/workspaces/{workspaceId}/tags",
		PathKeys: []string{"workspaceId"},
		Body:     []string{"name", "color", "notes", "followerIds"},
	},
	"asana.delete_attachment": {
		Method:   "DELETE",
		Path:     "/attachments/{attachmentId}",
		PathKeys: []string{"attachmentId"},
	},
	"asana.delete_custom_field": {
		Method:   "DELETE",
		Path:     "/custom_fields/{customFieldId}",
		PathKeys: []string{"customFieldId"},
	},
	"asana.delete_project": {
		Method:   "DELETE",
		Path:     "/projects/{projectId}",
		PathKeys: []string{"projectId"},
	},
	"asana.delete_section": {
		Method:   "DELETE",
		Path:     "/sections/{sectionId}",
		PathKeys: []string{"sectionId"},
	},
	"asana.delete_story": {
		Method:   "DELETE",
		Path:     "/stories/{storyId}",
		PathKeys: []string{"storyId"},
	},
	"asana.delete_tag": {
		Method:   "DELETE",
		Path:     "/tags/{tagId}",
		PathKeys: []string{"tagId"},
	},
	"asana.delete_task": {
		Method:   "DELETE",
		Path:     "/tasks/{taskId}",
		PathKeys: []string{"taskId"},
	},
	"asana.duplicate_project": {
		Method:   "POST",
		Path:     "/projects/{projectId}/duplicate",
		PathKeys: []string{"projectId"},
		Body:     []string{"name", "include"},
	},
	"asana.duplicate_task": {
		Method:   "POST",
		Path:     "/tasks/{taskId}/duplicate",
		PathKeys: []string{"taskId"},
		Body:     []string{"name", "include"},
	},
	"asana.get_attachment": {
		Method:   "GET",
		Path:     "/attachments/{attachmentId}",
		PathKeys: []string{"attachmentId"},
		Query:    []string{"includeFields"},
	},
	"asana.get_custom_field": {
		Method:   "GET",
		Path:     "/custom_fields/{customFieldId}",
		PathKeys: []string{"customFieldId"},
		Query:    []string{"includeFields"},
	},
	"asana.get_project": {
		Method:   "GET",
		Path:     "/projects/{projectId}",
		PathKeys: []string{"projectId"},
		Query:    []string{"includeFields"},
	},
	"asana.get_project_task_counts": {
		Method:   "GET",
		Path:     "/projects/{projectId}/task_counts",
		PathKeys: []string{"projectId"},
		Query:    []string{"includeFields"},
	},
	"asana.get_section": {
		Method:   "GET",
		Path:     "/sections/{sectionId}",
		PathKeys: []string{"sectionId"},
		Query:    []string{"includeFields"},
	},
	"asana.get_story": {
		Method:   "GET",
		Path:     "/stories/{storyId}",
		PathKeys: []string{"storyId"},
		Query:    []string{"includeFields"},
	},
	"asana.get_tag": {
		Method:   "GET",
		Path:     "/tags/{tagId}",
		PathKeys: []string{"tagId"},
		Query:    []string{"includeFields"},
	},
	"asana.get_task": {
		Method:   "GET",
		Path:     "/tasks/{taskId}",
		PathKeys: []string{"taskId"},
		Query:    []string{"includeFields"},
	},
	"asana.get_task_by_custom_id": {
		Method:   "GET",
		Path:     "/workspaces/{workspaceId}/tasks/custom_id:{customId}",
		PathKeys: []string{"workspaceId", "customId"},
	},
	"asana.get_team": {
		Method:   "GET",
		Path:     "/teams/{teamId}",
		PathKeys: []string{"teamId"},
		Query:    []string{"includeFields"},
	},
	"asana.get_user": {
		Method:   "GET",
		Path:     "/users/{userId}",
		PathKeys: []string{"userId"},
		Query:    []string{"workspaceId", "includeFields"},
	},
	"asana.get_workspace": {
		Method:   "GET",
		Path:     "/workspaces/{workspaceId}",
		PathKeys: []string{"workspaceId"},
		Query:    []string{"includeFields"},
	},
	"asana.get_workspace_events": {
		Method:   "GET",
		Path:     "/workspaces/{workspaceId}/events",
		PathKeys: []string{"workspaceId"},
		Query:    []string{"sync"},
	},
	"asana.get_workspace_user": {
		Method:   "GET",
		Path:     "/workspaces/{workspaceId}/users/{userId}",
		PathKeys: []string{"workspaceId", "userId"},
		Query:    []string{"includeFields"},
	},
	"asana.insert_custom_field_enum_option": {
		Method:   "POST",
		Path:     "/custom_fields/{customFieldId}/enum_options/insert",
		PathKeys: []string{"customFieldId"},
		Body:     []string{"enumOptionId", "beforeEnumOptionId", "afterEnumOptionId"},
	},
	"asana.insert_project_section": {
		Method:   "POST",
		Path:     "/projects/{projectId}/sections/insert",
		PathKeys: []string{"projectId"},
		Body:     []string{"sectionId", "beforeSectionId", "afterSectionId"},
	},
	"asana.list_attachments": {
		Method: "GET",
		Path:   "/attachments",
		Query:  []string{"parent", "limit", "cursor", "includeFields"},
	},
	"asana.list_project_custom_field_settings": {
		Method:   "GET",
		Path:     "/projects/{projectId}/custom_field_settings",
		PathKeys: []string{"projectId"},
		Query:    []string{"limit", "cursor", "includeFields"},
	},
	"asana.list_project_sections": {
		Method:   "GET",
		Path:     "/projects/{projectId}/sections",
		PathKeys: []string{"projectId"},
		Query:    []string{"limit", "cursor", "includeFields"},
	},
	"asana.list_project_tasks": {
		Method:   "GET",
		Path:     "/projects/{projectId}/tasks",
		PathKeys: []string{"projectId"},
		Query:    []string{"completedSince", "limit", "cursor", "includeFields"},
	},
	"asana.list_projects": {
		Method: "GET",
		Path:   "/projects",
		Query:  []string{"workspaceId", "teamId", "archived", "limit", "cursor", "includeFields"},
	},
	"asana.list_section_tasks": {
		Method:   "GET",
		Path:     "/sections/{sectionId}/tasks",
		PathKeys: []string{"sectionId"},
		Query:    []string{"completedSince", "limit", "cursor", "includeFields"},
	},
	"asana.list_subtasks": {
		Method:   "GET",
		Path:     "/tasks/{taskId}/subtasks",
		PathKeys: []string{"taskId"},
		Query:    []string{"limit", "cursor", "includeFields"},
	},
	"asana.list_tag_tasks": {
		Method:   "GET",
		Path:     "/tags/{tagId}/tasks",
		PathKeys: []string{"tagId"},
		Query:    []string{"limit", "cursor", "includeFields"},
	},
	"asana.list_tags": {
		Method: "GET",
		Path:   "/tags",
		Query:  []string{"workspaceId", "limit", "cursor", "includeFields"},
	},
	"asana.list_task_dependencies": {
		Method:   "GET",
		Path:     "/tasks/{taskId}/dependencies",
		PathKeys: []string{"taskId"},
		Query:    []string{"limit", "cursor", "includeFields"},
	},
	"asana.list_task_dependents": {
		Method:   "GET",
		Path:     "/tasks/{taskId}/dependents",
		PathKeys: []string{"taskId"},
		Query:    []string{"limit", "cursor", "includeFields"},
	},
	"asana.list_task_projects": {
		Method:   "GET",
		Path:     "/tasks/{taskId}/projects",
		PathKeys: []string{"taskId"},
		Query:    []string{"limit", "cursor", "includeFields"},
	},
	"asana.list_task_stories": {
		Method:   "GET",
		Path:     "/tasks/{taskId}/stories",
		PathKeys: []string{"taskId"},
		Query:    []string{"limit", "cursor", "includeFields"},
	},
	"asana.list_task_tags": {
		Method:   "GET",
		Path:     "/tasks/{taskId}/tags",
		PathKeys: []string{"taskId"},
		Query:    []string{"limit", "cursor", "includeFields"},
	},
	"asana.list_tasks": {
		Method: "GET",
		Path:   "/tasks",
		Query:  []string{"assignee", "projectId", "sectionId", "workspaceId", "completedSince", "modifiedSince", "limit", "cursor", "includeFields"},
	},
	"asana.list_team_custom_field_settings": {
		Method:   "GET",
		Path:     "/teams/{teamId}/custom_field_settings",
		PathKeys: []string{"teamId"},
		Query:    []string{"includeFields"},
	},
	"asana.list_team_projects": {
		Method:   "GET",
		Path:     "/teams/{teamId}/projects",
		PathKeys: []string{"teamId"},
		Query:    []string{"archived", "limit", "cursor", "includeFields"},
	},
	"asana.list_team_users": {
		Method:   "GET",
		Path:     "/teams/{teamId}/users",
		PathKeys: []string{"teamId"},
		Query:    []string{"cursor", "includeFields"},
	},
	"asana.list_user_favorites": {
		Method:   "GET",
		Path:     "/users/{userId}/favorites",
		PathKeys: []string{"userId"},
		Query:    []string{"workspaceId", "resourceType", "limit", "cursor", "includeFields"},
	},
	"asana.list_user_task_list_tasks": {
		Method:   "GET",
		Path:     "/user_task_lists/{userTaskListId}/tasks",
		PathKeys: []string{"userTaskListId"},
		Query:    []string{"completedSince", "limit", "cursor", "includeFields"},
	},
	"asana.list_user_teams": {
		Method:   "GET",
		Path:     "/users/{userId}/teams",
		PathKeys: []string{"userId"},
		Query:    []string{"organizationId", "limit", "cursor", "includeFields"},
	},
	"asana.list_users": {
		Method: "GET",
		Path:   "/users",
		Query:  []string{"workspaceId", "teamId", "limit", "cursor", "includeFields"},
	},
	"asana.list_workspace_custom_fields": {
		Method:   "GET",
		Path:     "/workspaces/{workspaceId}/custom_fields",
		PathKeys: []string{"workspaceId"},
		Query:    []string{"limit", "cursor", "includeFields"},
	},
	"asana.list_workspace_projects": {
		Method:   "GET",
		Path:     "/workspaces/{workspaceId}/projects",
		PathKeys: []string{"workspaceId"},
		Query:    []string{"archived", "limit", "cursor", "includeFields"},
	},
	"asana.list_workspace_tags": {
		Method:   "GET",
		Path:     "/workspaces/{workspaceId}/tags",
		PathKeys: []string{"workspaceId"},
		Query:    []string{"limit", "cursor", "includeFields"},
	},
	"asana.list_workspace_teams": {
		Method:   "GET",
		Path:     "/workspaces/{workspaceId}/teams",
		PathKeys: []string{"workspaceId"},
		Query:    []string{"limit", "cursor", "includeFields"},
	},
	"asana.list_workspace_users": {
		Method:   "GET",
		Path:     "/workspaces/{workspaceId}/users",
		PathKeys: []string{"workspaceId"},
		Query:    []string{"cursor", "includeFields"},
	},
	"asana.list_workspaces": {
		Method: "GET",
		Path:   "/workspaces",
		Query:  []string{"limit", "cursor", "includeFields"},
	},
	"asana.remove_project_custom_field": {
		Method:   "POST",
		Path:     "/projects/{projectId}/removeCustomFieldSetting",
		PathKeys: []string{"projectId"},
		Body:     []string{"customFieldId"},
	},
	"asana.remove_project_followers": {
		Method:   "POST",
		Path:     "/projects/{projectId}/removeFollowers",
		PathKeys: []string{"projectId"},
		Body:     []string{"followers"},
		QueryCSV: []string{"followers"},
	},
	"asana.remove_project_members": {
		Method:   "POST",
		Path:     "/projects/{projectId}/removeMembers",
		PathKeys: []string{"projectId"},
		Body:     []string{"members"},
		QueryCSV: []string{"members"},
	},
	"asana.remove_task_dependencies": {
		Method:   "POST",
		Path:     "/tasks/{taskId}/removeDependencies",
		PathKeys: []string{"taskId"},
		Body:     []string{"dependencyIds"},
		QueryCSV: []string{"dependencyIds"},
	},
	"asana.remove_task_dependents": {
		Method:   "POST",
		Path:     "/tasks/{taskId}/removeDependents",
		PathKeys: []string{"taskId"},
		Body:     []string{"dependentIds"},
		QueryCSV: []string{"dependentIds"},
	},
	"asana.remove_task_followers": {
		Method:   "POST",
		Path:     "/tasks/{taskId}/removeFollowers",
		PathKeys: []string{"taskId"},
		Body:     []string{"followerIds"},
		QueryCSV: []string{"followerIds"},
	},
	"asana.remove_task_project": {
		Method:   "POST",
		Path:     "/tasks/{taskId}/removeProject",
		PathKeys: []string{"taskId"},
		Body:     []string{"projectId"},
	},
	"asana.remove_task_tag": {
		Method:   "POST",
		Path:     "/tasks/{taskId}/removeTag",
		PathKeys: []string{"taskId"},
		Body:     []string{"tagId"},
	},
	"asana.remove_team_user": {
		Method:   "POST",
		Path:     "/teams/{teamId}/removeUser",
		PathKeys: []string{"teamId"},
		Body:     []string{"user"},
	},
	"asana.remove_workspace_user": {
		Method:   "POST",
		Path:     "/workspaces/{workspaceId}/removeUser",
		PathKeys: []string{"workspaceId"},
		Body:     []string{"user"},
	},
	"asana.search_workspace_projects": {
		Method:   "POST",
		Path:     "/workspaces/{workspaceId}/projects/search",
		PathKeys: []string{"workspaceId"},
		Body:     []string{"text", "sortBy", "sortAscending", "completed", "limit", "teamIds", "ownerIds", "memberIds", "excludedMemberIds", "portfolioIds", "completedOn", "completedOnBefore", "completedOnAfter", "completedAtBefore", "completedAtAfter", "createdOn", "createdOnBefore", "createdOnAfter", "createdAtBefore", "createdAtAfter", "dueOn", "dueOnBefore", "dueOnAfter", "dueAtBefore", "dueAtAfter", "startOn", "startOnBefore", "startOnAfter", "customFieldFilters", "includeFields"},
	},
	"asana.search_workspace_tasks": {
		Method:   "POST",
		Path:     "/workspaces/{workspaceId}/tasks/search",
		PathKeys: []string{"workspaceId"},
		Body:     []string{"text", "resourceSubtype", "assigneeIds", "excludedAssigneeIds", "portfolioIds", "projectIds", "excludedProjectIds", "allProjectIds", "sectionIds", "excludedSectionIds", "allSectionIds", "tagIds", "excludedTagIds", "allTagIds", "teamIds", "followerIds", "excludedFollowerIds", "creatorIds", "excludedCreatorIds", "assignedByIds", "excludedAssignedByIds", "excludedLikerIds", "excludedCommenterIds", "dueOn", "dueOnBefore", "dueOnAfter", "dueAtBefore", "dueAtAfter", "startOn", "startOnBefore", "startOnAfter", "createdOn", "createdOnBefore", "createdOnAfter", "createdAtBefore", "createdAtAfter", "completedOn", "completedOnBefore", "completedOnAfter", "completedAtBefore", "completedAtAfter", "modifiedOn", "modifiedOnBefore", "modifiedOnAfter", "modifiedAtBefore", "modifiedAtAfter", "isBlocking", "isBlocked", "hasAttachment", "completed", "limit", "cursor", "includeFields"},
	},
	"asana.set_task_parent": {
		Method:   "POST",
		Path:     "/tasks/{taskId}/setParent",
		PathKeys: []string{"taskId"},
		Body:     []string{"parentId", "insertBefore", "insertAfter"},
	},
	"asana.update_custom_field": {
		Method:   "PUT",
		Path:     "/custom_fields/{customFieldId}",
		PathKeys: []string{"customFieldId"},
		Body:     []string{"name", "description", "precision", "format", "currencyCode", "customLabel", "customLabelPosition", "hasNotificationsEnabled", "inputRestrictions"},
	},
	"asana.update_custom_field_enum_option": {
		Method:   "PUT",
		Path:     "/enum_options/{enumOptionId}",
		PathKeys: []string{"enumOptionId"},
		Body:     []string{"name", "color", "enabled"},
	},
	"asana.update_project": {
		Method:   "PUT",
		Path:     "/projects/{projectId}",
		PathKeys: []string{"projectId"},
		Body:     []string{"name", "archived", "color", "icon", "notes", "htmlNotes", "dueOn", "startOn", "defaultView", "privacySetting", "defaultAccessLevel", "minimumAccessLevelForCustomization", "minimumAccessLevelForSharing", "customFields", "owner", "followers"},
	},
	"asana.update_section": {
		Method:   "PUT",
		Path:     "/sections/{sectionId}",
		PathKeys: []string{"sectionId"},
		Body:     []string{"name"},
	},
	"asana.update_story": {
		Method:   "PUT",
		Path:     "/stories/{storyId}",
		PathKeys: []string{"storyId"},
		Body:     []string{"text", "htmlText", "isPinned"},
	},
	"asana.update_tag": {
		Method:   "PUT",
		Path:     "/tags/{tagId}",
		PathKeys: []string{"tagId"},
		Body:     []string{"name", "color", "notes"},
	},
	"asana.update_task": {
		Method:   "PUT",
		Path:     "/tasks/{taskId}",
		PathKeys: []string{"taskId"},
		Body:     []string{"name", "notes", "htmlNotes", "assignee", "assigneeSectionId", "completed", "dueOn", "dueAt", "startOn", "startAt", "approvalStatus", "resourceSubtype", "customFields", "liked", "customTypeId", "customTypeStatusOptionId"},
	},
	"asana.update_team": {
		Method:   "PUT",
		Path:     "/teams/{teamId}",
		PathKeys: []string{"teamId"},
		Body:     []string{"name", "description", "htmlDescription", "visibility", "editTeamNameOrDescriptionAccessLevel", "editTeamVisibilityOrTrashTeamAccessLevel", "memberInviteManagementAccessLevel", "guestInviteManagementAccessLevel", "joinRequestManagementAccessLevel", "teamMemberRemovalAccessLevel", "teamContentManagementAccessLevel", "endorsed"},
	},
	"asana.update_user": {
		Method:   "PUT",
		Path:     "/users/{userId}",
		PathKeys: []string{"userId"},
		Body:     []string{"workspaceId", "name", "customFields"},
	},
	"asana.update_workspace": {
		Method:   "PUT",
		Path:     "/workspaces/{workspaceId}",
		PathKeys: []string{"workspaceId"},
		Body:     []string{"name"},
	},
	"asana.update_workspace_user": {
		Method:   "PUT",
		Path:     "/workspaces/{workspaceId}/users/{userId}",
		PathKeys: []string{"workspaceId", "userId"},
		Body:     []string{"name", "customFields"},
	},
}

type AsanaExecutor struct {
	client  *http.Client
	baseURL string
}

func NewAsanaExecutor() *AsanaExecutor {
	return &AsanaExecutor{client: http.DefaultClient, baseURL: asanaAPIBaseURL}
}

func (e *AsanaExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	route, ok := asanaRoutes[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, tokenType, oauthValues, err := providers.ProviderOAuthCredential(req.Credentials, "Asana")
	if err != nil {
		return nil, err
	}
	_, _ = tokenType, oauthValues

	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	for _, field := range asanaRequiredFields[req.ActionID] {
		if err := asanaRequireField(input, field); err != nil {
			return nil, err
		}
	}
	for _, field := range route.ExtraRequired {
		if err := asanaRequireField(input, field); err != nil {
			return nil, err
		}
	}

	path := route.Path

	for _, key := range route.PathKeys {
		value, err := asanaPathValue(input, key)
		if err != nil {
			return nil, err
		}
		path = strings.ReplaceAll(path, "{"+key+"}", value)
	}
	for segment, key := range route.PathMap {
		value, err := asanaPathValue(input, key)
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

	body, err := asanaBuildBody(input, route, secret)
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
		return nil, providers.ProviderRedactError(asanaStatusError(status, providers.ProviderJSONErrorMessage(raw, "message", "error", "detail", "error_description", "title")), secret)
	}
	if parseErr != nil {
		if len(strings.TrimSpace(string(raw))) == 0 {
			return map[string]any{}, nil
		}
		return nil, providers.ProviderRedactError(contract.Errorf(contract.ErrProviderRequest, "Asana"+" returned invalid JSON."), secret)
	}
	if route.OutputKey != "" {
		record, ok := payload.(map[string]any)
		if !ok {
			return nil, providers.ProviderRedactError(providers.ProviderStatusError(http.StatusBadGateway, "Asana"+" returned invalid JSON."), secret)
		}
		payload = record[route.OutputKey]
	}

	if payload == nil {
		return map[string]any{}, nil
	}
	return payload, nil
}

func asanaBuildBody(input map[string]any, route AsanaRoute, secret string) (any, error) {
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

func asanaRequireField(input map[string]any, name string) error {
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

func asanaPathValue(input map[string]any, name string) (string, error) {
	if err := asanaRequireField(input, name); err != nil {
		return "", err
	}
	return strings.ReplaceAll(url.QueryEscape(providers.ProviderStringValue(input[name])), "+", "%20"), nil
}

func asanaStatusError(status int, message string) error {
	if status == http.StatusTooManyRequests {
		return &contract.RuntimeError{Code: "rate_limited", Status: status, Message: message}
	}
	if status == http.StatusBadRequest || status == http.StatusNotFound || status == http.StatusConflict || status == http.StatusUnprocessableEntity {
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	}
	return providers.ProviderStatusError(status, message)
}
