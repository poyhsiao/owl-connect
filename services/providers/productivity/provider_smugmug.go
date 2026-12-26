package productivity

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const smugmugAPIBaseURL = "https://api.smugmug.com/api/v2"

var smugmugMetaKeys = map[string]bool{
	"Uri": true, "Locator": true, "LocatorType": true, "UriDescription": true,
	"EndpointType": true, "DocUri": true, "Pages": true, "Options": true, "Timing": true,
}

type smugmugExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSmugmugExecutor() *smugmugExecutor {
	return &smugmugExecutor{client: http.DefaultClient, baseURL: smugmugAPIBaseURL}
}

func (e *smugmugExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "SmugMug", providers.APIKeyQuery("APIKey"))
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	action := strings.TrimPrefix(req.ActionID, "smugmug.")
	origin := "https://api.smugmug.com"
	if parsed, err := url.Parse(e.baseURL); err == nil && parsed.Scheme != "" && parsed.Host != "" {
		origin = parsed.Scheme + "://" + parsed.Host
	}

	requestObject := func(path string, query url.Values) (map[string]any, error) {
		return e.readObject(ctx, path, query, secret, origin)
	}
	requestList := func(path string, query url.Values) ([]any, map[string]any, error) {
		return e.readList(ctx, path, query, secret, origin)
	}
	relatedObject := func(rootPath, relation string, query url.Values) (map[string]any, error) {
		root, err := requestObject(rootPath, nil)
		if err != nil {
			return nil, err
		}
		uri := smugmugRelationURI(root, relation)
		if uri == "" {
			return nil, contract.Errorf(contract.ErrProviderRequest, "smugmug response is missing the %s relation", relation)
		}
		return e.readObject(ctx, uri, query, secret, origin)
	}
	relatedList := func(rootPath, relation string, query url.Values) ([]any, map[string]any, error) {
		root, err := requestObject(rootPath, nil)
		if err != nil {
			return nil, nil, err
		}
		uri := smugmugRelationURI(root, relation)
		if uri == "" {
			return nil, nil, contract.Errorf(contract.ErrProviderRequest, "smugmug response is missing the %s relation", relation)
		}
		return e.readList(ctx, uri, query, secret, origin)
	}

	nickname, nickErr := providers.ProviderInputString(input, "nickname")
	nodeID, nodeErr := providers.ProviderInputString(input, "nodeId")
	albumKey, albumErr := providers.ProviderInputString(input, "albumKey")
	imageKey, imageErr := providers.ProviderInputString(input, "imageKey")

	switch action {
	case "get_user":
		if nickErr != nil {
			return nil, nickErr
		}
		user, err := requestObject("/user/"+providers.JSEncode(nickname), nil)
		return map[string]any{"user": user}, err
	case "get_user_profile":
		if nickErr != nil {
			return nil, nickErr
		}
		obj, err := relatedObject("/user/"+providers.JSEncode(nickname), "UserProfile", nil)
		return map[string]any{"userProfile": obj}, err
	case "get_user_features":
		if nickErr != nil {
			return nil, nickErr
		}
		obj, err := relatedObject("/user/"+providers.JSEncode(nickname), "Features", nil)
		return map[string]any{"features": obj}, err
	case "get_user_root_node":
		if nickErr != nil {
			return nil, nickErr
		}
		obj, err := relatedObject("/user/"+providers.JSEncode(nickname), "Node", nil)
		return map[string]any{"rootNode": obj}, err
	case "get_user_bio_image":
		if nickErr != nil {
			return nil, nickErr
		}
		obj, err := relatedObject("/user/"+providers.JSEncode(nickname), "BioImage", nil)
		return map[string]any{"bioImage": obj}, err
	case "get_user_featured_albums":
		if nickErr != nil {
			return nil, nickErr
		}
		items, pages, err := relatedList("/user/"+providers.JSEncode(nickname), "UserFeaturedAlbums", nil)
		return map[string]any{"featuredAlbums": items, "pages": pages}, err
	case "search_user_content":
		if nickErr != nil {
			return nil, nickErr
		}
		query, err := providers.ProviderInputString(input, "query")
		if err != nil {
			return nil, err
		}
		params := smugmugQuery(input, "Order", "count", "start")
		params.Set("q", query)
		items, pages, err := requestList("/user/"+providers.JSEncode(nickname)+"!imagesearch", params)
		return map[string]any{"images": items, "pages": pages}, err
	case "get_folder_by_user_path":
		if nickErr != nil {
			return nil, nickErr
		}
		folder, err := requestObject(smugmugFolderPath(nickname, providers.ProviderOptionalString(input, "folderPath")), nil)
		if err != nil {
			return nil, err
		}
		if id := providers.ProviderOptionalString(input, "folderId"); id != "" {
			if actual, _ := folder["FolderID"].(string); actual != "" && actual != id {
				return nil, contract.Errorf(contract.ErrInvalidInput, "folderId does not match the resolved folder")
			}
		}
		return map[string]any{"folder": folder}, nil
	case "get_folder_details":
		if nodeErr != nil {
			return nil, nodeErr
		}
		folder, err := requestObject("/node/"+providers.JSEncode(nodeID), nil)
		if err != nil {
			return nil, err
		}
		if folderType, _ := folder["Type"].(string); folderType != "" && folderType != "Folder" {
			return nil, contract.Errorf(contract.ErrInvalidInput, "the requested node is not a folder")
		}
		return map[string]any{"folder": folder}, nil
	case "get_folder_subfolders", "get_folder_albums":
		if nickErr != nil {
			return nil, nickErr
		}
		folder, err := requestObject(smugmugFolderPath(nickname, providers.ProviderOptionalString(input, "folderPath")), nil)
		if err != nil {
			return nil, err
		}
		if id := providers.ProviderOptionalString(input, "folderId"); id != "" {
			if actual, _ := folder["FolderID"].(string); actual != "" && actual != id {
				return nil, contract.Errorf(contract.ErrInvalidInput, "folderId does not match the resolved folder")
			}
		}
		relation := "Folders"
		resultKey := "folders"
		if action == "get_folder_albums" {
			relation, resultKey = "FolderAlbums", "albums"
		}
		uri := smugmugRelationURI(folder, relation)
		if uri == "" {
			return map[string]any{resultKey: []any{}, "pages": smugmugPages(nil, 0)}, nil
		}
		items, pages, err := e.readList(ctx, uri, nil, secret, origin)
		return map[string]any{resultKey: items, "pages": pages}, err
	case "list_child_nodes":
		if nodeErr != nil {
			return nil, nodeErr
		}
		items, pages, err := requestList("/node/"+providers.JSEncode(nodeID)+"!children", smugmugQuery(input, "count", "start"))
		return map[string]any{"nodes": items, "pages": pages}, err
	case "get_node_parent":
		if nodeErr != nil {
			return nil, nodeErr
		}
		obj, err := relatedObject("/node/"+providers.JSEncode(nodeID), "ParentNode", nil)
		return map[string]any{"parentNode": obj}, err
	case "get_node_parents":
		if nodeErr != nil {
			return nil, nodeErr
		}
		items, pages, err := relatedList("/node/"+providers.JSEncode(nodeID), "ParentNodes", nil)
		return map[string]any{"parentNodes": items, "pages": pages}, err
	case "get_node_highlight_image":
		if nodeErr != nil {
			return nil, nodeErr
		}
		obj, err := relatedObject("/node/"+providers.JSEncode(nodeID), "HighlightImage", nil)
		return map[string]any{"highlightImage": obj}, err
	case "get_album":
		if albumErr != nil {
			return nil, albumErr
		}
		obj, err := requestObject("/album/"+providers.JSEncode(albumKey), nil)
		return map[string]any{"album": obj}, err
	case "get_album_highlight_image":
		if albumErr != nil {
			return nil, albumErr
		}
		obj, err := relatedObject("/album/"+providers.JSEncode(albumKey), "HighlightImage", nil)
		return map[string]any{"highlightImage": obj}, err
	case "get_album_images":
		if albumErr != nil {
			return nil, albumErr
		}
		items, pages, err := relatedList("/album/"+providers.JSEncode(albumKey), "AlbumImages", smugmugQuery(input, "count", "start"))
		return map[string]any{"albumImages": items, "pages": pages}, err
	case "get_album_image":
		if albumErr != nil || imageErr != nil {
			if albumErr != nil {
				return nil, albumErr
			}
			return nil, imageErr
		}
		obj, err := requestObject("/album/"+providers.JSEncode(albumKey)+"/image/"+providers.JSEncode(imageKey), nil)
		return map[string]any{"albumImage": obj}, err
	case "get_image":
		if imageErr != nil {
			return nil, imageErr
		}
		obj, err := requestObject("/image/"+providers.JSEncode(imageKey), nil)
		return map[string]any{"image": obj}, err
	case "get_image_metadata":
		if imageErr != nil {
			return nil, imageErr
		}
		obj, err := relatedObject("/image/"+providers.JSEncode(imageKey), "ImageMetadata", nil)
		return map[string]any{"imageMetadata": obj}, err
	case "get_image_sizes", "get_image_size_details":
		if imageErr != nil {
			return nil, imageErr
		}
		details, err := relatedObject("/image/"+providers.JSEncode(imageKey), "ImageSizeDetails", nil)
		if err != nil {
			return nil, err
		}
		if action == "get_image_size_details" {
			return map[string]any{"imageSizeDetails": details}, nil
		}
		return smugmugExtractImageSizes(details), nil
	default:
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
}

