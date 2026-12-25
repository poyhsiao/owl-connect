package knowledge

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

func censusBureauTestExecutor(t *testing.T, handler http.HandlerFunc) *censusBureauExecutor {
	t.Helper()

	server := providertest.NewProviderTestServer(t, handler)
	executor := NewCensusBureauExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL

	return executor
}

func censusBureauExecute(t *testing.T, executor *censusBureauExecutor, action string, input map[string]any) (any, error) {
	t.Helper()

	return executor.Execute(context.Background(), contract.ExecuteRequest{
		ActionID:    "census_bureau." + action,
		Input:       input,
		Credentials: `{"apiKey":"secret"}`,
	})
}

func TestCensusBureauExecutorMetadata(t *testing.T) {
	t.Parallel()

	var paths []string
	var queries []url.Values
	executor := censusBureauTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		queries = append(queries, r.URL.Query())
		switch {
		case r.URL.Path == "/data.json":
			_, _ = io.WriteString(w, `{"dataset":[`+
				`{"title":"ACS 5","description":"Detailed","c_vintage":"2022","c_dataset":["acs","acs5"],"identifier":["id1"],`+
				`"distribution":[{"accessURL":"https://api.census.gov/data/2022/acs/acs5"}]},`+
				`{"title":"Poverty","c_vintage":2021,"c_dataset":["timeseries"],"identifier":[]}]}`)
		case r.URL.Path == "/data/2022/acs/acs5/variables.json":
			_, _ = io.WriteString(w, `{"variables":{`+
				`"B":{"label":"Beta","predicateType":"int","group":"G","limit":0,"predicateOnly":"true","required":"false","attributes":"A","values":{"1":"one"}},`+
				`"A":{"label":"Alpha"}}}`)
		case r.URL.Path == "/data/2022/acs/acs5/groups.json":
			_, _ = io.WriteString(w, `{"groups":[{"name":"B01001","description":"People","variables":"https://v"}]}`)
		case r.URL.Path == "/data/2022/acs/acs5/groups/B01001.json":
			_, _ = io.WriteString(w, `{"name":"B01001","description":"People","variables":{"A":{"label":"Alpha"}}}`)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	})

	out, err := censusBureauExecute(t, executor, "list_datasets", map[string]any{"search": "ACS", "vintage": 2022, "limit": 1})
	if err != nil {
		t.Fatalf("list_datasets: %v", err)
	}
	result := out.(map[string]any)
	if result["count"] != 1 || result["totalMatched"] != 1 {
		t.Fatalf("list_datasets counts = %#v", result)
	}
	dataset := result["datasets"].([]any)[0].(map[string]any)
	if dataset["vintage"] != 2022 || dataset["datasetPath"] != "2022/acs/acs5" || dataset["title"] != "ACS 5" {
		t.Fatalf("dataset = %#v", dataset)
	}
	if dataset["distributionUrl"] != "https://api.census.gov/data/2022/acs/acs5" {
		t.Fatalf("distributionUrl = %#v", dataset["distributionUrl"])
	}
	if queries[0].Get("key") != "secret" {
		t.Fatalf("key query = %v", queries[0])
	}

	out, err = censusBureauExecute(t, executor, "list_variables", map[string]any{"datasetPath": "/data/2022/acs/acs5"})
	if err != nil {
		t.Fatalf("list_variables: %v", err)
	}
	variables := out.(map[string]any)["variables"].([]any)
	if len(variables) != 2 {
		t.Fatalf("variables = %#v", variables)
	}
	first, second := variables[0].(map[string]any), variables[1].(map[string]any)
	if first["name"] != "A" || second["name"] != "B" {
		t.Fatalf("variables not sorted: %#v", variables)
	}
	if second["limit"] != 0 || second["predicateOnly"] != true || second["required"] != false || second["values"] == nil {
		t.Fatalf("variable B = %#v", second)
	}
	if first["limit"] != nil || first["predicateOnly"] != nil {
		t.Fatalf("variable A nullable fields = %#v", first)
	}

	out, err = censusBureauExecute(t, executor, "list_groups", map[string]any{"datasetPath": "2022/acs/acs5"})
	if err != nil {
		t.Fatalf("list_groups: %v", err)
	}
	group := out.(map[string]any)["groups"].([]any)[0].(map[string]any)
	if group["name"] != "B01001" || group["variablesUrl"] != "https://v" {
		t.Fatalf("group = %#v", group)
	}

	out, err = censusBureauExecute(t, executor, "get_group", map[string]any{"datasetPath": "2022/acs/acs5", "group": "B01001"})
	if err != nil {
		t.Fatalf("get_group: %v", err)
	}
	detail := out.(map[string]any)["group"].(map[string]any)
	if detail["name"] != "B01001" || len(detail["variables"].([]any)) != 1 {
		t.Fatalf("group detail = %#v", detail)
	}
	wantPaths := []string{
		"/data.json",
		"/data/2022/acs/acs5/variables.json",
		"/data/2022/acs/acs5/groups.json",
		"/data/2022/acs/acs5/groups/B01001.json",
	}
	if !reflect.DeepEqual(paths, wantPaths) {
		t.Fatalf("paths = %v, want %v", paths, wantPaths)
	}
}

