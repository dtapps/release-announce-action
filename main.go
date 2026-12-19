package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/dtapps/release-announce-action/pkg/announce"
	"github.com/google/go-github/v93/github"
)

// version 版本号，打包时通过 ldflags 注入（RawVersion）。
var version = "dev"

// main 打印运行时间后启动公告任务（发布或清理过期公告），并在失败时输出错误并退出。
func main() {
	announce.PrintTimeInfo(os.Stdout)
	if err := run(os.Stdout, os.Stderr); err != nil {
		fmt.Fprintf(os.Stderr, "错误: %v\n", err)
		os.Exit(1)
	}
}

// run 读取并校验参数，交由 announce 包完成 Issue / Discussions 公告的创建、更新或过期清理。
func run(stdout, stderr io.Writer) error {
	s, err := readSettings()
	if err != nil {
		return err
	}
	printSettings(stderr, s)

	ctx := context.Background()
	client, err := github.NewClient(
		github.WithTimeout(60*time.Second),
		github.WithAuthToken(s.token),
		github.WithURLs(&s.apiEndpoint, nil),
	)
	if err != nil {
		return fmt.Errorf("初始化 GitHub 客户端失败: %w", err)
	}

	owner, repo, _ := strings.Cut(s.slug, "/")
	result, err := announce.Run(ctx, announce.Options{
		Mode:          s.mode,
		Client:        client,
		GraphQL:       announce.NewGraphQLClient(s.graphqlEndpoint, s.token),
		Owner:         owner,
		Repo:          repo,
		Version:       s.version,
		PreviousTag:   s.previousTag,
		BodyFile:      s.bodyFile,
		TitleTemplate: s.title,
		Labels:        s.labels,
		Category:      s.category,
		CategoryID:    s.categoryID,
		SkipPatterns:  s.skipVerPat,
		Days:          s.days,
		Output:        stdout,
	}, stdout)
	if err != nil {
		return err
	}
	if result.URL != "" {
		_, _ = fmt.Fprintf(stdout, "公告地址: %s\n", result.URL)
	}
	if announce.IsCleanupMode(s.mode) {
		return writeOutputs(cleanupOutputs(s.mode, result))
	}
	return writeOutputs(map[string]string{
		"number": strconv.Itoa(result.Number),
		"action": result.Action,
		"url":    result.URL,
	})
}

// cleanupOutputs 把清理结果转换成输出：关闭模式输出 closed_count / closed_numbers，
// 删除模式输出 deleted_count / deleted_numbers。
func cleanupOutputs(mode string, result announce.Result) map[string]string {
	prefix, numbers := "closed", result.ClosedNumbers
	if announce.IsDeleteMode(mode) {
		prefix, numbers = "deleted", result.DeletedNumbers
	}
	items := make([]string, 0, len(numbers))
	for _, number := range numbers {
		items = append(items, strconv.Itoa(number))
	}
	return map[string]string{
		prefix + "_count":   strconv.Itoa(len(numbers)),
		prefix + "_numbers": strings.Join(items, ","),
	}
}

// writeOutputs 把结果写入 GITHUB_OUTPUT 供后续步骤读取；本地运行未设置时跳过。
func writeOutputs(outputs map[string]string) error {
	path := strings.TrimSpace(os.Getenv("GITHUB_OUTPUT"))
	if path == "" {
		return nil
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600) // #nosec G304,G703 -- GITHUB_OUTPUT 由 GitHub Runner 提供。
	if err != nil {
		return fmt.Errorf("打开 GITHUB_OUTPUT 失败: %w", err)
	}
	keys := make([]string, 0, len(outputs))
	for key := range outputs {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		value := outputs[key]
		if strings.ContainsAny(value, "\r\n") {
			_ = file.Close()
			return fmt.Errorf("输出 %s 包含换行，无法通过 GITHUB_OUTPUT 传递", key)
		}
		if _, err := fmt.Fprintf(file, "%s=%s\n", key, value); err != nil {
			_ = file.Close()
			return fmt.Errorf("写入输出 %s 失败: %w", key, err)
		}
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("关闭 GITHUB_OUTPUT 失败: %w", err)
	}
	return nil
}
