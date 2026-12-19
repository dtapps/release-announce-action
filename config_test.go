package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dtapps/release-announce-action/pkg/announce"
)

// allModes 是 Action 支持的全部运行模式。
var allModes = []string{
	announce.ModeIssue, announce.ModeDiscussions,
	announce.ModeCloseIssue, announce.ModeCloseDiscussions,
	announce.ModeDeleteIssue, announce.ModeDeleteDiscussions,
}

func TestResolveParamPriority(t *testing.T) {
	t.Run("ci wins", func(t *testing.T) {
		t.Setenv("INPUT_TEST", "ci")
		value, source := resolveParam("INPUT_TEST", "fallback", "file")
		if value != "ci" || source != "ci" {
			t.Fatalf("resolveParam() = %q, %q; want ci, ci", value, source)
		}
	})
	t.Run("config file wins over default", func(t *testing.T) {
		t.Setenv("INPUT_TEST", "") // 空值视为未设置，回退到配置文件优先级
		value, source := resolveParam("INPUT_TEST", "fallback", "file")
		if value != "file" || source != "配置文件" {
			t.Fatalf("resolveParam() = %q, %q; want file, 配置文件", value, source)
		}
	})
	t.Run("fallback", func(t *testing.T) {
		value, source := resolveParam("INPUT_TEST", "fallback", "")
		if value != "fallback" || source != "默认值" {
			t.Fatalf("resolveParam() = %q, %q; want fallback, 默认值", value, source)
		}
	})
}

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	return writeConfigAt(t, t.TempDir(), "release-announce.yml", content)
}

