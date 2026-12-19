package announce

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/go-github/v93/github"
)

func writeJSON(t *testing.T, w http.ResponseWriter, value any) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(value); err != nil {
		t.Fatalf("encode response: %v", err)
	}
}

// ptrInt / ptrStr 生成测试数据中的指针字段。
//
//go:fix inline
func ptrInt(value int) *int { return new(value) }

//go:fix inline
func ptrStr(value string) *string { return new(value) }

// newTimestamp 解析 RFC 3339 时间，生成测试数据里的 github.Timestamp。
func newTimestamp(t *testing.T, value string) *github.Timestamp {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		t.Fatalf("parse time %q: %v", value, err)
	}
	return &github.Timestamp{Time: parsed}
}

func newBodyFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "release_body.md")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write body file: %v", err)
	}
	return path
}

// newTestClient 创建指向测试服务的 REST 客户端。
func newTestClient(t *testing.T, serverURL string) *github.Client {
	t.Helper()
	client, err := github.NewClient(github.WithURLs(&serverURL, nil), github.WithAuthToken("test-token"))
	if err != nil {
		t.Fatalf("github.NewClient() error = %v", err)
	}
	return client
}

func TestRenderTemplate(t *testing.T) {
	values := map[string]string{"VERSION": "v1.2.3", "PREVIOUS_TAG": "v1.2.2"}
	got := RenderTemplate("[发版公告] {{VERSION}}（对比 {{PREVIOUS_TAG}}，未知 {{UNKNOWN}}）", values)
	want := "[发版公告] v1.2.3（对比 v1.2.2，未知 {{UNKNOWN}}）"
	if got != want {
		t.Fatalf("RenderTemplate() = %q, want %q", got, want)
	}
}

func TestValidate(t *testing.T) {
	cases := []struct {
		name        string
		opts        Options
		errContains string
	}{
		{
			name:        "unknown mode",
			opts:        Options{Mode: "release", Owner: "acme", Repo: "app", Version: "v1", BodyFile: "b.md"},
			errContains: "mode 必须是",
		},
		{
			name:        "issue without client",
			opts:        Options{Mode: ModeIssue, Owner: "acme", Repo: "app", Version: "v1", BodyFile: "b.md"},
			errContains: "issue 模式需要 REST 客户端",
		},
		{
			name:        "discussions without graphql",
			opts:        Options{Mode: ModeDiscussions, Owner: "acme", Repo: "app", Version: "v1", BodyFile: "b.md"},
			errContains: "discussions 模式需要 GraphQL 客户端",
		},
		{
			name:        "missing version",
			opts:        Options{Mode: ModeDiscussions, GraphQL: NewGraphQLClient("https://example.com/graphql", "t"), Owner: "acme", Repo: "app", BodyFile: "b.md"},
			errContains: "version 不能为空",
		},
		{
			name:        "close issue without client",
			opts:        Options{Mode: ModeCloseIssue, Owner: "acme", Repo: "app"},
			errContains: "close_issue 模式需要 REST 客户端",
		},
		{
			name:        "close discussions without graphql",
			opts:        Options{Mode: ModeCloseDiscussions, Owner: "acme", Repo: "app"},
			errContains: "close_discussions 模式需要 GraphQL 客户端",
		},
		{
			name:        "close mode rejects negative days",
			opts:        Options{Mode: ModeCloseIssue, Client: newTestClient(t, "https://api.github.com"), Owner: "acme", Repo: "app", Days: -1},
			errContains: "days 必须是非负整数",
		},
		{
			name:        "close mode rejects title starting with placeholder",
			opts:        Options{Mode: ModeCloseDiscussions, GraphQL: NewGraphQLClient("https://example.com/graphql", "t"), Owner: "acme", Repo: "app", TitleTemplate: "{{VERSION}} 发版公告"},
			errContains: "title 模板必须以固定文本开头",
		},
		{
			name:        "delete issue without client",
			opts:        Options{Mode: ModeDeleteIssue, GraphQL: NewGraphQLClient("https://example.com/graphql", "t"), Owner: "acme", Repo: "app"},
			errContains: "delete_issue 模式需要 REST 客户端",
		},
		{
			name:        "delete issue without graphql",
			opts:        Options{Mode: ModeDeleteIssue, Client: newTestClient(t, "https://api.github.com"), Owner: "acme", Repo: "app"},
			errContains: "delete_issue 模式需要 GraphQL 客户端",
		},
		{
			name:        "delete discussions without graphql",
			opts:        Options{Mode: ModeDeleteDiscussions, Owner: "acme", Repo: "app"},
			errContains: "delete_discussions 模式需要 GraphQL 客户端",
		},
		{
			name:        "delete mode rejects negative days",
			opts:        Options{Mode: ModeDeleteDiscussions, GraphQL: NewGraphQLClient("https://example.com/graphql", "t"), Owner: "acme", Repo: "app", Days: -1},
			errContains: "days 必须是非负整数",
		},
		{
			name:        "delete mode rejects title starting with placeholder",
			opts:        Options{Mode: ModeDeleteIssue, Client: newTestClient(t, "https://api.github.com"), GraphQL: NewGraphQLClient("https://example.com/graphql", "t"), Owner: "acme", Repo: "app", TitleTemplate: "{{VERSION}} 发版公告"},
			errContains: "title 模板必须以固定文本开头",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.opts.Validate()
			if err == nil || !strings.Contains(err.Error(), tc.errContains) {
				t.Fatalf("Validate() error = %v, want error containing %q", err, tc.errContains)
			}
		})
	}
}

// TestValidateCleanupModesNeedNoVersionOrBody 验证清理模式不需要版本号和正文。
func TestValidateCleanupModesNeedNoVersionOrBody(t *testing.T) {
	cases := []Options{
		{Mode: ModeCloseIssue, Client: newTestClient(t, "https://api.github.com"), Owner: "acme", Repo: "app"},
		{Mode: ModeCloseDiscussions, GraphQL: NewGraphQLClient("https://example.com/graphql", "t"), Owner: "acme", Repo: "app"},
		// 删除 Issue 时列表走 REST、删除走 GraphQL，两个客户端都需要。
		{Mode: ModeDeleteIssue, Client: newTestClient(t, "https://api.github.com"), GraphQL: NewGraphQLClient("https://example.com/graphql", "t"), Owner: "acme", Repo: "app"},
		{Mode: ModeDeleteDiscussions, GraphQL: NewGraphQLClient("https://example.com/graphql", "t"), Owner: "acme", Repo: "app"},
	}
	for _, opts := range cases {
		if err := opts.Validate(); err != nil {
			t.Fatalf("Validate(%s) error = %v, want nil", opts.Mode, err)
		}
	}
}

