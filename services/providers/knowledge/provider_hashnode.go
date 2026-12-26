package knowledge

import (
	"context"
	"fmt"
	"net/http"

	"app/services/contract"
	"app/services/providers"
)

const hashnodeAPIBaseURL = "https://gql-beta.hashnode.com/"

const (
	hashnodeUserSelection         = `id username name email profilePicture tagline location dateJoined`
	hashnodePublicationSelection  = `id title url isTeam`
	hashnodePageInfoSelection     = `hasNextPage endCursor`
	hashnodeUserSummarySelection  = `id username name`
	hashnodePostSummarySelection  = `id title subtitle slug url brief publishedAt updatedAt`
	hashnodePostSelection         = hashnodePostSummarySelection + ` content { markdown html } author { ` + hashnodeUserSummarySelection + ` } tags { id name slug } readTimeInMinutes views`
	hashnodeMutationPostSelection = `id title slug url publishedAt updatedAt`
	hashnodeDraftSelection        = `id title subtitle slug content { markdown html } author { ` + hashnodeUserSummarySelection +
		` } publication { ` + hashnodePublicationSelection + ` } tags { id name slug } updatedAt scheduledDate isSubmittedForReview`
)

type hashnodeOperation struct {
	name      string
	query     string
	variables func(map[string]any) (map[string]any, error)
	outputKey string
	dataPath  string
}

type hashnodeExecutor struct {
	client  *http.Client
	baseURL string
}

func NewHashnodeExecutor() *hashnodeExecutor {
	return &hashnodeExecutor{client: http.DefaultClient, baseURL: hashnodeAPIBaseURL}
}

func (e *hashnodeExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	_, secret, err := providers.ResolveAPIKeySecret(req.Credentials, "Hashnode", providers.APIKeyHeader("Authorization", "Bearer "))
	if err != nil {
		return nil, err
	}
	op, ok := hashnodeOperations[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	variables, err := op.variables(req.Input)
	if err != nil {
		return nil, err
	}

	body := map[string]any{"operationName": op.name, "query": op.query, "variables": variables}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost, URL: e.baseURL, Body: body,
		Headers: map[string]string{
			"authorization": "Bearer " + secret,
			"accept":        "application/json",
		},
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	payload, parseErr := providers.ProviderJSONValue(raw)
	if status < 200 || status >= 300 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(hashnodeErrorMessage(payload, status), secret))
	}
	if parseErr != nil {
		return nil, parseErr
	}
	record, ok := payload.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Hashnode response must be an object.")
	}
	if errors, ok := record["errors"].([]any); ok && len(errors) > 0 {
		return nil, providers.ProviderStatusError(status, providers.ProviderRedactKey(hashnodeGraphQLErrorMessage(errors), secret))
	}
	data, ok := record["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Hashnode returned no GraphQL data.")
	}

	return hashnodeShape(op, data), nil
}

func hashnodeShape(op hashnodeOperation, data map[string]any) any {
	if op.dataPath == "" {
		return map[string]any{op.outputKey: data}
	}
	value, ok := data[op.dataPath]
	if !ok {
		return map[string]any{op.outputKey: nil}
	}
	record, ok := value.(map[string]any)
	if !ok {
		return map[string]any{op.outputKey: value}
	}
	if op.outputKey != "publications" && op.outputKey != "posts" {
		if nested, exists := record[op.outputKey]; exists {
			return map[string]any{op.outputKey: nested}
		}
		return map[string]any{op.outputKey: record}
	}
	if connection, ok := record[op.outputKey].(map[string]any); ok {
		record = connection
	}
	edges, _ := record["edges"].([]any)
	items := make([]any, 0, len(edges))
	for _, edge := range edges {
		if edgeRecord, ok := edge.(map[string]any); ok {
			items = append(items, edgeRecord["node"])
		}
	}
	result := map[string]any{op.outputKey: items}
	if pageInfo, ok := record["pageInfo"]; ok {
		result["pageInfo"] = pageInfo
	}
	if op.outputKey == "posts" {
		if publication, ok := data["publication"]; ok {
			result["publication"] = publication
		}
	}

	return result
}

func hashnodeRequired(input map[string]any, key string) (string, error) {
	return providers.ProviderInputString(input, key)
}

func hashnodeInt(input map[string]any, key string, fallback int) int {
	if n, ok, err := providers.ProviderOptionalInt(input, key); err == nil && ok {
		return n
	}

	return fallback
}

func hashnodeOptionalString(input map[string]any, key string) map[string]any {
	if text, ok := input[key]; ok && text != nil {
		return map[string]any{key: text}
	}

	return nil
}

