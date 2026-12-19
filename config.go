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
	"slices"
	"strconv"
	"strings"

	"github.com/dtapps/release-announce-action/pkg/announce"
	"gopkg.in/yaml.v3"
)

// defaultConfigPaths 是未传 config_file 时的默认配置文件探测顺序，只认 .yml / .yaml。
var defaultConfigPaths = []string{
	".github/release-announce.yml",
	".github/release-announce.yaml",
}

// supportedConfigExts 是配置文件允许的扩展名。
var supportedConfigExts = []string{".yml", ".yaml"}

// cleanupSectionKeys 是清理类模式段（close_* / delete_*）允许出现的键。
var cleanupSectionKeys = []string{"title", "days"}

// sectionKeys 是各模式段允许出现的键：模式用不到的键写在段里不会生效，解析时直接报错，
// 避免被静默忽略。顺序即报错提示里的顺序。
var sectionKeys = []struct {
	mode    string
	allowed []string
}{
	{announce.ModeIssue, []string{"body_file", "title", "labels", "skip_versions"}},
	{announce.ModeDiscussions, []string{"body_file", "title", "category", "category_id", "skip_versions"}},
	{announce.ModeCloseIssue, cleanupSectionKeys},
	{announce.ModeCloseDiscussions, cleanupSectionKeys},
	{announce.ModeDeleteIssue, cleanupSectionKeys},
	{announce.ModeDeleteDiscussions, cleanupSectionKeys},
}

// fileConfig 对应配置文件的某一段（全局或某个模式段）；指针为 nil 表示未设置。
type fileConfig struct {
	BodyFile     *string  `yaml:"body_file"`
	Title        *string  `yaml:"title"`
	Labels       []string `yaml:"labels"`
	Category     *string  `yaml:"category"`
	CategoryID   *string  `yaml:"category_id"`
	SkipVersions *string  `yaml:"skip_versions"`
	Days         *int     `yaml:"days"`
}

// configFile 是配置文件的顶层结构：全局配置内联，模式段是各模式的细化配置。
type configFile struct {
	fileConfig        `yaml:",inline"`
	Issue             *fileConfig `yaml:"issue"`
	Discussions       *fileConfig `yaml:"discussions"`
	CloseIssue        *fileConfig `yaml:"close_issue"`
	CloseDiscussions  *fileConfig `yaml:"close_discussions"`
	DeleteIssue       *fileConfig `yaml:"delete_issue"`
	DeleteDiscussions *fileConfig `yaml:"delete_discussions"`
}

// configSection 是配置文件里的一个模式段。
type configSection struct {
	mode   string
	config *fileConfig
}

