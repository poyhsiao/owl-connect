package productivity

import (
	"context"
	"net/http"
	"strings"

	"app/services/contract"
	"app/services/providers"
)

const slabAPIBaseURL = "https://api.slab.com"

const (
	slabUserSummaryFields = `
  id
  name
  email
`
	slabTopicSummaryFields = `
  id
  name
  privacy
`
	slabUserFields = `
  id
  name
  title
  email
  description
  type
  deactivatedAt
  insertedAt
  updatedAt
  avatar { original thumb preset }
`
	slabTopicFields = `
  id
  name
  description
  insertedAt
  updatedAt
  privacy
  memberEditable
  inheritParent
  hierarchy
  parent { ` + slabTopicSummaryFields + ` }
  ancestors { ` + slabTopicSummaryFields + ` }
  children { ` + slabTopicSummaryFields + ` }
  owners { ` + slabUserSummaryFields + ` }
  members { ` + slabUserSummaryFields + ` }
`
	slabPostFields = `
  id
  linkAccess
  archivedAt
  publishedAt
  title
  insertedAt
  content
  updatedAt
  version
  owner { ` + slabUserSummaryFields + ` }
  topics { ` + slabTopicSummaryFields + ` }
`
)

type slabExecutor struct {
	client  *http.Client
	baseURL string
}

func NewSlabExecutor() *slabExecutor {
	return &slabExecutor{client: http.DefaultClient, baseURL: slabAPIBaseURL}
}

type slabSpec struct {
	operation string
	query     string
	outKey    string
	vars      func(map[string]any) (map[string]any, error)
	transform func(any) (any, error)
}