func writeConfigAt(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("mkdir config dir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

func TestLoadConfigFileDefaultMissingIsIgnored(t *testing.T) {
	t.Chdir(t.TempDir())
	cfg, used, err := loadConfigFile("", announce.ModeIssue)
	if err != nil {
		t.Fatalf("loadConfigFile() error = %v, want nil", err)
	}
	if used != "" {
		t.Errorf("loadConfigFile() used = %q, want empty", used)
	}
	if cfg.bodyFileString() != "" {
		t.Errorf("loadConfigFile() = %+v, want empty config", cfg)
	}
}

func TestLoadConfigFileDefaultYAMLFallback(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	want := filepath.Join(".github", "release-announce.yaml")
	writeConfigAt(t, dir, want, "body_file: from_yaml.md\n")
	cfg, used, err := loadConfigFile("", announce.ModeIssue)
	if err != nil {
		t.Fatalf("loadConfigFile() error = %v, want nil", err)
	}
	if used != want {
		t.Errorf("loadConfigFile() used = %q, want %q", used, want)
	}
	if cfg.bodyFileString() != "from_yaml.md" {
		t.Errorf("bodyFileString() = %q", cfg.bodyFileString())
	}
}

func TestLoadConfigFileDefaultYMLWins(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	writeConfigAt(t, dir, filepath.Join(".github", "release-announce.yaml"), "body_file: from_yaml.md\n")
	want := filepath.Join(".github", "release-announce.yml")
	writeConfigAt(t, dir, want, "body_file: from_yml.md\n")
	cfg, used, err := loadConfigFile("", announce.ModeIssue)
	if err != nil {
		t.Fatalf("loadConfigFile() error = %v, want nil", err)
	}
	if used != want {
		t.Errorf("loadConfigFile() used = %q, want %q", used, want)
	}
	if cfg.bodyFileString() != "from_yml.md" {
		t.Errorf("bodyFileString() = %q", cfg.bodyFileString())
	}
}

func TestLoadConfigFileMissingExplicitIsIgnored(t *testing.T) {
	cfg, used, err := loadConfigFile(filepath.Join(t.TempDir(), "missing.yml"), announce.ModeIssue)
	if err != nil {
		t.Fatalf("loadConfigFile() error = %v, want nil", err)
	}
	if used != "" {
		t.Errorf("loadConfigFile() used = %q, want empty", used)
	}
	if cfg.bodyFileString() != "" || cfg.labelsString() != "" {
		t.Fatalf("loadConfigFile() = %+v, want empty config", cfg)
	}
}

func TestLoadConfigFileRejectsUnsupportedExt(t *testing.T) {
	path := filepath.Join(t.TempDir(), "release-announce.json")
	if _, _, err := loadConfigFile(path, announce.ModeIssue); err == nil {
		t.Fatal("loadConfigFile() error = nil, want unsupported extension error")
	}
}

func TestLoadConfigFileEmptyIsOK(t *testing.T) {
	cfg, used, err := loadConfigFile(writeConfig(t, ""), announce.ModeIssue)
	if err != nil {
		t.Fatalf("loadConfigFile() error = %v", err)
	}
	if cfg == nil || used == "" {
		t.Fatalf("loadConfigFile() = %+v, used = %q", cfg, used)
	}
}

func TestLoadConfigFileUnknownFieldFails(t *testing.T) {
	if _, _, err := loadConfigFile(writeConfig(t, "unknown_field: 1\n"), announce.ModeIssue); err == nil {
		t.Fatal("loadConfigFile() error = nil, want unknown field error")
	}
}

func TestLoadConfigFileModeKeyFails(t *testing.T) {
	// mode 只能来自 with 参数，写进配置文件必须按未知字段报错。
	if _, _, err := loadConfigFile(writeConfig(t, "mode: close_issue\n"), announce.ModeCloseIssue); err == nil {
		t.Fatal("loadConfigFile() error = nil, want unknown field error for mode")
	}
}

func TestLoadConfigFileParsesValues(t *testing.T) {
	cfg, _, err := loadConfigFile(writeConfig(t, `body_file: issue_body.md
title: '[发版公告] {{VERSION}}'
labels:
  - 发版公告
  - release
category: Announcements
category_id: DIC_kwDOxxxx
skip_versions: nightly
days: 90
`), announce.ModeIssue)
	if err != nil {
		t.Fatalf("loadConfigFile() error = %v", err)
	}
	if cfg.bodyFileString() != "issue_body.md" {
		t.Errorf("bodyFileString() = %q", cfg.bodyFileString())
	}
	if cfg.titleString() != "[发版公告] {{VERSION}}" {
		t.Errorf("titleString() = %q", cfg.titleString())
	}
	if cfg.labelsString() != "发版公告,release" {
		t.Errorf("labelsString() = %q", cfg.labelsString())
	}
	if cfg.categoryString() != "Announcements" {
		t.Errorf("categoryString() = %q", cfg.categoryString())
	}
	if cfg.categoryIDString() != "DIC_kwDOxxxx" {
		t.Errorf("categoryIDString() = %q", cfg.categoryIDString())
	}
	if cfg.skipVersionsString() != "nightly" {
		t.Errorf("skipVersionsString() = %q", cfg.skipVersionsString())
	}
	if cfg.daysString() != "90" {
		t.Errorf("daysString() = %q, want 90", cfg.daysString())
	}
}

func TestLoadConfigFileIssueSectionOverridesGlobal(t *testing.T) {
	cfg, _, err := loadConfigFile(writeConfig(t, `body_file: global_body.md
title: '[全局] {{VERSION}}'
labels:
  - 全局标签
days: 30
issue:
  body_file: issue_body.md
  skip_versions: nightly
discussions:
  category: Announcements
close_issue:
  days: 90
`), announce.ModeIssue)
	if err != nil {
		t.Fatalf("loadConfigFile() error = %v", err)
	}
	if cfg.bodyFileString() != "issue_body.md" {
		t.Errorf("bodyFileString() = %q, want issue 段覆盖全局", cfg.bodyFileString())
	}
	if cfg.skipVersionsString() != "nightly" {
		t.Errorf("skipVersionsString() = %q", cfg.skipVersionsString())
	}
	if cfg.titleString() != "[全局] {{VERSION}}" {
		t.Errorf("titleString() = %q, want 全局值保留", cfg.titleString())
	}
	if cfg.labelsString() != "全局标签" {
		t.Errorf("labelsString() = %q, want 全局值保留", cfg.labelsString())
	}
	// 其它模式段的值不能漏进 issue 模式。
	if cfg.categoryString() != "" {
		t.Errorf("categoryString() = %q, want empty in issue mode", cfg.categoryString())
	}
	if cfg.daysString() != "30" {
		t.Errorf("daysString() = %q, want 全局值 30", cfg.daysString())
	}
}

func TestLoadConfigFileDiscussionsSectionOverridesGlobal(t *testing.T) {
	cfg, _, err := loadConfigFile(writeConfig(t, `title: '[全局] {{VERSION}}'
category: General
discussions:
  category: Announcements
  category_id: DIC_kwDOxxxx
`), announce.ModeDiscussions)
	if err != nil {
		t.Fatalf("loadConfigFile() error = %v", err)
	}
	if cfg.categoryString() != "Announcements" || cfg.categoryIDString() != "DIC_kwDOxxxx" {
		t.Errorf("category/category_id = %q/%q, want discussions 段覆盖全局", cfg.categoryString(), cfg.categoryIDString())
	}
	if cfg.titleString() != "[全局] {{VERSION}}" {
		t.Errorf("titleString() = %q, want 全局值保留", cfg.titleString())
	}
}

func TestLoadConfigFileCleanupSectionsOverrideGlobal(t *testing.T) {
	path := writeConfig(t, `title: '[全局] {{VERSION}}'
days: 30
issue:
  body_file: issue_body.md
close_issue:
  days: 90
  title: '[发版公告] {{VERSION}}'
close_discussions:
  days: 7
delete_issue:
  days: 60
delete_discussions:
  days: 14
`)

	cfg, used, err := loadConfigFile(path, announce.ModeCloseIssue)
	if err != nil {
		t.Fatalf("loadConfigFile() error = %v", err)
	}
	if used != path {
		t.Errorf("loadConfigFile() used = %q, want %q", used, path)
	}
	if cfg.daysString() != "90" || cfg.titleString() != "[发版公告] {{VERSION}}" {
		t.Errorf("days/title = %q/%q, want close_issue 段覆盖全局", cfg.daysString(), cfg.titleString())
	}
	// 其它模式段的值不能漏进当前模式。
	if cfg.bodyFileString() != "" {
		t.Errorf("bodyFileString() = %q, want empty in close_issue mode", cfg.bodyFileString())
	}

	cfg, _, err = loadConfigFile(path, announce.ModeCloseDiscussions)
	if err != nil {
		t.Fatalf("loadConfigFile() error = %v", err)
	}
	if cfg.daysString() != "7" || cfg.titleString() != "[全局] {{VERSION}}" {
		t.Errorf("days/title = %q/%q, want close_discussions 段的 days 与全局 title", cfg.daysString(), cfg.titleString())
	}

	cfg, _, err = loadConfigFile(path, announce.ModeDeleteIssue)
	if err != nil {
		t.Fatalf("loadConfigFile() error = %v", err)
	}
	if cfg.daysString() != "60" || cfg.titleString() != "[全局] {{VERSION}}" {
		t.Errorf("days/title = %q/%q, want delete_issue 段的 days 与全局 title", cfg.daysString(), cfg.titleString())
	}

	cfg, _, err = loadConfigFile(path, announce.ModeDeleteDiscussions)
	if err != nil {
		t.Fatalf("loadConfigFile() error = %v", err)
	}
	if cfg.daysString() != "14" || cfg.titleString() != "[全局] {{VERSION}}" {
		t.Errorf("days/title = %q/%q, want delete_discussions 段的 days 与全局 title", cfg.daysString(), cfg.titleString())
	}

	cfg, _, err = loadConfigFile(path, announce.ModeIssue)
	if err != nil {
		t.Fatalf("loadConfigFile() error = %v", err)
	}
	if cfg.daysString() != "30" || cfg.bodyFileString() != "issue_body.md" {
		t.Errorf("days/body_file = %q/%q, want 全局 days 与 issue 段 body_file", cfg.daysString(), cfg.bodyFileString())
	}

	cfg, _, err = loadConfigFile(path, "bogus")
	if err != nil {
		t.Fatalf("loadConfigFile() error = %v", err)
	}
	if cfg.daysString() != "30" || cfg.bodyFileString() != "" {
		t.Errorf("unknown mode: days = %q, body_file = %q, want global values only", cfg.daysString(), cfg.bodyFileString())
	}
}

func TestLoadConfigFileSectionUnknownFieldFails(t *testing.T) {
	for _, section := range []string{"issue", "discussions", "close_issue", "close_discussions", "delete_issue", "delete_discussions"} {
		if _, _, err := loadConfigFile(writeConfig(t, section+":\n  unknown_field: 1\n"), announce.ModeIssue); err == nil {
			t.Errorf("loadConfigFile() with unknown field in %s section: error = nil, want unknown field error", section)
		}
	}
}

func TestLoadConfigFileSectionRejectsKeysModeDoesNotUse(t *testing.T) {
	cases := []struct {
		name, content, want string
	}{
		{"days in issue section", "issue:\n  days: 90\n", "issue 段不支持 days"},
		{"category in issue section", "issue:\n  category: Announcements\n", "issue 段不支持 category"},
		{"labels in discussions section", "discussions:\n  labels:\n    - 发版公告\n", "discussions 段不支持 labels"},
		{"body_file in close_issue section", "close_issue:\n  body_file: a.md\n", "close_issue 段不支持 body_file"},
		{"multiple keys in close_discussions section", "close_discussions:\n  labels:\n    - a\n  skip_versions: nightly\n", "close_discussions 段不支持 labels / skip_versions"},
		{"labels in delete_issue section", "delete_issue:\n  labels:\n    - a\n", "delete_issue 段不支持 labels"},
		{"category_id in delete_discussions section", "delete_discussions:\n  category_id: DIC_kwDOxxxx\n", "delete_discussions 段不支持 category_id"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// 与运行模式无关：段内写错键在任何模式下都要报错。
			for _, mode := range allModes {
				_, _, err := loadConfigFile(writeConfig(t, c.content), mode)
				if err == nil || !strings.Contains(err.Error(), c.want) {
					t.Fatalf("loadConfigFile(mode=%s) error = %v, want %q", mode, err, c.want)
				}
			}
		})
	}
}

func TestExampleConfigFilesLoadInEveryMode(t *testing.T) {
	// 示例配置是用户直接复制的模板，任何模式下都必须能通过严格解析。
	for _, name := range []string{
		"release-announce.example.yml",
		"release-announce.issue.example.yml",
		"release-announce.discussions.example.yml",
		"release-announce.close.example.yml",
		"release-announce.delete.example.yml",
	} {
		for _, mode := range allModes {
			cfg, used, err := loadConfigFile(name, mode)
			if err != nil {
				t.Fatalf("loadConfigFile(%s, %s) error = %v", name, mode, err)
			}
			if used != name {
				t.Fatalf("loadConfigFile(%s, %s) used = %q, want the example file", name, mode, used)
			}
			if cfg.titleString() != "[发版公告] {{VERSION}}" {
				t.Errorf("loadConfigFile(%s, %s) title = %q, want the default template", name, mode, cfg.titleString())
			}
		}
	}
}

// clearActionInputs 清空 Action 输入相关环境变量，模拟 CI 未直接配置这些参数。
func clearActionInputs(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"INPUT_MODE", "INPUT_TOKEN", "INPUT_VERSION", "INPUT_PREVIOUS_TAG",
		"INPUT_BODY_FILE", "INPUT_TITLE", "INPUT_LABELS", "INPUT_CATEGORY", "INPUT_CATEGORY_ID",
		"INPUT_SKIP_VERSIONS", "INPUT_CONFIG_FILE", "INPUT_DAYS",
		"GITHUB_API_URL", "GITHUB_GRAPHQL_URL",
	} {
		if err := os.Unsetenv(key); err != nil {
			t.Fatalf("unset %s: %v", key, err)
		}
	}
}

