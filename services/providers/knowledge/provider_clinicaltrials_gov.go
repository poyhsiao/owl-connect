package knowledge

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"

	"app/services/contract"
	"app/services/providers"
)

const (
	clinicalTrialsBaseURL           = "https://clinicaltrials.gov/api/v2"
	clinicalTrialsMaxResponseBytes  = 16 << 20
	clinicalTrialsMaxBatchIDs       = 100
	clinicalTrialsMaxRequestURLSize = 7000
	clinicalTrialsMaxRedirects      = 3
)

var (
	clinicalTrialsSummaryFields = []string{
		"NCTId", "BriefTitle", "OfficialTitle", "OverallStatus", "StudyType", "Phase",
		"Condition", "InterventionType", "InterventionName", "LeadSponsorName", "HasResults",
	}
	clinicalTrialsNctIDPattern = regexp.MustCompile(`^[Nn][Cc][Tt]0*[1-9][0-9]{0,7}$`)
	clinicalTrialsRedirects    = map[int]bool{
		http.StatusMovedPermanently:  true,
		http.StatusFound:             true,
		http.StatusSeeOther:          true,
		http.StatusTemporaryRedirect: true,
		http.StatusPermanentRedirect: true,
	}
)

// clinicalTrialsResponseBudget bounds the combined body of one action's
// requests, mirroring the upstream per-action response budget.
type clinicalTrialsResponseBudget struct {
	consumed int
	max      int
}

// clinicalTrialsExecutor implements the ClinicalTrials.gov API v2 actions.
type clinicalTrialsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewClinicalTrialsExecutor() *clinicalTrialsExecutor {
	return &clinicalTrialsExecutor{client: http.DefaultClient, baseURL: clinicalTrialsBaseURL}
}

func (e *clinicalTrialsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	switch req.ActionID {
	case "clinicaltrials_gov.search_studies":
		return e.searchStudies(ctx, req.Input)
	case "clinicaltrials_gov.get_study":
		return e.getStudy(ctx, req.Input)
	case "clinicaltrials_gov.get_studies_by_nct_ids":
		return e.getStudiesByNctIDs(ctx, req.Input)
	case "clinicaltrials_gov.get_study_eligibility":
		return e.getStudyEligibility(ctx, req.Input)
	case "clinicaltrials_gov.get_study_locations":
		return e.getStudyLocations(ctx, req.Input)
	case "clinicaltrials_gov.get_study_results":
		return e.getStudyResults(ctx, req.Input)
	case "clinicaltrials_gov.get_study_documents":
		return e.getStudyDocuments(ctx, req.Input)
	case "clinicaltrials_gov.get_study_metadata":
		return e.getStudyMetadata(ctx, req.Input)
	case "clinicaltrials_gov.list_search_areas":
		return e.listSearchAreas(ctx)
	case "clinicaltrials_gov.list_enums":
		return e.listEnums(ctx)
	case "clinicaltrials_gov.get_registry_size_statistics":
		return e.getRegistrySizeStatistics(ctx)
	case "clinicaltrials_gov.get_field_value_statistics":
		return e.getFieldValueStatistics(ctx, req.Input)
	case "clinicaltrials_gov.get_list_field_size_statistics":
		return e.getListFieldSizeStatistics(ctx, req.Input)
	case "clinicaltrials_gov.get_api_version":
		return e.getAPIVersion(ctx)
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *clinicalTrialsExecutor) searchStudies(ctx context.Context, input map[string]any) (any, error) {
	if err := clinicalTrialsAssertFiltersNotIgnored(input); err != nil {
		return nil, err
	}

	query := url.Values{}
	for _, pair := range [][2]string{
		{"query.cond", "conditionQuery"},
		{"query.term", "termQuery"},
		{"query.locn", "locationQuery"},
		{"query.titles", "titleQuery"},
		{"query.intr", "interventionQuery"},
		{"query.outc", "outcomeQuery"},
		{"query.spons", "sponsorQuery"},
		{"query.lead", "leadSponsorQuery"},
		{"query.id", "idQuery"},
		{"query.patient", "patientQuery"},
		{"filter.advanced", "advancedFilter"},
		{"pageToken", "pageToken"},
	} {
		if value := clinicalTrialsOptionalInputString(input, pair[1]); value != "" {
			query.Set(pair[0], value)
		}
	}

	markupFormat, err := clinicalTrialsInputMarkupFormat(input)
	if err != nil {
		return nil, err
	}
	if markupFormat != "" {
		query.Set("markupFormat", markupFormat)
	}

	statuses, ok, err := clinicalTrialsOptionalStringArray(input, "overallStatuses")
	if err != nil {
		return nil, err
	}
	if ok {
		if len(statuses) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "overallStatuses must contain at least one status.")
		}
		query.Set("filter.overallStatus", strings.Join(statuses, "|"))
	}

	nctIDs, ok, err := clinicalTrialsInputNctIDs(input, "nctIds", 400)
	if err != nil {
		return nil, err
	}
	if ok {
		query.Set("filter.ids", strings.Join(nctIDs, "|"))
	}

	if rawGeo, exists := input["geo"]; exists && rawGeo != nil {
		geo, ok := rawGeo.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "geo must be an object.")
		}
		latitude, err := clinicalTrialsInputNumber(geo, "latitude")
		if err != nil {
			return nil, err
		}
		longitude, err := clinicalTrialsInputNumber(geo, "longitude")
		if err != nil {
			return nil, err
		}
		distance, err := clinicalTrialsInputNumber(geo, "distance")
		if err != nil {
			return nil, err
		}
		unit := clinicalTrialsOptionalInputString(geo, "unit")
		if unit == "" {
			unit = "km"
		}
		if unit != "km" && unit != "mi" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "geo.unit must be km or mi.")
		}
		query.Set("filter.geo", fmt.Sprintf("distance(%s,%s,%s%s)",
			clinicalTrialsFormatDecimal(latitude),
			clinicalTrialsFormatDecimal(longitude),
			clinicalTrialsFormatDecimal(distance),
			unit,
		))
	}

	fields, _, err := clinicalTrialsOptionalStringArray(input, "fields")
	if err != nil {
		return nil, err
	}
	query.Set("fields", strings.Join(clinicalTrialsStudyFields(fields), "|"))

	if rawSort, exists := input["sort"]; exists && rawSort != nil {
		sortItems, err := clinicalTrialsInputRecordArray(rawSort, "sort")
		if err != nil {
			return nil, err
		}
		if len(sortItems) == 0 || len(sortItems) > 2 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "sort must contain one or two options.")
		}
		parts := make([]string, 0, len(sortItems))
		for index, item := range sortItems {
			field, err := clinicalTrialsInputString(item, "field")
			if err != nil {
				return nil, contract.Errorf(contract.ErrInvalidInput, "sort[%d].field must be a non-empty string.", index)
			}
			direction := clinicalTrialsOptionalInputString(item, "direction")
			if direction != "" {
				if direction != "asc" && direction != "desc" {
					return nil, contract.Errorf(contract.ErrInvalidInput, "sort[%d].direction must be asc or desc.", index)
				}
				field += ":" + direction
			}
			parts = append(parts, field)
		}
		query.Set("sort", strings.Join(parts, "|"))
	}

	if countTotal, ok, err := clinicalTrialsInputBool(input, "countTotal"); err != nil {
		return nil, err
	} else if ok {
		query.Set("countTotal", strconv.FormatBool(countTotal))
	}

	if rawPageSize, exists := input["pageSize"]; exists && rawPageSize != nil {
		pageSize, err := clinicalTrialsInputInteger(rawPageSize, "pageSize")
		if err != nil {
			return nil, err
		}
		if pageSize < 1 || pageSize > 1000 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "pageSize must be between 1 and 1000.")
		}
		query.Set("pageSize", strconv.Itoa(pageSize))
	}

	payloadValue, err := e.requestJSON(ctx, "/studies", query, false, nil)
	if err != nil {
		return nil, err
	}
	payload, err := clinicalTrialsRecord(payloadValue, "ClinicalTrials.gov studies response")
	if err != nil {
		return nil, err
	}
	rawStudies, err := clinicalTrialsRecordArray(payload["studies"], "ClinicalTrials.gov studies response studies")
	if err != nil {
		return nil, err
	}
	studies := make([]map[string]any, 0, len(rawStudies))
	for _, rawStudy := range rawStudies {
		study, err := normalizeClinicalTrialsStudy(rawStudy)
		if err != nil {
			return nil, err
		}
		studies = append(studies, study)
	}

	return map[string]any{
		"studies":       studies,
		"count":         len(studies),
		"totalCount":    clinicalTrialsOptionalInteger(payload["totalCount"]),
		"nextPageToken": clinicalTrialsNullableString(payload["nextPageToken"]),
	}, nil
}

