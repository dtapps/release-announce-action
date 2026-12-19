// Package announce 提供把发布内容发布到 GitHub Issue / Discussions，以及清理过期公告的核心能力。
//
// 唯一性由标题决定：同标题公告已存在就更新正文，不存在才创建，重跑不会刷出重复公告。
// 清理模式按标题模板的固定前缀识别公告，只处理创建时间超过保留天数的 open 公告：可以关闭，也可以删除。
// 该包不读取 Actions 环境变量，也不加载配置文件，可直接被其他 Go 程序引用。
package announce

import (
	"context"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"

	"github.com/google/go-github/v93/github"
)

// 运行模式，与 Action 的 mode 参数取值保持一致：
// issue / discussions 发布公告，close_issue / close_discussions 关闭过期公告，
// delete_issue / delete_discussions 删除过期公告。
const (
	ModeIssue             = "issue"
	ModeDiscussions       = "discussions"
	ModeCloseIssue        = "close_issue"
	ModeCloseDiscussions  = "close_discussions"
	ModeDeleteIssue       = "delete_issue"
	ModeDeleteDiscussions = "delete_discussions"
)

// 默认值。
const (
	// DefaultTitleTemplate 是未显式配置标题时使用的模板。
	DefaultTitleTemplate = "[发版公告] {{VERSION}}"
	// DefaultLabel 是公告 Issue 默认使用的标签。
	DefaultLabel = "发版公告"
	// DefaultCategory 是公告 Discussion 默认使用的分类名。
	DefaultCategory = "General"
	// DefaultBodyFile 是默认的公告正文文件。
	DefaultBodyFile = "release_body.md"
	// DefaultDays 是清理模式下公告的默认保留天数。
	DefaultDays = 30
)

// 公告动作，用于输出 action。
const (
	ActionCreated = "created"
	ActionUpdated = "updated"
	ActionSkipped = "skipped"
)

// Options 是一次公告任务的输入参数。
type Options struct {
	Mode          string           // 运行模式：issue / discussions 发布公告；close_* / delete_* 关闭或删除过期公告
	Client        *github.Client   // GitHub REST 客户端，issue / close_issue / delete_issue 模式必填
	GraphQL       *GraphQLClient   // GitHub GraphQL 客户端，discussions 模式及全部 Discussions、删除类操作必填
	Owner         string           // 仓库所有者，必填
	Repo          string           // 仓库名称，必填
	Version       string           // 本次发布的版本号，发布模式必填
	PreviousTag   string           // 上一个对比基准 tag，可为空
	BodyFile      string           // 公告正文文件，通常由 release-changelog 的 issue / discussions 模式生成
	TitleTemplate string           // 标题模板，支持 {{VERSION}} / {{PREVIOUS_TAG}} / {{REPOSLUG}}；清理模式按它识别公告
	Labels        []string         // issue 模式创建时携带的标签
	Category      string           // discussions 模式使用的分类名
	CategoryID    string           // discussions 模式的分类 node id；非空时跳过分类查询
	SkipPatterns  []*regexp.Regexp // 版本跳过正则列表；版本命中任一则跳过发布（正常退出，不报错）

	// Days 是清理模式（close_* / delete_*）下公告的保留天数：创建时间早于
	// 「当前时间减 Days 天」的 open 公告会被处理，0 表示全部 open 公告。发布模式不使用。
	Days   int
	Output io.Writer // 运行日志输出，nil 时丢弃
}

// Result 汇总一次公告任务的结果。
type Result struct {
	Number int    // 发布模式：本次创建或更新的 Issue / Discussion 编号
	Action string // 发布模式：本次动作 created / updated / skipped
	URL    string // 发布模式：本次创建或更新的公告地址

	// ClosedNumbers 是 close_issue / close_discussions 模式下已关闭的过期公告编号，按编号升序。
	ClosedNumbers []int
	// DeletedNumbers 是 delete_issue / delete_discussions 模式下已删除的过期公告编号，按编号升序。
	DeletedNumbers []int
}

// IsCleanupMode 判断是否为清理过期公告的模式（关闭或删除）。
func IsCleanupMode(mode string) bool {
	return IsDeleteMode(mode) || mode == ModeCloseIssue || mode == ModeCloseDiscussions
}

// IsDeleteMode 判断是否为删除过期公告的模式。
func IsDeleteMode(mode string) bool {
	return mode == ModeDeleteIssue || mode == ModeDeleteDiscussions
}