// setEmptyConfigFile 将配置文件指向临时空文件，隔离仓库内的示例配置。
func setEmptyConfigFile(t *testing.T) {
	t.Helper()
	t.Setenv("INPUT_CONFIG_FILE", writeConfig(t, ""))
}

func TestReadSettingsResolvesFromConfigFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "release-announce.yml")
	content := `
title: '[全局] {{VERSION}}'
labels:
  - 全局标签
skip_versions: nightly
issue:
  body_file: issue_body.md
`
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	t.Run("mode section beats global", func(t *testing.T) {
		clearActionInputs(t)
		t.Setenv("INPUT_CONFIG_FILE", path)
		t.Setenv("INPUT_TOKEN", "test-token")
		t.Setenv("GITHUB_REPOSITORY", "acme/app")
		t.Setenv("INPUT_MODE", "issue")
		t.Setenv("INPUT_VERSION", "v1.2.3")

		s, err := readSettings()
		if err != nil {
			t.Fatalf("readSettings() error = %v", err)
		}
		if !strings.HasSuffix(s.bodyFile, "issue_body.md") || s.sources["body_file"] != "配置文件" {
			t.Fatalf("body_file = %q (%s), want issue_body.md (配置文件)", s.bodyFile, s.sources["body_file"])
		}
		if s.title != "[全局] {{VERSION}}" || s.sources["title"] != "配置文件" {
			t.Fatalf("title = %q (%s), want 全局 (配置文件)", s.title, s.sources["title"])
		}
		if s.sources["labels"] != "配置文件" || len(s.labels) != 1 || s.labels[0] != "全局标签" {
			t.Fatalf("labels = %v (%s), want [全局标签] (配置文件)", s.labels, s.sources["labels"])
		}
		if s.sources["skip_versions"] != "配置文件" || len(s.skipVerPat) != 1 || s.skipVerPat[0].String() != "nightly" {
			t.Fatalf("skipVerPat = %v (%s), want [nightly] (配置文件)", s.skipVerPat, s.sources["skip_versions"])
		}
	})

	t.Run("ci beats config file", func(t *testing.T) {
		clearActionInputs(t)
		t.Setenv("INPUT_CONFIG_FILE", path)
		t.Setenv("INPUT_TOKEN", "test-token")
		t.Setenv("GITHUB_REPOSITORY", "acme/app")
		t.Setenv("INPUT_MODE", "issue")
		t.Setenv("INPUT_VERSION", "v1.2.3")
		t.Setenv("INPUT_TITLE", "[CI] {{VERSION}}")

		s, err := readSettings()
		if err != nil {
			t.Fatalf("readSettings() error = %v", err)
		}
		if s.title != "[CI] {{VERSION}}" || s.sources["title"] != "ci" {
			t.Fatalf("title = %q (%s), want [CI] (ci)", s.title, s.sources["title"])
		}
	})

	t.Run("discussions section is selected by mode", func(t *testing.T) {
		clearActionInputs(t)
		t.Setenv("INPUT_CONFIG_FILE", path)
		t.Setenv("INPUT_TOKEN", "test-token")
		t.Setenv("GITHUB_REPOSITORY", "acme/app")
		t.Setenv("INPUT_MODE", "discussions")
		t.Setenv("INPUT_VERSION", "v1.2.3")

		s, err := readSettings()
		if err != nil {
			t.Fatalf("readSettings() error = %v", err)
		}
		// discussions 没有细分配置，回退到默认 body_file；相对路径会按 GITHUB_WORKSPACE 解析，因此只校验后缀。
		if !strings.HasSuffix(s.bodyFile, "release_body.md") || s.sources["body_file"] != "默认值" {
			t.Fatalf("body_file = %q (%s), want 以 release_body.md 结尾 (默认值)", s.bodyFile, s.sources["body_file"])
		}
		if s.category != "General" || s.sources["category"] != "默认值" {
			t.Fatalf("category = %q (%s), want General (默认值)", s.category, s.sources["category"])
		}
	})
}