func (e *clinicalTrialsExecutor) getStudy(ctx context.Context, input map[string]any) (any, error) {
	nctID, err := clinicalTrialsRequiredNctID(input)
	if err != nil {
		return nil, err
	}
	query := url.Values{}
	fields, _, err := clinicalTrialsOptionalStringArray(input, "fields")
	if err != nil {
		return nil, err
	}
	query.Set("fields", strings.Join(clinicalTrialsStudyFields(fields), "|"))
	markupFormat, err := clinicalTrialsInputMarkupFormat(input)
	if err != nil {
		return nil, err
	}
	if markupFormat != "" {
		query.Set("markupFormat", markupFormat)
	}

	payloadValue, err := e.requestJSON(ctx, "/studies/"+url.PathEscape(nctID), query, true, nil)
	if err != nil {
		return nil, err
	}
	if payloadValue == nil {
		return map[string]any{"found": false, "study": nil}, nil
	}
	rawStudy, err := clinicalTrialsRecord(payloadValue, "ClinicalTrials.gov study response")
	if err != nil {
		return nil, err
	}
	study, err := normalizeClinicalTrialsStudy(rawStudy)
	if err != nil {
		return nil, err
	}

	return map[string]any{"found": true, "study": study}, nil
}

func (e *clinicalTrialsExecutor) getStudiesByNctIDs(ctx context.Context, input map[string]any) (any, error) {
	requested, err := clinicalTrialsRequiredNctIDs(input, "nctIds", 1000)
	if err != nil {
		return nil, err
	}
	requested = clinicalTrialsUniqueStrings(requested)

	fields, _, err := clinicalTrialsOptionalStringArray(input, "fields")
	if err != nil {
		return nil, err
	}
	fields = append(append([]string{}, fields...), "NCTIdAlias")
	markupFormat, err := clinicalTrialsInputMarkupFormat(input)
	if err != nil {
		return nil, err
	}

	rawStudies, err := e.requestStudyBatches(ctx, requested, clinicalTrialsStudyFields(fields), markupFormat)
	if err != nil {
		return nil, err
	}

	studyByRequestedID := map[string]map[string]any{}
	for _, rawStudy := range rawStudies {
		identification, err := clinicalTrialsIdentification(rawStudy)
		if err != nil {
			return nil, err
		}
		canonicalRaw, err := clinicalTrialsResponseString(identification["nctId"], "ClinicalTrials.gov nctId")
		if err != nil {
			return nil, err
		}
		studyByRequestedID[clinicalTrialsNormalizeNctID(canonicalRaw)] = rawStudy
		aliases, err := clinicalTrialsOptionalResponseStringArray(identification["nctIdAliases"], "ClinicalTrials.gov nctIdAliases")
		if err != nil {
			return nil, err
		}
		for _, alias := range aliases {
			studyByRequestedID[clinicalTrialsNormalizeNctID(alias)] = rawStudy
		}
	}

	studies := []map[string]any{}
	foundNctIDs := []string{}
	notFoundNctIDs := []string{}
	addedCanonicalIDs := map[string]bool{}
	for _, requestedID := range requested {
		rawStudy := studyByRequestedID[requestedID]
		if rawStudy == nil {
			notFoundNctIDs = append(notFoundNctIDs, requestedID)
			continue
		}
		study, err := normalizeClinicalTrialsStudy(rawStudy)
		if err != nil {
			return nil, err
		}
		canonical, _ := study["nctId"].(string)
		if !addedCanonicalIDs[canonical] {
			studies = append(studies, study)
			foundNctIDs = append(foundNctIDs, canonical)
			addedCanonicalIDs[canonical] = true
		}
	}

	return map[string]any{
		"studies":        studies,
		"foundNctIds":    foundNctIDs,
		"notFoundNctIds": notFoundNctIDs,
		"count":          len(studies),
	}, nil
}