// sections 按固定顺序返回配置文件里的模式段，便于逐段校验键名。
func (f *configFile) sections() []configSection {
	return []configSection{
		{announce.ModeIssue, f.Issue},
		{announce.ModeDiscussions, f.Discussions},
		{announce.ModeCloseIssue, f.CloseIssue},
		{announce.ModeCloseDiscussions, f.CloseDiscussions},
		{announce.ModeDeleteIssue, f.DeleteIssue},
		{announce.ModeDeleteDiscussions, f.DeleteDiscussions},
	}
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

func (c *fileConfig) daysString() string {
	if c == nil || c.Days == nil {
		return ""
	}
	return strconv.Itoa(*c.Days)
}

// setKeys 按固定顺序返回当前段里已设置的键名，用于校验模式段内是否有不生效的键。
func (c *fileConfig) setKeys() []string {
	if c == nil {
		return nil
	}
	var keys []string
	if c.BodyFile != nil {
		keys = append(keys, "body_file")
	}
	if c.Title != nil {
		keys = append(keys, "title")
	}
	if len(c.Labels) > 0 {
		keys = append(keys, "labels")
	}
	if c.Category != nil {
		keys = append(keys, "category")
	}
	if c.CategoryID != nil {
		keys = append(keys, "category_id")
	}
	if c.SkipVersions != nil {
		keys = append(keys, "skip_versions")
	}
	if c.Days != nil {
		keys = append(keys, "days")
	}
	return keys
}

// applyFileConfig 用 src 中已设置的字段覆盖 dst 的同名字段。
func applyFileConfig(dst, src *fileConfig) {
	if src == nil {
		return
	}
	if src.BodyFile != nil {
		dst.BodyFile = src.BodyFile
	}
	if src.Title != nil {
		dst.Title = src.Title
	}
	if len(src.Labels) > 0 {
		dst.Labels = src.Labels
	}
	if src.Category != nil {
		dst.Category = src.Category
	}
	if src.CategoryID != nil {
		dst.CategoryID = src.CategoryID
	}
	if src.SkipVersions != nil {
		dst.SkipVersions = src.SkipVersions
	}
	if src.Days != nil {
		dst.Days = src.Days
	}
}

// loadConfigFile 读取配置文件，并把当前模式的细分配置合并到全局配置之上。
// path 为空时按默认路径依次探测；扩展名不是 .yml / .yaml 时报错。
// 配置文件不是必须的：所有候选文件都不存在时返回空配置，不报错。used 是实际读取到的文件路径。
func loadConfigFile(path, mode string) (cfg *fileConfig, used string, err error) {
	candidates := defaultConfigPaths
	if path != "" {
		if err := checkConfigExt(path); err != nil {
			return nil, "", err
		}
		candidates = []string{path}
	}
	for _, candidate := range candidates {
		data, readErr := os.ReadFile(candidate) // #nosec G304 G703 -- 路径来自 Action config_file 参数，属预期功能输入
		if readErr != nil {
			if errors.Is(readErr, os.ErrNotExist) {
				continue
			}
			return nil, "", fmt.Errorf("读取配置文件 %s 失败: %w", candidate, readErr)
		}
		merged, parseErr := decodeConfigFile(candidate, data, mode)
		if parseErr != nil {
			return nil, "", parseErr
		}
		return merged, candidate, nil
	}
	return &fileConfig{}, "", nil
}

// checkConfigExt 校验配置文件扩展名，只支持 .yml / .yaml。
func checkConfigExt(path string) error {
	ext := strings.ToLower(filepath.Ext(path))
	if slices.Contains(supportedConfigExts, ext) {
		return nil
	}
	return fmt.Errorf("参数 config_file 只支持 .yml / .yaml，当前值: %q", path)
}

// checkSectionKeys 校验模式段里只包含该模式会用到的键，见 sectionKeys。
func checkSectionKeys(section configSection) error {
	var allowed []string
	for _, entry := range sectionKeys {
		if entry.mode == section.mode {
			allowed = entry.allowed
		}
	}
	var unsupported []string
	for _, key := range section.config.setKeys() {
		if !slices.Contains(allowed, key) {
			unsupported = append(unsupported, key)
		}
	}
	if len(unsupported) > 0 {
		return fmt.Errorf("配置文件 %s 段不支持 %s（仅支持 %s）", section.mode, strings.Join(unsupported, " / "), strings.Join(allowed, " / "))
	}
	return nil
}

// decodeConfigFile 解析配置内容：先套用全局配置，再用当前模式的细分段覆盖。
// 所有模式段的键名都会校验，与当前运行在哪个模式无关，写错的键尽早暴露。
func decodeConfigFile(path string, data []byte, mode string) (*fileConfig, error) {
	var file configFile
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	// 空文件或只有注释时解码返回 io.EOF，视为没有配置。
	if err := decoder.Decode(&file); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("解析配置文件 %s 失败: %w", path, err)
	}
	merged := &fileConfig{}
	applyFileConfig(merged, &file.fileConfig)
	for _, section := range file.sections() {
		if err := checkSectionKeys(section); err != nil {
			return nil, err
		}
		if section.mode == mode {
			applyFileConfig(merged, section.config)
		}
	}
	return merged, nil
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
	days            int
	configFile      string
	apiEndpoint     string
	graphqlEndpoint string
	token           string
	slug            string
	sources         map[string]string
}

