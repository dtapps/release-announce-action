package announce

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

// announcement 是清理时用到的公告信息，Issue 与 Discussion 列表都会转换成它。
type announcement struct {
	id         string    // Issue / Discussion 的 node id，删除时用；Issue 关闭时不用
	number     int       // 公告编号
	title      string    // 标题
	created    time.Time // 创建时间；零值表示无法识别
	createdRaw string    // 创建时间的原始文本，只用于日志
}

// announcementTitlePrefix 返回标题模板中第一个占位符之前的固定文本，清理模式用它识别公告：
// 模板含占位符时公告标题以该文本开头（exact 为 false），不含占位符时与模板完全一致（exact 为 true）。
// 固定文本为空（模板以占位符开头）时无法可靠识别公告，返回 false。
func announcementTitlePrefix(template string) (prefix string, exact, ok bool) {
	head, _, hasPlaceholder := strings.Cut(template, "{{")
	prefix = strings.TrimSpace(head)
	if prefix == "" {
		return "", false, false
	}
	return prefix, !hasPlaceholder, true
}

// isAnnouncementTitle 判断标题是否属于标题模板对应的公告。
func isAnnouncementTitle(title, prefix string, exact bool) bool {
	title = strings.TrimSpace(title)
	if exact {
		return title == prefix
	}
	return strings.HasPrefix(title, prefix)
}

// expiredAnnouncements 按标题模板的固定前缀识别公告，挑出创建时间早于「当前时间减保留天数」的条目，
// 按编号升序返回；创建时间无法识别的条目跳过并告警。
func expiredAnnouncements(items []announcement, opts Options, out io.Writer) []announcement {
	prefix, exact, _ := announcementTitlePrefix(opts.TitleTemplate)
	cutoff := time.Now().In(LocalLocation()).AddDate(0, 0, -opts.Days)
	var expired []announcement
	for _, item := range items {
		if item.number == 0 || !isAnnouncementTitle(item.title, prefix, exact) {
			continue
		}
		if item.created.IsZero() {
			_, _ = fmt.Fprintf(out, "警告: 公告 #%d 的创建时间 %q 无法识别，跳过\n", item.number, item.createdRaw)
			continue
		}
		if item.created.Before(cutoff) {
			expired = append(expired, item)
		}
	}
	sort.Slice(expired, func(i, j int) bool {
		return expired[i].number < expired[j].number
	})
	_, _ = fmt.Fprintf(out, "保留天数 %d 天（截止 %s），发现 %d 个过期公告\n", opts.Days, cutoff.Format(time.DateTime), len(expired))
	return expired
}

// 清理动作的日志用词。
const (
	verbClose  = "关闭"
	verbDelete = "删除"
)

// cleanupExpired 逐条处理过期公告并返回处理成功的编号：单条失败不影响其余公告，
// 结束后汇总失败并返回错误。name 是日志里的公告名称（如「公告 Issue」），verb 是动作（关闭 / 删除）。
func cleanupExpired(out io.Writer, name, verb string, expired []announcement, act func(item announcement) error) ([]int, error) {
	var done []int
	var failed []string
	for _, item := range expired {
		_, _ = fmt.Fprintf(out, "%s过期%s #%d %s（创建于 %s）... ", verb, name, item.number, item.title, item.created.In(LocalLocation()).Format(time.DateOnly))
		if err := act(item); err != nil {
			_, _ = fmt.Fprintf(out, "失败: %v\n", err)
			failed = append(failed, fmt.Sprintf("公告 #%d: %v", item.number, err))
			continue
		}
		_, _ = fmt.Fprintf(out, "已%s\n", verb)
		done = append(done, item.number)
	}
	_, _ = fmt.Fprintf(out, "完成: %s %d 个过期公告，失败 %d 个\n", verb, len(done), len(failed))
	if len(failed) > 0 {
		return done, fmt.Errorf("%s过期公告失败 %d 个:\n  - %s", verb, len(failed), strings.Join(failed, "\n  - "))
	}
	return done, nil
}