func (e *clinicalTrialsExecutor) getStudyEligibility(ctx context.Context, input map[string]any) (any, error) {
	nctID, err := clinicalTrialsRequiredNctID(input)
	if err != nil {
		return nil, err
	}
	markupFormat, err := clinicalTrialsInputMarkupFormat(input)
	if err != nil {
		return nil, err
	}
	payload, err := e.requestStudyView(ctx, nctID, []string{"NCTId", "BriefTitle", "OverallStatus", "EligibilityModule"}, markupFormat)
	if err != nil {
		return nil, err
	}
	if payload == nil {
		return map[string]any{
			"found": false, "nctId": nctID, "briefTitle": nil, "overallStatus": nil, "eligibility": nil,
		}, nil
	}

	identity, err := clinicalTrialsIdentity(payload)
	if err != nil {
		return nil, err
	}
	protocol, err := clinicalTrialsRecord(payload["protocolSection"], "ClinicalTrials.gov protocolSection")
	if err != nil {
		return nil, err
	}
	var eligibility any
	if rawEligibility := clinicalTrialsOptionalRecord(protocol["eligibilityModule"]); rawEligibility != nil {
		standardAges, err := clinicalTrialsOptionalResponseStringArray(rawEligibility["stdAges"], "ClinicalTrials.gov stdAges")
		if err != nil {
			return nil, err
		}
		if standardAges == nil {
			standardAges = []string{}
		}
		eligibility = map[string]any{
			"criteria":          clinicalTrialsNullableString(rawEligibility["eligibilityCriteria"]),
			"healthyVolunteers": clinicalTrialsOptionalBool(rawEligibility["healthyVolunteers"]),
			"sex":               clinicalTrialsNullableString(rawEligibility["sex"]),
			"genderBased":       clinicalTrialsOptionalBool(rawEligibility["genderBased"]),
			"genderDescription": clinicalTrialsNullableString(rawEligibility["genderDescription"]),
			"minimumAge":        clinicalTrialsNullableString(rawEligibility["minimumAge"]),
			"maximumAge":        clinicalTrialsNullableString(rawEligibility["maximumAge"]),
			"standardAges":      standardAges,
			"studyPopulation":   clinicalTrialsNullableString(rawEligibility["studyPopulation"]),
			"samplingMethod":    clinicalTrialsNullableString(rawEligibility["samplingMethod"]),
			"raw":               rawEligibility,
		}
	}

	return map[string]any{
		"found":         true,
		"nctId":         identity["nctId"],
		"briefTitle":    identity["briefTitle"],
		"overallStatus": identity["overallStatus"],
		"eligibility":   eligibility,
	}, nil
}

func (e *clinicalTrialsExecutor) getStudyLocations(ctx context.Context, input map[string]any) (any, error) {
	nctID, err := clinicalTrialsRequiredNctID(input)
	if err != nil {
		return nil, err
	}
	payload, err := e.requestStudyView(ctx, nctID, []string{"NCTId", "BriefTitle", "OverallStatus", "ContactsLocationsModule"}, "")
	if err != nil {
		return nil, err
	}
	if payload == nil {
		return map[string]any{
			"found": false, "nctId": nctID, "briefTitle": nil, "overallStatus": nil,
			"centralContacts": []map[string]any{}, "overallOfficials": []map[string]any{}, "locations": []map[string]any{},
		}, nil
	}

	identity, err := clinicalTrialsIdentity(payload)
	if err != nil {
		return nil, err
	}
	protocol, err := clinicalTrialsRecord(payload["protocolSection"], "ClinicalTrials.gov protocolSection")
	if err != nil {
		return nil, err
	}
	contactsLocations := clinicalTrialsOptionalRecord(protocol["contactsLocationsModule"])

	rawCentralContacts, err := clinicalTrialsOptionalRecordArray(contactsLocations["centralContacts"], "ClinicalTrials.gov centralContacts")
	if err != nil {
		return nil, err
	}
	centralContacts := make([]map[string]any, 0, len(rawCentralContacts))
	for _, contact := range rawCentralContacts {
		centralContacts = append(centralContacts, normalizeClinicalTrialsContact(contact))
	}

	rawOfficials, err := clinicalTrialsOptionalRecordArray(contactsLocations["overallOfficials"], "ClinicalTrials.gov overallOfficials")
	if err != nil {
		return nil, err
	}
	overallOfficials := make([]map[string]any, 0, len(rawOfficials))
	for _, official := range rawOfficials {
		overallOfficials = append(overallOfficials, map[string]any{
			"name":        clinicalTrialsNullableString(official["name"]),
			"affiliation": clinicalTrialsNullableString(official["affiliation"]),
			"role":        clinicalTrialsNullableString(official["role"]),
			"raw":         official,
		})
	}

	rawLocations, err := clinicalTrialsOptionalRecordArray(contactsLocations["locations"], "ClinicalTrials.gov locations")
	if err != nil {
		return nil, err
	}
	locations := make([]map[string]any, 0, len(rawLocations))
	for _, location := range rawLocations {
		rawContacts, err := clinicalTrialsOptionalRecordArray(location["contacts"], "ClinicalTrials.gov location contacts")
		if err != nil {
			return nil, err
		}
		contacts := make([]map[string]any, 0, len(rawContacts))
		for _, contact := range rawContacts {
			contacts = append(contacts, normalizeClinicalTrialsContact(contact))
		}

		var geoPoint any
		if rawGeoPoint := clinicalTrialsOptionalRecord(location["geoPoint"]); rawGeoPoint != nil {
			latitude, hasLatitude := clinicalTrialsOptionalFloat(rawGeoPoint["lat"])
			longitude, hasLongitude := clinicalTrialsOptionalFloat(rawGeoPoint["lon"])
			if hasLatitude && hasLongitude {
				geoPoint = map[string]any{"latitude": latitude, "longitude": longitude}
			}
		}

		locations = append(locations, map[string]any{
			"facility":   clinicalTrialsNullableString(location["facility"]),
			"status":     clinicalTrialsNullableString(location["status"]),
			"city":       clinicalTrialsNullableString(location["city"]),
			"state":      clinicalTrialsNullableString(location["state"]),
			"postalCode": clinicalTrialsNullableString(location["zip"]),
			"country":    clinicalTrialsNullableString(location["country"]),
			"contacts":   contacts,
			"geoPoint":   geoPoint,
			"raw":        location,
		})
	}

	return map[string]any{
		"found":            true,
		"nctId":            identity["nctId"],
		"briefTitle":       identity["briefTitle"],
		"overallStatus":    identity["overallStatus"],
		"centralContacts":  centralContacts,
		"overallOfficials": overallOfficials,
		"locations":        locations,
	}, nil
}

func (e *clinicalTrialsExecutor) getStudyResults(ctx context.Context, input map[string]any) (any, error) {
	nctID, err := clinicalTrialsRequiredNctID(input)
	if err != nil {
		return nil, err
	}
	markupFormat, err := clinicalTrialsInputMarkupFormat(input)
	if err != nil {
		return nil, err
	}
	payload, err := e.requestStudyView(ctx, nctID, []string{"NCTId", "BriefTitle", "HasResults", "ResultsSection"}, markupFormat)
	if err != nil {
		return nil, err
	}
	if payload == nil {
		return map[string]any{"found": false, "nctId": nctID, "briefTitle": nil, "hasResults": nil, "results": nil}, nil
	}

	identity, err := clinicalTrialsIdentity(payload)
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"found":      true,
		"nctId":      identity["nctId"],
		"briefTitle": identity["briefTitle"],
		"hasResults": clinicalTrialsOptionalBool(payload["hasResults"]),
		"results":    clinicalTrialsOptionalRecordOrNil(payload["resultsSection"]),
	}, nil
}