func TestIsCleanupMode(t *testing.T) {
	for _, mode := range []string{ModeIssue, ModeDiscussions, "", "release"} {
		if IsCleanupMode(mode) || IsDeleteMode(mode) {
			t.Errorf("IsCleanupMode/IsDeleteMode(%q) = true, want false", mode)
		}
	}
	for _, mode := range []string{ModeCloseIssue, ModeCloseDiscussions} {
		if !IsCleanupMode(mode) || IsDeleteMode(mode) {
			t.Errorf("close mode %q: IsCleanupMode/IsDeleteMode = false/true, want true/false", mode)
		}
	}
	for _, mode := range []string{ModeDeleteIssue, ModeDeleteDiscussions} {
		if !IsCleanupMode(mode) || !IsDeleteMode(mode) {
			t.Errorf("delete mode %q: IsCleanupMode/IsDeleteMode = false/false, want true/true", mode)
		}
	}
}

// TestRunCreatesIssue 验证没有同标题公告时会创建 Issue，并携带标签。
func TestRunCreatesIssue(t *testing.T) {
	var created map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/issues":
			writeJSON(t, w, []*github.Issue{{Number: new(1), Title: new("其他公告")}})
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/app/issues":
			if err := json.NewDecoder(r.Body).Decode(&created); err != nil {
				t.Fatalf("decode create issue body: %v", err)
			}
			writeJSON(t, w, &github.Issue{Number: new(12), HTMLURL: new("https://github.com/acme/app/issues/12")})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	result, err := Run(context.Background(), Options{
		Mode:          ModeIssue,
		Client:        newTestClient(t, server.URL),
		Owner:         "acme",
		Repo:          "app",
		Version:       "v1.2.3",
		BodyFile:      newBodyFile(t, "## 更新内容"),
		TitleTemplate: DefaultTitleTemplate,
	}, nil)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.Number != 12 || result.Action != ActionCreated {
		t.Fatalf("Run() result = %+v, want created #12", result)
	}
	if created["title"] != "[发版公告] v1.2.3" {
		t.Fatalf("created title = %v, want [发版公告] v1.2.3", created["title"])
	}
	labels, _ := created["labels"].([]any)
	if len(labels) != 1 || labels[0] != DefaultLabel {
		t.Fatalf("created labels = %v, want [%s]", created["labels"], DefaultLabel)
	}
}

// TestRunUpdatesAllDuplicateIssues 验证同标题的多条 Issue 全部更新，编号取最小的一条。
func TestRunUpdatesAllDuplicateIssues(t *testing.T) {
	var patched []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/issues":
			if r.URL.Query().Get("state") != "all" {
				t.Errorf("state = %q, want all", r.URL.Query().Get("state"))
			}
			writeJSON(t, w, []*github.Issue{
				{Number: new(7), Title: new("[发版公告] v1.2.3")},
				{Number: new(8), Title: new("[发版公告] v1.2.30")},
				{Number: new(3), Title: new("[发版公告] v1.2.3")},
			})
		case r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/repos/acme/app/issues/"):
			patched = append(patched, r.URL.Path)
			writeJSON(t, w, &github.Issue{})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	result, err := Run(context.Background(), Options{
		Mode:     ModeIssue,
		Client:   newTestClient(t, server.URL),
		Owner:    "acme",
		Repo:     "app",
		Version:  "v1.2.3",
		BodyFile: newBodyFile(t, "正文"),
	}, nil)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.Action != ActionUpdated || result.Number != 3 {
		t.Fatalf("Run() result = %+v, want updated lowest number 3", result)
	}
	if len(patched) != 2 || !strings.HasSuffix(patched[0], "/3") || !strings.HasSuffix(patched[1], "/7") {
		t.Fatalf("patched paths = %v, want issues 3 and 7", patched)
	}
}

// TestRunIgnoresPullRequests 验证同名 Pull Request 不参与唯一性判断。
func TestRunIgnoresPullRequests(t *testing.T) {
	var createCalls int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/issues":
			writeJSON(t, w, []*github.Issue{{
				Number:           new(4),
				Title:            new("[发版公告] v1.2.3"),
				PullRequestLinks: &github.PullRequestLinks{URL: new("https://api.github.com/repos/acme/app/pulls/4")},
			}})
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/app/issues":
			createCalls++
			writeJSON(t, w, &github.Issue{Number: new(9)})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	result, err := Run(context.Background(), Options{
		Mode:     ModeIssue,
		Client:   newTestClient(t, server.URL),
		Owner:    "acme",
		Repo:     "app",
		Version:  "v1.2.3",
		BodyFile: newBodyFile(t, "正文"),
	}, nil)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.Action != ActionCreated || result.Number != 9 || createCalls != 1 {
		t.Fatalf("result = %+v, createCalls = %d; want created #9 once", result, createCalls)
	}
}

// TestRunSkipsVersionMatchingSkipPattern 验证版本命中跳过规则时不调用任何 API，正常退出。
func TestRunSkipsVersionMatchingSkipPattern(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("不应调用 API: %s %s", r.Method, r.URL.Path)
		http.NotFound(w, r)
	}))
	defer server.Close()

	pattern, err := regexp.Compile("nightly")
	if err != nil {
		t.Fatalf("compile pattern: %v", err)
	}

	var output strings.Builder
	result, err := Run(context.Background(), Options{
		Mode:         ModeIssue,
		Client:       newTestClient(t, server.URL),
		Owner:        "acme",
		Repo:         "app",
		Version:      "v20261205000000-nightly.v1.2.0",
		BodyFile:     newBodyFile(t, "正文"),
		SkipPatterns: []*regexp.Regexp{pattern},
	}, &output)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.Action != ActionSkipped || result.Number != 0 || result.URL != "" {
		t.Fatalf("Run() result = %+v, want skipped with empty number and url", result)
	}
	if !strings.Contains(output.String(), "命中跳过规则") {
		t.Errorf("output = %q, want skip message", output.String())
	}
}

