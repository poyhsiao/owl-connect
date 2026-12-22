package knowledge

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"

	"app/services/contract"
	"app/services/providers/providertest"
)

const clinicalTrialsStudyJSON = `{
	"protocolSection": {
		"identificationModule": {"nctId": "NCT04280705", "briefTitle": "A study", "officialTitle": "Official title", "nctIdAliases": ["NCT00000002"]},
		"statusModule": {"overallStatus": "RECRUITING"},
		"designModule": {"studyType": "INTERVENTIONAL", "phases": ["PHASE2"]},
		"conditionsModule": {"conditions": ["COVID-19"]},
		"armsInterventionsModule": {"interventions": [{"name": "Drug", "type": "DRUG"}]},
		"sponsorCollaboratorsModule": {"leadSponsor": {"name": "Sponsor"}},
		"eligibilityModule": {"eligibilityCriteria": "Adults", "healthyVolunteers": true, "sex": "ALL", "genderBased": false, "genderDescription": "All", "minimumAge": "18 Years", "maximumAge": "99 Years", "stdAges": ["ADULT", "OLDER_ADULT"], "studyPopulation": "Population", "samplingMethod": "Probability Sample"},
		"contactsLocationsModule": {
			"centralContacts": [{"name": "Central", "role": "CONTACT", "phone": "555", "phoneExt": "1", "email": "central@example.com"}],
			"overallOfficials": [{"name": "Official", "affiliation": "Affiliation", "role": "PRINCIPAL_INVESTIGATOR"}],
			"locations": [{"facility": "Clinic", "status": "RECRUITING", "city": "Taipei", "state": "TPE", "zip": "100", "country": "Taiwan", "contacts": [{"name": "Site", "phone": "666"}], "geoPoint": {"lat": 25.03, "lon": 121.56}}]
		}
	},
	"hasResults": true,
	"resultsSection": {"participantFlowModule": {"groups": []}},
	"documentSection": {"largeDocumentModule": {"noSap": true, "largeDocs": [{"typeAbbrev": "P", "label": "Protocol", "date": "2024-01-01", "uploadDate": "2024-02-01", "filename": "protocol.pdf", "size": 1024, "hasProtocol": true, "hasSap": false, "hasIcf": true}]}}
}`