func (e *clinicalTrialsExecutor) getStudyDocuments(ctx context.Context, input map[string]any) (any, error) {
	nctID, err := clinicalTrialsRequiredNctID(input)
	if err != nil {
		return nil, err
	}
	payload, err := e.requestStudyView(ctx, nctID, []string{"NCTId", "BriefTitle", "LargeDocumentModule"}, "")
	if err != nil {
		return nil, err
	}
	if payload == nil {
		return map[string]any{
			"found": false, "nctId": nctID, "briefTitle": nil,
			"noStatisticalAnalysisPlan": nil, "documents": []map[string]any{},
		}, nil
	}

	identity, err := clinicalTrialsIdentity(payload)
	if err != nil {
		return nil, err
	}
	documentSection := clinicalTrialsOptionalRecord(payload["documentSection"])
	documentModule := clinicalTrialsOptionalRecord(documentSection["largeDocumentModule"])
	rawDocuments, err := clinicalTrialsOptionalRecordArray(documentModule["largeDocs"], "ClinicalTrials.gov largeDocs")
	if err != nil {
		return nil, err
	}
	documents := make([]map[string]any, 0, len(rawDocuments))
	for _, document := range rawDocuments {
		documents = append(documents, map[string]any{
			"type":                       clinicalTrialsNullableString(document["typeAbbrev"]),
			"label":                      clinicalTrialsNullableString(document["label"]),
			"documentDate":               clinicalTrialsNullableString(document["date"]),
			"uploadDate":                 clinicalTrialsNullableString(document["uploadDate"]),
			"filename":                   clinicalTrialsNullableString(document["filename"]),
			"sizeBytes":                  clinicalTrialsOptionalInteger(document["size"]),
			"hasProtocol":                clinicalTrialsOptionalBool(document["hasProtocol"]),
			"hasStatisticalAnalysisPlan": clinicalTrialsOptionalBool(document["hasSap"]),
			"hasInformedConsentForm":     clinicalTrialsOptionalBool(document["hasIcf"]),
			"raw":                        document,
		})
	}

	return map[string]any{
		"found":                     true,
		"nctId":                     identity["nctId"],
		"briefTitle":                identity["briefTitle"],
		"noStatisticalAnalysisPlan": clinicalTrialsOptionalBool(documentModule["noSap"]),
		"documents":                 documents,
	}, nil
}

func (e *clinicalTrialsExecutor) getStudyMetadata(ctx context.Context, input map[string]any) (any, error) {
	query := url.Values{}
	for _, pair := range [][2]string{
		{"includeIndexedOnly", "includeIndexedOnly"},
		{"includeHistoricOnly", "includeHistoricOnly"},
	} {
		if flag, ok, err := clinicalTrialsInputBool(input, pair[1]); err != nil {
			return nil, err
		} else if ok {
			query.Set(pair[0], strconv.FormatBool(flag))
		}
	}

	payloadValue, err := e.requestJSON(ctx, "/studies/metadata", query, false, nil)
	if err != nil {
		return nil, err
	}
	fields, err := clinicalTrialsRecordArray(payloadValue, "ClinicalTrials.gov study metadata response")
	if err != nil {
		return nil, err
	}

	return map[string]any{"fields": fields, "count": len(fields)}, nil
}

func (e *clinicalTrialsExecutor) listSearchAreas(ctx context.Context) (any, error) {
	payloadValue, err := e.requestJSON(ctx, "/studies/search-areas", url.Values{}, false, nil)
	if err != nil {
		return nil, err
	}
	documents, err := clinicalTrialsRecordArray(payloadValue, "ClinicalTrials.gov search areas response")
	if err != nil {
		return nil, err
	}

	return map[string]any{"documents": documents, "count": len(documents)}, nil
}

func (e *clinicalTrialsExecutor) listEnums(ctx context.Context) (any, error) {
	payloadValue, err := e.requestJSON(ctx, "/studies/enums", url.Values{}, false, nil)
	if err != nil {
		return nil, err
	}
	rawEnums, err := clinicalTrialsRecordArray(payloadValue, "ClinicalTrials.gov enums response")
	if err != nil {
		return nil, err
	}
	enums := make([]map[string]any, 0, len(rawEnums))
	for index, item := range rawEnums {
		enumType, err := clinicalTrialsResponseString(item["type"], fmt.Sprintf("ClinicalTrials.gov enums[%d].type", index))
		if err != nil {
			return nil, err
		}
		pieces, err := clinicalTrialsResponseStringArray(item["pieces"], fmt.Sprintf("ClinicalTrials.gov enums[%d].pieces", index))
		if err != nil {
			return nil, err
		}
		rawValues, err := clinicalTrialsRecordArray(item["values"], fmt.Sprintf("ClinicalTrials.gov enums[%d].values", index))
		if err != nil {
			return nil, err
		}
		values := make([]map[string]any, 0, len(rawValues))
		for valueIndex, value := range rawValues {
			entry := map[string]any{
				"value":       nil,
				"legacyValue": nil,
			}
			resolved, err := clinicalTrialsResponseString(value["value"], fmt.Sprintf("ClinicalTrials.gov enums[%d].values[%d].value", index, valueIndex))
			if err != nil {
				return nil, err
			}
			entry["value"] = resolved
			resolved, err = clinicalTrialsResponseString(value["legacyValue"], fmt.Sprintf("ClinicalTrials.gov enums[%d].values[%d].legacyValue", index, valueIndex))
			if err != nil {
				return nil, err
			}
			entry["legacyValue"] = resolved
			if exceptions := clinicalTrialsOptionalRecord(value["exceptions"]); exceptions != nil {
				entry["exceptions"] = exceptions
			}
			values = append(values, entry)
		}
		enums = append(enums, map[string]any{"type": enumType, "pieces": pieces, "values": values})
	}

	return map[string]any{"enums": enums, "count": len(enums)}, nil
}

func (e *clinicalTrialsExecutor) getRegistrySizeStatistics(ctx context.Context) (any, error) {
	payloadValue, err := e.requestJSON(ctx, "/stats/size", url.Values{}, false, nil)
	if err != nil {
		return nil, err
	}

	return clinicalTrialsRecord(payloadValue, "ClinicalTrials.gov registry size statistics response")
}