func TestRunRejectsEmptyBodyFile(t *testing.T) {
	_, err := Run(context.Background(), Options{
		Mode:     ModeIssue,
		Client:   newTestClient(t, "https://api.github.com"),
		Owner:    "acme",
		Repo:     "app",
		Version:  "v1.2.3",
		BodyFile: newBodyFile(t, "   \n"),
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "为空") {
		t.Fatalf("Run() error = %v, want empty body error", err)
	}
}

func TestRunRejectsMissingBodyFile(t *testing.T) {
	_, err := Run(context.Background(), Options{
		Mode:     ModeIssue,
		Client:   newTestClient(t, "https://api.github.com"),
		Owner:    "acme",
		Repo:     "app",
		Version:  "v1.2.3",
		BodyFile: filepath.Join(t.TempDir(), "missing.md"),
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "读取正文文件") {
		t.Fatalf("Run() error = %v, want read body error", err)
	}
}

// newGraphQLServer 启动一个按 GraphQL 查询内容分流的测试服务，handler 的返回值包进 data。
func newGraphQLServer(t *testing.T, handler func(query string, variables map[string]any) any) *httptest.Server {
	t.Helper()
	return newGraphQLResponseServer(t, func(query string, variables map[string]any) any {
		return map[string]any{"data": handler(query, variables)}
	})
}

// newGraphQLResponseServer 启动一个 GraphQL 测试服务，handler 的返回值就是完整响应体，可用来返回 errors。
func newGraphQLResponseServer(t *testing.T, handler func(query string, variables map[string]any) any) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		var payload struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			t.Errorf("decode graphql payload: %v", err)
			http.Error(w, "bad payload", http.StatusBadRequest)
			return
		}
		writeJSON(t, w, handler(payload.Query, payload.Variables))
	}))
	t.Cleanup(server.Close)
	return server
}

func TestRunCreatesDiscussion(t *testing.T) {
	var createdVariables map[string]any
	server := newGraphQLServer(t, func(query string, variables map[string]any) any {
		switch {
		case strings.Contains(query, "createDiscussion"):
			createdVariables = variables
			return map[string]any{"createDiscussion": map[string]any{
				"discussion": map[string]any{"number": 5, "url": "https://github.com/acme/app/discussions/5"},
			}}
		case strings.Contains(query, "discussionCategories"):
			return map[string]any{"repository": map[string]any{
				"discussionCategories": map[string]any{"nodes": []any{
					map[string]any{"id": "C_other", "name": "Q&A"},
					map[string]any{"id": "C_general", "name": "General"},
				}},
			}}
		case strings.Contains(query, "discussions("):
			return map[string]any{"repository": map[string]any{"discussions": map[string]any{
				"nodes":    []any{},
				"pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""},
			}}}
		default:
			return map[string]any{"repository": map[string]any{"id": "R_1"}}
		}
	})

	result, err := Run(context.Background(), Options{
		Mode:          ModeDiscussions,
		GraphQL:       NewGraphQLClient(server.URL, "test-token"),
		Owner:         "acme",
		Repo:          "app",
		Version:       "v1.2.3",
		BodyFile:      newBodyFile(t, "## 更新内容"),
		TitleTemplate: DefaultTitleTemplate,
	}, nil)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.Number != 5 || result.Action != ActionCreated || result.URL == "" {
		t.Fatalf("Run() result = %+v, want created #5", result)
	}
	if createdVariables["repositoryId"] != "R_1" || createdVariables["categoryId"] != "C_general" {
		t.Fatalf("create variables = %v, want repositoryId R_1 and categoryId C_general", createdVariables)
	}
	if createdVariables["title"] != "[发版公告] v1.2.3" {
		t.Fatalf("create title = %v", createdVariables["title"])
	}
}

func TestRunUpdatesAllDuplicateDiscussions(t *testing.T) {
	var updated []string
	server := newGraphQLServer(t, func(query string, variables map[string]any) any {
		switch {
		case strings.Contains(query, "updateDiscussion"):
			updated = append(updated, variables["id"].(string))
			return map[string]any{"updateDiscussion": map[string]any{
				"discussion": map[string]any{"number": 4, "url": "https://github.com/acme/app/discussions/4"},
			}}
		case strings.Contains(query, "discussions("):
			return map[string]any{"repository": map[string]any{"discussions": map[string]any{
				"nodes": []any{
					map[string]any{"id": "D_9", "number": 9, "title": "[发版公告] v1.2.3", "url": "https://github.com/acme/app/discussions/9"},
					map[string]any{"id": "D_4", "number": 4, "title": "[发版公告] v1.2.3", "url": "https://github.com/acme/app/discussions/4"},
					map[string]any{"id": "D_5", "number": 5, "title": "其他公告", "url": "https://github.com/acme/app/discussions/5"},
				},
				"pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""},
			}}}
		default:
			t.Fatalf("unexpected query: %s", query)
			return nil
		}
	})

	result, err := Run(context.Background(), Options{
		Mode:     ModeDiscussions,
		GraphQL:  NewGraphQLClient(server.URL, "test-token"),
		Owner:    "acme",
		Repo:     "app",
		Version:  "v1.2.3",
		BodyFile: newBodyFile(t, "正文"),
	}, nil)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if result.Action != ActionUpdated || result.Number != 4 {
		t.Fatalf("Run() result = %+v, want updated lowest number 4", result)
	}
	if len(updated) != 2 || updated[0] != "D_4" || updated[1] != "D_9" {
		t.Fatalf("updated ids = %v, want [D_4 D_9]", updated)
	}
}

func TestGraphQLClientReportsErrors(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(t, w, map[string]any{"errors": []map[string]string{{"message": "Could not resolve to a Repository"}}})
	}))
	defer server.Close()

	err := NewGraphQLClient(server.URL, "token").Do(context.Background(), "query { viewer { login } }", nil, nil)
	if err == nil || !strings.Contains(err.Error(), "Could not resolve to a Repository") {
		t.Fatalf("Do() error = %v, want GraphQL error", err)
	}
}

func TestGraphQLClientUsesBearerToken(t *testing.T) {
	var auth string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		writeJSON(t, w, map[string]any{"data": map[string]any{"repository": map[string]any{"id": "R_1"}}})
	}))
	defer server.Close()

	var data repositoryIDData
	if err := NewGraphQLClient(server.URL, "secret").Do(context.Background(), repositoryIDQuery, map[string]any{"owner": "a", "repo": "b"}, &data); err != nil {
		t.Fatalf("Do() error = %v", err)
	}
	if auth != "Bearer secret" {
		t.Fatalf("Authorization = %q, want Bearer secret", auth)
	}
	if data.Repository.ID != "R_1" {
		t.Fatalf("repository id = %q, want R_1", data.Repository.ID)
	}
}

