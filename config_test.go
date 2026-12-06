package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveParamPriority(t *testing.T) {
	t.Run("ci wins", func(t *testing.T) {
		t.Setenv("INPUT_TEST", "ci")
		value, source := resolveParam("INPUT_TEST", "fallback", "mode", "global")
		if value != "ci" || source != "ci" {
			t.Fatalf("resolveParam() = %q, %q; want ci, ci", value, source)
		}
	})
	t.Run("mode section wins over global", func(t *testing.T) {
		t.Setenv("INPUT_TEST", "") // 空值视为未设置，回退到配置文件优先级
		value, source := resolveParam("INPUT_TEST", "fallback", "mode", "global")
		if value != "mode" || source != "mode 配置" {
			t.Fatalf("resolveParam() = %q, %q; want mode, mode 配置", value, source)
		}
	})
	t.Run("global wins over default", func(t *testing.T) {
		value, source := resolveParam("INPUT_TEST", "fallback", "", "global")
		if value != "global" || source != "全局配置" {
			t.Fatalf("resolveParam() = %q, %q; want global, 全局配置", value, source)
		}
	})
	t.Run("fallback", func(t *testing.T) {
		value, source := resolveParam("INPUT_TEST", "fallback", "", "")
		if value != "fallback" || source != "默认值" {
			t.Fatalf("resolveParam() = %q, %q; want fallback, 默认值", value, source)
		}
	})
}

func TestLoadConfigFile(t *testing.T) {
	t.Run("empty path returns empty config", func(t *testing.T) {
		cfg, err := loadConfigFile("")
		if err != nil {
			t.Fatalf("loadConfigFile() error = %v", err)
		}
		if cfg == nil || cfg.Issue != nil || cfg.Discussions != nil {
			t.Fatalf("loadConfigFile() = %+v, want empty config", cfg)
		}
	})

	t.Run("missing path returns empty config", func(t *testing.T) {
		cfg, err := loadConfigFile(filepath.Join(t.TempDir(), "absent.yml"))
		if err != nil {
			t.Fatalf("loadConfigFile() error = %v", err)
		}
		if cfg == nil || cfg.Issue != nil || cfg.Discussions != nil {
			t.Fatalf("loadConfigFile() = %+v, want empty config", cfg)
		}
	})

	t.Run("parses global and mode sections", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "release-announce.yml")
		content := `
body_file: body.md
title: '[公告] {{VERSION}}'
labels:
  - 发版公告
  - 重要
category: Announcements
issue:
  body_file: issue_body.md
discussions:
  category_id: DIC_kwDOxxxx
`
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("write config: %v", err)
		}
		cfg, err := loadConfigFile(path)
		if err != nil {
			t.Fatalf("loadConfigFile() error = %v", err)
		}
		if cfg.bodyFileString() != "body.md" || cfg.labelsString() != "发版公告,重要" || cfg.categoryString() != "Announcements" {
			t.Fatalf("global = body %q, labels %q, category %q", cfg.bodyFileString(), cfg.labelsString(), cfg.categoryString())
		}
		if got := cfg.section("issue").bodyFileString(); got != "issue_body.md" {
			t.Fatalf("issue body_file = %q, want issue_body.md", got)
		}
		if got := cfg.section("discussions").categoryIDString(); got != "DIC_kwDOxxxx" {
			t.Fatalf("discussions category_id = %q, want DIC_kwDOxxxx", got)
		}
	})

	t.Run("unknown field errors", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "release-announce.yml")
		if err := os.WriteFile(path, []byte("unknown_key: 1\n"), 0o600); err != nil {
			t.Fatalf("write config: %v", err)
		}
		_, err := loadConfigFile(path)
		if err == nil {
			t.Fatal("loadConfigFile() error = nil, want unknown field error")
		}
	})

	t.Run("unknown mode section errors", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "release-announce.yml")
		if err := os.WriteFile(path, []byte("release:\n  body_file: x.md\n"), 0o600); err != nil {
			t.Fatalf("write config: %v", err)
		}
		_, err := loadConfigFile(path)
		if err == nil {
			t.Fatal("loadConfigFile() error = nil, want unknown section error")
		}
	})
}