func (e *smugmugExecutor) smugRequestURL(ctx context.Context, path string, query url.Values, secret, origin string) (string, error) {
	target := path
	if !strings.HasPrefix(path, "http://") && !strings.HasPrefix(path, "https://") {
		base := strings.TrimRight(e.baseURL, "/")
		if !strings.HasPrefix(path, "/") {
			path = "/" + path
		}
		target = base + path
	} else {
		parsed, err := url.Parse(path)
		if err != nil || parsed.Scheme+"://"+parsed.Host != origin {
			return "", contract.Errorf(contract.ErrProviderRequest, "smugmug relation URL must use %s", origin)
		}
	}
	if query == nil {
		query = url.Values{}
	}
	query.Set("APIKey", secret)
	if !query.Has("_verbosity") {
		query.Set("_verbosity", "1")
	}
	return target + "?" + query.Encode(), nil
}

func (e *smugmugExecutor) smugRaw(ctx context.Context, path string, query url.Values, secret, origin string) (map[string]any, error) {
	target, err := e.smugRequestURL(ctx, path, query, secret, origin)
	if err != nil {
		return nil, err
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{Method: http.MethodGet, URL: target})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		message := providers.ProviderJSONErrorMessage(raw, "Message", "message", "Error", "error")
		if message == "" {
			message = fmt.Sprintf("SmugMug request failed with HTTP %d", status)
		}
		return nil, providers.ProviderRedactError(providers.ProviderStatusError(status, message), secret)
	}
	if parseErr != nil {
		return nil, providers.ProviderRedactError(parseErr, secret)
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "smugmug returned an invalid JSON response")
	}
	responseBody, ok := record["Response"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "smugmug response is missing Response data")
	}
	return responseBody, nil
}

