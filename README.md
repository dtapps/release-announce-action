# release-announce-action

[![GitHub 访问](https://visitor-badge.laobi.icu/badge?page_id=github/dtapps/release-announce-action)](https://github.com/dtapps/release-announce-action) [![GitHub 最新版本](https://img.shields.io/github/v/release/dtapps/release-announce-action?style=flat)](https://github.com/dtapps/release-announce-action/releases) [![GitHub 距离上次发布](https://img.shields.io/github/release-date/dtapps/release-announce-action)](https://github.com/dtapps/release-announce-action) [![GHCR 拉取次数](https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fghcr-badge.elias.eu.org%2Fapi%2Fdtapps%2Frelease-announce-action%2Frelease-announce-action&query=downloadCount&label=ghcr%20pulls&logo=docker&logoColor=white&color=2496ed)](https://github.com/dtapps/release-announce-action/pkgs/container/release-announce-action) [![GitHub Release 下载数](https://img.shields.io/github/downloads/dtapps/release-announce-action/total?logo=github&color=blue)](https://github.com/dtapps/release-announce-action/releases) [![GitHub 仓库年龄](https://img.shields.io/github/created-at/dtapps/release-announce-action)](https://github.com/dtapps/release-announce-action) [![Go 版本](https://img.shields.io/github/go-mod/go-version/dtapps/release-announce-action?style=flat)](https://go.dev/) [![许可证](https://img.shields.io/github/license/dtapps/release-announce-action?style=flat)](LICENSE)

把发布内容发布到 GitHub Issue 或 Discussions 的 GitHub Action：按标题判断唯一性，同标题公告已存在就更新正文，不存在才创建，重跑不会刷出重复公告。

正文直接复用 [release-changelog-action](https://github.com/dtapps/release-changelog-action) 的 `issue` / `discussions` 模式输出，本 Action 不重复生成内容；免构建，Composite Action 运行时按平台（linux / darwin / windows）自动下载对应 Release 归档里的静态二进制。

## 功能特性

- 两种发布目标：`mode: issue` 发布到仓库 Issue，`mode: discussions` 发布到仓库 Discussions
- 正文复用 release-changelog 的输出，本 Action 只负责发布
- 按标题判断唯一性：同标题公告已存在就更新正文，不存在才创建
- 已关闭（closed）的同标题 Issue 也会更新，不会因为关闭过就再建一条
- 历史遗留的多条同标题公告会全部更新成同一份内容；Discussion 无法删除，因此不关闭任何一条
- 同名 Pull Request 不参与匹配，避免把 PR 误判成公告
- Discussion 分类支持按名称匹配，也支持直接用 `category_id` 跳过分类查询
- 输出 `number` / `action` / `url`，方便后续流水线引用

## 快速开始

### 前置条件

- Workflow 需要声明对应权限：`mode: issue` 用 `issues: write`；`mode: discussions` 用 `discussions: write`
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

## 参数说明

| 参数            | 类型   | 默认值                                                                    | 说明                                                                           |
|-----------------|--------|---------------------------------------------------------------------------|--------------------------------------------------------------------------------|
| `mode`          | string | 无，必填                                                                  | 发布目标：`issue` / `discussions`                                              |
| `token`         | string | `${{ github.token }}`                                                     | GitHub Token；按模式需要 `issues: write` 或 `discussions: write`               |
| `cli_version`   | string | `latest`                                                                  | 要执行的 CLI 版本，填 Release tag（如 `v1.2.3`）；`latest` 表示最新正式版      |
| `version`       | string | 无，必填                                                                  | 本次发布版本号；通常取 release-changelog 的 `version` 输出                     |
| `previous_tag`  | string | 空                                                                        | 上一个对比 tag；通常取 release-changelog 的 `previous_tag` 输出                |
| `body_file`     | string | `release_body.md`                                                         | 公告正文文件；通常取 release-changelog 的 `body_file` 输出                     |
| `title`         | string | `[发版公告] {{VERSION}}`                                                  | 标题模板，决定唯一性；同标题视为同一条公告                                     |
| `labels`        | string | `发版公告`                                                                | `issue` 模式创建时的标签，逗号分隔；标签不存在时由 GitHub 忽略                 |
| `category`      | string | `General`                                                                 | `discussions` 模式的讨论分类名                                                 |
| `category_id`   | string | 空                                                                        | `discussions` 模式的分类 node id；填了直接使用，跳过分类查询                   |
| `skip_versions` | string | 空                                                                        | 逗号分隔的版本跳过正则；版本命中任一则跳过公告（正常退出不报错），如 `nightly` |
| `config_file`   | string | 依次尝试 `.github/release-announce.yml` / `.github/release-announce.yaml` | YAML 配置文件路径，只支持 `.yml` / `.yaml`；文件不存在时忽略                   |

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

```yaml
body_file: release_body.md
title: '[发版公告] {{VERSION}}'
labels:
  - 发版公告
category: General

# 版本跳过规则：逗号分隔的正则；版本命中任一则跳过公告（正常退出，不报错）
skip_versions: nightly

issue:
  labels:
    - 发版公告
    - 更新日志

discussions:
  category: Announcements
  # category_id: DIC_kwDOxxxx
```

优先级：with 参数 > 对应 mode 的细分配置 > 全局配置 > 内置默认值。配置文件不是必需的：文件不存在（不传时的默认路径，或显式指定的路径）时直接忽略，不报错；未知字段会报错。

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

## 权限

Issue 模式：

```yaml
permissions:
  contents: read
  issues: write
```

Discussions 模式：

```yaml
permissions:
  contents: read
  discussions: write
```

部分仓库或组织策略下，`GITHUB_TOKEN` 读不到 Discussions（接口返回 404，看起来像「没开启 Discussions」）。此时可配一个带 `Discussions: Read and write` 权限的 PAT 覆盖 `token`，或用 `category_id` 跳过分类查询。

## 输出变量

| 输出     | 说明                                                                 |
|----------|----------------------------------------------------------------------|
| `number` | 本次创建或更新的 Issue / Discussion 编号                             |
| `action` | `created`、`updated` 或 `skipped`（版本命中 `skip_versions` 时跳过） |
| `url`    | 本次创建或更新的公告地址                                             |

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