func (e *clinicalTrialsExecutor) getFieldValueStatistics(ctx context.Context, input map[string]any) (any, error) {
	query := url.Values{}
	for _, pair := range [][2]string{{"types", "types"}, {"fields", "fields"}} {
		values, ok, err := clinicalTrialsOptionalStringArray(input, pair[1])
		if err != nil {
			return nil, err
		}
		if ok {
			if len(values) == 0 {
				return nil, contract.Errorf(contract.ErrInvalidInput, "%s must contain at least one value.", pair[1])
			}
			query.Set(pair[0], strings.Join(values, "|"))
		}
	}
	payloadValue, err := e.requestJSON(ctx, "/stats/field/values", query, false, nil)
	if err != nil {
		return nil, err
	}
	statistics, err := clinicalTrialsRecordArray(payloadValue, "ClinicalTrials.gov field value statistics response")
	if err != nil {
		return nil, err
	}

	return map[string]any{"statistics": statistics, "count": len(statistics)}, nil
}

func (e *clinicalTrialsExecutor) getListFieldSizeStatistics(ctx context.Context, input map[string]any) (any, error) {
	query := url.Values{}
	fields, ok, err := clinicalTrialsOptionalStringArray(input, "fields")
	if err != nil {
		return nil, err
	}
	if ok {
		if len(fields) == 0 {
			return nil, contract.Errorf(contract.ErrInvalidInput, "fields must contain at least one value.")
		}
		query.Set("fields", strings.Join(fields, "|"))
	}
	payloadValue, err := e.requestJSON(ctx, "/stats/field/sizes", query, false, nil)
	if err != nil {
		return nil, err
	}
	statistics, err := clinicalTrialsRecordArray(payloadValue, "ClinicalTrials.gov list field size statistics response")
	if err != nil {
		return nil, err
	}

	return map[string]any{"statistics": statistics, "count": len(statistics)}, nil
}

func (e *clinicalTrialsExecutor) getAPIVersion(ctx context.Context) (any, error) {
	payloadValue, err := e.requestJSON(ctx, "/version", url.Values{}, false, nil)
	if err != nil {
		return nil, err
	}
	payload, err := clinicalTrialsRecord(payloadValue, "ClinicalTrials.gov version response")
	if err != nil {
		return nil, err
	}
	apiVersion, err := clinicalTrialsResponseString(payload["apiVersion"], "ClinicalTrials.gov apiVersion")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"apiVersion":    apiVersion,
		"dataTimestamp": clinicalTrialsNullableString(payload["dataTimestamp"]),
	}, nil
}

func (e *clinicalTrialsExecutor) requestStudyView(ctx context.Context, nctID string, fields []string, markupFormat string) (map[string]any, error) {
	query := url.Values{"fields": {strings.Join(fields, "|")}}
	if markupFormat != "" {
		query.Set("markupFormat", markupFormat)
	}
	payloadValue, err := e.requestJSON(ctx, "/studies/"+url.PathEscape(nctID), query, true, nil)
	if err != nil {
		return nil, err
	}
	if payloadValue == nil {
		return nil, nil
	}

	return clinicalTrialsRecord(payloadValue, fmt.Sprintf("ClinicalTrials.gov %s study response", nctID))
}

func (e *clinicalTrialsExecutor) requestStudyBatches(ctx context.Context, nctIDs []string, fields []string, markupFormat string) ([]map[string]any, error) {
	studies := []map[string]any{}
	budget := &clinicalTrialsResponseBudget{max: clinicalTrialsMaxResponseBytes}
	deadline := time.Now().Add(providers.ProviderRequestTimeout)
	for start := 0; start < len(nctIDs); start += clinicalTrialsMaxBatchIDs {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return nil, contract.Errorf(contract.ErrProviderRequest, "ClinicalTrials.gov request timed out.")
		}
		end := start + clinicalTrialsMaxBatchIDs
		if end > len(nctIDs) {
			end = len(nctIDs)
		}
		batchCtx, cancel := context.WithTimeout(ctx, remaining)
		batch, err := e.requestStudyBatch(batchCtx, nctIDs[start:end], fields, markupFormat, budget)
		cancel()
		if err != nil {
			return nil, err
		}
		studies = append(studies, batch...)
	}

	return studies, nil
}

func (e *clinicalTrialsExecutor) requestStudyBatch(ctx context.Context, nctIDs []string, fields []string, markupFormat string, budget *clinicalTrialsResponseBudget) ([]map[string]any, error) {
	query := url.Values{}
	query.Set("filter.ids", strings.Join(nctIDs, "|"))
	query.Set("fields", strings.Join(fields, "|"))
	query.Set("pageSize", strconv.Itoa(len(nctIDs)))
	if markupFormat != "" {
		query.Set("markupFormat", markupFormat)
	}

	payloadValue, err := e.requestJSON(ctx, "/studies", query, false, budget)
	if err != nil {
		return nil, err
	}
	payload, err := clinicalTrialsRecord(payloadValue, "ClinicalTrials.gov batch studies response")
	if err != nil {
		return nil, err
	}

	return clinicalTrialsRecordArray(payload["studies"], "ClinicalTrials.gov batch studies response studies")
}

func (e *clinicalTrialsExecutor) requestJSON(ctx context.Context, path string, query url.Values, allowNotFound bool, budget *clinicalTrialsResponseBudget) (any, error) {
	requestURL, err := url.Parse(e.effectiveBaseURL() + path)
	if err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ClinicalTrials.gov request URL is invalid.")
	}
	requestURL.RawQuery = query.Encode()
	if err := clinicalTrialsAssertURLWithinLimit(requestURL); err != nil {
		return nil, err
	}

	ctx, cancel := context.WithTimeout(ctx, providers.ProviderRequestTimeout)
	defer cancel()
	raw, status, err := e.fetchWithOfficialRedirects(ctx, requestURL)
	if err != nil {
		return nil, err
	}
	if budget != nil {
		if budget.consumed+len(raw) > budget.max {
			return nil, clinicalTrialsResponseTooLargeError()
		}
		budget.consumed += len(raw)
	}
	if allowNotFound && status == http.StatusNotFound {
		return nil, nil
	}
	if status < 200 || status >= 300 {
		return nil, clinicalTrialsResponseError(status, string(raw))
	}
	if len(raw) == 0 {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ClinicalTrials.gov returned an empty response.")
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "ClinicalTrials.gov returned malformed JSON.")
	}

	return value, nil
}

