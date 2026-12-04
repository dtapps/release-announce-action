package announce

import (
	"context"
	"fmt"
	"io"
	"sort"

	"github.com/google/go-github/v93/github"
)

// issuePageSize 是查询 Issue 列表时每页的条数。
const issuePageSize = 100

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

// findIssuesByTitle 在 open / closed 两种状态下列出仓库 Issue，按标题精确匹配，按编号升序返回。
// 关闭的 Issue 也算「已经创建过」，后续会更新而不是新建；Pull Request 不参与匹配。
func findIssuesByTitle(ctx context.Context, client *github.Client, owner, repo, title string) ([]*github.Issue, error) {
	var matched []*github.Issue
	opts := &github.IssueListByRepoOptions{
		State:       "all",
		Sort:        "created",
		Direction:   "asc",
		ListOptions: github.ListOptions{Page: 1, PerPage: issuePageSize},
	}
	for {
		items, resp, err := client.Issues.ListByRepo(ctx, owner, repo, opts)
		if err != nil {
			return nil, fmt.Errorf("查询 Issue 第 %d 页失败: %w", opts.ListOptions.Page, err)
		}
		for _, item := range items {
			if item.IsPullRequest() || item.GetTitle() != title || item.GetNumber() == 0 {
				continue
			}
			matched = append(matched, item)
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
