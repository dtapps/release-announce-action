package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/dtapps/release-announce-action/pkg/announce"
)

func writeJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(value)
}

func TestPrintSettings(t *testing.T) {
	s := settings{
		mode:            "discussions",
		version:         "v1.2.3",
		previousTag:     "v1.2.2",
		bodyFile:        "release_body.md",
		title:           "[发版公告] {{VERSION}}",
		labels:          []string{"发版公告"},
		category:        "General",
		categoryID:      "",
		configFile:      ".github/release-announce.yml",
		apiEndpoint:     "https://api.github.com",
		graphqlEndpoint: "https://api.github.com/graphql",
		token:           "secret-token",
		slug:            "acme/app",
		sources: map[string]string{
			"config_file":  "默认值",
			"mode":         "ci",
			"version":      "ci",
			"previous_tag": "ci",
			"body_file":    "默认值",
			"title":        "默认值",
			"labels":       "默认值",
			"category":     "默认值",
			"category_id":  "默认值",
		},
	}
	var output bytes.Buffer
	printSettings(&output, s)
	for _, want := range []string{
		"输入参数:",
		"mode=discussions（运行模式，ci）",
		"version=v1.2.3（版本号，ci）",
		"body_file=release_body.md（公告正文，默认值）",
		"title=[发版公告] {{VERSION}}（标题模板，默认值）",
		"labels=发版公告（Issue 标签，默认值）",
		"category=General（讨论分类，默认值）",
		"api_endpoint=https://api.github.com",
		"graphql_endpoint=https://api.github.com/graphql",
		"repository=acme/app",
		"token=******",
	} {
		if !strings.Contains(output.String(), want) {
			t.Errorf("printSettings() 缺少 %q: %s", want, output.String())
		}
	}
	if strings.Contains(output.String(), "secret-token") {
		t.Error("printSettings() 泄漏了 token 明文")
	}
}

func TestPrintSettingsCloseMode(t *testing.T) {
	s := settings{
		mode:            announce.ModeCloseIssue,
		title:           "[发版公告] {{VERSION}}",
		days:            90,
		configFile:      ".github/release-announce.yml",
		apiEndpoint:     "https://api.github.com",
		graphqlEndpoint: "https://api.github.com/graphql",
		token:           "secret-token",
		slug:            "acme/app",
		sources: map[string]string{
			"config_file": "ci",
			"mode":        "ci",
			"title":       "配置文件",
			"days":        "配置文件",
		},
	}
	var output bytes.Buffer
	printSettings(&output, s)
	for _, want := range []string{
		"mode=close_issue（运行模式，ci）",
		"title=[发版公告] {{VERSION}}（标题模板，配置文件）",
		"days=90（保留天数，配置文件）",
		"api_endpoint=https://api.github.com",
		"repository=acme/app",
		"token=******",
	} {
		if !strings.Contains(output.String(), want) {
			t.Errorf("printSettings() 缺少 %q: %s", want, output.String())
		}
	}
	// 发布模式专用参数不该出现在清理模式的日志里。
	for _, unwanted := range []string{"version=", "body_file=", "labels=", "category="} {
		if strings.Contains(output.String(), unwanted) {
			t.Errorf("printSettings() 不应在清理模式打印 %q: %s", unwanted, output.String())
		}
	}
	if strings.Contains(output.String(), "secret-token") {
		t.Error("printSettings() 泄漏了 token 明文")
	}
}

func TestSecretStatus(t *testing.T) {
	if got := secretStatus(""); got != "(未设置)" {
		t.Fatalf("secretStatus(\"\") = %q, want (未设置)", got)
	}
	if got := secretStatus("secret"); got != "******" {
		t.Fatalf("secretStatus(\"secret\") = %q, want ******", got)
	}
}

func TestSplitLabels(t *testing.T) {
	got := splitLabels(" 发版公告 , , 重要")
	if len(got) != 2 || got[0] != "发版公告" || got[1] != "重要" {
		t.Fatalf("splitLabels() = %v, want [发版公告 重要]", got)
	}
}

