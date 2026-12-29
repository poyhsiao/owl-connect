package geo

import (
	"app/services/contract"
	"app/services/providers"
	"context"
	"net/http"
	"strconv"
	"strings"
)

const google_mapsAPIBaseURL = "https://places.googleapis.com"

type google_mapsExecutor struct {
	client  *http.Client
	baseURL string
}

func NewGoogleMapsExecutor() *google_mapsExecutor {
	return &google_mapsExecutor{client: http.DefaultClient, baseURL: google_mapsAPIBaseURL}
}

var google_mapsActionSpecs = map[string]providers.ActionSpec{
	"google_maps.autocomplete_places":  {Method: http.MethodPost, Path: "/v1/places:autocomplete", Body: []providers.ActionField{{Name: "input", Input: "input", Required: true}, {Name: "sessionToken", Input: "sessionToken"}, {Name: "languageCode", Input: "languageCode"}, {Name: "regionCode", Input: "regionCode"}}},
	"google_maps.compute_route_matrix": {Method: http.MethodPost, Path: "/distanceMatrix/v2:computeRouteMatrix", Body: []providers.ActionField{{Name: "origins", Input: "origins", Kind: providers.ActionRaw, Required: true}, {Name: "destinations", Input: "destinations", Kind: providers.ActionRaw, Required: true}}, BodyExtra: true, BodyExcluded: []string{"fieldMask"}},
	"google_maps.compute_routes":       {Method: http.MethodPost, Path: "/directions/v2:computeRoutes", Body: []providers.ActionField{{Name: "origin", Input: "origin", Kind: providers.ActionObject, Required: true}, {Name: "destination", Input: "destination", Kind: providers.ActionObject, Required: true}}, BodyExtra: true, BodyExcluded: []string{"fieldMask"}},
	"google_maps.geocode_address":      {Method: http.MethodGet, Path: "/maps/api/geocode/json", Query: []providers.ActionField{{Name: "address", Input: "address", Required: true}, {Name: "bounds", Input: "bounds"}, {Name: "components", Input: "components"}, {Name: "language", Input: "language"}, {Name: "region", Input: "region"}}},
	"google_maps.get_place":            {Method: http.MethodGet, Path: "/v1/places/{placeId}", Query: []providers.ActionField{{Name: "languageCode", Input: "languageCode"}, {Name: "regionCode", Input: "regionCode"}}, Headers: map[string]string{"x-goog-fieldmask": "id,displayName,formattedAddress,location,types,businessStatus,googleMapsUri"}},
	"google_maps.reverse_geocode":      {Method: http.MethodGet, Path: "/maps/api/geocode/json", Query: []providers.ActionField{{Name: "latlng", Input: "coordinates", Required: true}, {Name: "result_type", Input: "resultTypes", Kind: providers.ActionCSV}, {Name: "location_type", Input: "locationTypes", Kind: providers.ActionCSV}, {Name: "language", Input: "language"}, {Name: "region", Input: "region"}}},
	"google_maps.search_nearby_places": {Method: http.MethodPost, Path: "/v1/places:searchNearby", Headers: map[string]string{"x-goog-fieldmask": "places.id,places.displayName,places.formattedAddress,places.location,places.types,places.businessStatus,places.googleMapsUri"}, BodyExtra: true, BodyExcluded: []string{"fieldMask", "latitude", "longitude", "radiusMeters"}},
	"google_maps.search_places":        {Method: http.MethodPost, Path: "/v1/places:searchText", Body: []providers.ActionField{{Name: "textQuery", Input: "textQuery", Required: true}, {Name: "pageSize", Input: "pageSize", Kind: providers.ActionInt}, {Name: "pageToken", Input: "pageToken"}, {Name: "languageCode", Input: "languageCode"}, {Name: "regionCode", Input: "regionCode"}}, Headers: map[string]string{"x-goog-fieldmask": "places.id,places.displayName,places.formattedAddress,places.location,places.types,places.businessStatus,places.googleMapsUri,nextPageToken"}},
}

func (e *google_mapsExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec, ok := google_mapsActionSpecs[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	auth, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Google Maps", providers.APIKeyHeader("x-goog-api-key", ""))
	if err != nil {
		return nil, err
	}
	specCopy := spec
	headers := map[string]string{}
	queryKey := false
	switch req.ActionID {
	case "google_maps.geocode_address", "google_maps.reverse_geocode":
		queryKey = true
	case "google_maps.search_places", "google_maps.search_nearby_places", "google_maps.get_place":
		mask := providers.ProviderOptionalString(req.Input, "fieldMask")
		if mask != "" {
			headers["x-goog-fieldmask"] = mask
		}
	case "google_maps.compute_routes", "google_maps.compute_route_matrix":
		mask := providers.ProviderOptionalString(req.Input, "fieldMask")
		if mask == "" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "fieldMask is required.")
		}
		headers["x-goog-fieldmask"] = mask
		if req.ActionID == "google_maps.compute_route_matrix" && mask != "*" {
			found := false
			for _, part := range strings.Split(mask, ",") {
				if strings.TrimSpace(part) == "status" {
					found = true
				}
			}
			if !found {
				return nil, contract.Errorf(contract.ErrInvalidInput, "fieldMask for compute_route_matrix must include status.")
			}
		}
	}
	if queryKey {
		specCopy.Query = append(specCopy.Query, providers.ActionField{Name: "key", Kind: providers.ActionConst, Const: secret})
	} else {
		headers[auth.HeaderName] = auth.HeaderValue
	}
	if req.ActionID == "google_maps.reverse_geocode" {
		lat, latOK, err := providers.ProviderOptionalNumber(req.Input, "latitude")
		if err != nil || !latOK {
			return nil, contract.Errorf(contract.ErrInvalidInput, "latitude must be a number.")
		}
		lon, lonOK, err := providers.ProviderOptionalNumber(req.Input, "longitude")
		if err != nil || !lonOK {
			return nil, contract.Errorf(contract.ErrInvalidInput, "longitude must be a number.")
		}
		specCopy.Query = append(specCopy.Query, providers.ActionField{Name: "latlng", Kind: providers.ActionConst,
			Const: strconv.FormatFloat(lat, 'f', -1, 64) + "," + strconv.FormatFloat(lon, 'f', -1, 64)})
	}
	if req.ActionID == "google_maps.search_nearby_places" {
		lat, _, _ := providers.ProviderOptionalNumber(req.Input, "latitude")
		lon, _, _ := providers.ProviderOptionalNumber(req.Input, "longitude")
		radius, _, _ := providers.ProviderOptionalNumber(req.Input, "radiusMeters")
		specCopy.Body = append(specCopy.Body, providers.ActionField{Name: "locationRestriction", Kind: providers.ActionConst,
			Const: map[string]any{"circle": map[string]any{"center": map[string]any{"latitude": lat, "longitude": lon}, "radius": radius}}})
	}
	return providers.ExecuteActionSpec(ctx, e.client, e.baseURL, specCopy, req.Input, headers, secret)

}
