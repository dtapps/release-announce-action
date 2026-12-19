# release-announce-action

[![GitHub Visitors](https://visitor-badge.laobi.icu/badge?page_id=github/dtapps/release-announce-action)](https://github.com/dtapps/release-announce-action) [![GitHub Latest Release](https://img.shields.io/github/v/release/dtapps/release-announce-action?style=flat)](https://github.com/dtapps/release-announce-action/releases) [![GitHub Time Since Last Release](https://img.shields.io/github/release-date/dtapps/release-announce-action)](https://github.com/dtapps/release-announce-action) [![GHCR Pulls](https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fghcr-badge.elias.eu.org%2Fapi%2Fdtapps%2Frelease-announce-action%2Frelease-announce-action&query=downloadCount&label=ghcr%20pulls&logo=docker&logoColor=white&color=2496ed)](https://github.com/dtapps/release-announce-action/pkgs/container/release-announce-action) [![GitHub Release Downloads](https://img.shields.io/github/downloads/dtapps/release-announce-action/total?logo=github&color=blue)](https://github.com/dtapps/release-announce-action/releases) [![GitHub Repository Age](https://img.shields.io/github/created-at/dtapps/release-announce-action)](https://github.com/dtapps/release-announce-action) [![Go Version](https://img.shields.io/github/go-mod/go-version/dtapps/release-announce-action?style=flat)](https://go.dev/) [![License](https://img.shields.io/github/license/dtapps/release-announce-action?style=flat)](LICENSE)

A GitHub Action that publishes release notes to GitHub Issues or Discussions. Uniqueness is determined by title: an announcement with the same title is updated in place, and a new one is created only when none exists, so re-runs never produce duplicates.

The body directly reuses the output of the `issue` / `discussions` modes of [release-changelog-action](https://github.com/dtapps/release-changelog-action); this Action does not regenerate the content. No build required: the composite Action downloads the static binary for the runner platform (linux / darwin / windows) from the matching Release archive.

## Features

- Two publishing targets: `mode: issue` publishes to repository Issues, `mode: discussions` publishes to repository Discussions
- The body reuses the output of release-changelog; this Action only handles publishing
- Uniqueness by title: an existing announcement with the same title is updated; otherwise a new one is created
- Closed Issues with the same title are also updated instead of creating a new one
- Multiple legacy announcements with the same title are all updated to the same content; Discussions cannot be deleted, so none are closed
- Pull Requests with the same name are excluded from matching to avoid mistaking a PR for an announcement
- Discussion categories can be matched by name, or a `category_id` can be used directly to skip the category lookup
- Exposes `number` / `action` / `url` outputs for use in later workflow steps

## Quick Start

### Prerequisites

- The workflow must declare the appropriate permissions: `issues: write` for `mode: issue`, `discussions: write` for `mode: discussions`
- `mode: discussions` requires Discussions to be enabled in the repository under Settings → General
- If using a custom token, make sure it has read/write permissions for Issues or Discussions

### Publish to an Issue

First generate the announcement body with the `issue` mode of `release-changelog-action`, then add this Action to the same workflow:

```yaml
permissions:
  contents: read
  issues: write

steps:
  - name: Checkout
    uses: actions/checkout@v7
    with:
      fetch-depth: 0

  - name: Generate announcement body
    id: changelog
    uses: dtapps/release-changelog-action@main
    with:
      mode: issue
      version: ${{ github.ref_name }}
      out_file: announcement_body.md

  - name: Publish announcement
    id: announce
    uses: dtapps/release-announce-action@main
    with:
      mode: issue
      version: ${{ steps.changelog.outputs.version }}
      previous_tag: ${{ steps.changelog.outputs.previous_tag }}
      body_file: ${{ steps.changelog.outputs.body_file }}
```

### Publish to Discussions

```yaml
permissions:
  contents: read
  discussions: write

steps:
  - name: Generate announcement body
    id: changelog
    uses: dtapps/release-changelog-action@main
    with:
      mode: discussions
      version: ${{ github.ref_name }}
      out_file: announcement_body.md

  - name: Publish announcement
    id: announce
    uses: dtapps/release-announce-action@main
    with:
      mode: discussions
      version: ${{ steps.changelog.outputs.version }}
      previous_tag: ${{ steps.changelog.outputs.previous_tag }}
      body_file: ${{ steps.changelog.outputs.body_file }}
      category: General
```

`body_file` / `version` / `previous_tag` all come from the outputs of release-changelog; there is no need to regenerate them in this Action.

## Inputs

| Input           | Type   | Default                                                                    | Description                                                                                         |
|-----------------|--------|----------------------------------------------------------------------------|-----------------------------------------------------------------------------------------------------|
| `mode`          | string | none, required                                                             | Publishing target: `issue` / `discussions`                                                          |
| `token`         | string | `${{ github.token }}`                                                      | GitHub Token; requires `issues: write` or `discussions: write` depending on the mode                |
| `cli_version`   | string | `latest`                                                                   | CLI version to run, a Release tag such as `v1.2.3`; `latest` means the latest stable release        |
| `version`       | string | none, required                                                             | Version being released; usually the `version` output of release-changelog                           |
| `previous_tag`  | string | empty                                                                      | Previous tag to compare against; usually the `previous_tag` output of release-changelog             |
| `body_file`     | string | `release_body.md`                                                          | Announcement body file; usually the `body_file` output of release-changelog                         |
| `title`         | string | `[发版公告] {{VERSION}}`                                                   | Title template that determines uniqueness; the same title is treated as the same announcement       |
| `labels`        | string | `发版公告`                                                                 | Labels applied when creating an `issue` announcement, comma-separated; ignored by GitHub if missing |
| `category`      | string | `General`                                                                  | Discussion category name for `discussions` mode                                                     |
| `category_id`   | string | empty                                                                      | Category node id for `discussions` mode; when set, used directly to skip the category lookup        |
| `skip_versions` | string | empty                                                                      | Comma-separated regexes for versions to skip; a match skips the announcement (exits successfully)   |
| `config_file`   | string | tries `.github/release-announce.yml`, then `.github/release-announce.yaml` | Path to the YAML config file, `.yml` / `.yaml` only; ignored when the file does not exist           |

### Placeholders

The `title` template supports the following placeholders:

| Placeholder        | Replaced with                              |
|--------------------|--------------------------------------------|
| `{{VERSION}}`      | Version being released                     |
| `{{PREVIOUS_TAG}}` | Previous tag to compare, may be empty      |
| `{{REPOSLUG}}`     | Current repository slug, e.g. `dtapps/app` |

> Placeholders use the Action's own template syntax, not GitHub Actions expressions; do not write `${{ VERSION }}`.

## Configuration File

When `config_file` is not set, `.github/release-announce.yml` and then `.github/release-announce.yaml` at the repository root are tried in order. You can also specify another path with `config_file` (`.yml` / `.yaml` only):

```yaml
body_file: release_body.md
title: '[发版公告] {{VERSION}}'
labels:
  - 发版公告
category: General

# Version skip rules: comma-separated regexes; a match skips the announcement (exits successfully)
skip_versions: nightly

issue:
  labels:
    - 发版公告
    - 更新日志

discussions:
  category: Announcements
  # category_id: DIC_kwDOxxxx
```

Precedence: `with` inputs > mode-specific configuration > global configuration > built-in defaults. The config file is optional: a missing file (default candidates or an explicit path) is ignored without an error; unknown fields cause an error.

## Uniqueness and Idempotency

- The rendered title is the exact uniqueness key.
- Issues: repository Issues are listed in both `open` and `closed` states (Pull Requests excluded); when one or more match, all matches are updated, `action=updated`, and `number` is the smallest issue number.
- Discussions: all repository discussions are listed page by page; when multiple match, all are updated and `number` is the smallest discussion number.
- When there is no match, a new announcement is created with `action=created`.
- Changing the `title` template changes the uniqueness key: new versions will be created under the new title, and historical announcements are not migrated automatically.

## Version Filtering

`skip_versions` accepts comma-separated regular expressions; if the version matches any of them, the announcement is skipped (the Action exits successfully). A typical use case is filtering nightly builds:

```yaml
- name: Publish announcement
  uses: dtapps/release-announce-action@main
  with:
    mode: issue
    version: ${{ steps.changelog.outputs.version }}
    body_file: ${{ steps.changelog.outputs.body_file }}
    skip_versions: nightly
```

Matching is substring-based (not anchored), so `nightly` matches timestamped nightly versions like `v20261205000000-nightly.v1.2.0`. You can also use anchors for precise control, e.g. `^v\d+-rc\.` to skip only rc versions, or `nightly|.*-beta\..*` to combine conditions. When skipped, the `action` output is `skipped`, and `number` and `url` are empty.

## Permissions

Issue mode:

```yaml
permissions:
  contents: read
  issues: write
```

Discussions mode:

```yaml
permissions:
  contents: read
  discussions: write
```

Under some repository or organization policies, `GITHUB_TOKEN` cannot read Discussions (the API returns 404, which looks like Discussions are not enabled). In that case, configure a PAT with `Discussions: Read and write` permission to override `token`, or use `category_id` to skip the category lookup.

## Outputs

| Output   | Description                                                                   |
|----------|-------------------------------------------------------------------------------|
| `number` | Number of the Issue / Discussion created or updated in this run               |
| `action` | `created`, `updated`, or `skipped` (when the version matches `skip_versions`) |
| `url`    | URL of the announcement created or updated in this run                        |

## Using as a Go Library

If you need to call the publishing logic directly from your own Go project, import `github.com/dtapps/release-announce-action/pkg/announce`:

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

For `discussions` mode, additionally pass `GraphQL: announce.NewGraphQLClient(endpoint, token)` and `Category` or `CategoryID`.

## Troubleshooting

### 403 Forbidden

Check that the workflow or job `permissions` include the corresponding write permission; when using a custom token, confirm it belongs to the target repository and has Issue / Discussions permissions.

### Discussions returns 404

Discussions are not enabled in the repository, or the token lacks Discussions permissions. First enable Discussions under Settings → General, then verify token permissions; if it still fails, set `category_id` to skip the category lookup.

### No new announcement was created, only an old one was updated

This is expected behavior: the same title is treated as the same announcement. To distinguish versions, make sure the `title` template includes `{{VERSION}}`.

### Labels did not take effect

GitHub ignores labels that do not exist. Create the label with the same name in the repository first, or change `labels` to an existing one.

### Body is empty or cannot be read

Confirm that `body_file` points to a file already generated by release-changelog and that the path is correct relative to `GITHUB_WORKSPACE`.

## Development

```bash
make deps   # install dependencies
make check  # vet / lint / test / vulnerability scan
make format # format code
```

## Star History

[![Star History](https://api.star-history.com/chart?repos=dtapps/release-announce-action&type=date&legend=top-left)](https://www.star-history.com/?repos=dtapps%2Fskills&type=date&legend=top-left)

## Download Statistics

[![Download Statistics](https://release-monitor.com/chart/dtapps/release-announce-action.svg?stable=5)](https://release-monitor.com/#/dtapps/release-announce-action)
