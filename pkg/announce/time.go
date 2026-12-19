package announce

import (
	"fmt"
	"io"
	"os"
	"strings"
	"time"
)

// LocalLocation 优先使用 TZ，其次使用系统本地时区，均不可用时回退 UTC。
func LocalLocation() *time.Location {
	if name := strings.TrimSpace(os.Getenv("TZ")); name != "" {
		if location, err := time.LoadLocation(strings.TrimPrefix(name, ":")); err == nil {
			return location
		}
		return time.UTC
	}
	if time.Local != nil {
		return time.Local
	}
	return time.UTC
}

// PrintTimeInfo 打印当前时间和时区，便于在流水线日志里对齐发布时间。
func PrintTimeInfo(w io.Writer) {
	location := LocalLocation()
	now := time.Now().In(location)
	_, _ = fmt.Fprintf(w, "当前时间: %s，时区: %s (%s)\n", now.Format(time.DateTime), location, now.Format("Z07:00"))
}

// parseCreatedAt 解析 GitHub 返回的创建时间（RFC 3339，带时区，小数秒可有可无）；无法解析时返回 false。
func parseCreatedAt(value string) (time.Time, bool) {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	return parsed, err == nil
}