func TestCompileSkipPatterns(t *testing.T) {
	patterns, err := compileSkipPatterns(" nightly , .*-beta\\..* ,")
	if err != nil {
		t.Fatalf("compileSkipPatterns() error = %v", err)
	}
	if len(patterns) != 2 {
		t.Fatalf("compileSkipPatterns() = %d patterns, want 2", len(patterns))
	}
	if !patterns[0].MatchString("v20261205000000-nightly.v1.2.0") {
		t.Error("pattern nightly should match nightly version")
	}
	if patterns[0].MatchString("v1.2.3") {
		t.Error("pattern nightly should not match stable version")
	}
	if !patterns[1].MatchString("v1.2.3-beta.1") {
		t.Error("pattern .*-beta\\..* should match beta version")
	}
}

func TestCompileSkipPatternsRejectsInvalid(t *testing.T) {
	_, err := compileSkipPatterns("nightly,[")
	if err == nil || !strings.Contains(err.Error(), "skip_versions 含有非法正则") {
		t.Fatalf("compileSkipPatterns() error = %v, want invalid pattern error", err)
	}
}

// TestRunSkipsVersionFromEnvironment 验证版本命中 INPUT_SKIP_VERSIONS 时不调用任何 API 且输出 action=skipped。
func TestRunSkipsVersionFromEnvironment(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("不应调用 API: %s %s", r.Method, r.URL.Path)
		http.NotFound(w, r)
	}))
	defer server.Close()

	outputFile := filepath.Join(t.TempDir(), "output.txt")
	setActionEnv(t, server.URL, "issue")
	t.Setenv("INPUT_VERSION", "v20261205000000-nightly.v1.2.0")
	t.Setenv("INPUT_SKIP_VERSIONS", "nightly")
	t.Setenv("GITHUB_OUTPUT", outputFile)

	if err := run(io.Discard, io.Discard); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	outputs, err := os.ReadFile(outputFile) // #nosec G304 -- 测试读取自己创建的临时输出文件。
	if err != nil {
		t.Fatalf("read GITHUB_OUTPUT: %v", err)
	}
	for _, want := range []string{"number=0", "action=skipped", "url="} {
		if !strings.Contains(string(outputs), want) {
			t.Errorf("GITHUB_OUTPUT 缺少 %q: %s", want, outputs)
		}
	}
}

// TestRunIssuesFromEnvironment 验证 Action 环境变量能正确传入 announce 并创建 Issue。
func TestRunIssuesFromEnvironment(t *testing.T) {
	var created map[string]any
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/issues":
			writeJSON(w, []any{})
		case r.Method == http.MethodPost && r.URL.Path == "/repos/acme/app/issues":
			if err := json.NewDecoder(r.Body).Decode(&created); err != nil {
				t.Fatalf("decode create issue body: %v", err)
			}
			writeJSON(w, map[string]any{"number": 12, "html_url": "https://github.com/acme/app/issues/12"})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	outputFile := filepath.Join(t.TempDir(), "output.txt")
	setActionEnv(t, server.URL, "issue")
	t.Setenv("GITHUB_OUTPUT", outputFile)

	if err := run(io.Discard, io.Discard); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if created["title"] != "[发版公告] v1.2.3" {
		t.Fatalf("created title = %v, want [发版公告] v1.2.3", created["title"])
	}
	outputs, err := os.ReadFile(outputFile) // #nosec G304 -- 测试读取自己创建的临时输出文件。
	if err != nil {
		t.Fatalf("read GITHUB_OUTPUT: %v", err)
	}
	for _, want := range []string{"number=12", "action=created", "url=https://github.com/acme/app/issues/12"} {
		if !strings.Contains(string(outputs), want) {
			t.Errorf("GITHUB_OUTPUT 缺少 %q: %s", want, outputs)
		}
	}
}