func (e *smugmugExecutor) readObject(ctx context.Context, path string, query url.Values, secret, origin string) (map[string]any, error) {
	responseBody, err := e.smugRaw(ctx, path, query, secret, origin)
	if err != nil {
		return nil, err
	}
	for key, value := range responseBody {
		if !smugmugMetaKeys[key] {
			record, ok := value.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "smugmug returned an invalid object response")
			}
			return record, nil
		}
	}
	return nil, contract.Errorf(contract.ErrProviderRequest, "smugmug response is missing primary data")
}

func (e *smugmugExecutor) readList(ctx context.Context, path string, query url.Values, secret, origin string) ([]any, map[string]any, error) {
	responseBody, err := e.smugRaw(ctx, path, query, secret, origin)
	if err != nil {
		return nil, nil, err
	}
	var items []any
	for key, value := range responseBody {
		if !smugmugMetaKeys[key] {
			if array, ok := value.([]any); ok {
				items = make([]any, 0, len(array))
				for _, item := range array {
					if _, ok := item.(map[string]any); ok {
						items = append(items, item)
					}
				}
			}
			break
		}
	}
	pages, _ := responseBody["Pages"].(map[string]any)
	return items, smugmugPages(pages, len(items)), nil
}

func smugmugRelationURI(record map[string]any, name string) string {
	uris, _ := record["Uris"].(map[string]any)
	relation := uris[name]
	if text, ok := relation.(string); ok {
		return text
	}
	if object, ok := relation.(map[string]any); ok {
		text, _ := object["Uri"].(string)
		return text
	}
	return ""
}

