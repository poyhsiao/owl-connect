package finance

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestIndieGoGoExecutorUsesPublicAPIPaths(t *testing.T) {
	t.Parallel()
	var paths []string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path+"?"+r.URL.RawQuery)
		switch r.URL.Path {
		case "/api/public/creators/getCreator":
			_, _ = io.WriteString(w, `{"name":"creator"}`)
		case "/api/public/projects/getActiveCrowdfundingProjects":
			_, _ = io.WriteString(w, `[{"projectName":"one"}]`)
		case "/api/public/projects/getCrowdfundingProject":
			_, _ = io.WriteString(w, `{"name":"creator"}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	})

	executor := NewIndieGoGoExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	out, err := executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "indiegogo.get_creator",
		Input:    map[string]any{"urlName": "some creator"},
	})
	if err != nil {
		t.Fatalf("get_creator: %v", err)
	}
	creator, _ := out.(map[string]any)["creator"].(map[string]any)
	if creator["name"] != "creator" {
		t.Fatalf("creator = %#v", out)
	}

	if _, err := executor.Execute(context.Background(), contract.ExecuteRequest{ActionID: "indiegogo.list_active_crowdfunding_projects"}); err != nil {
		t.Fatalf("list projects: %v", err)
	}

	out, err = executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID: "indiegogo.get_crowdfunding_project",
		Input:    map[string]any{"urlName": "some-project"},
	})
	if err != nil {
		t.Fatalf("get_crowdfunding_project: %v", err)
	}
	if project, _ := out.(map[string]any)["project"].(map[string]any); project["name"] != "creator" {
		t.Fatalf("project = %#v", out)
	}

	if !strings.Contains(paths[0], "urlName=some+creator") {
		t.Fatalf("query was not forwarded: %s", paths[0])
	}
	if !strings.HasPrefix(paths[2], "/api/public/projects/getCrowdfundingProject?") ||
		!strings.Contains(paths[2], "urlName=some-project") {
		t.Fatalf("project path = %s", paths[2])
	}
}