func TestAnnouncementTitlePrefix(t *testing.T) {
	cases := []struct {
		template   string
		wantPrefix string
		wantExact  bool
		wantOK     bool
	}{
		{"[发版公告] {{VERSION}}", "[发版公告]", false, true},
		{"[发版公告] {{VERSION}} · 正式版", "[发版公告]", false, true},
		{"  发版公告 / {{VERSION}} / {{REPOSLUG}}", "发版公告 /", false, true},
		{"发版公告", "发版公告", true, true},
		{"  发版公告  ", "发版公告", true, true},
		{"{{VERSION}} 发版公告", "", false, false},
		{"  {{VERSION}}", "", false, false},
		{"", "", false, false},
	}
	for _, c := range cases {
		prefix, exact, ok := announcementTitlePrefix(c.template)
		if prefix != c.wantPrefix || exact != c.wantExact || ok != c.wantOK {
			t.Errorf("announcementTitlePrefix(%q) = %q, %t, %t; want %q, %t, %t",
				c.template, prefix, exact, ok, c.wantPrefix, c.wantExact, c.wantOK)
		}
	}
}

func TestIsAnnouncementTitle(t *testing.T) {
	cases := []struct {
		title, prefix string
		exact         bool
		want          bool
	}{
		{" [发版公告] v1.2.3 ", "[发版公告]", false, true},
		{"需求：[发版公告]", "[发版公告]", false, false},
		{"发版公告", "发版公告", true, true},
		{" 发版公告 ", "发版公告", true, true},
		{"发版公告 v1.0.0", "发版公告", true, false},
	}
	for _, c := range cases {
		if got := isAnnouncementTitle(c.title, c.prefix, c.exact); got != c.want {
			t.Errorf("isAnnouncementTitle(%q, %q, %t) = %t, want %t", c.title, c.prefix, c.exact, got, c.want)
		}
	}
}

// TestRunCloseIssueClosesOnlyExpiredAnnouncements 验证只关闭过期的公告 Issue：
// 未过期、非公告标题、同名 Pull Request、创建时间无法识别的都不动，结果按编号升序。
func TestRunCloseIssueClosesOnlyExpiredAnnouncements(t *testing.T) {
	oldStamp := newTimestamp(t, time.Now().AddDate(0, 0, -40).Format(time.RFC3339))
	freshStamp := newTimestamp(t, time.Now().AddDate(0, 0, -5).Format(time.RFC3339))
	olderStamp := newTimestamp(t, time.Now().AddDate(0, 0, -300).Format(time.RFC3339))
	var patched []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/issues":
			if state := r.URL.Query().Get("state"); state != "open" {
				t.Errorf("state = %q, want open", state)
			}
			writeJSON(t, w, []*github.Issue{
				{Number: new(9), Title: new("[发版公告] v0.9.0"), CreatedAt: freshStamp},
				{Number: new(7), Title: new("普通需求"), CreatedAt: olderStamp},
				// 与公告同名的 Pull Request 不是公告，不能被关闭。
				{Number: new(6), Title: new("[发版公告] v0.6.0"), CreatedAt: oldStamp, PullRequestLinks: &github.PullRequestLinks{}},
				{Number: new(5), Title: new("[发版公告] v0.5.0")},
				{Number: new(3), Title: new("[发版公告] v0.3.0"), CreatedAt: oldStamp},
				{Number: new(2), Title: new("[发版公告] v0.2.0"), CreatedAt: oldStamp},
			})
		case r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/repos/acme/app/issues/"):
			patched = append(patched, r.URL.Path)
			var payload struct {
				State       string `json:"state"`
				StateReason string `json:"state_reason"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("decode close issue body: %v", err)
			}
			if payload.State != "closed" || payload.StateReason != "completed" {
				t.Errorf("close payload = %+v, want closed / completed", payload)
			}
			writeJSON(t, w, &github.Issue{})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	var output bytes.Buffer
	result, err := Run(context.Background(), Options{
		Mode:   ModeCloseIssue,
		Client: newTestClient(t, server.URL),
		Owner:  "acme",
		Repo:   "app",
		Days:   30,
	}, &output)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if got := fmt.Sprint(result.ClosedNumbers); got != "[2 3]" {
		t.Fatalf("Run() closed = %v, want [2 3]", result.ClosedNumbers)
	}
	if result.Number != 0 || result.Action != "" || result.URL != "" {
		t.Errorf("Run() publish fields = %+v, want empty in close mode", result)
	}
	if len(patched) != 2 || !strings.HasSuffix(patched[0], "/issues/2") || !strings.HasSuffix(patched[1], "/issues/3") {
		t.Fatalf("patched paths = %v, want issues 2 and 3", patched)
	}
	for _, want := range []string{"发现 2 个过期公告", `公告 #5 的创建时间 "" 无法识别`, "关闭过期公告 Issue #2", "关闭 2 个过期公告，失败 0 个"} {
		if !strings.Contains(output.String(), want) {
			t.Errorf("Run() output = %q, missing %q", output.String(), want)
		}
	}
}

func TestRunCloseIssueWithoutExpiredAnnouncements(t *testing.T) {
	nowStamp := newTimestamp(t, time.Now().Format(time.RFC3339))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/issues" {
			writeJSON(t, w, []*github.Issue{{Number: new(9), Title: new("[发版公告] v1.0.0"), CreatedAt: nowStamp}})
			return
		}
		t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		http.NotFound(w, r)
	}))
	defer server.Close()

	var output bytes.Buffer
	result, err := Run(context.Background(), Options{Mode: ModeCloseIssue, Client: newTestClient(t, server.URL), Owner: "acme", Repo: "app", Days: 30}, &output)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(result.ClosedNumbers) != 0 || !strings.Contains(output.String(), "发现 0 个过期公告") {
		t.Fatalf("Run() result = %+v, output = %q, want nothing closed", result, output.String())
	}
}

func TestRunCloseIssueDaysZeroClosesFreshAnnouncements(t *testing.T) {
	freshStamp := newTimestamp(t, time.Now().Add(-time.Hour).Format(time.RFC3339))
	var patched []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/issues":
			writeJSON(t, w, []*github.Issue{{Number: new(9), Title: new("[发版公告] v1.0.0"), CreatedAt: freshStamp}})
		case r.Method == http.MethodPatch:
			patched = append(patched, r.URL.Path)
			writeJSON(t, w, &github.Issue{})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	result, err := Run(context.Background(), Options{Mode: ModeCloseIssue, Client: newTestClient(t, server.URL), Owner: "acme", Repo: "app"}, nil)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	// days=0 表示不保留，刚创建的公告也关。
	if len(result.ClosedNumbers) != 1 || result.ClosedNumbers[0] != 9 || len(patched) != 1 {
		t.Fatalf("Run() closed = %v, patched = %v, want issue 9 closed", result.ClosedNumbers, patched)
	}
}