// Validate 校验运行模式、该模式下的必填参数与依赖，避免在缺少版本号、正文或客户端时发出空公告，
// 或在无法识别公告时误关 / 误删 Issue / Discussion。
func (o Options) Validate() error {
	var errs []string
	switch o.Mode {
	case ModeIssue:
		if o.Client == nil {
			errs = append(errs, "issue 模式需要 REST 客户端")
		}
	case ModeDiscussions:
		if o.GraphQL == nil {
			errs = append(errs, "discussions 模式需要 GraphQL 客户端")
		}
	case ModeCloseIssue:
		if o.Client == nil {
			errs = append(errs, "close_issue 模式需要 REST 客户端")
		}
		errs = append(errs, validateCleanup(o)...)
	case ModeCloseDiscussions:
		if o.GraphQL == nil {
			errs = append(errs, "close_discussions 模式需要 GraphQL 客户端")
		}
		errs = append(errs, validateCleanup(o)...)
	case ModeDeleteIssue:
		if o.Client == nil {
			errs = append(errs, "delete_issue 模式需要 REST 客户端")
		}
		if o.GraphQL == nil {
			errs = append(errs, "delete_issue 模式需要 GraphQL 客户端：GitHub 只在 GraphQL 提供删除接口")
		}
		errs = append(errs, validateCleanup(o)...)
	case ModeDeleteDiscussions:
		if o.GraphQL == nil {
			errs = append(errs, "delete_discussions 模式需要 GraphQL 客户端")
		}
		errs = append(errs, validateCleanup(o)...)
	default:
		errs = append(errs, fmt.Sprintf("mode 必须是 %s / %s / %s / %s / %s / %s，当前值: %q",
			ModeIssue, ModeDiscussions, ModeCloseIssue, ModeCloseDiscussions, ModeDeleteIssue, ModeDeleteDiscussions, o.Mode))
	}
	if strings.TrimSpace(o.Owner) == "" || strings.TrimSpace(o.Repo) == "" {
		errs = append(errs, "owner 和 repo 不能为空")
	}
	// 只有发布公告才需要版本号和正文；清理模式按标题模板识别公告，不需要它们。
	if o.Mode == ModeIssue || o.Mode == ModeDiscussions {
		if strings.TrimSpace(o.Version) == "" {
			errs = append(errs, "version 不能为空")
		}
		if strings.TrimSpace(o.BodyFile) == "" {
			errs = append(errs, "body_file 不能为空")
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("参数校验失败:\n  - %s", strings.Join(errs, "\n  - "))
	}
	return nil
}

// validateCleanup 校验清理模式的公共参数：保留天数必须非负，标题模板必须以固定文本开头（否则无法识别公告）。
func validateCleanup(o Options) []string {
	var errs []string
	if o.Days < 0 {
		errs = append(errs, fmt.Sprintf("days 必须是非负整数，当前值: %d", o.Days))
	}
	if _, _, ok := announcementTitlePrefix(effectiveTitleTemplate(o.TitleTemplate)); !ok {
		errs = append(errs, fmt.Sprintf("title 模板必须以固定文本开头才能识别公告（如 %q），当前值: %q", DefaultTitleTemplate, o.TitleTemplate))
	}
	return errs
}

// Run 按模式执行：发布模式读取正文、按标题幂等创建或更新公告；清理模式关闭或删除创建时间
// 超过保留天数的 open 公告。过程日志写入 out。
func Run(ctx context.Context, opts Options, out io.Writer) (Result, error) {
	var result Result
	if out == nil {
		out = io.Discard
	}
	if err := opts.Validate(); err != nil {
		return result, err
	}
	opts = opts.withDefaults()
	opts.Output = out

	switch opts.Mode {
	case ModeCloseIssue, ModeDeleteIssue:
		removed, err := cleanupIssues(ctx, opts, out)
		return cleanupResult(opts.Mode, removed), err
	case ModeCloseDiscussions, ModeDeleteDiscussions:
		removed, err := cleanupDiscussions(ctx, opts, out)
		return cleanupResult(opts.Mode, removed), err
	}

	for _, pattern := range opts.SkipPatterns {
		if pattern.MatchString(opts.Version) {
			result.Action = ActionSkipped
			_, _ = fmt.Fprintf(out, "版本 %s 命中跳过规则 %q，跳过发版公告\n", opts.Version, pattern.String())
			return result, nil
		}
	}

	body, err := os.ReadFile(opts.BodyFile) // #nosec G304 -- 路径来自流水线 body_file 参数，读取用户指定文件是预期行为。
	if err != nil {
		return result, fmt.Errorf("读取正文文件 %s 失败: %w", opts.BodyFile, err)
	}
	if strings.TrimSpace(string(body)) == "" {
		return result, fmt.Errorf("正文文件 %s 为空", opts.BodyFile)
	}

	title := strings.TrimSpace(RenderTemplate(opts.TitleTemplate, opts.templateValues()))
	if title == "" {
		return result, fmt.Errorf("标题渲染结果为空，请检查 title 模板")
	}
	if strings.ContainsAny(title, "\r\n") {
		return result, fmt.Errorf("标题不能包含换行，请检查 title 模板")
	}
	_, _ = fmt.Fprintf(out, "公告标题: %s\n", title)

	switch opts.Mode {
	case ModeIssue:
		return upsertIssue(ctx, opts, title, string(body), out)
	case ModeDiscussions:
		return upsertDiscussion(ctx, opts, title, string(body), out)
	}
	return result, fmt.Errorf("不支持的 mode: %q", opts.Mode)
}

// cleanupResult 把清理成功的编号按模式放进对应的结果字段。
func cleanupResult(mode string, removed []int) Result {
	if IsDeleteMode(mode) {
		return Result{DeletedNumbers: removed}
	}
	return Result{ClosedNumbers: removed}
}

// withDefaults 为未配置的可选项补上默认值。
func (o Options) withDefaults() Options {
	o.TitleTemplate = effectiveTitleTemplate(o.TitleTemplate)
	if o.Mode == ModeDiscussions && strings.TrimSpace(o.Category) == "" && strings.TrimSpace(o.CategoryID) == "" {
		o.Category = DefaultCategory
	}
	if o.Mode == ModeIssue && len(o.Labels) == 0 {
		o.Labels = []string{DefaultLabel}
	}
	return o
}

// effectiveTitleTemplate 返回实际生效的标题模板：未配置时用内置默认值。
func effectiveTitleTemplate(template string) string {
	if strings.TrimSpace(template) == "" {
		return DefaultTitleTemplate
	}
	return template
}