// prepareBaseInputs 设置一组可通过校验的基础输入。
func prepareBaseInputs(t *testing.T) {
	t.Helper()
	clearActionInputs(t)
	t.Setenv("INPUT_TOKEN", "test-token")
	t.Setenv("GITHUB_REPOSITORY", "acme/app")
	t.Setenv("INPUT_MODE", "issue")
	t.Setenv("INPUT_VERSION", "v1.2.3")
}

func TestReadSettingsDefaultConfigFile(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.MkdirAll(filepath.Join(dir, ".github"), 0o750); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	path := filepath.Join(dir, ".github", "release-announce.yaml")
	if err := os.WriteFile(path, []byte("title: '[默认] {{VERSION}}'\n"), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}

	prepareBaseInputs(t)
	s, err := readSettings()
	if err != nil {
		t.Fatalf("readSettings() error = %v", err)
	}
	if s.configFile != filepath.Join(".github", "release-announce.yaml") || s.sources["config_file"] != "默认值" {
		t.Fatalf("config_file = %q (%s), want .github/release-announce.yaml (默认值)", s.configFile, s.sources["config_file"])
	}
	if s.title != "[默认] {{VERSION}}" || s.sources["title"] != "配置文件" {
		t.Fatalf("title = %q (%s), want 默认配置文件取值 (配置文件)", s.title, s.sources["title"])
	}
}