func (e *clinicalTrialsExecutor) fetchWithOfficialRedirects(ctx context.Context, initial *url.URL) ([]byte, int, error) {
	client := e.manualRedirectClient()
	originalQuery := initial.RawQuery
	current := *initial
	for redirectCount := 0; redirectCount <= clinicalTrialsMaxRedirects; redirectCount++ {
		var header http.Header
		raw, status, err := providers.DoProviderCall(ctx, client, providers.ProviderCall{
			Method:         http.MethodGet,
			URL:            current.String(),
			ResponseHeader: &header,
		})
		if err != nil {
			return nil, 0, err
		}
		if !clinicalTrialsRedirects[status] {
			return raw, status, nil
		}

		location := header.Get("location")
		if location == "" || redirectCount == clinicalTrialsMaxRedirects {
			return nil, 0, contract.Errorf(contract.ErrProviderRequest, "ClinicalTrials.gov returned an invalid or excessive redirect.")
		}
		redirected, err := current.Parse(location)
		if err != nil {
			return nil, 0, contract.Errorf(contract.ErrProviderRequest, "ClinicalTrials.gov returned an invalid redirect location.")
		}
		if !e.allowedURL(redirected) {
			return nil, 0, contract.Errorf(contract.ErrProviderRequest, "ClinicalTrials.gov redirected outside the official /api/v2 boundary.")
		}
		original, err := url.ParseQuery(originalQuery)
		if err != nil {
			return nil, 0, contract.Errorf(contract.ErrProviderRequest, "ClinicalTrials.gov returned an invalid redirect location.")
		}
		merged := redirected.Query()
		for key, values := range original {
			if _, exists := merged[key]; exists {
				continue
			}
			for _, value := range values {
				merged.Add(key, value)
			}
		}
		redirected.RawQuery = merged.Encode()
		if err := clinicalTrialsAssertURLWithinLimit(redirected); err != nil {
			return nil, 0, err
		}
		current = *redirected
	}

	return nil, 0, contract.Errorf(contract.ErrProviderRequest, "ClinicalTrials.gov redirect failed.")
}

func (e *clinicalTrialsExecutor) manualRedirectClient() *http.Client {
	base := e.client
	if base == nil {
		base = http.DefaultClient
	}
	clone := *base
	clone.CheckRedirect = func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	}

	return &clone
}

func (e *clinicalTrialsExecutor) effectiveBaseURL() string {
	if e.baseURL == "" {
		return clinicalTrialsBaseURL
	}

	return e.baseURL
}

func (e *clinicalTrialsExecutor) allowedURL(candidate *url.URL) bool {
	base, err := url.Parse(e.effectiveBaseURL())
	if err != nil {
		return false
	}
	basePath := strings.TrimRight(base.Path, "/")
	if candidate.Scheme != base.Scheme || candidate.Host != base.Host {
		return false
	}

	return candidate.Path == basePath || strings.HasPrefix(candidate.Path, basePath+"/")
}

func clinicalTrialsAssertURLWithinLimit(requestURL *url.URL) error {
	if len(requestURL.String()) > clinicalTrialsMaxRequestURLSize {
		return contract.Errorf(contract.ErrInvalidInput, "ClinicalTrials.gov request URL is too long; reduce identifiers, fields, or query text, or use get_studies_by_nct_ids for large identifier lists.")
	}

	return nil
}

func clinicalTrialsResponseError(status int, body string) error {
	message := strings.TrimSpace(body)
	if len(message) > 4096 {
		message = message[:4096]
	}
	if message == "" {
		message = fmt.Sprintf("ClinicalTrials.gov request failed with status %d", status)
	}
	switch status {
	case http.StatusBadRequest, http.StatusNotFound:
		return contract.Errorf(contract.ErrInvalidInput, "%s", message)
	default:
		return providers.ProviderStatusError(status, message)
	}
}

func clinicalTrialsResponseTooLargeError() error {
	return contract.Errorf(contract.ErrProviderRequest, "ClinicalTrials.gov response exceeds %d bytes; reduce pageSize, identifiers, or requested fields.", clinicalTrialsMaxResponseBytes)
}

func clinicalTrialsAssertFiltersNotIgnored(input map[string]any) error {
	hasFilter := false
	for _, name := range []string{"overallStatuses", "nctIds", "advancedFilter", "geo"} {
		if value, exists := input[name]; exists && value != nil {
			hasFilter = true
		}
	}
	if !hasFilter {
		return nil
	}
	for _, name := range []string{
		"conditionQuery", "termQuery", "locationQuery", "titleQuery", "interventionQuery",
		"outcomeQuery", "sponsorQuery", "leadSponsorQuery", "idQuery", "patientQuery",
	} {
		if clinicalTrialsIsNctIDOnlyQuery(clinicalTrialsOptionalInputString(input, name)) {
			return contract.Errorf(contract.ErrInvalidInput, "ClinicalTrials.gov ignores filters when any query contains only NCT IDs; use nctIds with filters instead.")
		}
	}

	return nil
}

func clinicalTrialsIsNctIDOnlyQuery(value string) bool {
	tokens := strings.FieldsFunc(value, func(character rune) bool {
		return strings.ContainsRune(", \t\n\r\f\v", character)
	})
	if len(tokens) == 0 {
		return false
	}
	for _, token := range tokens {
		if !clinicalTrialsIsNctID(token) {
			return false
		}
	}

	return true
}

func clinicalTrialsIsNctID(value string) bool {
	if len(value) < 4 || len(value) > 11 || !strings.EqualFold(value[:3], "NCT") {
		return false
	}
	digits := value[3:]
	number, err := strconv.Atoi(digits)
	if err != nil || number <= 0 {
		return false
	}
	for _, digit := range digits {
		if digit < '0' || digit > '9' {
			return false
		}
	}

	return true
}

func clinicalTrialsStudyFields(extra []string) []string {
	seen := make(map[string]bool, len(clinicalTrialsSummaryFields)+len(extra))
	fields := make([]string, 0, len(clinicalTrialsSummaryFields)+len(extra))
	for _, field := range append(append([]string{}, clinicalTrialsSummaryFields...), extra...) {
		if seen[field] {
			continue
		}
		seen[field] = true
		fields = append(fields, field)
	}

	return fields
}

func clinicalTrialsFormatDecimal(value float64) string {
	return strconv.FormatFloat(value, 'f', -1, 64)
}

func clinicalTrialsNormalizeNctID(value string) string {
	trimmed := strings.TrimSpace(value)
	if len(trimmed) < 3 {
		return trimmed
	}
	digits := trimmed[3:]
	number := 0
	parsed := false
	for _, character := range digits {
		if character < '0' || character > '9' {
			break
		}
		number = number*10 + int(character-'0')
		parsed = true
	}
	if !parsed {
		return "NCT00000NaN"
	}

	return fmt.Sprintf("NCT%08d", number)
}

