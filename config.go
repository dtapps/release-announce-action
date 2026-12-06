package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/dtapps/release-announce-action/pkg/announce"
	"gopkg.in/yaml.v3"
)

// defaultConfigName 是默认配置文件名（不含后缀），按 .yml、.yaml 依次尝试。
const defaultConfigName = ".github/release-announce"

// configExts 是允许的配置文件后缀，也是默认配置文件的查找顺序。
var configExts = []string{".yml", ".yaml"}

// hasConfigExt 判断路径后缀是否为支持的配置文件后缀。
func hasConfigExt(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".yml", ".yaml":
		return true
	}
	return false
}

// findDefaultConfigFile 返回第一个存在的默认配置文件；都不存在时返回空路径。
func findDefaultConfigFile() string {
	for _, ext := range configExts {
		path := defaultConfigName + ext
		if _, err := os.Stat(path); err == nil {
			return path
		}
	}
	return ""
}

// fileConfig 对应配置文件（全局部分或 issue / discussions 下的模式部分）；指针为 nil 表示未设置。
type fileConfig struct {
	BodyFile     *string  `yaml:"body_file"`
	Title        *string  `yaml:"title"`
	Labels       []string `yaml:"labels"`
	Category     *string  `yaml:"category"`
	CategoryID   *string  `yaml:"category_id"`
	SkipVersions *string  `yaml:"skip_versions"`
}

func (c *fileConfig) bodyFileString() string {
	if c == nil || c.BodyFile == nil {
		return ""
	}
	return *c.BodyFile
}

func (c *fileConfig) titleString() string {
	if c == nil || c.Title == nil {
		return ""
	}
	return *c.Title
}

func (c *fileConfig) labelsString() string {
	if c == nil || len(c.Labels) == 0 {
		return ""
	}
	return strings.Join(c.Labels, ",")
}

func (c *fileConfig) categoryString() string {
	if c == nil || c.Category == nil {
		return ""
	}
	return *c.Category
}

func (c *fileConfig) categoryIDString() string {
	if c == nil || c.CategoryID == nil {
		return ""
	}
	return *c.CategoryID
}

func (c *fileConfig) skipVersionsString() string {
	if c == nil || c.SkipVersions == nil {
		return ""
	}
	return *c.SkipVersions
}

// configFile 是配置文件的顶层结构：全局配置内联，模式细分配置按当前 mode 选择。
type configFile struct {
	fileConfig  `yaml:",inline"`
	Issue       *fileConfig `yaml:"issue"`
	Discussions *fileConfig `yaml:"discussions"`
}

// section 返回当前模式对应的细分配置；没有配置时返回 nil。
func (c *configFile) section(mode string) *fileConfig {
	if c == nil {
		return nil
	}
	switch mode {
	case announce.ModeIssue:
		return c.Issue
	case announce.ModeDiscussions:
		return c.Discussions
	}
	return nil
}

// loadConfigFile 读取并解析 YAML 配置文件；路径为空或文件不存在时返回空配置（配置文件非必需）。
func loadConfigFile(path string) (*configFile, error) {
	if path == "" {
		return &configFile{}, nil
	}
	data, err := os.ReadFile(path) // #nosec G304 -- 路径来自 Action config_file 参数，属预期功能输入
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return &configFile{}, nil
		}
		return nil, fmt.Errorf("读取配置文件 %s 失败: %w", path, err)
	}
	var cfg configFile
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(&cfg); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("解析配置文件 %s 失败: %w", path, err)
	}
	return &cfg, nil
}

// settings 汇总一次运行解析后的全部入参。
type settings struct {
	mode            string
	version         string
	previousTag     string
	bodyFile        string
	title           string
	labels          []string
	category        string
	categoryID      string
	skipVerPat      []*regexp.Regexp
	configFile      string
	apiEndpoint     string
	graphqlEndpoint string
	token           string
	slug            string
	sources         map[string]string
}

