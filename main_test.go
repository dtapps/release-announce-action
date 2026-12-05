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
		"mode=discussions（发布目标，ci）",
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
}

func TestWriteOutputsSkipsWithoutPath(t *testing.T) {
	t.Setenv("GITHUB_OUTPUT", "")
	if err := writeOutputs(map[string]string{"number": "1"}); err != nil {
		t.Fatalf("writeOutputs() error = %v", err)
	}
}

func TestLocalLocationUsesTimezoneOrFallsBackToUTC(t *testing.T) {
	t.Setenv("TZ", "Asia/Shanghai")
	if got := localLocation().String(); got != "Asia/Shanghai" {
		t.Fatalf("localLocation() = %q", got)
	}

	t.Setenv("TZ", "UTC")
	if got := localLocation(); got != time.UTC {
		t.Fatalf("localLocation() = %q, want UTC", got)
	}

	t.Setenv("TZ", "Invalid/Timezone")
	if got := localLocation(); got != time.UTC {
		t.Fatalf("localLocation() = %q, want UTC", got)
	}
}

func TestPrintTimeInfo(t *testing.T) {
	t.Setenv("TZ", "Asia/Shanghai")
	location, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		t.Fatal(err)
	}

	before := time.Now().In(location).Add(-time.Second)
	var output bytes.Buffer
	printTimeInfo(&output)
	after := time.Now().In(location).Add(time.Second)

	const prefix = "当前时间: "
	const suffix = "，时区: Asia/Shanghai (+08:00)"
	line := strings.TrimSpace(output.String())
	if !strings.HasPrefix(line, prefix) || !strings.HasSuffix(line, suffix) {
		t.Fatalf("output = %q, want current time and Asia/Shanghai (+08:00)", output.String())
	}
	printed, err := time.ParseInLocation(time.DateTime, strings.TrimSuffix(strings.TrimPrefix(line, prefix), suffix), location)
	if err != nil {
		t.Fatalf("parse printed time %q: %v", line, err)
	}
	if printed.Before(before) || printed.After(after) {
		t.Fatalf("printed time = %s, want between %s and %s", printed, before, after)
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