// readSettings 读取 Action 入参与配置文件，按 with 参数 > 配置文件当前模式段 > 配置文件全局 > 默认值 的优先级合并并校验。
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

	// mode 只来自 with 参数（配置文件里不接受 mode 键）：它决定读取配置文件的哪个模式段。
	modeValue, modeSource := resolveParam("INPUT_MODE", announce.ModeIssue, "")
	s.mode, s.sources["mode"] = strings.TrimSpace(modeValue), modeSource

	// 配置文件的优先级最低：with 参数 > 配置文件当前模式段 > 配置文件全局 > 内置默认值。
	// 配置文件不是必须的，未传 config_file 时探测默认路径，都读不到就用内置默认值。
	configValue := strings.TrimSpace(os.Getenv("INPUT_CONFIG_FILE"))
	s.sources["config_file"] = "默认值"
	if configValue != "" {
		s.sources["config_file"] = "ci"
	}
	cfg, usedPath, err := loadConfigFile(configValue, s.mode)
	if err != nil {
		return settings{}, err
	}
	switch {
	case usedPath != "":
		s.configFile = usedPath
	case configValue != "":
		s.configFile = configValue + "(未找到)"
	default:
		s.configFile = "(未使用)"
	}

	s.version, s.sources["version"] = resolveParam("INPUT_VERSION", "", "")
	s.previousTag, s.sources["previous_tag"] = resolveParam("INPUT_PREVIOUS_TAG", "", "")
	s.bodyFile, s.sources["body_file"] = resolveParam("INPUT_BODY_FILE", announce.DefaultBodyFile, cfg.bodyFileString())
	s.title, s.sources["title"] = resolveParam("INPUT_TITLE", announce.DefaultTitleTemplate, cfg.titleString())
	s.category, s.sources["category"] = resolveParam("INPUT_CATEGORY", announce.DefaultCategory, cfg.categoryString())
	s.categoryID, s.sources["category_id"] = resolveParam("INPUT_CATEGORY_ID", "", cfg.categoryIDString())

	skipValue, skipSource := resolveParam("INPUT_SKIP_VERSIONS", "", cfg.skipVersionsString())
	s.sources["skip_versions"] = skipSource
	if strings.TrimSpace(skipValue) != "" {
		patterns, parseErr := compileSkipPatterns(skipValue)
		if parseErr != nil {
			errs = append(errs, parseErr.Error())
		} else {
			s.skipVerPat = patterns
		}
	}

	labelsValue, labelsSource := resolveParam("INPUT_LABELS", announce.DefaultLabel, cfg.labelsString())
	s.sources["labels"] = labelsSource
	s.labels = splitLabels(labelsValue)

	daysValue, daysSource := resolveParam("INPUT_DAYS", strconv.Itoa(announce.DefaultDays), cfg.daysString())
	s.sources["days"] = daysSource
	days, daysErr := strconv.Atoi(daysValue)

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
	switch s.mode {
	case announce.ModeIssue, announce.ModeDiscussions,
		announce.ModeCloseIssue, announce.ModeCloseDiscussions,
		announce.ModeDeleteIssue, announce.ModeDeleteDiscussions:
	default:
		errs = append(errs, fmt.Sprintf("参数 mode 必须是 issue / discussions / close_issue / close_discussions / delete_issue / delete_discussions，当前值: %q", s.mode))
	}
	// 只有发布公告才需要版本号和正文；清理模式按标题模板识别公告，不需要它们。
	if s.mode == announce.ModeIssue || s.mode == announce.ModeDiscussions {
		if strings.TrimSpace(s.version) == "" {
			errs = append(errs, "缺少必要参数 version（通常取自 release-changelog 的 version 输出）")
		}
		if strings.TrimSpace(s.bodyFile) == "" {
			errs = append(errs, "参数 body_file 不能为空")
		}
	}
	if s.mode == announce.ModeDiscussions && s.categoryID == "" && s.category == "" {
		errs = append(errs, "discussions 模式需要 category 或 category_id")
	}
	if daysErr != nil || days < 0 {
		errs = append(errs, fmt.Sprintf("参数 days 必须是非负整数，当前值: %q", daysValue))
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

	s.days = days
	s.bodyFile = resolveWorkspacePath(getEnv("GITHUB_WORKSPACE", "."), s.bodyFile)
	return s, nil
}

// printSettings 在开始执行前打印解析后的输入参数，便于排查流水线配置；只打印当前模式会用到的参数。
func printSettings(w io.Writer, s settings) {
	_, _ = fmt.Fprintln(w, "输入参数:")
	_, _ = fmt.Fprintf(w, "  config_file=%s（配置文件，%s）\n", s.configFile, s.sources["config_file"])
	_, _ = fmt.Fprintf(w, "  mode=%s（运行模式，%s）\n", s.mode, s.sources["mode"])
	if announce.IsCleanupMode(s.mode) {
		_, _ = fmt.Fprintf(w, "  title=%s（标题模板，%s）\n", s.title, s.sources["title"])
		_, _ = fmt.Fprintf(w, "  days=%d（保留天数，%s）\n", s.days, s.sources["days"])
	} else {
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

// resolveParam 按 with 参数 > 配置文件（已合并当前模式段与全局配置）> 默认值 的优先级解析参数，返回取值和来源。
func resolveParam(key, fallback, fileValue string) (string, string) {
	if value, ok := lookupEnvNonEmpty(key); ok {
		return value, "ci"
	}
	if fileValue != "" {
		return fileValue, "配置文件"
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