func TestCensusBureauExecutorQueriesDataset(t *testing.T) {
	t.Parallel()

	var query url.Values
	executor := censusBureauTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.Query()
		if r.URL.Path != "/data/2022/acs/acs5" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_, _ = io.WriteString(w, `[["NAME","B01001_001E","FLAG"],["Alabama","5",null]]`)
	})

	out, err := censusBureauExecute(t, executor, "query_dataset", map[string]any{
		"datasetPath": "data/2022/acs/acs5",
		"variables":   []any{"NAME", "B01001_001E", "FLAG"},
		"for":         "state:*",
		"in":          []any{"us:*"},
		"predicates":  map[string]any{"ucgid": "p1", "s": []any{"a", "b"}, "flag": true},
	})
	if err != nil {
		t.Fatalf("query_dataset: %v", err)
	}
	if query.Get("get") != "NAME,B01001_001E,FLAG" || query.Get("for") != "state:*" || query.Get("in") != "us:*" {
		t.Fatalf("query = %v", query)
	}
	if query.Get("ucgid") != "p1" || query.Get("flag") != "true" {
		t.Fatalf("predicates = %v", query)
	}
	if !reflect.DeepEqual(query["s"], []string{"a", "b"}) {
		t.Fatalf("s predicate = %v", query["s"])
	}
	if query.Get("key") != "secret" {
		t.Fatalf("key = %v", query)
	}

	result := out.(map[string]any)
	if result["rowCount"] != 1 {
		t.Fatalf("rowCount = %#v", result["rowCount"])
	}
	if !reflect.DeepEqual(result["columns"], []string{"NAME", "B01001_001E", "FLAG"}) {
		t.Fatalf("columns = %#v", result["columns"])
	}
	row := result["rows"].([]any)[0].(map[string]any)
	if row["NAME"] != "Alabama" || row["B01001_001E"] != "5" || row["FLAG"] != nil {
		t.Fatalf("row = %#v", row)
	}
}