func TestReadSettingsWithoutConfigFile(t *testing.T) {
	t.Chdir(t.TempDir())

	prepareBaseInputs(t)
	s, err := readSettings()
	if err != nil {
		t.Fatalf("readSettings() error = %v", err)
	}
	if s.configFile != "(未使用)" || s.sources["config_file"] != "默认值" {
		t.Fatalf("config_file = %q (%s), want (未使用) (默认值)", s.configFile, s.sources["config_file"])
	}
	if s.title != "[发版公告] {{VERSION}}" || s.sources["title"] != "默认值" {
		t.Fatalf("title = %q (%s), want 内置默认值", s.title, s.sources["title"])
	}
}

func TestReadSettingsMissingExplicitConfigFile(t *testing.T) {
	prepareBaseInputs(t)
	path := filepath.Join(t.TempDir(), "absent.yml")
	t.Setenv("INPUT_CONFIG_FILE", path)

	s, err := readSettings()
	if err != nil {
		t.Fatalf("readSettings() error = %v, want 配置文件缺失不算错误", err)
	}
	if s.sources["config_file"] != "ci" || s.configFile != path+"(未找到)" {
		t.Fatalf("config_file = %q (%s), want 路径加 (未找到) / ci", s.configFile, s.sources["config_file"])
	}
	if s.title != "[发版公告] {{VERSION}}" || s.sources["title"] != "默认值" {
		t.Fatalf("title = %q (%s), want 内置默认值", s.title, s.sources["title"])
	}
}

func TestReadSettingsRejectsUnsupportedConfigExt(t *testing.T) {
	prepareBaseInputs(t)
	t.Setenv("INPUT_CONFIG_FILE", "release-announce.json")

	_, err := readSettings()
	if err == nil {
		t.Fatal("readSettings() error = nil, want 后缀校验错误")
	}
	if !strings.Contains(err.Error(), ".yml") {
		t.Fatalf("readSettings() error = %v, want 提示仅支持 .yml / .yaml", err)
	}
}