func TestRunCloseIssueMatchesExactTitleWhenTemplateHasNoPlaceholder(t *testing.T) {
	oldStamp := newTimestamp(t, time.Now().AddDate(0, 0, -40).Format(time.RFC3339))
	var patched []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/issues":
			writeJSON(t, w, []*github.Issue{
				{Number: new(1), Title: new("发版公告"), CreatedAt: oldStamp},
				{Number: new(2), Title: new("发版公告 v1.0.0"), CreatedAt: oldStamp},
			})
		case r.Method == http.MethodPatch:
			patched = append(patched, r.URL.Path)
			writeJSON(t, w, &github.Issue{})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	result, err := Run(context.Background(), Options{Mode: ModeCloseIssue, Client: newTestClient(t, server.URL), Owner: "acme", Repo: "app", TitleTemplate: "发版公告"}, nil)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	// 模板不含占位符时只有一个固定标题的公告，只关标题完全一致的 Issue。
	if len(result.ClosedNumbers) != 1 || result.ClosedNumbers[0] != 1 || len(patched) != 1 || !strings.HasSuffix(patched[0], "/issues/1") {
		t.Fatalf("Run() closed = %v, patched = %v, want only issue 1", result.ClosedNumbers, patched)
	}
}

func TestRunCloseIssueUsesConfiguredTitleTemplate(t *testing.T) {
	oldStamp := newTimestamp(t, time.Now().AddDate(0, 0, -40).Format(time.RFC3339))
	var patched []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/issues":
			writeJSON(t, w, []*github.Issue{
				{Number: new(1), Title: new("发版公告 / v1.0.0 / acme/app"), CreatedAt: oldStamp},
				{Number: new(2), Title: new("[发版公告] v0.9.0"), CreatedAt: oldStamp},
			})
		case r.Method == http.MethodPatch:
			patched = append(patched, r.URL.Path)
			writeJSON(t, w, &github.Issue{})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	// 自定义标题模板：按模板第一个占位符之前的固定前缀识别公告，默认模板的标题不匹配。
	result, err := Run(context.Background(), Options{
		Mode:          ModeCloseIssue,
		Client:        newTestClient(t, server.URL),
		Owner:         "acme",
		Repo:          "app",
		TitleTemplate: "发版公告 / {{VERSION}} / {{REPOSLUG}}",
	}, nil)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(result.ClosedNumbers) != 1 || result.ClosedNumbers[0] != 1 || len(patched) != 1 {
		t.Fatalf("Run() closed = %v, patched = %v, want only issue 1", result.ClosedNumbers, patched)
	}
}

func TestRunCloseIssueContinuesAfterFailureAndReportsError(t *testing.T) {
	oldStamp := newTimestamp(t, time.Now().AddDate(0, 0, -40).Format(time.RFC3339))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/issues":
			writeJSON(t, w, []*github.Issue{
				{Number: new(2), Title: new("[发版公告] v0.2.0"), CreatedAt: oldStamp},
				{Number: new(3), Title: new("[发版公告] v0.3.0"), CreatedAt: oldStamp},
			})
		case r.Method == http.MethodPatch && strings.HasSuffix(r.URL.Path, "/issues/2"):
			http.Error(w, "boom", http.StatusInternalServerError)
		case r.Method == http.MethodPatch && strings.HasSuffix(r.URL.Path, "/issues/3"):
			writeJSON(t, w, &github.Issue{})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	var output bytes.Buffer
	result, err := Run(context.Background(), Options{Mode: ModeCloseIssue, Client: newTestClient(t, server.URL), Owner: "acme", Repo: "app"}, &output)
	// 单条失败不影响其余公告，结束后汇总失败并返回错误。
	if err == nil || !strings.Contains(err.Error(), "公告 #2") {
		t.Fatalf("Run() error = %v, want failure on issue 2", err)
	}
	if len(result.ClosedNumbers) != 1 || result.ClosedNumbers[0] != 3 {
		t.Fatalf("Run() closed = %v, want [3]", result.ClosedNumbers)
	}
	for _, want := range []string{"关闭过期公告 Issue #2", "失败:", "关闭 1 个过期公告，失败 1 个"} {
		if !strings.Contains(output.String(), want) {
			t.Errorf("Run() output = %q, missing %q", output.String(), want)
		}
	}
}

func TestRunCloseIssueFailsWhenListingIssues(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer server.Close()

	result, err := Run(context.Background(), Options{Mode: ModeCloseIssue, Client: newTestClient(t, server.URL), Owner: "acme", Repo: "app"}, nil)
	if err == nil || !strings.Contains(err.Error(), "获取 Issue 列表失败") {
		t.Fatalf("Run() error = %v, want list failure", err)
	}
	if len(result.ClosedNumbers) != 0 {
		t.Fatalf("Run() closed = %v, want none", result.ClosedNumbers)
	}
}

func TestListOpenIssuesPaginatesAndSorts(t *testing.T) {
	var states []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/repos/acme/app/issues" {
			http.NotFound(w, r)
			return
		}
		states = append(states, r.URL.Query().Get("state"))
		if r.URL.Query().Get("page") == "2" {
			writeJSON(t, w, []*github.Issue{{Number: new(300)}, {Number: new(200)}})
			return
		}
		// 第一页给满一页且编号倒序，并用 Link 头指向第二页，验证翻页与排序。
		w.Header().Set("Link", fmt.Sprintf(`<http://%s/repos/acme/app/issues?page=2>; rel="next"`, r.Host))
		issues := make([]*github.Issue, 0, issuePageSize)
		for number := issuePageSize; number >= 1; number-- {
			issues = append(issues, &github.Issue{Number: new(number)})
		}
		writeJSON(t, w, issues)
	}))
	defer server.Close()

	issues, err := listOpenIssues(context.Background(), newTestClient(t, server.URL), "acme", "app")
	if err != nil {
		t.Fatalf("listOpenIssues() error = %v", err)
	}
	if len(issues) != issuePageSize+2 {
		t.Fatalf("listOpenIssues() = %d issues, want %d", len(issues), issuePageSize+2)
	}
	if issues[0].GetNumber() != 1 || issues[issuePageSize-1].GetNumber() != issuePageSize || issues[issuePageSize].GetNumber() != 200 || issues[issuePageSize+1].GetNumber() != 300 {
		t.Fatalf("listOpenIssues() order = [%d %d %d %d], want ascending",
			issues[0].GetNumber(), issues[issuePageSize-1].GetNumber(), issues[issuePageSize].GetNumber(), issues[issuePageSize+1].GetNumber())
	}
	if len(states) != 2 || states[0] != "open" || states[1] != "open" {
		t.Fatalf("list requests state = %v, want open on every page", states)
	}
}