var slabSpecs = map[string]slabSpec{
	"slab.get_organization": {
		operation: "GetOrganization", outKey: "organization",
		query: `query GetOrganization { organization { id name host insertedAt updatedAt } }`,
	},
	"slab.list_users": {
		operation: "ListUsers", outKey: "organization",
		query: `query ListUsers($includeDeactivated: Boolean) { organization { users(includeDeactivated: $includeDeactivated) { ` + slabUserFields + ` } } }`,
		vars:  slabVars(nil, nil, "includeDeactivated"),
		transform: func(value any) (any, error) {
			object, ok := value.(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Slab organization was not an object.")
			}
			return map[string]any{"users": object["users"]}, nil
		},
	},
	"slab.get_user": {
		operation: "GetUser", outKey: "user",
		query: `query GetUser($id: ID!) { user(id: $id) { ` + slabUserFields + ` } }`,
		vars:  slabVars([]string{"id"}, nil),
	},
	"slab.get_post": {
		operation: "GetPost", outKey: "post",
		query: `query GetPost($id: ID!) { post(id: $id) { ` + slabPostFields + ` } }`,
		vars:  slabVars([]string{"id"}, nil),
	},
	"slab.get_posts": {
		operation: "GetPosts", outKey: "posts",
		query: `query GetPosts($ids: [ID!]!) { posts(ids: $ids) { ` + slabPostFields + ` } }`,
		vars:  slabIDListVars,
	},
	"slab.create_post": {
		operation: "CreatePost", outKey: "post",
		query: `mutation CreatePost($title: String, $topicId: ID, $templateId: ID) { createPost(title: $title, topicId: $topicId, templateId: $templateId) { ` + slabPostFields + ` } }`,
		vars:  slabVars(nil, []string{"title", "topicId", "templateId"}),
	},
	"slab.update_post": {
		operation: "UpdatePost", outKey: "post",
		query: `mutation UpdatePost($id: ID!, $ownerId: ID, $archived: Boolean, $published: Boolean, $linkAccess: PostLinkAccess, $bannerUrl: String) { updatePost(id: $id, ownerId: $ownerId, archived: $archived, published: $published, linkAccess: $linkAccess, bannerUrl: $bannerUrl) { ` + slabPostFields + ` } }`,
		vars:  slabVars([]string{"id"}, []string{"ownerId", "linkAccess", "bannerUrl"}, "archived", "published"),
	},
	"slab.sync_post": {
		operation: "SyncPost", outKey: "post",
		query: `mutation SyncPost($externalId: ID!, $format: PostContentFormat!, $content: String!, $editUrl: String, $readUrl: String) { syncPost(externalId: $externalId, format: $format, content: $content, editUrl: $editUrl, readUrl: $readUrl) { ` + slabPostFields + ` } }`,
		vars:  slabVars([]string{"externalId", "format", "content"}, []string{"editUrl", "readUrl"}),
	},
	"slab.delete_post": {
		operation: "DeletePost", outKey: "post",
		query: `mutation DeletePost($id: ID!) { deletePost(id: $id) { ` + slabPostFields + ` } }`,
		vars:  slabVars([]string{"id"}, nil),
	},
	"slab.get_topic": {
		operation: "GetTopic", outKey: "topic",
		query: `query GetTopic($id: ID!) { topic(id: $id) { ` + slabTopicFields + ` } }`,
		vars:  slabVars([]string{"id"}, nil),
	},
	"slab.get_topics": {
		operation: "GetTopics", outKey: "topics",
		query: `query GetTopics($ids: [ID!]!) { topics(ids: $ids) { ` + slabTopicFields + ` } }`,
		vars:  slabIDListVars,
	},
	"slab.create_topic": {
		operation: "CreateTopic", outKey: "topic",
		query: `mutation CreateTopic($name: String!, $description: Json, $parentId: ID, $memberEditable: TopicMemberEditable, $privacy: TopicPrivacy, $inheritParent: Boolean) { createTopic(name: $name, description: $description, parentId: $parentId, memberEditable: $memberEditable, privacy: $privacy, inheritParent: $inheritParent) { ` + slabTopicFields + ` } }`,
		vars:  slabVars([]string{"name"}, []string{"parentId", "memberEditable", "privacy"}, "inheritParent", "description"),
	},
	"slab.update_topic": {
		operation: "UpdateTopic", outKey: "topic",
		query: `mutation UpdateTopic($id: ID!, $name: String, $description: Json, $parentId: ID, $memberEditable: TopicMemberEditable, $privacy: TopicPrivacy, $bannerUrl: String, $inheritParent: Boolean, $propagatePrivacy: Boolean) { updateTopic(id: $id, name: $name, description: $description, parentId: $parentId, memberEditable: $memberEditable, privacy: $privacy, bannerUrl: $bannerUrl, inheritParent: $inheritParent, propagatePrivacy: $propagatePrivacy) { ` + slabTopicFields + ` } }`,
		vars:  slabVars([]string{"id"}, []string{"name", "parentId", "memberEditable", "privacy", "bannerUrl"}, "inheritParent", "propagatePrivacy", "description"),
	},
	"slab.delete_topic": {
		operation: "DeleteTopic", outKey: "topic",
		query: `mutation DeleteTopic($id: ID!) { deleteTopic(id: $id) { ` + slabTopicFields + ` } }`,
		vars:  slabVars([]string{"id"}, nil),
	},
	"slab.add_topic_to_post": {
		operation: "AddTopicToPost", outKey: "topic",
		query: `mutation AddTopicToPost($postId: ID!, $topicId: ID!) { addTopicToPost(postId: $postId, topicId: $topicId) { ` + slabTopicFields + ` } }`,
		vars:  slabVars([]string{"postId", "topicId"}, nil),
	},
	"slab.remove_topic_from_post": {
		operation: "RemoveTopicFromPost", outKey: "topic",
		query: `mutation RemoveTopicFromPost($postId: ID!, $topicId: ID!) { removeTopicFromPost(postId: $postId, topicId: $topicId) { ` + slabTopicFields + ` } }`,
		vars:  slabVars([]string{"postId", "topicId"}, nil),
	},
	"slab.search": {
		operation: "Search", outKey: "search",
		query:     `query Search($query: String!, $types: [SearchType!], $first: Int, $after: String, $last: Int, $before: String) { search(query: $query, types: $types, first: $first, after: $after, last: $last, before: $before) { pageInfo { hasPreviousPage hasNextPage startCursor endCursor } edges { cursor node { __typename ... on PostSearchResult { title highlight content post { ` + slabPostFields + ` } } ... on TopicSearchResult { name description topic { ` + slabTopicFields + ` } } ... on UserSearchResult { name title description user { ` + slabUserFields + ` } } ... on CommentSearchResult { content comment { id content insertedAt author { ` + slabUserSummaryFields + ` } } } } } } }`,
		vars:      slabSearchVars,
		transform: slabSearchTransform,
	},
}