func TestClinicalTrialsGovExecutorActions(t *testing.T) {
	t.Parallel()
	var requests []string
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		requests = append(requests, r.URL.Path+"?"+r.URL.RawQuery)
		switch {
		case r.URL.Path == "/api/v2/studies" && r.URL.Query().Get("filter.ids") != "":
			ids := strings.Split(r.URL.Query().Get("filter.ids"), "|")
			studies := make([]string, 0, len(ids))
			for _, id := range ids {
				if id == "NCT00000003" {
					continue
				}
				canonical := id
				if id == "NCT00000002" {
					canonical = "NCT04280705"
				}
				studies = append(
					studies,
					`{"protocolSection":{"identificationModule":{"nctId":"`+canonical+`","briefTitle":"Batch","nctIdAliases":["NCT00000002"]},"statusModule":{"overallStatus":"RECRUITING"}},"hasResults":false}`,
				)
			}
			_, _ = io.WriteString(w, `{"studies":[`+strings.Join(studies, ",")+`]}`)
		case r.URL.Path == "/api/v2/studies":
			_, _ = io.WriteString(
				w,
				`{"studies":[`+clinicalTrialsStudyJSON+`],"totalCount":1,"nextPageToken":"abc"}`,
			)
		case r.URL.Path == "/api/v2/studies/NCT99999999":
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"not found"}`)
		case strings.HasPrefix(r.URL.Path, "/api/v2/studies/NCT"):
			_, _ = io.WriteString(w, clinicalTrialsStudyJSON)
		case r.URL.Path == "/api/v2/studies/metadata":
			_, _ = io.WriteString(
				w,
				`[{"name":"NCTId","piece":"IdentificationModule"},{"name":"BriefTitle","piece":"IdentificationModule"}]`,
			)
		case r.URL.Path == "/api/v2/studies/search-areas":
			_, _ = io.WriteString(w, `[{"name":"ConditionSearch","parts":["Conditions"]}]`)
		case r.URL.Path == "/api/v2/studies/enums":
			_, _ = io.WriteString(
				w,
				`[{"type":"Status","pieces":["OverallStatus"],"values":[{"value":"Recruiting","legacyValue":"RECRUITING","exceptions":{"one":true}},{"value":"Completed","legacyValue":"COMPLETED"}]}]`,
			)
		case r.URL.Path == "/api/v2/stats/size":
			_, _ = io.WriteString(w, `{"totalStudies":500000,"recruitingStudies":50000}`)
		case r.URL.Path == "/api/v2/stats/field/values":
			_, _ = io.WriteString(
				w,
				`[{"field":"Phase","pieces":["Phase"],"topValues":[{"value":"PHASE2","studiesCount":10}]}]`,
			)
		case r.URL.Path == "/api/v2/stats/field/sizes":
			_, _ = io.WriteString(w, `[{"field":"Condition","maxSize":20}]`)
		case r.URL.Path == "/api/v2/version":
			_, _ = io.WriteString(w, `{"apiVersion":"2.0.4","dataTimestamp":"2026-01-01T00:00:00"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	executor := NewClinicalTrialsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/api/v2"
	ctx := context.Background()
	execute := func(t *testing.T, action string, input map[string]any) any {
		t.Helper()
		out, err := executor.Execute(ctx, contract.ExecuteRequest{ActionID: action, Input: input})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		return out
	}

	t.Run("search_studies", func(t *testing.T) {
		out := execute(t, "clinicaltrials_gov.search_studies", map[string]any{
			"conditionQuery":  "cancer",
			"overallStatuses": []any{"RECRUITING"},
			"fields":          []any{"Phase"},
			"sort":            []any{map[string]any{"field": "Phase", "direction": "desc"}},
			"countTotal":      true,
			"pageSize":        25,
			"markupFormat":    "markdown",
			"geo":             map[string]any{"latitude": 1.5, "longitude": -2, "distance": 10},
		})
		record := out.(map[string]any)
		studies := record["studies"].([]map[string]any)
		if len(studies) != 1 || studies[0]["nctId"] != "NCT04280705" ||
			studies[0]["studyUrl"] != "https://clinicaltrials.gov/study/NCT04280705" {
			t.Fatalf("studies = %#v", studies)
		}
		if studies[0]["officialTitle"] != "Official title" || studies[0]["hasResults"] != true {
			t.Fatalf("study = %#v", studies[0])
		}
		if record["count"] != 1 || record["totalCount"] != 1 || record["nextPageToken"] != "abc" {
			t.Fatalf("record = %#v", record)
		}
		last := requests[len(requests)-1]
		for _, fragment := range []string{"query.cond=cancer", "filter.overallStatus=RECRUITING", "fields=", "Phase", "sort=Phase%3Adesc", "countTotal=true", "pageSize=25", "markupFormat=markdown", "filter.geo=distance%281.5%2C-2%2C10km%29"} {
			if !strings.Contains(last, fragment) {
				t.Fatalf("request %s missing %s", last, fragment)
			}
		}
	})

	t.Run("get_study", func(t *testing.T) {
		record := execute(t, "clinicaltrials_gov.get_study", map[string]any{"nctId": "nct04280705"}).(map[string]any)
		if record["found"] != true || record["study"].(map[string]any)["nctId"] != "NCT04280705" {
			t.Fatalf("record = %#v", record)
		}
		missing := execute(t, "clinicaltrials_gov.get_study", map[string]any{"nctId": "NCT99999999"}).(map[string]any)
		if missing["found"] != false || missing["study"] != nil {
			t.Fatalf("missing = %#v", missing)
		}
	})

	t.Run("get_studies_by_nct_ids", func(t *testing.T) {
		record := execute(t, "clinicaltrials_gov.get_studies_by_nct_ids", map[string]any{
			"nctIds": []any{"NCT04280705", "nct00000002", "NCT00000003"},
		}).(map[string]any)
		found := record["foundNctIds"].([]string)
		notFound := record["notFoundNctIds"].([]string)
		if len(found) != 1 || found[0] != "NCT04280705" || len(notFound) != 1 ||
			notFound[0] != "NCT00000003" ||
			record["count"] != 1 {
			t.Fatalf("record = %#v", record)
		}
		last := requests[len(requests)-1]
		if !strings.Contains(last, "NCTIdAlias") || !strings.Contains(last, "pageSize=3") {
			t.Fatalf("request = %s", last)
		}
	})

	t.Run("study_views", func(t *testing.T) {
		eligibility := execute(t, "clinicaltrials_gov.get_study_eligibility", map[string]any{"nctId": "NCT04280705"}).(map[string]any)
		details := eligibility["eligibility"].(map[string]any)
		if details["criteria"] != "Adults" || details["healthyVolunteers"] != true ||
			len(details["standardAges"].([]string)) != 2 {
			t.Fatalf("eligibility = %#v", eligibility)
		}

		locations := execute(t, "clinicaltrials_gov.get_study_locations", map[string]any{"nctId": "NCT04280705"}).(map[string]any)
		location := locations["locations"].([]map[string]any)[0]
		if location["facility"] != "Clinic" || location["postalCode"] != "100" ||
			location["geoPoint"].(map[string]any)["latitude"] != 25.03 {
			t.Fatalf("locations = %#v", locations)
		}
		if len(locations["centralContacts"].([]map[string]any)) != 1 ||
			locations["centralContacts"].([]map[string]any)[0]["phoneExtension"] != "1" {
			t.Fatalf("central contacts = %#v", locations["centralContacts"])
		}

		results := execute(t, "clinicaltrials_gov.get_study_results", map[string]any{"nctId": "NCT04280705"}).(map[string]any)
		if results["hasResults"] != true || results["results"] == nil {
			t.Fatalf("results = %#v", results)
		}

		documents := execute(t, "clinicaltrials_gov.get_study_documents", map[string]any{"nctId": "NCT04280705"}).(map[string]any)
		document := documents["documents"].([]map[string]any)[0]
		if documents["noStatisticalAnalysisPlan"] != true || document["sizeBytes"] != 1024 ||
			document["hasStatisticalAnalysisPlan"] != false {
			t.Fatalf("documents = %#v", documents)
		}
	})

	t.Run("metadata_and_reference", func(t *testing.T) {
		metadata := execute(t, "clinicaltrials_gov.get_study_metadata", map[string]any{"includeIndexedOnly": true, "includeHistoricOnly": false}).(map[string]any)
		if metadata["count"] != 2 || len(metadata["fields"].([]map[string]any)) != 2 {
			t.Fatalf("metadata = %#v", metadata)
		}
		last := requests[len(requests)-1]
		if !strings.Contains(last, "includeIndexedOnly=true") ||
			!strings.Contains(last, "includeHistoricOnly=false") {
			t.Fatalf("request = %s", last)
		}

		areas := execute(t, "clinicaltrials_gov.list_search_areas", nil).(map[string]any)
		if areas["count"] != 1 {
			t.Fatalf("areas = %#v", areas)
		}

		enums := execute(t, "clinicaltrials_gov.list_enums", nil).(map[string]any)
		values := enums["enums"].([]map[string]any)[0]["values"].([]map[string]any)
		if enums["count"] != 1 || values[0]["legacyValue"] != "RECRUITING" ||
			values[0]["exceptions"] == nil ||
			values[1]["exceptions"] != nil {
			t.Fatalf("enums = %#v", enums)
		}

		size := execute(t, "clinicaltrials_gov.get_registry_size_statistics", nil).(map[string]any)
		if size["totalStudies"] != float64(500000) {
			t.Fatalf("size = %#v", size)
		}

		valuesStats := execute(t, "clinicaltrials_gov.get_field_value_statistics", map[string]any{"types": []any{"ENUM"}, "fields": []any{"Phase"}}).(map[string]any)
		if valuesStats["count"] != 1 {
			t.Fatalf("value statistics = %#v", valuesStats)
		}
		last = requests[len(requests)-1]
		if !strings.Contains(last, "types=ENUM") || !strings.Contains(last, "fields=Phase") {
			t.Fatalf("request = %s", last)
		}

		sizes := execute(t, "clinicaltrials_gov.get_list_field_size_statistics", map[string]any{"fields": []any{"Condition"}}).(map[string]any)
		if sizes["count"] != 1 {
			t.Fatalf("size statistics = %#v", sizes)
		}

		version := execute(t, "clinicaltrials_gov.get_api_version", nil).(map[string]any)
		if version["apiVersion"] != "2.0.4" || version["dataTimestamp"] != "2026-01-01T00:00:00" {
			t.Fatalf("version = %#v", version)
		}
	})
}

func TestClinicalTrialsGovExecutorErrorsAndBoundaries(t *testing.T) {
	t.Parallel()
	redirectQuery := ""
	server := providertest.NewProviderTestServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/version":
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"message":"slow down"}`)
		case "/api/v2/stats/size":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"message":"boom"}`)
		case "/api/v2/stats/field/sizes":
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"message":"no"}`)
		case "/api/v2/studies/enums":
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"message":"missing"}`)
		case "/api/v2/studies/NCT11111111":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"message":"bad id"}`)
		case "/api/v2/studies/NCT22222222":
			w.Header().Set("Location", "/api/v2/studies/NCT04280705?pageSize=5")
			w.WriteHeader(http.StatusFound)
		case "/api/v2/studies/NCT04280705":
			redirectQuery = r.URL.RawQuery
			_, _ = io.WriteString(
				w,
				`{"protocolSection":{"identificationModule":{"nctId":"NCT04280705","briefTitle":"Redirected"},"statusModule":{}},"hasResults":false}`,
			)
		case "/api/v2/studies/NCT33333333":
			w.Header().Set("Location", "https://example.com/api/v2/studies/1")
			w.WriteHeader(http.StatusFound)
		case "/api/v2/studies/NCT44444444":
			w.Header().Set("Location", "/api/v2/studies/NCT44444444")
			w.WriteHeader(http.StatusFound)
		case "/api/v2/studies/NCT55555555":
			_, _ = io.WriteString(w, `[]`)
		case "/api/v2/studies/NCT66666666":
			w.WriteHeader(http.StatusOK)
		case "/api/v2/studies/NCT77777777":
			_, _ = io.WriteString(w, `not json`)
		case "/api/v2/studies":
			_, _ = io.WriteString(w, `{"studies":"nope"}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})

	executor := NewClinicalTrialsExecutor()
	executor.client, executor.baseURL = server.Client(), server.URL+"/api/v2"
	ctx := context.Background()
	run := func(action string, input map[string]any) (any, error) {
		return executor.Execute(ctx, contract.ExecuteRequest{ActionID: action, Input: input})
	}

	_, err := run("clinicaltrials_gov.missing", nil)
	providertest.AssertRuntimeCode(t, err, "action_not_found")

	_, err = run("clinicaltrials_gov.get_study", map[string]any{"nctId": "abc"})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = run("clinicaltrials_gov.get_api_version", nil)
	providertest.AssertRuntimeCode(t, err, "rate_limited")

	_, err = run("clinicaltrials_gov.get_registry_size_statistics", nil)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	_, err = run("clinicaltrials_gov.get_list_field_size_statistics", nil)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	_, err = run("clinicaltrials_gov.list_enums", nil)
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = run("clinicaltrials_gov.get_study", map[string]any{"nctId": "NCT11111111"})
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	out, err := run("clinicaltrials_gov.get_study", map[string]any{"nctId": "NCT22222222"})
	if err != nil {
		t.Fatalf("redirected get_study: %v", err)
	}
	if out.(map[string]any)["study"].(map[string]any)["briefTitle"] != "Redirected" {
		t.Fatalf("out = %#v", out)
	}
	if !strings.Contains(redirectQuery, "pageSize=5") ||
		!strings.Contains(redirectQuery, "fields=") {
		t.Fatalf("redirect query was not merged: %s", redirectQuery)
	}

	for _, nctID := range []string{"NCT33333333", "NCT44444444", "NCT55555555", "NCT66666666", "NCT77777777"} {
		_, err = run("clinicaltrials_gov.get_study", map[string]any{"nctId": nctID})
		providertest.AssertRuntimeCode(t, err, "provider_error")
	}

	_, err = run("clinicaltrials_gov.search_studies", nil)
	providertest.AssertRuntimeCode(t, err, "provider_error")

	_, err = run(
		"clinicaltrials_gov.search_studies",
		map[string]any{"nctIds": []any{"NCT04280705"}, "idQuery": "NCT04280705"},
	)
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = run(
		"clinicaltrials_gov.search_studies",
		map[string]any{"conditionQuery": strings.Repeat("a", 8000)},
	)
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = run(
		"clinicaltrials_gov.get_study",
		map[string]any{"nctId": "NCT04280705", "markupFormat": "bogus"},
	)
	providertest.AssertRuntimeCode(t, err, "invalid_input")

	_, err = run(
		"clinicaltrials_gov.get_studies_by_nct_ids",
		map[string]any{"nctIds": []any{"bad"}},
	)
	providertest.AssertRuntimeCode(t, err, "invalid_input")
}