// TestRunCloseDiscussionsClosesOnlyExpiredAnnouncements 验证只关闭过期的公告讨论：
// 列表只查 open 状态，非公告标题、已关闭的同名讨论、创建时间无法识别的都不动，结果按编号升序。
func TestRunCloseDiscussionsClosesOnlyExpiredAnnouncements(t *testing.T) {
	old := time.Now().AddDate(0, 0, -40).Format(time.RFC3339)
	fresh := time.Now().AddDate(0, 0, -5).Format(time.RFC3339)
	var closed []string
	var problems []string
	server := newGraphQLServer(t, func(query string, variables map[string]any) any {
		switch {
		case strings.Contains(query, "closeDiscussion"):
			closed = append(closed, variables["id"].(string))
			return map[string]any{"closeDiscussion": map[string]any{"discussion": map[string]any{"number": 3}}}
		case strings.Contains(query, "discussions("):
			if !strings.Contains(query, "states: OPEN") {
				problems = append(problems, "list query should filter by states: OPEN")
			}
			return map[string]any{"repository": map[string]any{"discussions": map[string]any{
				"nodes": []any{
					map[string]any{"id": "D_9", "number": 9, "title": "[发版公告] v0.9.0", "createdAt": fresh, "closed": false},
					map[string]any{"id": "D_7", "number": 7, "title": "普通讨论", "createdAt": old, "closed": false},
					map[string]any{"id": "D_6", "number": 6, "title": "[发版公告] v0.6.0", "createdAt": old, "closed": true},
					map[string]any{"id": "D_5", "number": 5, "title": "[发版公告] v0.5.0", "createdAt": "unknown", "closed": false},
					map[string]any{"id": "D_3", "number": 3, "title": "[发版公告] v0.3.0", "createdAt": old, "closed": false},
					map[string]any{"id": "D_2", "number": 2, "title": "[发版公告] v0.2.0", "createdAt": old, "closed": false},
				},
				"pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""},
			}}}
		default:
			problems = append(problems, "unexpected query: "+query)
			return nil
		}
	})

	var output bytes.Buffer
	result, err := Run(context.Background(), Options{
		Mode:    ModeCloseDiscussions,
		GraphQL: NewGraphQLClient(server.URL, "test-token"),
		Owner:   "acme",
		Repo:    "app",
		Days:    30,
	}, &output)
	if len(problems) > 0 {
		t.Fatalf("GraphQL requests: %s", strings.Join(problems, "; "))
	}
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if strings.Join(closed, ",") != "D_2,D_3" {
		t.Fatalf("closed ids = %v, want [D_2 D_3]", closed)
	}
	if len(result.ClosedNumbers) != 2 || result.ClosedNumbers[0] != 2 || result.ClosedNumbers[1] != 3 {
		t.Fatalf("Run() closed = %v, want [2 3]", result.ClosedNumbers)
	}
	for _, want := range []string{"发现 2 个过期公告", `公告 #5 的创建时间 "unknown" 无法识别`, "关闭过期公告讨论 #2", "关闭 2 个过期公告，失败 0 个"} {
		if !strings.Contains(output.String(), want) {
			t.Errorf("Run() output = %q, missing %q", output.String(), want)
		}
	}
}

// TestRunCloseDiscussionsPaginates 验证讨论列表按游标翻页，翻完所有 open 讨论后再统一判定过期。
func TestRunCloseDiscussionsPaginates(t *testing.T) {
	old := time.Now().AddDate(0, 0, -40).Format(time.RFC3339)
	fresh := time.Now().AddDate(0, 0, -5).Format(time.RFC3339)
	var cursors []any
	var closed []string
	server := newGraphQLServer(t, func(query string, variables map[string]any) any {
		switch {
		case strings.Contains(query, "closeDiscussion"):
			closed = append(closed, variables["id"].(string))
			return map[string]any{"closeDiscussion": map[string]any{"discussion": map[string]any{"number": 1}}}
		case strings.Contains(query, "discussions("):
			cursors = append(cursors, variables["cursor"])
			// 第二页的讨论编号更小：过期判定必须覆盖所有页，结果再按编号升序。
			if variables["cursor"] != nil {
				return map[string]any{"repository": map[string]any{"discussions": map[string]any{
					"nodes": []any{
						map[string]any{"id": "D_1", "number": 1, "title": "[发版公告] v0.1.0", "createdAt": old, "closed": false},
					},
					"pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""},
				}}}
			}
			return map[string]any{"repository": map[string]any{"discussions": map[string]any{
				"nodes": []any{
					map[string]any{"id": "D_4", "number": 4, "title": "[发版公告] v0.4.0", "createdAt": fresh, "closed": false},
					map[string]any{"id": "D_3", "number": 3, "title": "[发版公告] v0.3.0", "createdAt": old, "closed": false},
				},
				"pageInfo": map[string]any{"hasNextPage": true, "endCursor": "c1"},
			}}}
		default:
			return nil
		}
	})

	result, err := Run(context.Background(), Options{
		Mode:    ModeCloseDiscussions,
		GraphQL: NewGraphQLClient(server.URL, "test-token"),
		Owner:   "acme",
		Repo:    "app",
		Days:    30,
	}, nil)
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if len(cursors) != 2 || cursors[0] != nil || cursors[1] != "c1" {
		t.Fatalf("list cursors = %v, want [nil c1]", cursors)
	}
	if strings.Join(closed, ",") != "D_1,D_3" {
		t.Fatalf("closed ids = %v, want [D_1 D_3]", closed)
	}
	if len(result.ClosedNumbers) != 2 || result.ClosedNumbers[0] != 1 || result.ClosedNumbers[1] != 3 {
		t.Fatalf("Run() closed = %v, want [1 3]", result.ClosedNumbers)
	}
}