func hashnodeTags(input map[string]any) (any, error) {
	value, ok := input["tags"]
	if !ok || value == nil {
		return nil, nil
	}
	items, ok := value.([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrInvalidInput, "tags must be an array.")
	}
	tags := make([]any, 0, len(items))
	for _, item := range items {
		record, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrInvalidInput, "tags items must be objects.")
		}
		slug, err := providers.ProviderInputString(record, "slug")
		if err != nil {
			return nil, err
		}
		tag := map[string]any{"slug": slug}
		if name, ok := record["name"]; ok {
			tag["name"] = name
		}
		tags = append(tags, tag)
	}

	return tags, nil
}

func hashnodePostInput(input map[string]any, mode string) (map[string]any, error) {
	body := map[string]any{}
	if mode == "update" {
		id, err := hashnodeRequired(input, "id")
		if err != nil {
			return nil, err
		}
		body["id"] = id
	} else {
		publicationID, err := hashnodeRequired(input, "publicationId")
		if err != nil {
			return nil, err
		}
		body["publicationId"] = publicationID
		title, err := hashnodeRequired(input, "title")
		if err != nil {
			return nil, err
		}
		body["title"] = title
	}
	for key, dst := range map[string]string{
		"contentMarkdown": "contentMarkdown", "subtitle": "subtitle",
		"coverImage": "coverImage", "slug": "slug", "originalArticleURL": "originalArticleURL",
		"metaTitle": "metaTitle", "metaDescription": "metaDescription", "ogImage": "ogImage",
		"disableComments": "disableComments", "isDelisted": "isDelisted", "enableToc": "enableToc",
		"seriesId": "seriesId", "publishedAt": "publishedAt",
	} {
		if value, ok := input[key]; ok {
			body[dst] = value
		}
	}
	tags, err := hashnodeTags(input)
	if err != nil {
		return nil, err
	}
	if tags != nil {
		body["tags"] = tags
	}

	return body, nil
}

func hashnodeDraftInput(input map[string]any, mode string) (map[string]any, error) {
	body := map[string]any{}
	if mode == "update" {
		draftID, err := hashnodeRequired(input, "draftId")
		if err != nil {
			return nil, err
		}
		body["draftId"] = draftID
	} else {
		publicationID, err := hashnodeRequired(input, "publicationId")
		if err != nil {
			return nil, err
		}
		body["publicationId"] = publicationID
	}
	for _, key := range []string{
		"title", "subtitle", "contentMarkdown", "slug", "seriesId",
		"disableComments", "originalArticleURL", "publishedAt",
	} {
		if value, ok := input[key]; ok {
			body[key] = value
		}
	}
	tags, err := hashnodeTags(input)
	if err != nil {
		return nil, err
	}
	if tags != nil {
		body["tags"] = tags
	}

	return body, nil
}

