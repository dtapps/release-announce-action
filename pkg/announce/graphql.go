package announce

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// GraphQLClient 是访问 GitHub GraphQL API 的最小客户端。
//
// Discussions 没有仓库级 REST 端点（REST 里只有组织 / 团队 discussions），
// 查询分类、查找讨论、创建讨论、更新讨论都必须走 GraphQL，因此单独实现。
type GraphQLClient struct {
	endpoint string
	token    string
	http     *http.Client
}

// NewGraphQLClient 创建带超时和 Bearer 认证的 GraphQL 客户端。
func NewGraphQLClient(endpoint, token string) *GraphQLClient {
	return &GraphQLClient{
		endpoint: endpoint,
		token:    token,
		http:     &http.Client{Timeout: 60 * time.Second},
	}
}

// graphQLResponse 是 GraphQL 响应体：成功时读 data，失败时读 errors。
type graphQLResponse struct {
	Data   json.RawMessage `json:"data"`
	Errors []graphQLError  `json:"errors"`
}

type graphQLError struct {
	Message string `json:"message"`
}

// Do 执行一次 GraphQL 请求，把 data 解码到 out（out 为 nil 时忽略响应体）。
func (c *GraphQLClient) Do(ctx context.Context, query string, variables map[string]any, out any) error {
	payload, err := json.Marshal(map[string]any{
		"query":     query,
		"variables": variables,
	})
	if err != nil {
		return fmt.Errorf("编码 GraphQL 请求失败: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint, bytes.NewReader(payload))
	if err != nil {
		return fmt.Errorf("创建 GraphQL 请求失败: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")

	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("调用 GraphQL 接口失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return fmt.Errorf("读取 GraphQL 响应失败: %w", err)
	}

	var decoded graphQLResponse
	if err := json.Unmarshal(body, &decoded); err != nil {
		return fmt.Errorf("GraphQL 响应不是合法 JSON（HTTP %d）: %w", resp.StatusCode, err)
	}
	if len(decoded.Errors) > 0 {
		return fmt.Errorf("GraphQL 返回错误: %s", joinGraphQLErrors(decoded.Errors))
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GraphQL 请求失败: HTTP %d", resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	if len(decoded.Data) == 0 {
		return fmt.Errorf("GraphQL 响应缺少 data 字段")
	}
	if err := json.Unmarshal(decoded.Data, out); err != nil {
		return fmt.Errorf("解析 GraphQL 响应失败: %w", err)
	}
	return nil
}

// joinGraphQLErrors 把多条 GraphQL 错误拼成一行，便于日志阅读。
func joinGraphQLErrors(errs []graphQLError) string {
	messages := make([]string, 0, len(errs))
	for _, item := range errs {
		messages = append(messages, strings.TrimSpace(item.Message))
	}
	return strings.Join(messages, "; ")
}