func TestRunCloseDiscussionsContinuesAfterFailureAndReportsError(t *testing.T) {
	old := time.Now().AddDate(0, 0, -40).Format(time.RFC3339)
	server := newGraphQLResponseServer(t, func(query string, variables map[string]any) any {
		switch {
		case strings.Contains(query, "closeDiscussion") && variables["id"] == "D_2":
			return map[string]any{"errors": []map[string]string{{"message": "boom"}}}
		case strings.Contains(query, "closeDiscussion"):
			return map[string]any{"data": map[string]any{"closeDiscussion": map[string]any{"discussion": map[string]any{"number": 3}}}}
		default:
			return map[string]any{"data": map[string]any{"repository": map[string]any{"discussions": map[string]any{
				"nodes": []any{
					map[string]any{"id": "D_2", "number": 2, "title": "[发版公告] v0.2.0", "createdAt": old, "closed": false},
					map[string]any{"id": "D_3", "number": 3, "title": "[发版公告] v0.3.0", "createdAt": old, "closed": false},
				},
				"pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""},
			}}}}
		}
	})

	var output bytes.Buffer
	result, err := Run(context.Background(), Options{Mode: ModeCloseDiscussions, GraphQL: NewGraphQLClient(server.URL, "test-token"), Owner: "acme", Repo: "app"}, &output)
	// 单条失败不影响其余讨论，结束后汇总失败并返回错误。
	if err == nil || !strings.Contains(err.Error(), "公告 #2") {
		t.Fatalf("Run() error = %v, want failure on discussion 2", err)
	}
	if len(result.ClosedNumbers) != 1 || result.ClosedNumbers[0] != 3 {
		t.Fatalf("Run() closed = %v, want [3]", result.ClosedNumbers)
	}
	for _, want := range []string{"关闭过期公告讨论 #2", "失败:", "关闭 1 个过期公告，失败 1 个"} {
		if !strings.Contains(output.String(), want) {
			t.Errorf("Run() output = %q, missing %q", output.String(), want)
		}
	}
}

func TestRunCloseDiscussionsFailsWhenListing(t *testing.T) {
	server := newGraphQLResponseServer(t, func(string, map[string]any) any {
		return map[string]any{"errors": []map[string]string{{"message": "boom"}}}
	})

	result, err := Run(context.Background(), Options{Mode: ModeCloseDiscussions, GraphQL: NewGraphQLClient(server.URL, "test-token"), Owner: "acme", Repo: "app"}, nil)
	if err == nil || !strings.Contains(err.Error(), "获取 Discussions 列表失败") {
		t.Fatalf("Run() error = %v, want list failure", err)
	}
	if len(result.ClosedNumbers) != 0 {
		t.Fatalf("Run() closed = %v, want none", result.ClosedNumbers)
	}
}

// decodeGraphQLRequest 读取 GraphQL 请求体里的 query 与 variables。
func decodeGraphQLRequest(r *http.Request) (string, map[string]any, error) {
	var payload struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}
	err := json.NewDecoder(r.Body).Decode(&payload)
	return payload.Query, payload.Variables, err
}

