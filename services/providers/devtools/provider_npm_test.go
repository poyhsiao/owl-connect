package devtools

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

type npmStubResponse struct {
	status int
	body   string
}

func TestNpmExecutorRegistryDownloadsAndAudit(t *testing.T) {
	t.Parallel()
	overrides := map[string]npmStubResponse{}
	var searchQuery url.Values
	var authorization string
	var packageAccept string
	var rawPaths []string
	var auditMethod string
	var auditBody map[string][]string

	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		rawPaths = append(rawPaths, r.URL.EscapedPath())
		if override, ok := overrides[r.URL.Path]; ok {
			w.WriteHeader(override.status)
			_, _ = io.WriteString(w, override.body)
			return
		}
		switch {
		case r.URL.Path == "/-/whoami":
			authorization = r.Header.Get("authorization")
			_, _ = io.WriteString(w, `{"username":"octocat"}`)
		case r.URL.Path == "/-/v1/search":
			searchQuery = r.URL.Query()
			_, _ = io.WriteString(
				w,
				`{"objects":[{"package":{"name":"lodash"}}],"total":1,"time":"now"}`,
			)
		case r.URL.Path == "/-/npm/v1/security/advisories/bulk":
			auditMethod = r.Method
			raw, _ := io.ReadAll(r.Body)
			if err := json.Unmarshal(raw, &auditBody); err != nil {
				t.Errorf("audit body: %v", err)
			}
			_, _ = io.WriteString(
				w,
				`{"lodash":[{"id":7,"url":"https://npmjs.com/advisories/7","title":"Prototype pollution","severity":"high","vulnerable_versions":"<4.17.21","cwe":["CWE-1321"],"cvss":{"score":7.4,"vectorString":"CVSS:3.1/AV:N/AC:L"}}]}`,
			)
		case r.URL.Path == "/lodash":
			packageAccept = r.Header.Get("accept")
			_, _ = io.WriteString(
				w,
				`{"name":"lodash","dist-tags":{"latest":"4.17.21","beta":7},"versions":{"4.17.21":{},"4.17.20":{}},"modified":"2026-01-01T00:00:00Z"}`,
			)
		case r.URL.Path == "/lodash/4.17.21":
			_, _ = io.WriteString(w, `{"name":"lodash","version":"4.17.21"}`)
		case r.URL.Path == "/lodash/latest":
			_, _ = io.WriteString(w, `{"name":"lodash","version":"4.17.21"}`)
		case r.URL.Path == "/downloads/point/last-week/a":
			_, _ = io.WriteString(
				w,
				`{"package":"a","downloads":10,"start":"2026-01-01","end":"2026-01-07"}`,
			)
		case r.URL.Path == "/downloads/point/last-week/a,b":
			_, _ = io.WriteString(
				w,
				`{"a":{"package":"a","downloads":10,"start":"2026-01-01","end":"2026-01-07"},"b":{"package":"b","downloads":20,"start":"2026-01-01","end":"2026-01-07"}}`,
			)
		case r.URL.Path == "/downloads/point/last-week/@scope/pkg":
			_, _ = io.WriteString(
				w,
				`{"package":"@scope/pkg","downloads":30,"start":"2026-01-01","end":"2026-01-07"}`,
			)
		case r.URL.Path == "/downloads/point/2026-01-01:2026-01-31/a,b":
			_, _ = io.WriteString(
				w,
				`{"a":{"package":"a","downloads":10,"start":"2026-01-01","end":"2026-01-31"},"b":{"package":"b","downloads":20,"start":"2026-01-01","end":"2026-01-31"}}`,
			)
		case r.URL.Path == "/downloads/range/last-month/a":
			_, _ = io.WriteString(
				w,
				`{"package":"a","start":"2026-01-01","end":"2026-01-02","downloads":[{"day":"2026-01-01","downloads":3},{"day":"2026-01-02","downloads":4}]}`,
			)
		case r.URL.Path == "/versions/a/last-week":
			_, _ = io.WriteString(w, `{"package":"a","downloads":{"1.0.0":5,"2.0.0":9}}`)
		default:
			t.Errorf("unexpected npm path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"not found"}`)
		}
	})

	executor := NewNpmExecutor()
	executor.client, executor.baseURL, executor.downloadsURL = server.Client(), server.URL, server.URL
	ctx := context.Background()

	out, err := executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "npm.get_current_user", Credentials: `{"apiKey":"npm_secret"}`},
	)
	if err != nil {
		t.Fatalf("get_current_user: %v", err)
	}
	if out.(map[string]any)["username"] != "octocat" || authorization != "Bearer npm_secret" {
		t.Fatalf("get_current_user = %#v, authorization = %q", out, authorization)
	}
	_, err = executor.Execute(ctx, contract.ExecuteRequest{ActionID: "npm.get_current_user"})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	out, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID: "npm.search_packages",
			Input:    map[string]any{"text": "lodash", "size": 5, "from": 10},
		},
	)
	if err != nil {
		t.Fatalf("search_packages: %v", err)
	}
	if out.(map[string]any)["total"] != float64(1) ||
		searchQuery.Get(
			"text",
		) != "lodash" || searchQuery.Get("size") != "5" || searchQuery.Get("from") != "10" {
		t.Fatalf("search = %#v, query = %v", out, searchQuery)
	}

	out, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "npm.get_package", Input: map[string]any{"packageName": "lodash"}},
	)
	if err != nil {
		t.Fatalf("get_package: %v", err)
	}
	pkg := out.(map[string]any)
	if pkg["latestVersion"] != "4.17.21" || pkg["versionCount"] != 2 ||
		packageAccept != "application/vnd.npm.install-v1+json" {
		t.Fatalf("package = %#v, accept = %q", pkg, packageAccept)
	}
	if tags := pkg["distTags"].(map[string]string); tags["latest"] != "4.17.21" || len(tags) != 1 {
		t.Fatalf("distTags = %#v", tags)
	}

	out, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID: "npm.get_package_version",
			Input:    map[string]any{"packageName": "lodash", "version": "4.17.21"},
		},
	)
	if err != nil || out.(map[string]any)["version"] != "4.17.21" {
		t.Fatalf("get_package_version = %#v, %v", out, err)
	}
	if _, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "npm.get_package_version", Input: map[string]any{"packageName": "lodash"}}); err != nil {
		t.Fatalf("get_package_version latest: %v", err)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "npm.get_package_download_counts",
		Input: map[string]any{
			"packageNames": []any{"a", "@scope/pkg", "a"},
			"period":       "last-week",
		},
	})
	if err != nil {
		t.Fatalf("get_package_download_counts: %v", err)
	}
	counts := out.(map[string]any)
	packages := counts["packages"].([]any)
	if counts["start"] != "2026-01-01" || len(packages) != 2 ||
		packages[0].(map[string]any)["packageName"] != "a" ||
		packages[1].(map[string]any)["downloads"] != 30 {
		t.Fatalf("download counts = %#v", counts)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "npm.get_package_download_counts",
		Input: map[string]any{
			"packageNames": []any{"a", "b"},
			"period":       map[string]any{"startDate": "2026-01-01", "endDate": "2026-01-31"},
		},
	})
	if err != nil || len(out.(map[string]any)["packages"].([]any)) != 2 {
		t.Fatalf("custom period counts = %#v, %v", out, err)
	}

	out, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID: "npm.get_package_download_trend",
			Input:    map[string]any{"packageName": "a", "period": "last-month"},
		},
	)
	if err != nil {
		t.Fatalf("get_package_download_trend: %v", err)
	}
	trend := out.(map[string]any)
	if trend["totalDownloads"] != 7 || len(trend["dailyDownloads"].([]any)) != 2 {
		t.Fatalf("trend = %#v", trend)
	}

	out, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID: "npm.get_version_download_counts",
			Input:    map[string]any{"packageName": "a"},
		},
	)
	if err != nil {
		t.Fatalf("get_version_download_counts: %v", err)
	}
	versions := out.(map[string]any)["versions"].([]any)
	if out.(map[string]any)["totalDownloads"] != 14 ||
		versions[0].(map[string]any)["version"] != "2.0.0" || versions[1].(map[string]any)["version"] != "1.0.0" {
		t.Fatalf("version downloads = %#v", out)
	}

	out, err = executor.Execute(ctx, contract.ExecuteRequest{
		ActionID: "npm.audit_package_versions",
		Input: map[string]any{
			"packages": map[string]any{
				"lodash": []any{"4.17.21", "4.17.21"},
				"other":  []any{"v2.0.0-beta.1"},
			},
		},
	})
	if err != nil {
		t.Fatalf("audit_package_versions: %v", err)
	}
	audit := out.(map[string]any)
	summary := audit["summary"].(map[string]any)
	if auditMethod != http.MethodPost || summary["packageCount"] != 2 ||
		summary["affectedPackageCount"] != 1 ||
		summary["advisoryCount"] != 1 {
		t.Fatalf("audit = %#v, method = %q", audit, auditMethod)
	}
	if len(auditBody["lodash"]) != 1 || auditBody["lodash"][0] != "4.17.21" ||
		auditBody["other"][0] != "v2.0.0-beta.1" {
		t.Fatalf("audit body = %#v", auditBody)
	}
	results := audit["packages"].([]any)
	advisory := results[0].(map[string]any)["advisories"].([]any)[0].(map[string]any)
	if advisory["severity"] != "high" || advisory["vulnerableVersions"] != "<4.17.21" ||
		advisory["cvss"].(map[string]any)["score"] != 7.4 ||
		len(advisory["cwe"].([]any)) != 1 {
		t.Fatalf("advisory = %#v", advisory)
	}
	if len(results[1].(map[string]any)["advisories"].([]any)) != 0 {
		t.Fatalf("other advisories = %#v", results[1])
	}

	if !strings.Contains(strings.Join(rawPaths, " "), "/downloads/point/last-week/%40scope%2Fpkg") {
		t.Fatalf("scoped package path was not encoded: %v", rawPaths)
	}
}