func TestFindDefaultConfigFile(t *testing.T) {
	t.Run("no default file returns empty path", func(t *testing.T) {
		t.Chdir(t.TempDir())
		if path := findDefaultConfigFile(); path != "" {
			t.Fatalf("findDefaultConfigFile() = %q, want 空路径", path)
		}
	})

	t.Run("yaml extension is supported", func(t *testing.T) {
		dir := t.TempDir()
		t.Chdir(dir)
		if err := os.MkdirAll(filepath.Join(dir, ".github"), 0o750); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		if err := os.WriteFile(filepath.Join(dir, ".github", "release-announce.yaml"), []byte(""), 0o600); err != nil {
			t.Fatalf("write config: %v", err)
		}
		if path := findDefaultConfigFile(); path != filepath.Join(".github", "release-announce.yaml") {
			t.Fatalf("findDefaultConfigFile() = %q, want .github/release-announce.yaml", path)
		}
	})

	t.Run("yml wins over yaml", func(t *testing.T) {
		dir := t.TempDir()
		t.Chdir(dir)
		if err := os.MkdirAll(filepath.Join(dir, ".github"), 0o750); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
		for _, name := range []string{"release-announce.yml", "release-announce.yaml"} {
			if err := os.WriteFile(filepath.Join(dir, ".github", name), []byte(""), 0o600); err != nil {
				t.Fatalf("write config: %v", err)
			}
		}
		if path := findDefaultConfigFile(); path != filepath.Join(".github", "release-announce.yml") {
			t.Fatalf("findDefaultConfigFile() = %q, want .github/release-announce.yml", path)
		}
	})
}

// clearActionInputs 清空 Action 输入相关环境变量，模拟 CI 未直接配置这些参数。
func clearActionInputs(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"INPUT_MODE", "INPUT_TOKEN", "INPUT_VERSION", "INPUT_PREVIOUS_TAG",
		"INPUT_BODY_FILE", "INPUT_TITLE", "INPUT_LABELS", "INPUT_CATEGORY", "INPUT_CATEGORY_ID",
		"INPUT_SKIP_VERSIONS", "INPUT_CONFIG_FILE",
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
	path := filepath.Join(t.TempDir(), "release-announce.yml")
	if err := os.WriteFile(path, []byte(""), 0o600); err != nil {
		t.Fatalf("write empty config file: %v", err)
	}
	t.Setenv("INPUT_CONFIG_FILE", path)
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
		if !strings.HasSuffix(s.bodyFile, "issue_body.md") || s.sources["body_file"] != "mode 配置" {
			t.Fatalf("body_file = %q (%s), want issue_body.md (mode 配置)", s.bodyFile, s.sources["body_file"])
		}
		if s.title != "[全局] {{VERSION}}" || s.sources["title"] != "全局配置" {
			t.Fatalf("title = %q (%s), want 全局 (全局配置)", s.title, s.sources["title"])
		}
		if s.sources["labels"] != "全局配置" || len(s.labels) != 1 || s.labels[0] != "全局标签" {
			t.Fatalf("labels = %v (%s), want [全局标签] (全局配置)", s.labels, s.sources["labels"])
		}
		if s.sources["skip_versions"] != "全局配置" || len(s.skipVerPat) != 1 || s.skipVerPat[0].String() != "nightly" {
			t.Fatalf("skipVerPat = %v (%s), want [nightly] (全局配置)", s.skipVerPat, s.sources["skip_versions"])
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
	if s.title != "[默认] {{VERSION}}" || s.sources["title"] != "全局配置" {
		t.Fatalf("title = %q (%s), want 默认配置文件取值 (全局配置)", s.title, s.sources["title"])
	}
}

func TestReadSettingsWithoutConfigFile(t *testing.T) {
	t.Chdir(t.TempDir())

	prepareBaseInputs(t)
	s, err := readSettings()
	if err != nil {
		t.Fatalf("readSettings() error = %v", err)
	}
	if s.configFile != "" || s.sources["config_file"] != "默认值" {
		t.Fatalf("config_file = %q (%s), want 空路径 (默认值)", s.configFile, s.sources["config_file"])
	}
	if s.title != "[发版公告] {{VERSION}}" || s.sources["title"] != "默认值" {
		t.Fatalf("title = %q (%s), want 内置默认值", s.title, s.sources["title"])
	}
}

func TestReadSettingsMissingExplicitConfigFile(t *testing.T) {
	prepareBaseInputs(t)
	t.Setenv("INPUT_CONFIG_FILE", filepath.Join(t.TempDir(), "absent.yml"))

	s, err := readSettings()
	if err != nil {
		t.Fatalf("readSettings() error = %v, want 配置文件缺失不算错误", err)
	}
	if s.sources["config_file"] != "ci" || s.title != "[发版公告] {{VERSION}}" || s.sources["title"] != "默认值" {
		t.Fatalf("config_file 来源 = %s, title = %q (%s), want ci / 内置默认值", s.sources["config_file"], s.title, s.sources["title"])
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
