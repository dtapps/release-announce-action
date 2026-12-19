# release-announce-action

[![GitHub 访问](https://visitor-badge.laobi.icu/badge?page_id=github/dtapps/release-announce-action)](https://github.com/dtapps/release-announce-action) [![GitHub 最新版本](https://img.shields.io/github/v/release/dtapps/release-announce-action?style=flat)](https://github.com/dtapps/release-announce-action/releases) [![GitHub 距离上次发布](https://img.shields.io/github/release-date/dtapps/release-announce-action)](https://github.com/dtapps/release-announce-action) [![GHCR 拉取次数](https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fghcr-badge.elias.eu.org%2Fapi%2Fdtapps%2Frelease-announce-action%2Frelease-announce-action&query=downloadCount&label=ghcr%20pulls&logo=docker&logoColor=white&color=2496ed)](https://github.com/dtapps/release-announce-action/pkgs/container/release-announce-action) [![GitHub Release 下载数](https://img.shields.io/github/downloads/dtapps/release-announce-action/total?logo=github&color=blue)](https://github.com/dtapps/release-announce-action/releases) [![GitHub 仓库年龄](https://img.shields.io/github/created-at/dtapps/release-announce-action)](https://github.com/dtapps/release-announce-action) [![Go 版本](https://img.shields.io/github/go-mod/go-version/dtapps/release-announce-action?style=flat)](https://go.dev/) [![许可证](https://img.shields.io/github/license/dtapps/release-announce-action?style=flat)](LICENSE)

把发布内容发布到 GitHub Issue 或 Discussions 的 GitHub Action：按标题判断唯一性，同标题公告已存在就更新正文，不存在才创建，重跑不会刷出重复公告；也可以按保留天数关闭或删除过期的发版公告。

正文直接复用 [release-changelog-action](https://github.com/dtapps/release-changelog-action) 的 `issue` / `discussions` 模式输出，本 Action 不重复生成内容；免构建，Composite Action 运行时按平台（linux / darwin / windows）自动下载对应 Release 归档里的静态二进制。

## 功能特性

- 两种发布目标：`mode: issue` 发布到仓库 Issue，`mode: discussions` 发布到仓库 Discussions
- 正文复用 release-changelog 的输出，本 Action 只负责发布
- 按标题判断唯一性：同标题公告已存在就更新正文，不存在才创建
- 已关闭（closed）的同标题 Issue 也会更新，不会因为关闭过就再建一条
- 历史遗留的多条同标题公告会全部更新成同一份内容，发布模式不会关闭或删除任何一条
- 同名 Pull Request 不参与匹配，避免把 PR 误判成公告
- Discussion 分类支持按名称匹配，也支持直接用 `category_id` 跳过分类查询
- `close_issue` / `close_discussions` 模式：关闭创建时间超过保留天数的发版公告；`delete_issue` / `delete_discussions` 模式：直接删除，适合放进定时流水线定期清理
- 清理只认 `title` 模板匹配的公告，其它 Issue / Discussion 不会被关闭或删除；单条失败不影响其余公告
- 输出 `number` / `action` / `url`（发布模式）、`closed_count` / `closed_numbers`（关闭模式）与 `deleted_count` / `deleted_numbers`（删除模式），方便后续流水线引用

## 快速开始

### 前置条件

- Workflow 需要声明对应权限：`mode: issue` 用 `issues: write`；`mode: discussions` 用 `discussions: write`；清理模式与发布目标相同
- `mode: discussions` 需要在仓库 Settings → General 里开启 Discussions
- 若使用自定义令牌，需要补齐 Issue 或 Discussions 的读写权限

### 发布到 Issue

先由 `release-changelog-action` 的 `issue` 模式生成公告正文，再把本 Action 放进同一条流水线：

```yaml
permissions:
  contents: read
  issues: write

steps:
  - name: 检出代码
    uses: actions/checkout@v7
    with:
      fetch-depth: 0

  - name: 生成发版公告正文
    id: changelog
    uses: dtapps/release-changelog-action@main
    with:
      mode: issue
      version: ${{ github.ref_name }}
      out_file: announcement_body.md

  - name: 发布发版公告
    id: announce
    uses: dtapps/release-announce-action@main
    with:
      mode: issue
      version: ${{ steps.changelog.outputs.version }}
      previous_tag: ${{ steps.changelog.outputs.previous_tag }}
      body_file: ${{ steps.changelog.outputs.body_file }}
```

### 发布到 Discussions

```yaml
permissions:
  contents: read
  discussions: write

steps:
  - name: 生成发版公告正文
    id: changelog
    uses: dtapps/release-changelog-action@main
    with:
      mode: discussions
      version: ${{ github.ref_name }}
      out_file: announcement_body.md

  - name: 发布发版公告
    id: announce
    uses: dtapps/release-announce-action@main
    with:
      mode: discussions
      version: ${{ steps.changelog.outputs.version }}
      previous_tag: ${{ steps.changelog.outputs.previous_tag }}
      body_file: ${{ steps.changelog.outputs.body_file }}
      category: General
```

`body_file` / `version` / `previous_tag` 都来自 release-changelog 的输出，不需要在本 Action 里重新生成。

### 清理过期公告

发版公告会随版本不断累积。用 `close_issue`（或 `close_discussions`）模式定期关闭创建时间超过 `days` 天的公告，这一步不需要版本号和正文，可以单独放进定时流水线：

```yaml
on:
  schedule:
    - cron: '0 1 * * *'
  workflow_dispatch: {}

permissions:
  contents: read
  discussions: write

jobs:
  cleanup:
    runs-on: ubuntu-latest
    steps:
      - name: 关闭过期发版公告
        uses: dtapps/release-announce-action@main
        with:
          mode: close_discussions
          days: 30
```

清理 Issue 公告时把 `mode` 换成 `close_issue`，权限换成 `issues: write`。

要直接删除而不是关闭，把 `mode` 换成 `delete_discussions`（或 `delete_issue`），权限不变。删除不可恢复，第一次使用时建议先用较大的 `days` 确认范围。

## 参数说明

| 参数            | 类型   | 默认值                                                                    | 说明                                                                                                                                             |
|-----------------|--------|---------------------------------------------------------------------------|--------------------------------------------------------------------------------------------------------------------------------------------------|
| `mode`          | string | 无，必填                                                                  | 运行模式：`issue` / `discussions` 发布公告；`close_issue` / `close_discussions` 关闭过期公告；`delete_issue` / `delete_discussions` 删除过期公告 |
| `token`         | string | `${{ github.token }}`                                                     | GitHub Token；Issue 类模式需要 `issues: write`，Discussions 类模式需要 `discussions: write`                                                      |
| `cli_version`   | string | `latest`                                                                  | 要执行的 CLI 版本，填 Release tag（如 `v1.2.3`）；`latest` 表示最新正式版                                                                        |
| `version`       | string | 无，发布模式必填                                                          | 本次发布版本号；通常取 release-changelog 的 `version` 输出                                                                                       |
| `previous_tag`  | string | 空                                                                        | 上一个对比 tag；通常取 release-changelog 的 `previous_tag` 输出                                                                                  |
| `body_file`     | string | `release_body.md`                                                         | 公告正文文件；通常取 release-changelog 的 `body_file` 输出                                                                                       |
| `title`         | string | `[发版公告] {{VERSION}}`                                                  | 标题模板，决定唯一性；清理模式按它识别公告；同标题视为同一条公告                                                                                 |
| `labels`        | string | `发版公告`                                                                | `issue` 模式创建时的标签，逗号分隔；标签不存在时由 GitHub 忽略                                                                                   |
| `category`      | string | `General`                                                                 | `discussions` 模式的讨论分类名                                                                                                                   |
| `category_id`   | string | 空                                                                        | `discussions` 模式的分类 node id；填了直接使用，跳过分类查询                                                                                     |
| `skip_versions` | string | 空                                                                        | 逗号分隔的版本跳过正则；版本命中任一则跳过公告（正常退出不报错），如 `nightly`                                                                   |
| `days`          | int    | `30`                                                                      | 清理模式的保留天数：创建时间超过它的 open 公告会被关闭或删除，`0` 表示全部处理                                                                   |
| `config_file`   | string | 依次尝试 `.github/release-announce.yml` / `.github/release-announce.yaml` | YAML 配置文件路径，只支持 `.yml` / `.yaml`；文件不存在时忽略                                                                                     |

### 占位符

`title` 模板支持以下占位符：

| 占位符             | 替换值                        |
|--------------------|-------------------------------|
| `{{VERSION}}`      | 本次发布版本号                |
| `{{PREVIOUS_TAG}}` | 上一个对比 tag，可为空        |
| `{{REPOSLUG}}`     | 当前仓库标识，如 `dtapps/app` |

> 占位符是插件自己的模板语法，不是 GitHub Actions 表达式；不要写成 `${{ VERSION }}`。

## 配置文件

不传 `config_file` 时依次尝试仓库根目录的 `.github/release-announce.yml`、`.github/release-announce.yaml`；也可用 `config_file` 指定其他路径（只支持 `.yml` / `.yaml`）：

配置文件分两层：顶层键是全局配置，`issue` / `discussions` / `close_issue` / `close_discussions` / `delete_issue` / `delete_discussions` 段是各模式的细化配置：

```yaml
body_file: release_body.md # 全局配置，对所有模式生效
title: '[发版公告] {{VERSION}}'
labels:
  - 发版公告
category: General

# 版本跳过规则：逗号分隔的正则；版本命中任一则跳过公告（正常退出，不报错）
skip_versions: nightly

# 清理模式的保留天数：创建时间超过它的 open 公告会被关闭或删除
days: 30

issue: # 发布公告到 Issue 的细化配置，优先于全局
  labels:
    - 发版公告
    - 更新日志

discussions: # 发布公告到 Discussions 的细化配置，优先于全局
  category: Announcements
  # category_id: DIC_kwDOxxxx

close_issue: # 关闭过期公告 Issue 的细化配置，优先于全局
  days: 30

close_discussions: # 关闭过期公告讨论的细化配置，优先于全局
  days: 30

delete_issue: # 删除过期公告 Issue 的细化配置，优先于全局；删除不可恢复
  days: 30

delete_discussions: # 删除过期公告讨论的细化配置，优先于全局；删除不可恢复
  days: 30
```

优先级：with 参数 > 配置文件当前模式段 > 配置文件全局 > 内置默认值。

- `mode` 只能通过 with 参数传入，写进配置文件会报错。
- 模式段里只能写该模式会用到的键：`issue` 段支持 `body_file`、`title`、`labels`、`skip_versions`，`discussions` 段支持 `body_file`、`title`、`category`、`category_id`、`skip_versions`，四个清理段（`close_issue` / `close_discussions` / `delete_issue` / `delete_discussions`）支持 `title`、`days`。写了不生效的键会报错，避免被静默忽略。
- 配置文件不是必需的：文件不存在（不传时的默认路径，或显式指定的路径）时直接忽略，不报错。
- 文件存在但解析失败（含未知字段、模式段缩进错误）会报错，避免写错的配置被静默忽略。
- 执行日志的 `config_file` 会显示实际读取的文件，未读取到时为 `(未使用)`（没有找到默认配置）或 `<路径>(未找到)`（显式指定的文件不存在）。

## 唯一性与幂等

- 以渲染后的标题为唯一键，精确匹配。
- Issue：在 open 与 closed 两种状态下列出仓库 Issue（排除 Pull Request）；命中一条或多条时更新全部命中项，`action=updated`，`number` 取编号最小的一条。
- Discussions：分页列出仓库全部讨论；命中多条时同样全部更新，`number` 取编号最小的一条。
- 没有命中时创建，`action=created`。
- 修改 `title` 模板会改变唯一键：新版本会按新标题新建公告，历史公告不会被自动迁移。

## 版本过滤

`skip_versions` 支持逗号分隔的正则表达式，版本号命中任一则跳过公告（正常退出，不报错），典型场景是过滤 nightly：

```yaml
- name: 发布发版公告
  uses: dtapps/release-announce-action@main
  with:
    mode: issue
    version: ${{ steps.changelog.outputs.version }}
    body_file: ${{ steps.changelog.outputs.body_file }}
    skip_versions: nightly
```

匹配方式是子串匹配（不锚定首尾），所以 `nightly` 能命中 `v20261205000000-nightly.v1.2.0` 这类时间戳 nightly 版本。也可以用锚定写法精确控制，如 `^v\d+-rc\.` 只跳过 rc 版本，或 `nightly|.*-beta\..*` 组合多个条件。跳过时 `action` 输出为 `skipped`，`number` 与 `url` 为空。

## 清理过期公告

`mode: close_issue` / `close_discussions` 关闭创建时间超过 `days` 天的发版公告；`mode: delete_issue` / `delete_discussions` 把它们直接删除。两者识别与过期规则完全相同，适合放进定时流水线：

```yaml
- name: 清理过期发版公告
  uses: dtapps/release-announce-action@main
  with:
    mode: close_discussions # 换成 delete_discussions 即为删除
    days: 30
```

这一步只需要 `mode` 和 `days`，不需要 `version` 和 `body_file`；`title` 要和发布公告时用的一致。

- **识别规则**：只处理 open 状态、且标题与 `title` 模板匹配的 Issue / Discussion。模板含占位符时，取第一个占位符之前的固定文本作为前缀，标题以它开头的都算发版公告（`[发版公告] {{VERSION}}` 的前缀是 `[发版公告]`）；模板不含占位符时要求标题完全一致。其它 Issue / Discussion 不会被关闭或删除。
- **过期规则**：按创建时间计算，早于「当前时间减 `days` 天」即被关闭或删除；`days: 0` 表示处理全部 open 公告。
- **`title` 模板要求**：必须以固定文本开头。`{{VERSION}} 公告` 这类以占位符开头的模板无法可靠识别公告，会直接报错。
- **关闭不是删除**：关闭模式下过期公告只是被关闭，仍可搜索和重新打开；`issue` / `discussions` 模式按标题匹配时仍会命中已关闭的公告并更新正文，不会重复新建。
- **删除不可恢复**：删除模式下公告（Discussion 连同全部回复）被永久删除，无法找回。第一次使用时建议先用较大的 `days`，或先用关闭模式确认范围。
- **失败处理**：单条关闭 / 删除失败不影响其余公告，结束后汇总失败并以非零退出码结束；创建时间无法识别的公告会跳过并在日志里告警。

修改过 `title` 模板时注意：清理只认当前模板的前缀，旧模板生成的历史公告如果前缀不同，不会被清理。

> GitHub 只在 GraphQL API 提供删除接口（Issue 用 `deleteIssue`，Discussion 用 `deleteDiscussion`），REST API 没有删除端点，因此删除模式内部走 GraphQL。

## 权限

Issue 模式（含 `close_issue` / `delete_issue`）：

```yaml
permissions:
  contents: read
  issues: write
```

Discussions 模式（含 `close_discussions` / `delete_discussions`）：

```yaml
permissions:
  contents: read
  discussions: write
```

部分仓库或组织策略下，`GITHUB_TOKEN` 读不到 Discussions（接口返回 404，看起来像「没开启 Discussions」）。此时可配一个带 `Discussions: Read and write` 权限的 PAT 覆盖 `token`，或用 `category_id` 跳过分类查询。

令牌权限不足时，关闭 / 删除会逐条失败并在结束时汇总报错，日志里能看到每条的原因。

## 输出变量

| 输出              | 说明                                                                                               |
|-------------------|----------------------------------------------------------------------------------------------------|
| `number`          | `issue` / `discussions` 模式：本次创建或更新的 Issue / Discussion 编号                             |
| `action`          | `issue` / `discussions` 模式：`created`、`updated` 或 `skipped`（版本命中 `skip_versions` 时跳过） |
| `url`             | `issue` / `discussions` 模式：本次创建或更新的公告地址                                             |
| `closed_count`    | `close_issue` / `close_discussions` 模式：本次关闭的过期公告数量                                   |
| `closed_numbers`  | `close_issue` / `close_discussions` 模式：关闭的公告编号，逗号分隔、升序                           |
| `deleted_count`   | `delete_issue` / `delete_discussions` 模式：本次删除的过期公告数量                                 |
| `deleted_numbers` | `delete_issue` / `delete_discussions` 模式：删除的公告编号，逗号分隔、升序                         |

发布模式只写 `number` / `action` / `url`，关闭模式只写 `closed_count` / `closed_numbers`，删除模式只写 `deleted_count` / `deleted_numbers`，未写入的输出为空。

## 作为 Go 库使用

如果需要在自有 Go 项目中直接调用发布逻辑，可引用 `github.com/dtapps/release-announce-action/pkg/announce`：

```go
result, err := announce.Run(ctx, announce.Options{
	Mode:          announce.ModeIssue,
	Client:        githubClient,
	Owner:         "dtapps",
	Repo:          "app",
	Version:       "v1.2.3",
	PreviousTag:   "v1.2.2",
	BodyFile:      "release_body.md",
	TitleTemplate: "[发版公告] {{VERSION}}",
	Labels:        []string{"发版公告"},
}, os.Stdout)
```

`discussions` 模式需要额外传入 `GraphQL: announce.NewGraphQLClient(endpoint, token)`、`Category` 或 `CategoryID`。

清理过期公告时传 `Mode: announce.ModeCloseIssue`（或 `announce.ModeCloseDiscussions`）与 `Days`，不需要 `Version` 和 `BodyFile`；已关闭的公告编号通过 `result.ClosedNumbers` 读取。

删除过期公告时把 `Mode` 换成 `announce.ModeDeleteIssue` / `announce.ModeDeleteDiscussions`，已删除的公告编号通过 `result.DeletedNumbers` 读取。删除只能走 GraphQL，所以 `delete_issue` 模式需要同时传入 `Client`（列出 Issue）和 `GraphQL`（执行删除）。

## 排障

### 403 Forbidden

检查 Workflow 或 Job 的 `permissions` 是否包含对应写权限；使用自定义令牌时确认令牌属于目标仓库且有 Issue / Discussions 权限。

### Discussions 返回 404

仓库没开启 Discussions，或令牌没有 Discussions 权限。先到 Settings → General 开启 Discussions，再确认令牌权限；仍失败时配置 `category_id` 跳过分类查询。

### 没有创建新公告，只更新了旧的

这是预期行为：标题相同即视为同一条公告。需要按版本区分时，确认 `title` 模板里包含 `{{VERSION}}`。

### Labels 没有生效

GitHub 会忽略不存在的标签。先在仓库里创建同名标签，或把 `labels` 改成已存在的标签。

### 正文为空或读取失败

确认 `body_file` 指向 release-changelog 已生成的文件，且路径相对 `GITHUB_WORKSPACE` 正确。

### 清理过期公告没有关闭 / 删除任何 Issue / Discussion

检查：

1. `mode` 是否为 `close_issue` / `close_discussions` / `delete_issue` / `delete_discussions`，`days` 是否小于公告已存在的天数。
2. `title` 是否与发布公告时一致：清理只认当前 `title` 模板的固定前缀，前缀不同的历史公告不会被识别。
3. 日志里的「发现 N 个过期公告」，以及创建时间无法识别的告警。

### 报错：title 模板必须以固定文本开头

清理模式靠 `title` 模板第一个占位符之前的固定文本识别公告。模板以占位符开头时无法识别，改成带固定前缀的写法即可，如 `[发版公告] {{VERSION}}`。

### 删除 / 关闭失败

日志里每条失败的公告都带原因。多半是令牌权限不足：确认 Workflow 或 Job 的 `permissions` 包含 `issues: write` 或 `discussions: write`，自定义令牌具备对应目标的写权限。

## 开发

```bash
make deps   # 安装依赖
make check  # vet / lint / test / 漏洞检查
make format # 格式化
```

## Star 走势

[![Star 走势](https://api.star-history.com/chart?repos=dtapps/release-announce-action&type=date&legend=top-left)](https://www.star-history.com/?repos=dtapps%2Fskills&type=date&legend=top-left)

## 下载量统计图

[![下载量统计图](https://release-monitor.com/chart/dtapps/release-announce-action.svg?stable=5)](https://release-monitor.com/#/dtapps/release-announce-action)
