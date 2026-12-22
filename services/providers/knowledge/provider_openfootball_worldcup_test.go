package knowledge

import (
	"context"
	"errors"
	"io"
	"net/http"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func TestOpenFootballWorldCupExecutorMirrorsAndErrorMapping(t *testing.T) {
	t.Parallel()
	type mirrorResponse struct {
		status int
		body   string
	}
	responses := map[string]mirrorResponse{}
	var requested []string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requested = append(requested, r.URL.Path)
		response, ok := responses[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.WriteHeader(response.status)
		_, _ = io.WriteString(w, response.body)
	})

	executor := NewOpenFootballWorldCupExecutor()
	executor.client = server.Client()
	executor.baseURLs = []string{server.URL + "/jsdelivr", server.URL + "/esm", server.URL + "/raw"}
	ctx := context.Background()

	responses["/jsdelivr/2018/worldcup.teams.json"] = mirrorResponse{
		http.StatusOK,
		`[{"name":"Brazil","fifa_code":"BRA","group":"A"}]`,
	}
	out, err := executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "openfootball_worldcup.list_teams", Input: map[string]any{"season": float64(2018)}},
	)
	if err != nil {
		t.Fatalf("teams: %v", err)
	}
	teams := out.(map[string]any)
	if teams["sourceUrl"] != server.URL+"/jsdelivr/2018/worldcup.teams.json" {
		t.Fatalf("teams sourceUrl = %v", teams["sourceUrl"])
	}
	if list := teams["teams"].([]any); len(list) != 1 {
		t.Fatalf("teams = %#v", teams["teams"])
	}

	responses["/jsdelivr/2018/worldcup.stadiums.json"] = mirrorResponse{
		http.StatusOK,
		`{"name":"World Cup 2018","stadiums":[{"name":"Luzhniki"}]}`,
	}
	out, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "openfootball_worldcup.list_stadiums", Input: map[string]any{"season": float64(2018)}},
	)
	if err != nil {
		t.Fatalf("stadiums: %v", err)
	}
	if stadiums := out.(map[string]any); stadiums["tournament"].(map[string]any)["name"] != "World Cup 2018" ||
		len(stadiums["stadiums"].([]any)) != 1 {
		t.Fatalf("stadiums = %#v", out)
	}

	responses["/jsdelivr/2018/worldcup.quali_playoffs.json"] = mirrorResponse{
		http.StatusOK,
		`{"matches":[{"team1":"A","team2":"B"}]}`,
	}
	out, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID: "openfootball_worldcup.list_qualification_playoffs",
			Input:    map[string]any{"season": float64(2018)},
		},
	)
	if err != nil {
		t.Fatalf("qualification playoffs: %v", err)
	}
	if playoffs := out.(map[string]any); playoffs["tournament"].(map[string]any)["name"] != "World Cup 2018 Qualifying" ||
		len(playoffs["matches"].([]any)) != 1 {
		t.Fatalf("qualification playoffs = %#v", out)
	}

	responses["/jsdelivr/2018/worldcup.json"] = mirrorResponse{http.StatusInternalServerError, "boom"}
	responses["/esm/2018/worldcup.json"] = mirrorResponse{
		http.StatusOK,
		`{"name":"World Cup 2018","matches":[{"round":"Group A","team1":"Russia","team2":"Saudi Arabia"}]}`,
	}
	out, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "openfootball_worldcup.list_matches", Input: map[string]any{"season": float64(2018)}},
	)
	if err != nil {
		t.Fatalf("matches: %v", err)
	}
	matches := out.(map[string]any)
	if tournament := matches["tournament"].(map[string]any); tournament["name"] != "World Cup 2018" {
		t.Fatalf("tournament = %#v", tournament)
	}
	if list := matches["matches"].([]any); len(list) != 1 {
		t.Fatalf("matches = %#v", matches["matches"])
	}
	if matches["sourceUrl"] != server.URL+"/esm/2018/worldcup.json" {
		t.Fatalf("matches sourceUrl = %v", matches["sourceUrl"])
	}

	// A mirror 404 is remapped to 400 and stops the mirror fallback.
	before := len(requested)
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "openfootball_worldcup.list_groups", Input: map[string]any{"season": float64(2018)}},
	)
	providertest.AssertRuntimeCode(t, err, "provider_error")
	var runtimeError *contract.RuntimeError
	if !errors.As(err, &runtimeError) || runtimeError.Status != http.StatusBadRequest {
		t.Fatalf("404 error = %v, want a 400 provider_error", err)
	}
	if len(requested) != before+1 {
		t.Fatalf("requested %d mirrors after a 404, want 1", len(requested)-before)
	}

	responses["/jsdelivr/2018/worldcup.groups.json"] = mirrorResponse{
		http.StatusOK,
		`{"groups":[{"name":"A","teams":["Brazil"]}]}`,
	}
	out, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "openfootball_worldcup.list_groups", Input: map[string]any{"season": float64(2018)}},
	)
	if err != nil {
		t.Fatalf("groups: %v", err)
	}
	if tournament := out.(map[string]any)["tournament"].(map[string]any); tournament["name"] != "World Cup 2018" {
		t.Fatalf("groups tournament = %#v", tournament)
	}

	responses["/jsdelivr/2018/worldcup.json"] = mirrorResponse{http.StatusOK, `[]`}
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "openfootball_worldcup.list_matches", Input: map[string]any{"season": float64(2018)}},
	)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	for _, prefix := range []string{"/jsdelivr", "/esm", "/raw"} {
		responses[prefix+"/2018/worldcup.squads.json"] = mirrorResponse{http.StatusOK, "not json"}
	}
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "openfootball_worldcup.list_squads", Input: map[string]any{"season": float64(2018)}},
	)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	for _, input := range []map[string]any{nil, {"season": "2018"}, {"season": float64(2018.5)}} {
		_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "openfootball_worldcup.list_matches", Input: input})
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "openfootball_worldcup.missing"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")
}