// TestRunDeleteIssueDeletesOnlyExpiredAnnouncements 验证 delete_issue 模式用 REST 列表识别过期公告，
// 再逐个调用 GraphQL deleteIssue（传 Issue 的 node id）删除；未过期、非公告标题的 Issue 不动，结果按编号升序。
func TestRunDeleteIssueDeletesOnlyExpiredAnnouncements(t *testing.T) {
	oldStamp := newTimestamp(t, time.Now().AddDate(0, 0, -40).Format(time.RFC3339))
	freshStamp := newTimestamp(t, time.Now().AddDate(0, 0, -5).Format(time.RFC3339))
	var deleted []string
	var problems []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/issues":
			writeJSON(t, w, []*github.Issue{
				{NodeID: new("I_3"), Number: new(3), Title: new("[发版公告] v0.3.0"), CreatedAt: oldStamp},
				{NodeID: new("I_4"), Number: new(4), Title: new("[发版公告] v1.0.0"), CreatedAt: freshStamp},
				{NodeID: new("I_7"), Number: new(7), Title: new("普通需求"), CreatedAt: oldStamp},
				{NodeID: new("I_2"), Number: new(2), Title: new("[发版公告] v0.2.0"), CreatedAt: oldStamp},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/graphql":
			query, variables, err := decodeGraphQLRequest(r)
			if err != nil {
				problems = append(problems, "bad graphql payload: "+err.Error())
				http.Error(w, "bad payload", http.StatusBadRequest)
				return
			}
			// GitHub 没有删除 Issue 的 REST 端点，删除必须走 GraphQL 的 deleteIssue。
			if !strings.Contains(query, "deleteIssue(input: {issueId: $issueId})") {
				problems = append(problems, "unexpected mutation: "+query)
			}
			id, _ := variables["issueId"].(string)
			deleted = append(deleted, id)
			writeJSON(t, w, map[string]any{"data": map[string]any{"deleteIssue": map[string]any{"clientMutationId": nil}}})
		default:
			problems = append(problems, "unexpected request: "+r.Method+" "+r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	var output bytes.Buffer
	result, err := Run(context.Background(), Options{
		Mode:    ModeDeleteIssue,
		Client:  newTestClient(t, server.URL),
		GraphQL: NewGraphQLClient(server.URL+"/graphql", "test-token"),
		Owner:   "acme",
		Repo:    "app",
		Days:    30,
	}, &output)
	if len(problems) > 0 {
		t.Fatalf("requests: %s", strings.Join(problems, "; "))
	}
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if strings.Join(deleted, ",") != "I_2,I_3" {
		t.Fatalf("deleted ids = %v, want [I_2 I_3]", deleted)
	}
	if fmt.Sprint(result.DeletedNumbers) != "[2 3]" || len(result.ClosedNumbers) != 0 {
		t.Fatalf("Run() result = %+v, want deleted [2 3] and nothing closed", result)
	}
	for _, want := range []string{"发现 2 个过期公告", "删除过期公告 Issue #2", "已删除", "完成: 删除 2 个过期公告，失败 0 个"} {
		if !strings.Contains(output.String(), want) {
			t.Errorf("Run() output = %q, missing %q", output.String(), want)
		}
	}
	if strings.Contains(output.String(), "已关闭") {
		t.Errorf("Run() output = %q, should not mention closing in delete mode", output.String())
	}
}

func TestRunDeleteIssueContinuesAfterFailureAndReportsError(t *testing.T) {
	oldStamp := newTimestamp(t, time.Now().AddDate(0, 0, -40).Format(time.RFC3339))
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/issues":
			writeJSON(t, w, []*github.Issue{
				{NodeID: new("I_2"), Number: new(2), Title: new("[发版公告] v0.2.0"), CreatedAt: oldStamp},
				{NodeID: new("I_3"), Number: new(3), Title: new("[发版公告] v0.3.0"), CreatedAt: oldStamp},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/graphql":
			_, variables, _ := decodeGraphQLRequest(r)
			if variables["issueId"] == "I_2" {
				writeJSON(t, w, map[string]any{"errors": []map[string]string{{"message": "boom"}}})
				return
			}
			writeJSON(t, w, map[string]any{"data": map[string]any{"deleteIssue": map[string]any{"clientMutationId": nil}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	var output bytes.Buffer
	result, err := Run(context.Background(), Options{
		Mode:    ModeDeleteIssue,
		Client:  newTestClient(t, server.URL),
		GraphQL: NewGraphQLClient(server.URL+"/graphql", "test-token"),
		Owner:   "acme",
		Repo:    "app",
	}, &output)
	// 单条删除失败不影响其余 Issue，结束后汇总失败并返回错误。
	if err == nil || !strings.Contains(err.Error(), "公告 #2") || !strings.Contains(err.Error(), "删除过期公告失败") {
		t.Fatalf("Run() error = %v, want delete failure on issue 2", err)
	}
	if len(result.DeletedNumbers) != 1 || result.DeletedNumbers[0] != 3 {
		t.Fatalf("Run() deleted = %v, want [3]", result.DeletedNumbers)
	}
	for _, want := range []string{"删除过期公告 Issue #2", "失败:", "完成: 删除 1 个过期公告，失败 1 个"} {
		if !strings.Contains(output.String(), want) {
			t.Errorf("Run() output = %q, missing %q", output.String(), want)
		}
	}
}

// TestRunDeleteDiscussionsDeletesOnlyExpiredAnnouncements 验证 delete_discussions 模式只查 open 讨论，
// 并逐个调用 GraphQL deleteDiscussion 删除过期公告；非公告标题与已关闭的同名讨论不动。
func TestRunDeleteDiscussionsDeletesOnlyExpiredAnnouncements(t *testing.T) {
	old := time.Now().AddDate(0, 0, -40).Format(time.RFC3339)
	fresh := time.Now().AddDate(0, 0, -5).Format(time.RFC3339)
	var deleted []string
	var problems []string
	server := newGraphQLServer(t, func(query string, variables map[string]any) any {
		switch {
		case strings.Contains(query, "deleteDiscussion(input: {discussionId: $id})"):
			deleted = append(deleted, variables["id"].(string))
			return map[string]any{"deleteDiscussion": map[string]any{"clientMutationId": nil}}
		case strings.Contains(query, "discussions("):
			if !strings.Contains(query, "states: OPEN") {
				problems = append(problems, "list query should filter by states: OPEN")
			}
			return map[string]any{"repository": map[string]any{"discussions": map[string]any{
				"nodes": []any{
					map[string]any{"id": "D_9", "number": 9, "title": "[发版公告] v0.9.0", "createdAt": fresh, "closed": false},
					map[string]any{"id": "D_7", "number": 7, "title": "普通讨论", "createdAt": old, "closed": false},
					map[string]any{"id": "D_6", "number": 6, "title": "[发版公告] v0.6.0", "createdAt": old, "closed": true},
					map[string]any{"id": "D_3", "number": 3, "title": "[发版公告] v0.3.0", "createdAt": old, "closed": false},
					map[string]any{"id": "D_2", "number": 2, "title": "[发版公告] v0.2.0", "createdAt": old, "closed": false},
				},
				"pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""},
			}}}
		default:
			problems = append(problems, "unexpected query: "+query)
			return nil
		}
	})

	var output bytes.Buffer
	result, err := Run(context.Background(), Options{
		Mode:    ModeDeleteDiscussions,
		GraphQL: NewGraphQLClient(server.URL, "test-token"),
		Owner:   "acme",
		Repo:    "app",
		Days:    30,
	}, &output)
	if len(problems) > 0 {
		t.Fatalf("GraphQL requests: %s", strings.Join(problems, "; "))
	}
	if err != nil {
		t.Fatalf("Run() error = %v", err)
	}
	if strings.Join(deleted, ",") != "D_2,D_3" {
		t.Fatalf("deleted ids = %v, want [D_2 D_3]", deleted)
	}
	if fmt.Sprint(result.DeletedNumbers) != "[2 3]" || len(result.ClosedNumbers) != 0 {
		t.Fatalf("Run() result = %+v, want deleted [2 3] and nothing closed", result)
	}
	for _, want := range []string{"发现 2 个过期公告", "删除过期公告讨论 #2", "已删除", "完成: 删除 2 个过期公告，失败 0 个"} {
		if !strings.Contains(output.String(), want) {
			t.Errorf("Run() output = %q, missing %q", output.String(), want)
		}
	}
}

func TestRunDeleteDiscussionsContinuesAfterFailureAndReportsError(t *testing.T) {
	old := time.Now().AddDate(0, 0, -40).Format(time.RFC3339)
	server := newGraphQLResponseServer(t, func(query string, variables map[string]any) any {
		switch {
		case strings.Contains(query, "deleteDiscussion") && variables["id"] == "D_2":
			return map[string]any{"errors": []map[string]string{{"message": "boom"}}}
		case strings.Contains(query, "deleteDiscussion"):
			return map[string]any{"data": map[string]any{"deleteDiscussion": map[string]any{"clientMutationId": nil}}}
		default:
			return map[string]any{"data": map[string]any{"repository": map[string]any{"discussions": map[string]any{
				"nodes": []any{
					map[string]any{"id": "D_2", "number": 2, "title": "[发版公告] v0.2.0", "createdAt": old, "closed": false},
					map[string]any{"id": "D_3", "number": 3, "title": "[发版公告] v0.3.0", "createdAt": old, "closed": false},
				},
				"pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""},
			}}}}
		}
	})

	var output bytes.Buffer
	result, err := Run(context.Background(), Options{Mode: ModeDeleteDiscussions, GraphQL: NewGraphQLClient(server.URL, "test-token"), Owner: "acme", Repo: "app"}, &output)
	// 单条删除失败不影响其余讨论，结束后汇总失败并返回错误。
	if err == nil || !strings.Contains(err.Error(), "公告 #2") || !strings.Contains(err.Error(), "删除过期公告失败") {
		t.Fatalf("Run() error = %v, want delete failure on discussion 2", err)
	}
	if len(result.DeletedNumbers) != 1 || result.DeletedNumbers[0] != 3 {
		t.Fatalf("Run() deleted = %v, want [3]", result.DeletedNumbers)
	}
	for _, want := range []string{"删除过期公告讨论 #2", "失败:", "完成: 删除 1 个过期公告，失败 1 个"} {
		if !strings.Contains(output.String(), want) {
			t.Errorf("Run() output = %q, missing %q", output.String(), want)
		}
	}
}
