package announce

import (
	"context"
	"fmt"
	"io"
	"sort"
	"time"

	"github.com/google/go-github/v93/github"
)

const (
	// issuePageSize 是查询 Issue 列表时每页的条数。
	issuePageSize = 100
	// closedStateReason 是关闭过期公告时填写的关闭原因。
	closedStateReason = "completed"
)

// deleteIssueMutation 删除 Issue；GitHub 没有删除 Issue 的 REST 端点，删除只能走 GraphQL。
const deleteIssueMutation = `
mutation ($issueId: ID!) {
  deleteIssue(input: {issueId: $issueId}) {
    clientMutationId
  }
}`

// upsertIssue 按标题查找公告 Issue：命中就全部更新，未命中才创建。
func upsertIssue(ctx context.Context, opts Options, title, body string, out io.Writer) (Result, error) {
	var result Result

	matches, err := findIssuesByTitle(ctx, opts.Client, opts.Owner, opts.Repo, title)
	if err != nil {
		return result, err
	}
	if len(matches) > 0 {
		for _, issue := range matches {
			if err := updateIssue(ctx, opts.Client, opts.Owner, opts.Repo, issue.GetNumber(), title, body); err != nil {
				return result, fmt.Errorf("更新公告 Issue #%d 失败: %w", issue.GetNumber(), err)
			}
			_, _ = fmt.Fprintf(out, "已更新公告 Issue #%d\n", issue.GetNumber())
		}
		if len(matches) > 1 {
			_, _ = fmt.Fprintf(out, "同标题公告共 %d 条，已全部更新为同一份内容\n", len(matches))
		}
		result = Result{Number: matches[0].GetNumber(), Action: ActionUpdated, URL: matches[0].GetHTMLURL()}
		return result, nil
	}

	created, err := createIssue(ctx, opts, title, body)
	if err != nil {
		return result, fmt.Errorf("创建公告 Issue 失败: %w", err)
	}
	if created.GetNumber() == 0 {
		return result, fmt.Errorf("创建公告 Issue 成功但未返回编号")
	}
	_, _ = fmt.Fprintf(out, "已创建公告 Issue #%d\n", created.GetNumber())
	return Result{Number: created.GetNumber(), Action: ActionCreated, URL: created.GetHTMLURL()}, nil
}

// cleanupIssues 关闭或删除创建时间超过保留天数的 open 公告 Issue（按 Mode 选择动作）：只处理标题与
// 标题模板匹配的 Issue，其它 Issue 不会被处理。识别与过期规则见 expiredAnnouncements。
func cleanupIssues(ctx context.Context, opts Options, out io.Writer) ([]int, error) {
	issues, err := listOpenIssues(ctx, opts.Client, opts.Owner, opts.Repo)
	if err != nil {
		return nil, fmt.Errorf("获取 Issue 列表失败: %w", err)
	}
	items := make([]announcement, 0, len(issues))
	for _, issue := range issues {
		item := announcement{id: issue.GetNodeID(), number: issue.GetNumber(), title: issue.GetTitle()}
		if created := issue.GetCreatedAt(); !created.IsZero() {
			item.created = created.Time
			item.createdRaw = created.Format(time.RFC3339Nano)
		}
		items = append(items, item)
	}
	expired := expiredAnnouncements(items, opts, out)
	if len(expired) == 0 {
		return nil, nil
	}
	verb, act := issueCleanupAction(ctx, opts)
	return cleanupExpired(out, "公告 Issue", verb, expired, act)
}

// issueCleanupAction 按运行模式返回对过期公告 Issue 的动作：close_issue 关闭，delete_issue 删除。
func issueCleanupAction(ctx context.Context, opts Options) (string, func(announcement) error) {
	if IsDeleteMode(opts.Mode) {
		return verbDelete, func(item announcement) error {
			return deleteIssue(ctx, opts.GraphQL, item.id)
		}
	}
	return verbClose, func(item announcement) error {
		return closeIssue(ctx, opts.Client, opts.Owner, opts.Repo, item.number)
	}
}

// findIssuesByTitle 在 open / closed 两种状态下列出仓库 Issue，按标题精确匹配，按编号升序返回。
// 关闭的 Issue 也算「已经创建过」，后续会更新而不是新建；Pull Request 不参与匹配。
func findIssuesByTitle(ctx context.Context, client *github.Client, owner, repo, title string) ([]*github.Issue, error) {
	return listIssues(ctx, client, owner, repo, "all", func(issue *github.Issue) bool {
		return !issue.IsPullRequest() && issue.GetTitle() == title && issue.GetNumber() != 0
	})
}

// listOpenIssues 列出仓库全部 open 状态的 Issue，按编号升序返回；Pull Request 不在返回结果内。
func listOpenIssues(ctx context.Context, client *github.Client, owner, repo string) ([]*github.Issue, error) {
	return listIssues(ctx, client, owner, repo, "open", func(issue *github.Issue) bool {
		return !issue.IsPullRequest()
	})
}

// listIssues 分页列出仓库指定状态的 Issue，keep 决定哪些条目进入结果，按编号升序返回。
func listIssues(ctx context.Context, client *github.Client, owner, repo, state string, keep func(*github.Issue) bool) ([]*github.Issue, error) {
	var matched []*github.Issue
	opts := &github.IssueListByRepoOptions{
		State:       state,
		Sort:        "created",
		Direction:   "asc",
		ListOptions: github.ListOptions{Page: 1, PerPage: issuePageSize},
	}
	for {
		items, resp, err := client.Issues.ListByRepo(ctx, owner, repo, opts)
		if err != nil {
			return nil, fmt.Errorf("查询 %s 状态 Issue 第 %d 页失败: %w", state, opts.ListOptions.Page, err)
		}
		for _, item := range items {
			if keep(item) {
				matched = append(matched, item)
			}
		}
		if resp.NextPage == 0 {
			break
		}
		opts.ListOptions.Page = resp.NextPage
	}
	sort.Slice(matched, func(i, j int) bool {
		return matched[i].GetNumber() < matched[j].GetNumber()
	})
	return matched, nil
}

// createIssue 创建公告 Issue，并携带配置的标签。
func createIssue(ctx context.Context, opts Options, title, body string) (*github.Issue, error) {
	issue, _, err := opts.Client.Issues.Create(ctx, opts.Owner, opts.Repo, github.CreateIssueRequest{
		Title:  title,
		Body:   &body,
		Labels: opts.Labels,
	})
	if err != nil {
		return nil, err
	}
	return issue, nil
}

// updateIssue 更新指定公告 Issue 的标题与正文。
func updateIssue(ctx context.Context, client *github.Client, owner, repo string, number int, title, body string) error {
	_, _, err := client.Issues.Update(ctx, owner, repo, number, github.UpdateIssueRequest{
		Title: &title,
		Body:  &body,
	})
	return err
}

// closeIssue 关闭指定编号的 Issue，关闭原因记为 completed。
func closeIssue(ctx context.Context, client *github.Client, owner, repo string, number int) error {
	_, _, err := client.Issues.Update(ctx, owner, repo, number, github.UpdateIssueRequest{
		State:       new("closed"),
		StateReason: new(closedStateReason),
	})
	return err
}

// deleteIssue 删除指定 Issue。删除只能走 GraphQL，nodeID 是列表接口返回的 Issue node id。
func deleteIssue(ctx context.Context, gql *GraphQLClient, nodeID string) error {
	return gql.Do(ctx, deleteIssueMutation, map[string]any{"issueId": nodeID}, nil)
}
