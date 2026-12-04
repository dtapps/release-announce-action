package announce

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strings"
)

// GitHub 没有仓库级 Discussions 的 REST 端点，查询分类、查找讨论、创建讨论、更新讨论一律走 GraphQL。
const (
	// repositoryIDQuery 只取仓库 node id，创建讨论时作为 repositoryId。
	repositoryIDQuery = `
query ($owner: String!, $repo: String!) {
  repository(owner: $owner, name: $repo) {
    id
  }
}`

	// discussionCategoriesQuery 列出仓库的讨论分类，用于按分类名解析 node id。
	discussionCategoriesQuery = `
query ($owner: String!, $repo: String!) {
  repository(owner: $owner, name: $repo) {
    discussionCategories(first: 100) {
      nodes { id name }
    }
  }
}`

	// discussionsQuery 分页列出仓库的全部讨论，按标题在本地精确匹配。
	discussionsQuery = `
query ($owner: String!, $repo: String!, $cursor: String) {
  repository(owner: $owner, name: $repo) {
    discussions(first: 100, after: $cursor) {
      nodes { id number title url }
      pageInfo { hasNextPage endCursor }
    }
  }
}`

	// createDiscussionMutation 创建讨论。
	createDiscussionMutation = `
mutation ($repositoryId: ID!, $categoryId: ID!, $title: String!, $body: String!) {
  createDiscussion(input: {repositoryId: $repositoryId, categoryId: $categoryId, title: $title, body: $body}) {
    discussion { number url }
  }
}`

	// updateDiscussionMutation 更新讨论的标题与正文。
	updateDiscussionMutation = `
mutation ($id: ID!, $title: String!, $body: String!) {
  updateDiscussion(input: {discussionId: $id, title: $title, body: $body}) {
    discussion { number url }
  }
}`
)

// discussion 是 GraphQL 返回的讨论基本信息。
type discussion struct {
	ID     string `json:"id"`
	Number int    `json:"number"`
	Title  string `json:"title"`
	URL    string `json:"url"`
}

// discussionCategory 是讨论分类的 node id 与名称。
type discussionCategory struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type repositoryIDData struct {
	Repository struct {
		ID string `json:"id"`
	} `json:"repository"`
}

type discussionCategoriesData struct {
	Repository struct {
		DiscussionCategories struct {
			Nodes []discussionCategory `json:"nodes"`
		} `json:"discussionCategories"`
	} `json:"repository"`
}

type discussionsData struct {
	Repository struct {
		Discussions struct {
			Nodes    []discussion `json:"nodes"`
			PageInfo struct {
				HasNextPage bool   `json:"hasNextPage"`
				EndCursor   string `json:"endCursor"`
			} `json:"pageInfo"`
		} `json:"discussions"`
	} `json:"repository"`
}

type createDiscussionData struct {
	CreateDiscussion struct {
		Discussion discussion `json:"discussion"`
	} `json:"createDiscussion"`
}

type updateDiscussionData struct {
	UpdateDiscussion struct {
		Discussion discussion `json:"discussion"`
	} `json:"updateDiscussion"`
}

// upsertDiscussion 按标题查找公告讨论：命中就全部更新，未命中才创建。
func upsertDiscussion(ctx context.Context, opts Options, title, body string, out io.Writer) (Result, error) {
	var result Result

	matches, err := findDiscussionsByTitle(ctx, opts.GraphQL, opts.Owner, opts.Repo, title)
	if err != nil {
		return result, err
	}
	if len(matches) > 0 {
		for _, item := range matches {
			if err := updateDiscussion(ctx, opts.GraphQL, item.ID, title, body); err != nil {
				return result, fmt.Errorf("更新公告讨论 #%d 失败: %w", item.Number, err)
			}
			_, _ = fmt.Fprintf(out, "已更新公告讨论 #%d\n", item.Number)
		}
		if len(matches) > 1 {
			_, _ = fmt.Fprintf(out, "同标题公告共 %d 条，已全部更新为同一份内容\n", len(matches))
		}
		result = Result{Number: matches[0].Number, Action: ActionUpdated, URL: matches[0].URL}
		return result, nil
	}

	repositoryID, err := fetchRepositoryID(ctx, opts.GraphQL, opts.Owner, opts.Repo)
	if err != nil {
		return result, err
	}
	categoryID, categoryName, err := resolveCategoryID(ctx, opts.GraphQL, opts)
	if err != nil {
		return result, err
	}
	if categoryName != "" {
		_, _ = fmt.Fprintf(out, "使用讨论分类: %s\n", categoryName)
	}

	created, err := createDiscussion(ctx, opts.GraphQL, repositoryID, categoryID, title, body)
	if err != nil {
		return result, fmt.Errorf("创建公告讨论失败: %w", err)
	}
	if created.Number == 0 {
		return result, fmt.Errorf("创建公告讨论成功但未返回编号")
	}
	_, _ = fmt.Fprintf(out, "已创建公告讨论 #%d\n", created.Number)
	return Result{Number: created.Number, Action: ActionCreated, URL: created.URL}, nil
}