var hashnodeOperations = map[string]hashnodeOperation{
	"hashnode.get_current_user": {
		name:      "GetCurrentHashnodeUser",
		query:     `query GetCurrentHashnodeUser { me { ` + hashnodeUserSelection + ` } }`,
		variables: func(map[string]any) (map[string]any, error) { return map[string]any{}, nil },
		outputKey: "user", dataPath: "me",
	},
	"hashnode.list_my_publications": {
		name:  "ListMyHashnodePublications",
		query: `query ListMyHashnodePublications($first: Int!, $after: String) { me { publications(first: $first, after: $after) { edges { node { ` + hashnodePublicationSelection + ` } } pageInfo { ` + hashnodePageInfoSelection + ` } } } }`,
		variables: func(input map[string]any) (map[string]any, error) {
			vars := map[string]any{"first": hashnodeInt(input, "first", 20)}
			if after := hashnodeOptionalString(input, "after"); after != nil {
				vars["after"] = after["after"]
			}
			return vars, nil
		},
		outputKey: "publications", dataPath: "me",
	},
	"hashnode.get_post": {
		name:  "GetHashnodePost",
		query: `query GetHashnodePost($id: ID!) { post(id: $id) { ` + hashnodePostSelection + ` } }`,
		variables: func(input map[string]any) (map[string]any, error) {
			id, err := hashnodeRequired(input, "id")
			if err != nil {
				return nil, err
			}
			return map[string]any{"id": id}, nil
		},
		outputKey: "post", dataPath: "post",
	},
	"hashnode.list_publication_posts": {
		name:  "ListHashnodePublicationPosts",
		query: `query ListHashnodePublicationPosts($publicationId: ObjectId, $host: String, $first: Int!, $after: String) { publication(id: $publicationId, host: $host) { ` + hashnodePublicationSelection + ` posts(first: $first, after: $after) { edges { node { ` + hashnodePostSummarySelection + ` } } pageInfo { ` + hashnodePageInfoSelection + ` } } } }`,
		variables: func(input map[string]any) (map[string]any, error) {
			vars := map[string]any{"first": hashnodeInt(input, "first", 20)}
			for _, key := range []string{"publicationId", "host", "after"} {
				if value := hashnodeOptionalString(input, key); value != nil {
					vars[key] = value[key]
				}
			}
			return vars, nil
		},
		outputKey: "posts", dataPath: "publication",
	},
	"hashnode.publish_post": {
		name:  "PublishHashnodePost",
		query: `mutation PublishHashnodePost($input: PublishPostInput!) { publishPost(input: $input) { post { ` + hashnodeMutationPostSelection + ` } } }`,
		variables: func(input map[string]any) (map[string]any, error) {
			body, err := hashnodePostInput(input, "publish")
			if err != nil {
				return nil, err
			}
			return map[string]any{"input": body}, nil
		},
		outputKey: "post", dataPath: "publishPost",
	},
	"hashnode.update_post": {
		name:  "UpdateHashnodePost",
		query: `mutation UpdateHashnodePost($input: UpdatePostInput!) { updatePost(input: $input) { post { ` + hashnodeMutationPostSelection + ` } } }`,
		variables: func(input map[string]any) (map[string]any, error) {
			body, err := hashnodePostInput(input, "update")
			if err != nil {
				return nil, err
			}
			return map[string]any{"input": body}, nil
		},
		outputKey: "post", dataPath: "updatePost",
	},
	"hashnode.get_draft": {
		name:  "GetHashnodeDraft",
		query: `query GetHashnodeDraft($id: ObjectId!) { draft(id: $id) { ` + hashnodeDraftSelection + ` } }`,
		variables: func(input map[string]any) (map[string]any, error) {
			id, err := hashnodeRequired(input, "id")
			if err != nil {
				return nil, err
			}
			return map[string]any{"id": id}, nil
		},
		outputKey: "draft", dataPath: "draft",
	},
	"hashnode.create_draft": {
		name:  "CreateHashnodeDraft",
		query: `mutation CreateHashnodeDraft($input: CreateDraftInput!) { createDraft(input: $input) { draft { ` + hashnodeDraftSelection + ` } } }`,
		variables: func(input map[string]any) (map[string]any, error) {
			body, err := hashnodeDraftInput(input, "create")
			if err != nil {
				return nil, err
			}
			return map[string]any{"input": body}, nil
		},
		outputKey: "draft", dataPath: "createDraft",
	},
	"hashnode.update_draft": {
		name:  "UpdateHashnodeDraft",
		query: `mutation UpdateHashnodeDraft($input: UpdateDraftInput!) { updateDraft(input: $input) { draft { ` + hashnodeDraftSelection + ` } } }`,
		variables: func(input map[string]any) (map[string]any, error) {
			body, err := hashnodeDraftInput(input, "update")
			if err != nil {
				return nil, err
			}
			return map[string]any{"input": body}, nil
		},
		outputKey: "draft", dataPath: "updateDraft",
	},
	"hashnode.publish_draft": {
		name:  "PublishHashnodeDraft",
		query: `mutation PublishHashnodeDraft($input: PublishDraftInput!) { publishDraft(input: $input) { post { ` + hashnodeMutationPostSelection + ` } } }`,
		variables: func(input map[string]any) (map[string]any, error) {
			draftID, err := hashnodeRequired(input, "draftId")
			if err != nil {
				return nil, err
			}
			return map[string]any{"input": map[string]any{"draftId": draftID}}, nil
		},
		outputKey: "post", dataPath: "publishDraft",
	},
	"hashnode.delete_draft": {
		name:  "DeleteHashnodeDraft",
		query: `mutation DeleteHashnodeDraft($input: DeleteDraftInput!) { deleteDraft(input: $input) { draft { ` + hashnodeDraftSelection + ` } } }`,
		variables: func(input map[string]any) (map[string]any, error) {
			draftID, err := hashnodeRequired(input, "draftId")
			if err != nil {
				return nil, err
			}
			return map[string]any{"input": map[string]any{"draftId": draftID}}, nil
		},
		outputKey: "draft", dataPath: "deleteDraft",
	},
}

func hashnodeErrorMessage(payload any, status int) string {
	if record, ok := payload.(map[string]any); ok {
		if text := hashnodeGraphQLErrorMessage(record["errors"]); text != "" {
			return text
		}
	}

	return fmt.Sprintf("Hashnode request failed with status %d", status)
}

func hashnodeGraphQLErrorMessage(errors any) string {
	list, ok := errors.([]any)
	if !ok || len(list) == 0 {
		return "Hashnode returned a GraphQL error"
	}
	if first, ok := list[0].(map[string]any); ok {
		if message, ok := first["message"].(string); ok && message != "" {
			return message
		}
	}

	return "Hashnode returned an invalid GraphQL error"
}