func (e *slabExecutor) Execute(ctx context.Context, req contract.ExecuteRequest) (any, error) {
	spec, ok := slabSpecs[req.ActionID]
	if !ok {
		return nil, contract.Errorf(contract.ErrActionNotFound, "Action %s is not supported.", req.ActionID)
	}
	secret, err := providers.ParseAPIKeyCredential(req.Credentials, "Slab")
	if err != nil {
		return nil, err
	}
	input := req.Input
	if input == nil {
		input = map[string]any{}
	}
	vars := map[string]any{}
	if spec.vars != nil {
		var err error
		vars, err = spec.vars(input)
		if err != nil {
			return nil, err
		}
	}
	body := map[string]any{"operationName": spec.operation, "query": spec.query}
	if len(vars) > 0 {
		body["variables"] = vars
	}
	raw, status, err := providers.DoProviderCall(ctx, e.client, providers.ProviderCall{
		Method: http.MethodPost, URL: strings.TrimRight(e.baseURL, "/") + "/graphql",
		Headers: map[string]string{
			"Authorization": "Bearer " + secret,
			"accept":        "application/json",
			"content-type":  "application/json",
			"user-agent":    providers.ProviderUserAgent,
		},
		Body: body,
	})
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if status >= 400 {
		return nil, providers.ProviderUpstreamError(raw, status, secret, "Slab")
	}
	envelope, err := providers.ProviderJSONObject(raw, "Slab")
	if err != nil {
		return nil, providers.ProviderRedactError(err, secret)
	}
	if graphqlErrors, exists := envelope["errors"]; exists && graphqlErrors != nil {
		message, code := slabGraphQLErrors(graphqlErrors)
		if message == "" {
			message = "Slab GraphQL request failed."
		}
		if code == "UNAUTHENTICATED" || code == "FORBIDDEN" {
			return nil, providers.ProviderRedactError(&contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: message}, secret)
		}
		return nil, providers.ProviderRedactError(&contract.RuntimeError{Code: "provider_error", Status: http.StatusBadGateway, Message: message}, secret)
	}
	data, ok := envelope["data"].(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Slab response did not include data.")
	}
	field := data[spec.outKey]
	if spec.transform != nil {
		out, err := spec.transform(field)
		if err != nil {
			return nil, providers.ProviderRedactError(err, secret)
		}
		return out, nil
	}
	if field == nil {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Slab response is missing %s.", spec.outKey)
	}
	return map[string]any{spec.outKey: field}, nil
}

func slabVars(requiredStrings, optionalStrings []string, optionalBools ...string) func(map[string]any) (map[string]any, error) {
	return func(input map[string]any) (map[string]any, error) {
		vars := map[string]any{}
		for _, key := range requiredStrings {
			value, err := providers.ProviderInputString(input, key)
			if err != nil {
				return nil, err
			}
			vars[key] = strings.TrimSpace(value)
		}
		for _, key := range optionalStrings {
			if value := providers.ProviderOptionalString(input, key); value != "" {
				vars[key] = value
			} else if value, ok := input[key]; ok && value != nil && key == "description" {
				vars[key] = value
			}
		}
		for _, key := range optionalBools {
			if key == "description" {
				if value, ok := input[key]; ok && value != nil {
					vars[key] = value
				}
				continue
			}
			if value, ok, err := providers.OptionalBool(input, key); err != nil {
				return nil, err
			} else if ok {
				vars[key] = value
			}
		}
		return vars, nil
	}
}