// findDiscussionsByTitle 分页列出仓库讨论，按标题精确匹配，按编号升序返回。
func findDiscussionsByTitle(ctx context.Context, gql *GraphQLClient, owner, repo, title string) ([]discussion, error) {
	var matched []discussion
	cursor := ""
	for {
		variables := map[string]any{"owner": owner, "repo": repo}
		if cursor != "" {
			variables["cursor"] = cursor
		}
		var data discussionsData
		if err := gql.Do(ctx, discussionsQuery, variables, &data); err != nil {
			return nil, fmt.Errorf("查询 Discussions 失败: %w", err)
		}
		page := data.Repository.Discussions
		for _, item := range page.Nodes {
			if item.Title == title {
				matched = append(matched, item)
			}
		}
		if !page.PageInfo.HasNextPage || page.PageInfo.EndCursor == "" {
			break
		}
		cursor = page.PageInfo.EndCursor
	}
	sort.Slice(matched, func(i, j int) bool {
		return matched[i].Number < matched[j].Number
	})
	return matched, nil
}

// fetchRepositoryID 获取仓库 node id；创建讨论时作为 repositoryId。
func fetchRepositoryID(ctx context.Context, gql *GraphQLClient, owner, repo string) (string, error) {
	var data repositoryIDData
	if err := gql.Do(ctx, repositoryIDQuery, map[string]any{"owner": owner, "repo": repo}, &data); err != nil {
		return "", fmt.Errorf("查询仓库 ID 失败: %w", err)
	}
	if strings.TrimSpace(data.Repository.ID) == "" {
		return "", fmt.Errorf("未获取到仓库 ID，请确认仓库存在且令牌有访问权限")
	}
	return data.Repository.ID, nil
}

// resolveCategoryID 解析讨论分类 node id：显式配置优先，否则按分类名匹配，匹配不到退回第一个分类。
func resolveCategoryID(ctx context.Context, gql *GraphQLClient, opts Options) (string, string, error) {
	if id := strings.TrimSpace(opts.CategoryID); id != "" {
		return id, "", nil
	}
	var data discussionCategoriesData
	if err := gql.Do(ctx, discussionCategoriesQuery, map[string]any{"owner": opts.Owner, "repo": opts.Repo}, &data); err != nil {
		return "", "", fmt.Errorf("查询讨论分类失败: %w", err)
	}
	nodes := data.Repository.DiscussionCategories.Nodes
	if len(nodes) == 0 {
		return "", "", fmt.Errorf("仓库没有可用的讨论分类，请先在仓库设置中开启 Discussions，或配置 category_id")
	}
	for _, node := range nodes {
		if node.Name == opts.Category {
			return node.ID, node.Name, nil
		}
	}
	_, _ = fmt.Fprintf(opts.Output, "警告: 未找到分类 %q，改用第一个分类 %q\n", opts.Category, nodes[0].Name)
	return nodes[0].ID, nodes[0].Name, nil
}

// createDiscussion 创建公告讨论。
func createDiscussion(ctx context.Context, gql *GraphQLClient, repositoryID, categoryID, title, body string) (discussion, error) {
	var data createDiscussionData
	err := gql.Do(ctx, createDiscussionMutation, map[string]any{
		"repositoryId": repositoryID,
		"categoryId":   categoryID,
		"title":        title,
		"body":         body,
	}, &data)
	if err != nil {
		return discussion{}, err
	}
	return data.CreateDiscussion.Discussion, nil
}

// updateDiscussion 更新指定公告讨论的标题与正文。
func updateDiscussion(ctx context.Context, gql *GraphQLClient, id, title, body string) error {
	var data updateDiscussionData
	return gql.Do(ctx, updateDiscussionMutation, map[string]any{
		"id":    id,
		"title": title,
		"body":  body,
	}, &data)
}