func TestCensusBureauExecutorInvalidInput(t *testing.T) {
	t.Parallel()

	executor := censusBureauTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for name, run := range map[string]func() error{
		"missing dataset path": func() error {
			_, err := censusBureauExecute(t, executor, "list_variables", map[string]any{})

			return err
		},
		"empty dataset path": func() error {
			_, err := censusBureauExecute(t, executor, "list_groups", map[string]any{"datasetPath": "/data/"})

			return err
		},
		"traversal dataset path": func() error {
			_, err := censusBureauExecute(t, executor, "query_dataset", map[string]any{
				"datasetPath": "2022/../acs", "variables": []any{"NAME"}, "for": "us:*",
			})

			return err
		},
		"missing variables": func() error {
			_, err := censusBureauExecute(t, executor, "query_dataset", map[string]any{"datasetPath": "2022/acs/acs5", "for": "us:*"})

			return err
		},
		"missing for": func() error {
			_, err := censusBureauExecute(t, executor, "query_dataset", map[string]any{
				"datasetPath": "2022/acs/acs5", "variables": []any{"NAME"},
			})

			return err
		},
		"reserved predicate": func() error {
			_, err := censusBureauExecute(t, executor, "query_dataset", map[string]any{
				"datasetPath": "2022/acs/acs5", "variables": []any{"NAME"}, "for": "us:*", "predicates": map[string]any{"key": "x"},
			})

			return err
		},
		"reserved predicate casing": func() error {
			_, err := censusBureauExecute(t, executor, "query_dataset", map[string]any{
				"datasetPath": "2022/acs/acs5", "variables": []any{"NAME"}, "for": "us:*", "predicates": map[string]any{"KEY": "x"},
			})

			return err
		},
		"credential predicate alias": func() error {
			_, err := censusBureauExecute(t, executor, "query_dataset", map[string]any{
				"datasetPath": "2022/acs/acs5", "variables": []any{"NAME"}, "for": "us:*", "predicates": map[string]any{"api_key": "x"},
			})

			return err
		},
		"empty predicate array": func() error {
			_, err := censusBureauExecute(t, executor, "query_dataset", map[string]any{
				"datasetPath": "2022/acs/acs5", "variables": []any{"NAME"}, "for": "us:*", "predicates": map[string]any{"s": []any{}},
			})

			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			providertest.AssertRuntimeCode(t, run(), "invalid_input")
		})
	}
}

func TestCensusBureauExecutorUpstreamErrors(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name   string
		status int
		body   string
		code   string
	}{
		{"rate limited", http.StatusTooManyRequests, `{"error":"slow down"}`, "rate_limited"},
		{"server error", http.StatusInternalServerError, `{"message":"boom"}`, "provider_error"},
		{"unauthorized", http.StatusUnauthorized, `{"title":"bad key"}`, "provider_error"},
		{"bad request", http.StatusBadRequest, `plain failure`, "provider_error"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			executor := censusBureauTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(test.status)
				_, _ = io.WriteString(w, test.body)
			})
			_, err := censusBureauExecute(t, executor, "list_datasets", map[string]any{})
			providertest.AssertRuntimeCode(t, err, test.code)
		})
	}
}

func TestCensusBureauExecutorResponseErrors(t *testing.T) {
	t.Parallel()

	for name, body := range map[string]string{
		"invalid json":     `not json`,
		"missing dataset":  `{"other":[]}`,
		"query not array":  `{"rows":[]}`,
		"empty query rows": `[]`,
		"empty column":     `[["", "NAME"],["x","y"]]`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			executor := censusBureauTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
				_, _ = io.WriteString(w, body)
			})
			action := "list_datasets"
			input := map[string]any{}
			if name == "query not array" || name == "empty query rows" || name == "empty column" {
				action = "query_dataset"
				input = map[string]any{"datasetPath": "2022/acs/acs5", "variables": []any{"NAME"}, "for": "us:*"}
			}
			_, err := censusBureauExecute(t, executor, action, input)
			providertest.AssertRuntimeCode(t, err, "provider_error")
		})
	}
}

func TestCensusBureauExecutorCredentialErrors(t *testing.T) {
	t.Parallel()

	executor := censusBureauTestExecutor(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected upstream call")
	})
	for _, credentials := range []string{"", "not-json", `{}`, `{"apiKey":"  "}`} {
		_, err := executor.Execute(context.Background(), contract.ExecuteRequest{
			ActionID:    "census_bureau.list_datasets",
			Credentials: credentials,
		})
		providertest.AssertRuntimeCode(t, err, "connection_credential_invalid")
	}
}