func clinicalTrialsUniqueStrings(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}

	return out
}

func clinicalTrialsIdentification(raw map[string]any) (map[string]any, error) {
	protocol, err := clinicalTrialsRecord(raw["protocolSection"], "ClinicalTrials.gov protocolSection")
	if err != nil {
		return nil, err
	}

	return clinicalTrialsRecord(protocol["identificationModule"], "ClinicalTrials.gov identificationModule")
}

func clinicalTrialsIdentity(raw map[string]any) (map[string]any, error) {
	protocol, err := clinicalTrialsRecord(raw["protocolSection"], "ClinicalTrials.gov protocolSection")
	if err != nil {
		return nil, err
	}
	identification, err := clinicalTrialsIdentification(raw)
	if err != nil {
		return nil, err
	}
	nctIDRaw, err := clinicalTrialsResponseString(identification["nctId"], "ClinicalTrials.gov nctId")
	if err != nil {
		return nil, err
	}
	briefTitle, err := clinicalTrialsResponseString(identification["briefTitle"], "ClinicalTrials.gov briefTitle")
	if err != nil {
		return nil, err
	}
	status := clinicalTrialsOptionalRecord(protocol["statusModule"])

	return map[string]any{
		"nctId":         clinicalTrialsNormalizeNctID(nctIDRaw),
		"briefTitle":    briefTitle,
		"overallStatus": clinicalTrialsNullableString(status["overallStatus"]),
	}, nil
}

func normalizeClinicalTrialsStudy(raw map[string]any) (map[string]any, error) {
	protocol, err := clinicalTrialsRecord(raw["protocolSection"], "ClinicalTrials.gov protocolSection")
	if err != nil {
		return nil, err
	}
	identification, err := clinicalTrialsIdentification(raw)
	if err != nil {
		return nil, err
	}
	nctIDRaw, err := clinicalTrialsResponseString(identification["nctId"], "ClinicalTrials.gov nctId")
	if err != nil {
		return nil, err
	}
	nctID := clinicalTrialsNormalizeNctID(nctIDRaw)
	briefTitle, err := clinicalTrialsResponseString(identification["briefTitle"], "ClinicalTrials.gov briefTitle")
	if err != nil {
		return nil, err
	}

	status := clinicalTrialsOptionalRecord(protocol["statusModule"])
	design := clinicalTrialsOptionalRecord(protocol["designModule"])
	conditionsModule := clinicalTrialsOptionalRecord(protocol["conditionsModule"])
	interventionsModule := clinicalTrialsOptionalRecord(protocol["armsInterventionsModule"])
	sponsors := clinicalTrialsOptionalRecord(protocol["sponsorCollaboratorsModule"])
	leadSponsor := clinicalTrialsOptionalRecord(sponsors["leadSponsor"])

	rawInterventions, err := clinicalTrialsOptionalRecordArray(interventionsModule["interventions"], "ClinicalTrials.gov interventions")
	if err != nil {
		return nil, err
	}
	interventions := make([]map[string]any, 0, len(rawInterventions))
	for index, intervention := range rawInterventions {
		name, err := clinicalTrialsResponseString(intervention["name"], fmt.Sprintf("ClinicalTrials.gov interventions[%d].name", index))
		if err != nil {
			return nil, err
		}
		interventions = append(interventions, map[string]any{
			"name": name,
			"type": clinicalTrialsNullableString(intervention["type"]),
			"raw":  intervention,
		})
	}

	phases, err := clinicalTrialsOptionalResponseStringArray(design["phases"], "ClinicalTrials.gov phases")
	if err != nil {
		return nil, err
	}
	if phases == nil {
		phases = []string{}
	}
	conditions, err := clinicalTrialsOptionalResponseStringArray(conditionsModule["conditions"], "ClinicalTrials.gov conditions")
	if err != nil {
		return nil, err
	}
	if conditions == nil {
		conditions = []string{}
	}
	hasResults, err := clinicalTrialsResponseBool(raw["hasResults"], "ClinicalTrials.gov hasResults")
	if err != nil {
		return nil, err
	}

	return map[string]any{
		"nctId":         nctID,
		"briefTitle":    briefTitle,
		"officialTitle": clinicalTrialsNullableString(identification["officialTitle"]),
		"overallStatus": clinicalTrialsNullableString(status["overallStatus"]),
		"studyType":     clinicalTrialsNullableString(design["studyType"]),
		"phases":        phases,
		"conditions":    conditions,
		"interventions": interventions,
		"leadSponsor":   clinicalTrialsNullableString(leadSponsor["name"]),
		"hasResults":    hasResults,
		"studyUrl":      "https://clinicaltrials.gov/study/" + url.PathEscape(nctID),
		"raw":           raw,
	}, nil
}

func normalizeClinicalTrialsContact(contact map[string]any) map[string]any {
	return map[string]any{
		"name":           clinicalTrialsNullableString(contact["name"]),
		"role":           clinicalTrialsNullableString(contact["role"]),
		"phone":          clinicalTrialsNullableString(contact["phone"]),
		"phoneExtension": clinicalTrialsNullableString(contact["phoneExt"]),
		"email":          clinicalTrialsNullableString(contact["email"]),
		"raw":            contact,
	}
}

func clinicalTrialsInputString(input map[string]any, name string) (string, error) {
	value, ok := input[name].(string)
	if !ok || strings.TrimSpace(value) == "" {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a non-empty string.", name)
	}

	return strings.TrimSpace(value), nil
}

func clinicalTrialsOptionalInputString(input map[string]any, name string) string {
	value, _ := input[name].(string)

	return strings.TrimSpace(value)
}

func clinicalTrialsRequiredNctID(input map[string]any) (string, error) {
	value, err := clinicalTrialsInputString(input, "nctId")
	if err != nil {
		return "", err
	}

	return clinicalTrialsValidateNctID(value, "nctId")
}

func clinicalTrialsRequiredNctIDs(input map[string]any, name string, max int) ([]string, error) {
	values, ok, err := clinicalTrialsOptionalStringArray(input, name)
	if err != nil {
		return nil, err
	}
	if !ok || len(values) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must contain at least one identifier.", name)
	}
	if max > 0 && len(values) > max {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must contain at most %d identifiers.", name, max)
	}
	out := make([]string, 0, len(values))
	for _, value := range values {
		normalized, err := clinicalTrialsValidateNctID(value, name)
		if err != nil {
			return nil, err
		}
		out = append(out, normalized)
	}

	return out, nil
}