func smugmugQuery(input map[string]any, names ...string) url.Values {
	query := url.Values{}
	for _, name := range names {
		value := input[name]
		switch typed := value.(type) {
		case string:
			if strings.TrimSpace(typed) != "" {
				query.Set(name, typed)
			}
		case int, float64:
			query.Set(name, providers.ProviderStringValue(typed))
		case bool:
			query.Set(name, strconv.FormatBool(typed))
		}
	}
	return query
}

func smugmugFolderPath(nickname, folderPath string) string {
	segments := strings.Split(strings.Trim(folderPath, "/"), "/")
	parts := make([]string, 0, len(segments))
	for _, segment := range segments {
		if segment != "" {
			parts = append(parts, providers.JSEncode(segment))
		}
	}
	path := "/folder/user/" + providers.JSEncode(nickname)
	if len(parts) > 0 {
		path += "/" + strings.Join(parts, "/")
	}
	return path
}

func smugmugPages(pages map[string]any, count int) map[string]any {
	intOrDefault := func(key string, fallback int) int {
		if number, ok := providers.ProviderInteger(pages[key]); ok {
			return number
		}
		return fallback
	}
	return map[string]any{
		"count":          intOrDefault("Count", count),
		"start":          intOrDefault("Start", 1),
		"total":          intOrDefault("Total", count),
		"firstPage":      pages["FirstPage"],
		"prevPage":       pages["PrevPage"],
		"nextPage":       pages["NextPage"],
		"lastPage":       pages["LastPage"],
		"requestedCount": intOrDefault("RequestedCount", count),
	}
}

func smugmugExtractImageSizes(details map[string]any) map[string]any {
	usable := []any{}
	if items, ok := details["UsableSizes"].([]any); ok {
		for _, item := range items {
			usable = append(usable, providers.ProviderStringValue(item))
		}
	}
	sizes := []map[string]any{}
	for key, value := range details {
		if !strings.HasPrefix(key, "ImageSize") {
			continue
		}
		size, ok := value.(map[string]any)
		if !ok {
			continue
		}
		entry := map[string]any{"name": key}
		if url, ok := size["Url"].(string); ok && url != "" {
			entry["url"] = url
		}
		if number, ok := providers.ProviderInteger(size["Width"]); ok {
			entry["width"] = number
		}
		if number, ok := providers.ProviderInteger(size["Height"]); ok {
			entry["height"] = number
		}
		if number, ok := providers.ProviderInteger(size["Size"]); ok {
			entry["size"] = number
		}
		if ext, ok := size["Ext"].(string); ok && ext != "" {
			entry["ext"] = ext
		}
		if md5, ok := size["Md5"].(string); ok && md5 != "" {
			entry["md5"] = md5
		}
		sizes = append(sizes, entry)
	}
	sort.Slice(sizes, func(i, j int) bool { return sizes[i]["name"].(string) < sizes[j]["name"].(string) })
	return map[string]any{"usableSizes": usable, "sizes": sizes}
}