// TestRunDiscussionsFromEnvironment 验证 discussions 模式会通过 GraphQL 创建讨论。
func TestRunDiscussionsFromEnvironment(t *testing.T) {
	var createTitle string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/graphql" {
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
		switch {
		case strings.Contains(payload.Query, "createDiscussion"):
			createTitle, _ = payload.Variables["title"].(string)
			writeJSON(w, map[string]any{"data": map[string]any{"createDiscussion": map[string]any{
				"discussion": map[string]any{"number": 7, "url": "https://github.com/acme/app/discussions/7"},
			}}})
		case strings.Contains(payload.Query, "discussionCategories"):
			writeJSON(w, map[string]any{"data": map[string]any{"repository": map[string]any{
				"discussionCategories": map[string]any{"nodes": []any{map[string]any{"id": "C_general", "name": "General"}}},
			}}})
		case strings.Contains(payload.Query, "discussions("):
			writeJSON(w, map[string]any{"data": map[string]any{"repository": map[string]any{"discussions": map[string]any{
				"nodes":    []any{},
				"pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""},
			}}}})
		default:
			writeJSON(w, map[string]any{"data": map[string]any{"repository": map[string]any{"id": "R_1"}}})
		}
	}))
	defer server.Close()

	setActionEnv(t, server.URL, "discussions")
	t.Setenv("GITHUB_OUTPUT", filepath.Join(t.TempDir(), "output.txt"))

	if err := run(io.Discard, io.Discard); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if createTitle != "[发版公告] v1.2.3" {
		t.Fatalf("create title = %q, want [发版公告] v1.2.3", createTitle)
	}
}

// TestRunClosesExpiredIssues 验证 close_issue 模式不需要版本号和正文，通过 REST 关闭过期公告并输出清理结果。
func TestRunClosesExpiredIssues(t *testing.T) {
	old := time.Now().AddDate(0, 0, -40).Format(time.RFC3339)
	fresh := time.Now().AddDate(0, 0, -3).Format(time.RFC3339)
	var patched []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/issues":
			writeJSON(w, []map[string]any{
				{"number": 3, "title": "[发版公告] v0.3.0", "created_at": old},
				{"number": 4, "title": "[发版公告] v1.0.0", "created_at": fresh},
			})
		case r.Method == http.MethodPatch && r.URL.Path == "/repos/acme/app/issues/3":
			patched = append(patched, r.URL.Path)
			writeJSON(w, map[string]any{})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	outputFile := filepath.Join(t.TempDir(), "output.txt")
	setActionEnv(t, server.URL, announce.ModeCloseIssue)
	t.Setenv("INPUT_VERSION", "")
	t.Setenv("GITHUB_OUTPUT", outputFile)

	var stdout, stderr bytes.Buffer
	if err := run(&stdout, &stderr); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	outputs, err := os.ReadFile(outputFile) // #nosec G304 -- 测试读取自己创建的临时输出文件。
	if err != nil {
		t.Fatalf("read GITHUB_OUTPUT: %v", err)
	}
	for _, want := range []string{"closed_count=1", "closed_numbers=3"} {
		if !strings.Contains(string(outputs), want) {
			t.Errorf("GITHUB_OUTPUT 缺少 %q: %s", want, outputs)
		}
	}
	// 发布模式的输出在清理模式下不写入。
	for _, unwanted := range []string{"number=", "action=", "url="} {
		if strings.Contains(string(outputs), unwanted) {
			t.Errorf("GITHUB_OUTPUT 不应包含 %q: %s", unwanted, outputs)
		}
	}
	if len(patched) != 1 || !strings.HasSuffix(patched[0], "/issues/3") {
		t.Errorf("patched paths = %v, want only issue 3", patched)
	}
	for _, want := range []string{"mode=close_issue（运行模式，ci）", "days=30（保留天数，默认值）"} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("run() stderr 缺少 %q: %s", want, stderr.String())
		}
	}
}

