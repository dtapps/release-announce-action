// Package announce 提供把发布内容发布到 GitHub Issue / Discussions 的核心能力。
//
// 唯一性由标题决定：同标题公告已存在就更新正文，不存在才创建，重跑不会刷出重复公告。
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

// 发布目标，与 Action 的 mode 参数取值保持一致。
const (
	ModeIssue       = "issue"
	ModeDiscussions = "discussions"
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
)

// 公告动作，用于输出 action。
const (
	ActionCreated = "created"
	ActionUpdated = "updated"
	ActionSkipped = "skipped"
)

// Options 是一次公告发布任务的输入参数。
type Options struct {
	Mode          string           // 发布目标：issue / discussions
	Client        *github.Client   // GitHub REST 客户端，issue 模式必填
	GraphQL       *GraphQLClient   // GitHub GraphQL 客户端，discussions 模式必填
	Owner         string           // 仓库所有者，必填
	Repo          string           // 仓库名称，必填
	Version       string           // 本次发布的版本号，必填
	PreviousTag   string           // 上一个对比基准 tag，可为空
	BodyFile      string           // 公告正文文件，通常由 release-changelog 的 issue / discussions 模式生成
	TitleTemplate string           // 标题模板，支持 {{VERSION}} / {{PREVIOUS_TAG}} / {{REPOSLUG}}
	Labels        []string         // issue 模式创建时携带的标签
	Category      string           // discussions 模式使用的分类名
	CategoryID    string           // discussions 模式的分类 node id；非空时跳过分类查询
	SkipPatterns  []*regexp.Regexp // 版本跳过正则列表；版本命中任一则跳过发布（正常退出，不报错）
	Output        io.Writer        // 运行日志输出，nil 时丢弃
}

// Result 汇总一次公告发布的结果。
type Result struct {
	Number int    // 本次创建或更新的 Issue / Discussion 编号
	Action string // 本次动作：created / updated / skipped
	URL    string // 本次创建或更新的公告地址
}

// Validate 校验必填参数与模式相关依赖，避免在缺少版本号、正文或客户端时发出空公告。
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
	default:
		errs = append(errs, fmt.Sprintf("mode 必须是 %s / %s，当前值: %q", ModeIssue, ModeDiscussions, o.Mode))
	}
	if strings.TrimSpace(o.Owner) == "" || strings.TrimSpace(o.Repo) == "" {
		errs = append(errs, "owner 和 repo 不能为空")
	}
	if strings.TrimSpace(o.Version) == "" {
		errs = append(errs, "version 不能为空")
	}
	if strings.TrimSpace(o.BodyFile) == "" {
		errs = append(errs, "body_file 不能为空")
	}
	if len(errs) > 0 {
		return fmt.Errorf("参数校验失败:\n  - %s", strings.Join(errs, "\n  - "))
	}
	return nil
}

// Run 读取正文、按标题幂等创建或更新公告，过程日志写入 out。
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

// withDefaults 为未配置的可选项补上默认值。
func (o Options) withDefaults() Options {
	if strings.TrimSpace(o.TitleTemplate) == "" {
		o.TitleTemplate = DefaultTitleTemplate
	}
	if o.Mode == ModeDiscussions && strings.TrimSpace(o.Category) == "" && strings.TrimSpace(o.CategoryID) == "" {
		o.Category = DefaultCategory
	}
	if o.Mode == ModeIssue && len(o.Labels) == 0 {
		o.Labels = []string{DefaultLabel}
	}
	return o
}