func TestNpmExecutorValidationAndErrors(t *testing.T) {
	t.Parallel()
	overrides := map[string]npmStubResponse{}
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if override, ok := overrides[r.URL.Path]; ok {
			w.WriteHeader(override.status)
			_, _ = io.WriteString(w, override.body)
			return
		}
		switch {
		case r.URL.Path == "/lodash":
			_, _ = io.WriteString(
				w,
				`{"name":"lodash","dist-tags":{"latest":"1.0.0"},"versions":{},"modified":"now"}`,
			)
		case r.URL.Path == "/downloads/point/last-week/a,b":
			_, _ = io.WriteString(
				w,
				`{"a":{"package":"a","downloads":1,"start":"1","end":"2"},"b":{"package":"b","downloads":2,"start":"1","end":"2"}}`,
			)
		case r.URL.Path == "/downloads/range/last-week/a":
			_, _ = io.WriteString(w, `{"package":"a","start":"1","end":"2","downloads":[]}`)
		default:
			t.Errorf("unexpected npm path %s", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":"not found"}`)
		}
	})

	executor := NewNpmExecutor()
	executor.client, executor.baseURL, executor.downloadsURL = server.Client(), server.URL, server.URL
	ctx := context.Background()

	_, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: "npm.missing"})
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	for _, input := range []map[string]any{
		{"text": "x"},
		{"text": "lodash", "size": 0},
		{"text": "lodash", "from": -1},
		{"text": ""},
	} {
		_, err := executor.Execute(
			ctx,
			contract.ExecuteRequest{ActionID: "npm.search_packages", Input: input},
		)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	for _, input := range []map[string]any{
		{"packageNames": []any{}},
		{"packageNames": []any{"a"}, "period": "last-decade"},
		{"packageNames": []any{"a"}, "period": map[string]any{"startDate": "2026-02-01", "endDate": "2026-01-01"}},
		{"packageNames": []any{"a", "b"}, "period": map[string]any{"startDate": "2024-01-01", "endDate": "2026-01-01"}},
	} {
		_, err := executor.Execute(
			ctx,
			contract.ExecuteRequest{ActionID: "npm.get_package_download_counts", Input: input},
		)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}

	for _, versions := range []any{
		[]any{},
		[]any{"latest"},
		[]any{"^4.0.0"},
		[]any{"1.2"},
		[]any{"1.0.0", "  "},
	} {
		_, err := executor.Execute(
			ctx,
			contract.ExecuteRequest{
				ActionID: "npm.audit_package_versions",
				Input:    map[string]any{"packages": map[string]any{"lodash": versions}},
			},
		)
		providertest.AssertRuntimeCode(t, err, "invalid_input")
	}
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID: "npm.audit_package_versions",
			Input:    map[string]any{"packages": map[string]any{}},
		},
	)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
	if !npmIsExactVersion("v1.2.3-beta.1+build.5") || npmIsExactVersion("1.2.3-01") ||
		npmIsExactVersion("1.2.3.4") {
		t.Fatal("exact npm version validation diverged from upstream")
	}

	overrides["/-/v1/search"] = npmStubResponse{
		http.StatusTooManyRequests,
		`{"message":"slow down"}`,
	}
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "npm.search_packages", Input: map[string]any{"text": "lodash"}},
	)
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	overrides["/-/whoami"] = npmStubResponse{http.StatusUnauthorized, `{"message":"bad token"}`}
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "npm.get_current_user", Credentials: `{"apiKey":"bad"}`},
	)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	overrides["/lodash"] = npmStubResponse{http.StatusInternalServerError, `{"message":"boom"}`}
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "npm.get_package", Input: map[string]any{"packageName": "lodash"}},
	)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	overrides["/lodash"] = npmStubResponse{http.StatusNotFound, `{"error":"missing"}`}
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "npm.get_package", Input: map[string]any{"packageName": "lodash"}},
	)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	overrides["/lodash"] = npmStubResponse{http.StatusOK, "not json"}
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "npm.get_package", Input: map[string]any{"packageName": "lodash"}},
	)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	overrides["/lodash"] = npmStubResponse{
		http.StatusOK,
		`{"name":"lodash","dist-tags":{},"versions":{},"modified":"now"}`,
	}
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{ActionID: "npm.get_package", Input: map[string]any{"packageName": "lodash"}},
	)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	delete(overrides, "/lodash")
	overrides["/lodash/latest"] = npmStubResponse{http.StatusOK, `[]`}
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID: "npm.get_package_version",
			Input:    map[string]any{"packageName": "lodash"},
		},
	)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	overrides["/downloads/point/last-week/a,b"] = npmStubResponse{
		http.StatusOK,
		`{"a":null,"b":{"package":"b","downloads":2,"start":"1","end":"2"}}`,
	}
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID: "npm.get_package_download_counts",
			Input:    map[string]any{"packageNames": []any{"a", "b"}, "period": "last-week"},
		},
	)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	overrides["/downloads/point/last-week/a,b"] = npmStubResponse{
		http.StatusOK,
		`{"a":{"package":"a","downloads":1,"start":"1","end":"2"},"b":{"package":"b","downloads":2,"start":"1","end":"3"}}`,
	}
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID: "npm.get_package_download_counts",
			Input:    map[string]any{"packageNames": []any{"a", "b"}, "period": "last-week"},
		},
	)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	delete(overrides, "/downloads/point/last-week/a,b")
	overrides["/downloads/range/last-week/a"] = npmStubResponse{
		http.StatusOK,
		`{"package":"b","start":"1","end":"2","downloads":[]}`,
	}
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID: "npm.get_package_download_trend",
			Input:    map[string]any{"packageName": "a", "period": "last-week"},
		},
	)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	overrides["/versions/a/last-week"] = npmStubResponse{
		http.StatusOK,
		`{"package":"a","downloads":{"1.0.0":-1}}`,
	}
	_, err = executor.Execute(
		ctx,
		contract.ExecuteRequest{
			ActionID: "npm.get_version_download_counts",
			Input:    map[string]any{"packageName": "a"},
		},
	)
	providertest.AssertRuntimeCode(t, err, "provider_error")
}
