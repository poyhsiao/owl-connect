package productivity

import (
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const worksnapsAPIBaseURL = "https://api.worksnaps.com/api"

type worksnapsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewWorksnapsExecutor() *worksnapsExecutor {
	return &worksnapsExecutor{client: http.DefaultClient, baseURL: worksnapsAPIBaseURL}
}

func (e *worksnapsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Worksnaps", providers.APIKeyBasic(":ignored"))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}

	path, query, key, err := worksnapsRoute(req.ActionID, input)
	if err != nil {
		return nil, err
	}

	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method:  http.MethodGet,
		URL:     providers.ProviderURL(e.baseURL, path, query),
		Headers: providers.ProviderRequestHeaders(auth, map[string]string{"accept": "application/xml"}),
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status < 200 || status >= 300 {
		return nil, providers.ProviderError("Worksnaps", secret, status, worksnapsXMLErrorMessage(raw))
	}
	root, err := worksnapsParseXML(raw)
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if key == "reportLines" {
		return map[string]any{"reportLines": worksnapsChildren(root, "report_line")}, nil
	}
	if key == "user" {
		return map[string]any{"user": worksnapsXMLValue(root)}, nil
	}
	singular := map[string]string{
		"projects": "project", "project": "project", "tasks": "task", "task": "task",
		"userAssignments": "user_assignment", "taskAssignments": "task_assignment",
		"timeEntries": "time_entry", "timeEntry": "time_entry",
	}[key]
	if singular == "" {
		return map[string]any{key: worksnapsXMLValue(root)}, nil
	}
	if root.name == singular {
		return map[string]any{key: worksnapsXMLValue(root)}, nil
	}
	return map[string]any{key: worksnapsChildren(root, singular)}, nil
}

func worksnapsRoute(action string, input map[string]any) (string, url.Values, string, error) {
	switch action {
	case "worksnaps.get_current_user", "worksnaps.list_projects", "worksnaps.get_project",
		"worksnaps.list_project_tasks", "worksnaps.get_task", "worksnaps.list_project_user_assignments",
		"worksnaps.list_project_task_assignments", "worksnaps.list_project_time_entries",
		"worksnaps.get_project_time_entry", "worksnaps.get_project_time_report":
	default:
		return "", nil, "", contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
	query := url.Values{}
	projectID, err := worksnapsPositiveInt(input, "projectId")
	if err != nil {
		return "", nil, "", err
	}
	if action != "worksnaps.get_current_user" && action != "worksnaps.list_projects" && projectID == 0 {
		return "", nil, "", contract.Errorf(contract.ErrInvalidInput, "projectId must be a positive integer.")
	}
	switch action {
	case "worksnaps.get_current_user":
		return "/me.xml", query, "user", nil
	case "worksnaps.list_projects":
		if err := worksnapsBooleanFlag(input, "includeUserAssignment", query, "include_user_assignment"); err != nil {
			return "", nil, "", err
		}
		return "/projects.xml", query, "projects", nil
	case "worksnaps.get_project":
		if err := worksnapsBooleanFlag(input, "includeUserAssignment", query, "include_user_assignment"); err != nil {
			return "", nil, "", err
		}
		return "/projects/" + strconv.Itoa(projectID) + ".xml", query, "project", nil
	case "worksnaps.list_project_tasks":
		if err := worksnapsBooleanFlag(input, "includeTaskAssignment", query, "include_task_assignment"); err != nil {
			return "", nil, "", err
		}
		return "/projects/" + strconv.Itoa(projectID) + "/tasks.xml", query, "tasks", nil
	case "worksnaps.get_task":
		taskID, err := worksnapsPositiveInt(input, "taskId")
		if err != nil || taskID == 0 {
			return "", nil, "", contract.Errorf(contract.ErrInvalidInput, "taskId must be a positive integer.")
		}
		return "/projects/" + strconv.Itoa(projectID) + "/tasks/" + strconv.Itoa(taskID) + ".xml", query, "task", nil
	case "worksnaps.list_project_user_assignments":
		return "/projects/" + strconv.Itoa(projectID) + "/user_assignments.xml", query, "userAssignments", nil
	case "worksnaps.list_project_task_assignments":
		return "/projects/" + strconv.Itoa(projectID) + "/task_assignments.xml", query, "taskAssignments", nil
	case "worksnaps.list_project_time_entries":
		from, to, err := worksnapsTimestampRange(input)
		if err != nil {
			return "", nil, "", err
		}
		userIDs, err := worksnapsIDList(input, "userIds", true)
		if err != nil {
			return "", nil, "", err
		}
		query.Set("user_ids", userIDs)
		query.Set("from_timestamp", from)
		query.Set("to_timestamp", to)
		if taskIDs, err := worksnapsIDList(input, "taskIds", false); err != nil {
			return "", nil, "", err
		} else if taskIDs != "" {
			query.Set("task_ids", taskIDs)
		}
		if err := worksnapsTimeEntryType(input, query); err != nil {
			return "", nil, "", err
		}
		return "/projects/" + strconv.Itoa(projectID) + "/time_entries.xml", query, "timeEntries", nil
	case "worksnaps.get_project_time_entry":
		entryID, err := worksnapsPositiveInt(input, "timeEntryId")
		if err != nil || entryID == 0 {
			return "", nil, "", contract.Errorf(contract.ErrInvalidInput, "timeEntryId must be a positive integer.")
		}
		return "/projects/" + strconv.Itoa(projectID) + "/time_entries/" + strconv.Itoa(entryID) + ".xml", query, "timeEntry", nil
	case "worksnaps.get_project_time_report":
		reportType := providers.ProviderOptionalString(input, "reportType")
		if reportType != "time_entries" && reportType != "time_summary" {
			return "", nil, "", contract.Errorf(contract.ErrInvalidInput, "reportType must be time_entries or time_summary.")
		}
		from, to, err := worksnapsTimestampRange(input)
		if err != nil {
			return "", nil, "", err
		}
		userIDs, err := worksnapsIDList(input, "userIds", true)
		if err != nil {
			return "", nil, "", err
		}
		query.Set("name", reportType)
		query.Set("from_timestamp", from)
		query.Set("to_timestamp", to)
		query.Set("user_ids", userIDs)
		if taskIDs, err := worksnapsIDList(input, "taskIds", false); err != nil {
			return "", nil, "", err
		} else if taskIDs != "" {
			query.Set("task_ids", taskIDs)
		}
		if err := worksnapsTimeEntryType(input, query); err != nil {
			return "", nil, "", err
		}
		return "/projects/" + strconv.Itoa(projectID) + "/reports", query, "reportLines", nil
	default:
		return "", nil, "", contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", action)
	}
}

func worksnapsPositiveInt(input map[string]any, name string) (int, error) {
	value, ok, err := providers.ProviderOptionalInt(input, name)
	if err != nil {
		return 0, err
	}
	if !ok {
		return 0, nil
	}
	if value < 1 {
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be a positive integer.", name)
	}
	return value, nil
}

func worksnapsBooleanFlag(input map[string]any, name string, query url.Values, param string) error {
	value, ok, err := providers.ProviderOptionalBool(input, name)
	if err != nil || !ok {
		return err
	}
	if value {
		query.Set(param, "1")
	}
	return nil
}

func worksnapsTimestampRange(input map[string]any) (string, string, error) {
	from, err := worksnapsPositiveInt(input, "fromTimestamp")
	if err != nil || from == 0 {
		return "", "", contract.Errorf(contract.ErrInvalidInput, "fromTimestamp must be a positive integer.")
	}
	to, err := worksnapsPositiveInt(input, "toTimestamp")
	if err != nil || to == 0 {
		return "", "", contract.Errorf(contract.ErrInvalidInput, "toTimestamp must be a positive integer.")
	}
	if from > to {
		return "", "", contract.Errorf(contract.ErrInvalidInput, "fromTimestamp must be less than or equal to toTimestamp.")
	}
	return strconv.Itoa(from), strconv.Itoa(to), nil
}

func worksnapsIDList(input map[string]any, name string, required bool) (string, error) {
	value, present := input[name]
	if !present || value == nil {
		if required {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty array.", name)
		}
		return "", nil
	}
	items, ok := value.([]any)
	if !ok || len(items) == 0 {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty array.", name)
	}
	parts := make([]string, 0, len(items))
	for _, item := range items {
		id, ok := providers.ProviderInteger(item)
		if !ok || id < 1 {
			return "", contract.Errorf(contract.ErrInvalidInput, "%s must contain positive integers.", name)
		}
		parts = append(parts, strconv.Itoa(id))
	}
	return strings.Join(parts, ";"), nil
}

func worksnapsTimeEntryType(input map[string]any, query url.Values) error {
	value := providers.ProviderOptionalString(input, "timeEntryType")
	if value == "" {
		return nil
	}
	if value != "online" && value != "offline" {
		return contract.Errorf(contract.ErrInvalidInput, "timeEntryType must be online or offline.")
	}
	query.Set("time_entry_type", value)
	return nil
}

type worksnapsXMLNode struct {
	name     string
	children []*worksnapsXMLNode
	text     strings.Builder
}

func worksnapsXMLValue(node *worksnapsXMLNode) any {
	if len(node.children) == 0 {
		return strings.TrimSpace(node.text.String())
	}
	result := map[string]any{}
	for _, child := range node.children {
		value := worksnapsXMLValue(child)
		if existing, ok := result[child.name]; ok {
			if list, ok := existing.([]any); ok {
				result[child.name] = append(list, value)
			} else {
				result[child.name] = []any{existing, value}
			}
		} else {
			result[child.name] = value
		}
	}
	return result
}

func worksnapsChildren(root *worksnapsXMLNode, name string) []any {
	items := []any{}
	for _, child := range root.children {
		if child.name == name {
			items = append(items, worksnapsXMLValue(child))
		}
	}
	return items
}

func worksnapsParseXML(raw []byte) (*worksnapsXMLNode, error) {
	decoder := xml.NewDecoder(bytes.NewReader(raw))
	var root *worksnapsXMLNode
	var stack []*worksnapsXMLNode
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Worksnaps returned invalid XML.")
		}
		switch value := token.(type) {
		case xml.StartElement:
			node := &worksnapsXMLNode{name: value.Name.Local}
			if len(stack) == 0 {
				root = node
			} else {
				stack[len(stack)-1].children = append(stack[len(stack)-1].children, node)
			}
			stack = append(stack, node)
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		case xml.CharData:
			if len(stack) > 0 {
				stack[len(stack)-1].text.Write(value)
			}
		}
	}
	if root == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Worksnaps returned an empty XML document.")
	}
	return root, nil
}

func worksnapsXMLErrorMessage(raw []byte) string {
	root, err := worksnapsParseXML(raw)
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	for _, key := range []string{"error", "message", "error_message"} {
		for _, child := range root.children {
			if child.name == key || (root.name == "error" && child.name == "description") {
				if text := strings.TrimSpace(child.text.String()); text != "" {
					return text
				}
			}
		}
	}
	return strings.TrimSpace(root.text.String())
}