// readSettings 读取 Action 入参与配置文件，按 with 参数 > mode 配置 > 全局配置 > 默认值 的优先级合并并校验。
func readSettings() (settings, error) {
	s := settings{sources: map[string]string{}}
	var errs []string

	s.apiEndpoint = strings.TrimRight(getEnv("GITHUB_API_URL", "https://api.github.com"), "/")
	s.graphqlEndpoint = strings.TrimRight(strings.TrimSpace(os.Getenv("GITHUB_GRAPHQL_URL")), "/")
	if s.graphqlEndpoint == "" {
		s.graphqlEndpoint = s.apiEndpoint + "/graphql"
	}
	s.token = getEnv("INPUT_TOKEN", os.Getenv("GITHUB_TOKEN"))
	s.slug = strings.TrimSpace(os.Getenv("GITHUB_REPOSITORY"))

	if value, ok := lookupEnvNonEmpty("INPUT_CONFIG_FILE"); ok {
		if !hasConfigExt(value) {
			return settings{}, fmt.Errorf("参数 config_file 只支持 .yml / .yaml，当前值: %q", value)
		}
		s.configFile = value
		s.sources["config_file"] = "ci"
	} else {
		s.configFile = findDefaultConfigFile()
		s.sources["config_file"] = "默认值"
	}
	cfgFile, err := loadConfigFile(s.configFile)
	if err != nil {
		return settings{}, err
	}

	s.mode = getEnv("INPUT_MODE", announce.ModeIssue)
	if _, ok := lookupEnvNonEmpty("INPUT_MODE"); ok {
		s.sources["mode"] = "ci"
	} else {
		s.sources["mode"] = "默认值"
	}
	modeSection := cfgFile.section(s.mode)

	s.version, s.sources["version"] = resolveParam("INPUT_VERSION", "", "", "")
	s.previousTag, s.sources["previous_tag"] = resolveParam("INPUT_PREVIOUS_TAG", "", "", "")
	s.bodyFile, s.sources["body_file"] = resolveParam("INPUT_BODY_FILE", announce.DefaultBodyFile, modeSection.bodyFileString(), cfgFile.bodyFileString())
	s.title, s.sources["title"] = resolveParam("INPUT_TITLE", announce.DefaultTitleTemplate, modeSection.titleString(), cfgFile.titleString())
	s.category, s.sources["category"] = resolveParam("INPUT_CATEGORY", announce.DefaultCategory, modeSection.categoryString(), cfgFile.categoryString())
	s.categoryID, s.sources["category_id"] = resolveParam("INPUT_CATEGORY_ID", "", modeSection.categoryIDString(), cfgFile.categoryIDString())

	skipValue, skipSource := resolveParam("INPUT_SKIP_VERSIONS", "", modeSection.skipVersionsString(), cfgFile.skipVersionsString())
	s.sources["skip_versions"] = skipSource
	if strings.TrimSpace(skipValue) != "" {
		patterns, parseErr := compileSkipPatterns(skipValue)
		if parseErr != nil {
			errs = append(errs, parseErr.Error())
		} else {
			s.skipVerPat = patterns
		}
	}

	labelsValue, labelsSource := resolveParam("INPUT_LABELS", announce.DefaultLabel, modeSection.labelsString(), cfgFile.labelsString())
	s.sources["labels"] = labelsSource
	s.labels = splitLabels(labelsValue)

	if s.mode != announce.ModeIssue && s.mode != announce.ModeDiscussions {
		errs = append(errs, fmt.Sprintf("参数 mode 必须是 issue / discussions，当前值: %q", s.mode))
	}
	if s.token == "" {
		errs = append(errs, "缺少必要参数 token（GitHub Actions 中通过 with.token 传入，默认为 github.token）")
	}
	if s.slug == "" {
		errs = append(errs, "缺少必要环境变量 GITHUB_REPOSITORY（GitHub Actions 自动注入）")
	}
	owner, repo, validSlug := strings.Cut(s.slug, "/")
	if !validSlug || owner == "" || repo == "" || strings.Contains(repo, "/") {
		errs = append(errs, fmt.Sprintf("环境变量 GITHUB_REPOSITORY 必须是 owner/repo 格式，当前值: %q", s.slug))
	}
	if strings.TrimSpace(s.version) == "" {
		errs = append(errs, "缺少必要参数 version（通常取自 release-changelog 的 version 输出）")
	}
	if strings.TrimSpace(s.bodyFile) == "" {
		errs = append(errs, "参数 body_file 不能为空")
	}
	if s.mode == announce.ModeDiscussions && s.categoryID == "" && s.category == "" {
		errs = append(errs, "discussions 模式需要 category 或 category_id")
	}
	if !validHTTPURL(s.apiEndpoint) {
		errs = append(errs, fmt.Sprintf("GITHUB_API_URL 必须是 http(s) URL，当前值: %q", s.apiEndpoint))
	}
	if !validHTTPURL(s.graphqlEndpoint) {
		errs = append(errs, fmt.Sprintf("GraphQL 地址必须是 http(s) URL，当前值: %q", s.graphqlEndpoint))
	}

	if len(errs) > 0 {
		return settings{}, fmt.Errorf("参数校验失败:\n  - %s", strings.Join(errs, "\n  - "))
	}

	s.bodyFile = resolveWorkspacePath(getEnv("GITHUB_WORKSPACE", "."), s.bodyFile)
	return s, nil
}

