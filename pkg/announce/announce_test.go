package announce

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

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

// newGraphQLServer 启动一个按 GraphQL 查询内容分流的测试服务。
func newGraphQLServer(t *testing.T, handler func(query string, variables map[string]any) any) *httptest.Server {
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
			t.Fatalf("decode graphql payload: %v", err)
		}
		writeJSON(t, w, map[string]any{"data": handler(payload.Query, payload.Variables)})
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