func clinicalTrialsInputNctIDs(input map[string]any, name string, max int) ([]string, bool, error) {
	values, ok, err := clinicalTrialsOptionalStringArray(input, name)
	if err != nil || !ok {
		return nil, false, err
	}
	if len(values) == 0 {
		return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must contain at least one identifier.", name)
	}
	if max > 0 && len(values) > max {
		return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must contain at most %d identifiers.", name, max)
	}
	out := make([]string, 0, len(values))
	for _, value := range values {
		normalized, err := clinicalTrialsValidateNctID(value, name)
		if err != nil {
			return nil, false, err
		}
		out = append(out, normalized)
	}

	return out, true, nil
}

func clinicalTrialsValidateNctID(value string, name string) (string, error) {
	trimmed := strings.TrimSpace(value)
	if !clinicalTrialsNctIDPattern.MatchString(trimmed) {
		return "", contract.Errorf(contract.ErrInvalidInput, "%s must be a ClinicalTrials.gov identifier such as NCT04280705.", name)
	}

	return clinicalTrialsNormalizeNctID(trimmed), nil
}

func clinicalTrialsOptionalStringArray(input map[string]any, name string) ([]string, bool, error) {
	value, exists := input[name]
	if !exists || value == nil {
		return nil, false, nil
	}
	var items []any
	switch list := value.(type) {
	case []any:
		items = list
	case []string:
		items = make([]any, len(list))
		for index, item := range list {
			items[index] = item
		}
	default:
		return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of strings.", name)
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, false, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of non-empty strings.", name)
		}
		out = append(out, strings.TrimSpace(text))
	}

	return out, true, nil
}

func clinicalTrialsInputMarkupFormat(input map[string]any) (string, error) {
	value := clinicalTrialsOptionalInputString(input, "markupFormat")
	if value == "" {
		return "", nil
	}
	if value != "markdown" && value != "legacy" {
		return "", contract.Errorf(contract.ErrInvalidInput, "markupFormat must be markdown or legacy.")
	}

	return value, nil
}

func clinicalTrialsInputBool(input map[string]any, name string) (bool, bool, error) {
	value, exists := input[name]
	if !exists || value == nil {
		return false, false, nil
	}
	flag, ok := value.(bool)
	if !ok {
		return false, false, contract.Errorf(contract.ErrInvalidInput, "%s must be a boolean.", name)
	}

	return flag, true, nil
}

func clinicalTrialsInputNumber(record map[string]any, name string) (float64, error) {
	value, exists := record[name]
	if !exists {
		return 0, contract.Errorf(contract.ErrInvalidInput, "geo.%s is required.", name)
	}
	switch number := value.(type) {
	case int:
		return float64(number), nil
	case float64:
		if math.IsNaN(number) || math.IsInf(number, 0) {
			return 0, contract.Errorf(contract.ErrInvalidInput, "geo.%s must be a finite number.", name)
		}

		return number, nil
	default:
		return 0, contract.Errorf(contract.ErrInvalidInput, "geo.%s must be a number.", name)
	}
}

func clinicalTrialsInputInteger(value any, name string) (int, error) {
	switch number := value.(type) {
	case int:
		return number, nil
	case float64:
		if math.IsNaN(number) || math.IsInf(number, 0) || number != math.Trunc(number) {
			return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", name)
		}

		return int(number), nil
	default:
		return 0, contract.Errorf(contract.ErrInvalidInput, "%s must be an integer.", name)
	}
}

func clinicalTrialsInputRecordArray(value any, name string) ([]map[string]any, error) {
	if records, ok := value.([]map[string]any); ok {
		return records, nil
	}
	list, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of objects.", name)
	}
	out := make([]map[string]any, 0, len(list))
	for _, item := range list {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "%s must be an array of objects.", name)
		}
		out = append(out, record)
	}

	return out, nil
}

func clinicalTrialsRecord(value any, label string) (map[string]any, error) {
	record, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an object.", label)
	}

	return record, nil
}

func clinicalTrialsRecordArray(value any, label string) ([]map[string]any, error) {
	list, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an array.", label)
	}
	out := make([]map[string]any, 0, len(list))
	for index, item := range list {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s[%d] must be an object.", label, index)
		}
		out = append(out, record)
	}

	return out, nil
}

func clinicalTrialsOptionalRecordArray(value any, label string) ([]map[string]any, error) {
	if value == nil {
		return nil, nil
	}

	return clinicalTrialsRecordArray(value, label)
}

func clinicalTrialsResponseString(value any, label string) (string, error) {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return "", contract.Errorf(contract.ErrProviderRequest, "%s must be a non-empty string.", label)
	}

	return strings.TrimSpace(text), nil
}

func clinicalTrialsResponseStringArray(value any, label string) ([]string, error) {
	list, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "%s must be an array.", label)
	}
	out := make([]string, 0, len(list))
	for index, item := range list {
		text, ok := item.(string)
		if !ok || strings.TrimSpace(text) == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "%s[%d] must be a non-empty string.", label, index)
		}
		out = append(out, strings.TrimSpace(text))
	}

	return out, nil
}

func clinicalTrialsOptionalResponseStringArray(value any, label string) ([]string, error) {
	if value == nil {
		return nil, nil
	}

	return clinicalTrialsResponseStringArray(value, label)
}

func clinicalTrialsResponseBool(value any, label string) (bool, error) {
	flag, ok := value.(bool)
	if !ok {
		return false, contract.Errorf(contract.ErrProviderRequest, "%s must be a boolean.", label)
	}

	return flag, nil
}

func clinicalTrialsOptionalBool(value any) any {
	if flag, ok := value.(bool); ok {
		return flag
	}

	return nil
}

func clinicalTrialsOptionalInteger(value any) any {
	switch number := value.(type) {
	case int:
		return number
	case float64:
		if !math.IsNaN(number) && !math.IsInf(number, 0) && number == math.Trunc(number) {
			return int(number)
		}
	}

	return nil
}

func clinicalTrialsOptionalFloat(value any) (float64, bool) {
	switch number := value.(type) {
	case int:
		return float64(number), true
	case float64:
		if math.IsNaN(number) || math.IsInf(number, 0) {
			return 0, false
		}

		return number, true
	default:
		return 0, false
	}
}

func clinicalTrialsOptionalRecord(value any) map[string]any {
	record, ok := value.(map[string]any)
	if !ok {
		return nil
	}

	return record
}

func clinicalTrialsOptionalRecordOrNil(value any) any {
	if record := clinicalTrialsOptionalRecord(value); record != nil {
		return record
	}

	return nil
}

func clinicalTrialsNullableString(value any) any {
	text, ok := value.(string)
	if !ok || strings.TrimSpace(text) == "" {
		return nil
	}

	return strings.TrimSpace(text)
}