// printSettings 在开始执行前打印解析后的输入参数，便于排查流水线配置。
func printSettings(w io.Writer, s settings) {
	_, _ = fmt.Fprintln(w, "输入参数:")
	configPath := s.configFile
	if configPath == "" {
		configPath = "(未找到)"
	}
	_, _ = fmt.Fprintf(w, "  config_file=%s（配置文件，%s）\n", configPath, s.sources["config_file"])
	_, _ = fmt.Fprintf(w, "  mode=%s（发布目标，%s）\n", s.mode, s.sources["mode"])
	_, _ = fmt.Fprintf(w, "  version=%s（版本号，%s）\n", s.version, s.sources["version"])
	_, _ = fmt.Fprintf(w, "  previous_tag=%s（上一个版本，%s）\n", s.previousTag, s.sources["previous_tag"])
	_, _ = fmt.Fprintf(w, "  body_file=%s（公告正文，%s）\n", s.bodyFile, s.sources["body_file"])
	_, _ = fmt.Fprintf(w, "  title=%s（标题模板，%s）\n", s.title, s.sources["title"])
	_, _ = fmt.Fprintf(w, "  labels=%s（Issue 标签，%s）\n", strings.Join(s.labels, ","), s.sources["labels"])
	_, _ = fmt.Fprintf(w, "  category=%s（讨论分类，%s）\n", s.category, s.sources["category"])
	_, _ = fmt.Fprintf(w, "  category_id=%s（讨论分类 ID，%s）\n", s.categoryID, s.sources["category_id"])
	if len(s.skipVerPat) > 0 {
		patterns := make([]string, 0, len(s.skipVerPat))
		for _, pattern := range s.skipVerPat {
			patterns = append(patterns, pattern.String())
		}
		_, _ = fmt.Fprintf(w, "  skip_versions=%s（版本跳过规则，%s）\n", strings.Join(patterns, ","), s.sources["skip_versions"])
	}
	_, _ = fmt.Fprintf(w, "  api_endpoint=%s（REST API 地址）\n", s.apiEndpoint)
	_, _ = fmt.Fprintf(w, "  graphql_endpoint=%s（GraphQL API 地址）\n", s.graphqlEndpoint)
	_, _ = fmt.Fprintf(w, "  repository=%s（目标仓库）\n", s.slug)
	_, _ = fmt.Fprintf(w, "  token=%s（访问令牌）\n", secretStatus(s.token))
}

// secretStatus 只暴露敏感值是否已设置。
func secretStatus(value string) string {
	if value == "" {
		return "(未设置)"
	}
	return "******"
}

// splitLabels 把逗号分隔的标签字符串拆成列表，忽略空项与首尾空白。
func splitLabels(value string) []string {
	var labels []string
	for item := range strings.SplitSeq(value, ",") {
		if label := strings.TrimSpace(item); label != "" {
			labels = append(labels, label)
		}
	}
	return labels
}

// compileSkipPatterns 把逗号分隔的版本跳过规则编译成正则列表。
func compileSkipPatterns(value string) ([]*regexp.Regexp, error) {
	var patterns []*regexp.Regexp
	var invalid []string
	for item := range strings.SplitSeq(value, ",") {
		expr := strings.TrimSpace(item)
		if expr == "" {
			continue
		}
		pattern, err := regexp.Compile(expr)
		if err != nil {
			invalid = append(invalid, fmt.Sprintf("%q（%v）", expr, err))
			continue
		}
		patterns = append(patterns, pattern)
	}
	if len(invalid) > 0 {
		return nil, fmt.Errorf("skip_versions 含有非法正则: %s", strings.Join(invalid, "; "))
	}
	return patterns, nil
}

// resolveWorkspacePath 把相对路径解析到 GITHUB_WORKSPACE 下，绝对路径原样保留。
func resolveWorkspacePath(workspace, value string) string {
	if filepath.IsAbs(value) {
		return filepath.Clean(value)
	}
	return filepath.Join(workspace, value)
}

func validHTTPURL(value string) bool {
	parsed, err := url.Parse(value)
	return err == nil && (parsed.Scheme == "http" || parsed.Scheme == "https") && parsed.Host != ""
}

// lookupEnvNonEmpty 返回环境变量的非空值，未设置或为空时返回 false。
func lookupEnvNonEmpty(key string) (string, bool) {
	if value, ok := os.LookupEnv(key); ok && value != "" {
		return value, true
	}
	return "", false
}

// resolveParam 按 with 参数 > mode 细分配置 > 全局配置 > 默认值 的优先级解析参数，返回取值和来源。
func resolveParam(key, fallback, modeValue, globalValue string) (string, string) {
	if value, ok := lookupEnvNonEmpty(key); ok {
		return value, "ci"
	}
	if modeValue != "" {
		return modeValue, "mode 配置"
	}
	if globalValue != "" {
		return globalValue, "全局配置"
	}
	return fallback, "默认值"
}

// getEnv 读取环境变量，值为空时返回默认值。
func getEnv(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