// TestRunClosesExpiredDiscussions 验证 close_discussions 模式通过 GraphQL 关闭过期公告讨论并输出清理结果。
func TestRunClosesExpiredDiscussions(t *testing.T) {
	old := time.Now().AddDate(0, 0, -40).Format(time.RFC3339)
	fresh := time.Now().AddDate(0, 0, -3).Format(time.RFC3339)
	var closed []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/graphql" {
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
		switch {
		case strings.Contains(payload.Query, "closeDiscussion"):
			closed = append(closed, payload.Variables["id"].(string))
			writeJSON(w, map[string]any{"data": map[string]any{"closeDiscussion": map[string]any{
				"discussion": map[string]any{"number": 3},
			}}})
		case strings.Contains(payload.Query, "discussions("):
			writeJSON(w, map[string]any{"data": map[string]any{"repository": map[string]any{"discussions": map[string]any{
				"nodes": []any{
					map[string]any{"id": "D_3", "number": 3, "title": "[发版公告] v0.3.0", "createdAt": old, "closed": false},
					map[string]any{"id": "D_4", "number": 4, "title": "[发版公告] v1.0.0", "createdAt": fresh, "closed": false},
				},
				"pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""},
			}}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	outputFile := filepath.Join(t.TempDir(), "output.txt")
	setActionEnv(t, server.URL, announce.ModeCloseDiscussions)
	t.Setenv("INPUT_VERSION", "")
	t.Setenv("GITHUB_OUTPUT", outputFile)

	var stdout, stderr bytes.Buffer
	if err := run(&stdout, &stderr); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if strings.Join(closed, ",") != "D_3" {
		t.Errorf("closed ids = %v, want [D_3]", closed)
	}
	outputs, err := os.ReadFile(outputFile) // #nosec G304 -- 测试读取自己创建的临时输出文件。
	if err != nil {
		t.Fatalf("read GITHUB_OUTPUT: %v", err)
	}
	for _, want := range []string{"closed_count=1", "closed_numbers=3"} {
		if !strings.Contains(string(outputs), want) {
			t.Errorf("GITHUB_OUTPUT 缺少 %q: %s", want, outputs)
		}
	}
	for _, want := range []string{"mode=close_discussions（运行模式，ci）", "days=30（保留天数，默认值）"} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("run() stderr 缺少 %q: %s", want, stderr.String())
		}
	}
}

// TestRunDeletesExpiredIssues 验证 delete_issue 模式通过 REST 列表 + GraphQL deleteIssue 删除过期公告，
// 并只输出 deleted_count / deleted_numbers。
func TestRunDeletesExpiredIssues(t *testing.T) {
	old := time.Now().AddDate(0, 0, -40).Format(time.RFC3339)
	fresh := time.Now().AddDate(0, 0, -3).Format(time.RFC3339)
	var deleted []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/repos/acme/app/issues":
			writeJSON(w, []map[string]any{
				{"node_id": "I_3", "number": 3, "title": "[发版公告] v0.3.0", "created_at": old},
				{"node_id": "I_4", "number": 4, "title": "[发版公告] v1.0.0", "created_at": fresh},
			})
		case r.Method == http.MethodPost && r.URL.Path == "/graphql":
			var payload struct {
				Query     string         `json:"query"`
				Variables map[string]any `json:"variables"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Errorf("decode graphql payload: %v", err)
				http.Error(w, "bad payload", http.StatusBadRequest)
				return
			}
			if !strings.Contains(payload.Query, "deleteIssue") {
				t.Errorf("unexpected mutation: %s", payload.Query)
			}
			deleted = append(deleted, payload.Variables["issueId"].(string))
			writeJSON(w, map[string]any{"data": map[string]any{"deleteIssue": map[string]any{"clientMutationId": nil}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	outputFile := filepath.Join(t.TempDir(), "output.txt")
	setActionEnv(t, server.URL, announce.ModeDeleteIssue)
	t.Setenv("INPUT_VERSION", "")
	t.Setenv("GITHUB_OUTPUT", outputFile)

	var stdout, stderr bytes.Buffer
	if err := run(&stdout, &stderr); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if strings.Join(deleted, ",") != "I_3" {
		t.Errorf("deleted ids = %v, want [I_3]", deleted)
	}
	outputs, err := os.ReadFile(outputFile) // #nosec G304 -- 测试读取自己创建的临时输出文件。
	if err != nil {
		t.Fatalf("read GITHUB_OUTPUT: %v", err)
	}
	for _, want := range []string{"deleted_count=1", "deleted_numbers=3"} {
		if !strings.Contains(string(outputs), want) {
			t.Errorf("GITHUB_OUTPUT 缺少 %q: %s", want, outputs)
		}
	}
	// 关闭模式与发布模式的输出在删除模式下不写入。
	for _, unwanted := range []string{"closed_", "number=", "action=", "url="} {
		if strings.Contains(string(outputs), unwanted) {
			t.Errorf("GITHUB_OUTPUT 不应包含 %q: %s", unwanted, outputs)
		}
	}
	for _, want := range []string{"mode=delete_issue（运行模式，ci）", "days=30（保留天数，默认值）"} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("run() stderr 缺少 %q: %s", want, stderr.String())
		}
	}
}

// TestRunDeletesExpiredDiscussions 验证 delete_discussions 模式通过 GraphQL deleteDiscussion 删除过期公告讨论。
func TestRunDeletesExpiredDiscussions(t *testing.T) {
	old := time.Now().AddDate(0, 0, -40).Format(time.RFC3339)
	fresh := time.Now().AddDate(0, 0, -3).Format(time.RFC3339)
	var deleted []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/graphql" {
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
		switch {
		case strings.Contains(payload.Query, "deleteDiscussion"):
			deleted = append(deleted, payload.Variables["id"].(string))
			writeJSON(w, map[string]any{"data": map[string]any{"deleteDiscussion": map[string]any{"clientMutationId": nil}}})
		case strings.Contains(payload.Query, "discussions("):
			writeJSON(w, map[string]any{"data": map[string]any{"repository": map[string]any{"discussions": map[string]any{
				"nodes": []any{
					map[string]any{"id": "D_3", "number": 3, "title": "[发版公告] v0.3.0", "createdAt": old, "closed": false},
					map[string]any{"id": "D_4", "number": 4, "title": "[发版公告] v1.0.0", "createdAt": fresh, "closed": false},
				},
				"pageInfo": map[string]any{"hasNextPage": false, "endCursor": ""},
			}}}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	outputFile := filepath.Join(t.TempDir(), "output.txt")
	setActionEnv(t, server.URL, announce.ModeDeleteDiscussions)
	t.Setenv("INPUT_VERSION", "")
	t.Setenv("GITHUB_OUTPUT", outputFile)

	var stdout, stderr bytes.Buffer
	if err := run(&stdout, &stderr); err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if strings.Join(deleted, ",") != "D_3" {
		t.Errorf("deleted ids = %v, want [D_3]", deleted)
	}
	outputs, err := os.ReadFile(outputFile) // #nosec G304 -- 测试读取自己创建的临时输出文件。
	if err != nil {
		t.Fatalf("read GITHUB_OUTPUT: %v", err)
	}
	for _, want := range []string{"deleted_count=1", "deleted_numbers=3"} {
		if !strings.Contains(string(outputs), want) {
			t.Errorf("GITHUB_OUTPUT 缺少 %q: %s", want, outputs)
		}
	}
	if strings.Contains(string(outputs), "closed_") {
		t.Errorf("GITHUB_OUTPUT 不应包含关闭模式的输出: %s", outputs)
	}
	for _, want := range []string{"mode=delete_discussions（运行模式，ci）", "days=30（保留天数，默认值）"} {
		if !strings.Contains(stderr.String(), want) {
			t.Errorf("run() stderr 缺少 %q: %s", want, stderr.String())
		}
	}
}

func TestReadSettingsValidationErrors(t *testing.T) {
	cases := []struct {
		name        string
		errContains string
		setup       func(t *testing.T)
	}{
		{
			name:        "missing token",
			errContains: "缺少必要参数 token",
			setup: func(t *testing.T) {
				if err := os.Unsetenv("INPUT_TOKEN"); err != nil {
					t.Fatalf("unset INPUT_TOKEN: %v", err)
				}
				t.Setenv("GITHUB_TOKEN", "")
			},
		},
		{
			name:        "missing slug",
			errContains: "GITHUB_REPOSITORY",
			setup:       func(t *testing.T) { t.Setenv("GITHUB_REPOSITORY", "") },
		},
		{
			name:        "nested slug",
			errContains: "owner/repo",
			setup:       func(t *testing.T) { t.Setenv("GITHUB_REPOSITORY", "acme/app/sub") },
		},
		{
			name:        "unknown mode",
			errContains: "参数 mode 必须是 issue / discussions",
			setup:       func(t *testing.T) { t.Setenv("INPUT_MODE", "release") },
		},
		{
			name:        "missing version",
			errContains: "缺少必要参数 version",
			setup:       func(t *testing.T) { t.Setenv("INPUT_VERSION", "") },
		},
		{
			name:        "invalid graphql url",
			errContains: "GraphQL 地址",
			setup:       func(t *testing.T) { t.Setenv("GITHUB_GRAPHQL_URL", "ht tp://bad") },
		},
		{
			name:        "invalid skip pattern",
			errContains: "skip_versions",
			setup:       func(t *testing.T) { t.Setenv("INPUT_SKIP_VERSIONS", "nightly,[") },
		},
		{
			name:        "invalid api url",
			errContains: "GITHUB_API_URL",
			setup:       func(t *testing.T) { t.Setenv("GITHUB_API_URL", "ht tp://bad") },
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			clearActionInputs(t)
			setEmptyConfigFile(t)
			t.Setenv("INPUT_TOKEN", "test-token")
			t.Setenv("GITHUB_TOKEN", "test-token")
			t.Setenv("GITHUB_REPOSITORY", "acme/app")
			t.Setenv("INPUT_MODE", "issue")
			t.Setenv("INPUT_VERSION", "v1.2.3")
			t.Setenv("INPUT_BODY_FILE", "release_body.md")
			tc.setup(t)

			_, err := readSettings()
			if err == nil || !strings.Contains(err.Error(), tc.errContains) {
				t.Fatalf("readSettings() error = %v, want error containing %q", err, tc.errContains)
			}
		})
	}

	for _, days := range []string{"abc", "-1", "1.5"} {
		t.Run("invalid days "+days, func(t *testing.T) {
			clearActionInputs(t)
			setEmptyConfigFile(t)
			t.Setenv("INPUT_TOKEN", "test-token")
			t.Setenv("GITHUB_REPOSITORY", "acme/app")
			t.Setenv("INPUT_MODE", announce.ModeCloseIssue)
			t.Setenv("INPUT_DAYS", days)

			_, err := readSettings()
			if err == nil || !strings.Contains(err.Error(), "参数 days 必须是非负整数") {
				t.Fatalf("readSettings() error = %v, want invalid days error", err)
			}
		})
	}
}

func TestReadSettingsDefaultsToIssueMode(t *testing.T) {
	clearActionInputs(t)
	setEmptyConfigFile(t)
	t.Setenv("INPUT_TOKEN", "test-token")
	t.Setenv("GITHUB_REPOSITORY", "acme/app")
	t.Setenv("INPUT_VERSION", "v1.2.3")

	s, err := readSettings()
	if err != nil {
		t.Fatalf("readSettings() error = %v", err)
	}
	if s.mode != announce.ModeIssue || s.sources["mode"] != "默认值" {
		t.Errorf("mode = %q (%s), want issue (默认值)", s.mode, s.sources["mode"])
	}
	if s.days != announce.DefaultDays || s.sources["days"] != "默认值" {
		t.Errorf("days = %d (%s), want %d (默认值)", s.days, s.sources["days"], announce.DefaultDays)
	}
}

// TestReadSettingsCleanupModes 验证清理模式（关闭 / 删除）不需要版本号和正文，days 默认 30。
func TestReadSettingsCleanupModes(t *testing.T) {
	for _, mode := range []string{announce.ModeCloseIssue, announce.ModeCloseDiscussions, announce.ModeDeleteIssue, announce.ModeDeleteDiscussions} {
		t.Run(mode, func(t *testing.T) {
			clearActionInputs(t)
			setEmptyConfigFile(t)
			t.Setenv("INPUT_TOKEN", "test-token")
			t.Setenv("GITHUB_REPOSITORY", "acme/app")
			t.Setenv("INPUT_MODE", mode)
			// 不传 version / body_file：清理过期公告不需要它们。

			s, err := readSettings()
			if err != nil {
				t.Fatalf("readSettings() error = %v", err)
			}
			if s.mode != mode || s.sources["mode"] != "ci" {
				t.Errorf("mode = %q (%s), want %s (ci)", s.mode, s.sources["mode"], mode)
			}
			if s.days != announce.DefaultDays || s.sources["days"] != "默认值" {
				t.Errorf("days = %d (%s), want %d (默认值)", s.days, s.sources["days"], announce.DefaultDays)
			}
			if s.title != announce.DefaultTitleTemplate || s.sources["title"] != "默认值" {
				t.Errorf("title = %q (%s), want 内置默认值", s.title, s.sources["title"])
			}
		})
	}
}

// TestReadSettingsCloseModeConfigPriority 验证 days / title 按 with 参数 > 配置文件当前模式段 > 配置文件全局 > 默认值 解析。
func TestReadSettingsCloseModeConfigPriority(t *testing.T) {
	clearActionInputs(t)
	t.Setenv("INPUT_CONFIG_FILE", writeConfig(t, `title: '[全局] {{VERSION}}'
days: 30
close_issue:
  days: 90
  title: '[发版公告] {{VERSION}}'
close_discussions:
  days: 14
`))
	t.Setenv("INPUT_TOKEN", "test-token")
	t.Setenv("GITHUB_REPOSITORY", "acme/app")
	t.Setenv("INPUT_MODE", announce.ModeCloseIssue)

	s, err := readSettings()
	if err != nil {
		t.Fatalf("readSettings() error = %v", err)
	}
	if s.days != 90 || s.sources["days"] != "配置文件" {
		t.Errorf("days = %d (%s), want 90 (配置文件)", s.days, s.sources["days"])
	}
	if s.title != "[发版公告] {{VERSION}}" || s.sources["title"] != "配置文件" {
		t.Errorf("title = %q (%s), want close_issue 段的标题模板", s.title, s.sources["title"])
	}

	// with 参数优先于配置文件。
	t.Setenv("INPUT_DAYS", "7")
	s, err = readSettings()
	if err != nil {
		t.Fatalf("readSettings() error = %v", err)
	}
	if s.days != 7 || s.sources["days"] != "ci" {
		t.Errorf("days = %d (%s), want 7 (ci)", s.days, s.sources["days"])
	}

	// 只合并当前模式段：close_discussions 模式取不到 close_issue 段的 title。
	t.Setenv("INPUT_DAYS", "")
	t.Setenv("INPUT_MODE", announce.ModeCloseDiscussions)
	s, err = readSettings()
	if err != nil {
		t.Fatalf("readSettings() error = %v", err)
	}
	if s.days != 14 || s.sources["days"] != "配置文件" {
		t.Errorf("days = %d (%s), want 14 (配置文件)", s.days, s.sources["days"])
	}
	if s.title != "[全局] {{VERSION}}" || s.sources["title"] != "配置文件" {
		t.Errorf("title = %q (%s), want 全局的标题模板", s.title, s.sources["title"])
	}
}

func TestWriteOutputsSkipsWithoutPath(t *testing.T) {
	t.Setenv("GITHUB_OUTPUT", "")
	if err := writeOutputs(map[string]string{"number": "1"}); err != nil {
		t.Fatalf("writeOutputs() error = %v", err)
	}
}

// setActionEnv 设置一次完整运行所需的环境变量。
func setActionEnv(t *testing.T, apiURL, mode string) {
	t.Helper()
	t.Setenv("GITHUB_API_URL", apiURL)
	t.Setenv("GITHUB_GRAPHQL_URL", apiURL+"/graphql")
	t.Setenv("INPUT_TOKEN", "test-token")
	t.Setenv("GITHUB_REPOSITORY", "acme/app")
	t.Setenv("INPUT_MODE", mode)
	t.Setenv("INPUT_VERSION", "v1.2.3")
	t.Setenv("INPUT_PREVIOUS_TAG", "v1.2.2")
	t.Setenv("INPUT_BODY_FILE", newBodyFile(t, "## 更新内容"))
	t.Setenv("INPUT_TITLE", "")
	t.Setenv("INPUT_LABELS", "发版公告")
	t.Setenv("INPUT_CATEGORY", "General")
	t.Setenv("INPUT_CATEGORY_ID", "")
	t.Setenv("INPUT_DAYS", "")
	setEmptyConfigFile(t)
}

func newBodyFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "release_body.md")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write body file: %v", err)
	}
	return path
}