func slabIDListVars(input map[string]any) (map[string]any, error) {
	ids, ok, err := providers.ProviderStringList(input, "ids")
	if err != nil {
		return nil, err
	}
	if !ok || len(ids) == 0 {
		return nil, contract.Errorf(contract.ErrInvalidInput, "ids must be a non-empty array of strings.")
	}
	return map[string]any{"ids": ids}, nil
}

func slabSearchVars(input map[string]any) (map[string]any, error) {
	query, err := providers.ProviderInputString(input, "query")
	if err != nil {
		return nil, err
	}
	vars := map[string]any{"query": query}
	if types, ok, err := providers.ProviderStringList(input, "types"); err != nil {
		return nil, err
	} else if ok {
		vars["types"] = types
	}
	for _, key := range []string{"after", "before"} {
		if value := providers.ProviderOptionalString(input, key); value != "" {
			vars[key] = value
		}
	}
	for _, key := range []string{"first", "last"} {
		if value, ok, err := providers.ProviderOptionalInt(input, key); err != nil {
			return nil, err
		} else if ok {
			vars[key] = value
		}
	}
	return vars, nil
}

func slabSearchTransform(value any) (any, error) {
	search, ok := value.(map[string]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Slab search response is invalid.")
	}
	edges, ok := search["edges"].([]any)
	if !ok {
		return nil, contract.Errorf(contract.ErrProviderRequest, "Slab search edges are invalid.")
	}
	results := make([]any, 0, len(edges))
	for _, item := range edges {
		edge, ok := item.(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Slab search edge is invalid.")
		}
		node, ok := edge["node"].(map[string]any)
		if !ok {
			return nil, contract.Errorf(contract.ErrProviderRequest, "Slab search result node is invalid.")
		}
		base := map[string]any{"cursor": edge["cursor"], "highlight": node["highlight"]}
		switch node["__typename"] {
		case "PostSearchResult":
			post, ok := node["post"].(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Slab post search result is invalid.")
			}
			base["type"], base["title"], base["content"], base["post"] = "POST", node["title"], node["content"], post
		case "TopicSearchResult":
			topic, ok := node["topic"].(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Slab topic search result is invalid.")
			}
			base["type"], base["title"], base["content"], base["topic"] = "TOPIC", node["name"], node["description"], topic
		case "UserSearchResult":
			user, ok := node["user"].(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Slab user search result is invalid.")
			}
			base["type"], base["title"], base["content"], base["user"] = "USER", node["name"], node["description"], user
		case "CommentSearchResult":
			comment, ok := node["comment"].(map[string]any)
			if !ok {
				return nil, contract.Errorf(contract.ErrProviderRequest, "Slab comment search result is invalid.")
			}
			base["type"], base["content"], base["comment"] = "COMMENT", node["content"], comment
		default:
			return nil, contract.Errorf(contract.ErrProviderRequest, "Slab search returned an unknown result type.")
		}
		results = append(results, base)
	}
	return map[string]any{"pageInfo": search["pageInfo"], "results": results}, nil
}

func slabGraphQLErrors(value any) (string, string) {
	items, ok := value.([]any)
	if !ok {
		if object, ok := value.(map[string]any); ok {
			if message, ok := object["message"].(string); ok {
				return message, ""
			}
		}
		return "", ""
	}
	messages := []string{}
	code := ""
	for _, item := range items {
		object, ok := item.(map[string]any)
		if !ok {
			continue
		}
		if message, ok := object["message"].(string); ok && message != "" {
			messages = append(messages, message)
		}
		if code == "" {
			if extensions, ok := object["extensions"].(map[string]any); ok {
				code, _ = extensions["code"].(string)
			}
		}
	}
	return strings.Join(messages, "; "), code
}
