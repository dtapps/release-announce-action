# release-announce-action

[![GitHub Visitors](https://visitor-badge.laobi.icu/badge?page_id=github/dtapps/release-announce-action)](https://github.com/dtapps/release-announce-action) [![GitHub Latest Release](https://img.shields.io/github/v/release/dtapps/release-announce-action?style=flat)](https://github.com/dtapps/release-announce-action/releases) [![GitHub Time Since Last Release](https://img.shields.io/github/release-date/dtapps/release-announce-action)](https://github.com/dtapps/release-announce-action) [![GHCR Pulls](https://img.shields.io/badge/dynamic/json?url=https%3A%2F%2Fghcr-badge.elias.eu.org%2Fapi%2Fdtapps%2Frelease-announce-action%2Frelease-announce-action&query=downloadCount&label=ghcr%20pulls&logo=docker&logoColor=white&color=2496ed)](https://github.com/dtapps/release-announce-action/pkgs/container/release-announce-action) [![GitHub Release Downloads](https://img.shields.io/github/downloads/dtapps/release-announce-action/total?logo=github&color=blue)](https://github.com/dtapps/release-announce-action/releases) [![GitHub Repository Age](https://img.shields.io/github/created-at/dtapps/release-announce-action)](https://github.com/dtapps/release-announce-action) [![Go Version](https://img.shields.io/github/go-mod/go-version/dtapps/release-announce-action?style=flat)](https://go.dev/) [![License](https://img.shields.io/github/license/dtapps/release-announce-action?style=flat)](LICENSE)

A GitHub Action that publishes release notes to GitHub Issues or Discussions. Uniqueness is determined by title: an announcement with the same title is updated in place, and a new one is created only when none exists, so re-runs never produce duplicates. It can also close or delete expired announcements by retention days.

The body directly reuses the output of the `issue` / `discussions` modes of [release-changelog-action](https://github.com/dtapps/release-changelog-action); this Action does not regenerate the content. No build required: the composite Action downloads the static binary for the runner platform (linux / darwin / windows) from the matching Release archive.

## Features

- Two publishing targets: `mode: issue` publishes to repository Issues, `mode: discussions` publishes to repository Discussions
- The body reuses the output of release-changelog; this Action only handles publishing
- Uniqueness by title: an existing announcement with the same title is updated; otherwise a new one is created
- Closed Issues with the same title are also updated instead of creating a new one
- Multiple legacy announcements with the same title are all updated to the same content; publishing modes never close or delete any of them
- Pull Requests with the same name are excluded from matching to avoid mistaking a PR for an announcement
- Discussion categories can be matched by name, or a `category_id` can be used directly to skip the category lookup
- `close_issue` / `close_discussions` modes: close announcements created more than the retention days ago; `delete_issue` / `delete_discussions` modes: delete them outright, ideal for scheduled cleanup workflows
- Cleanup only touches announcements matching the `title` template, so other Issues / Discussions are never closed or deleted; one failed close or delete does not stop the rest
- Exposes `number` / `action` / `url` (publishing modes), `closed_count` / `closed_numbers` (close modes) and `deleted_count` / `deleted_numbers` (delete modes) outputs for use in later workflow steps

## Quick Start

### Prerequisites

- The workflow must declare the appropriate permissions: `issues: write` for `mode: issue`, `discussions: write` for `mode: discussions`; cleanup modes use the same permission as their publishing target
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

### Clean Up Expired Announcements

Announcements pile up release after release. Use `close_discussions` (or `close_issue`) mode to periodically close announcements created more than `days` days ago; this step needs neither a version nor a body, so it can live in its own scheduled workflow:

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
      - name: Close expired announcements
        uses: dtapps/release-announce-action@main
        with:
          mode: close_discussions
          days: 30
```

To clean up Issue announcements, switch `mode` to `close_issue` and the permission to `issues: write`.

To delete instead of close, switch `mode` to `delete_discussions` (or `delete_issue`); the permission stays the same. Deletion cannot be undone, so start with a large `days` value to confirm the scope.

## Inputs

| Input           | Type   | Default                                                                    | Description                                                                                                                                                                   |
|-----------------|--------|----------------------------------------------------------------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `mode`          | string | none, required                                                             | Run mode: `issue` / `discussions` publish the announcement; `close_issue` / `close_discussions` close expired ones; `delete_issue` / `delete_discussions` delete expired ones |
| `token`         | string | `${{ github.token }}`                                                      | GitHub Token; Issue modes require `issues: write`, Discussions modes require `discussions: write`                                                                             |
| `cli_version`   | string | `latest`                                                                   | CLI version to run, a Release tag such as `v1.2.3`; `latest` means the latest stable release                                                                                  |
| `version`       | string | none, required in publishing modes                                         | Version being released; usually the `version` output of release-changelog                                                                                                     |
| `previous_tag`  | string | empty                                                                      | Previous tag to compare against; usually the `previous_tag` output of release-changelog                                                                                       |
| `body_file`     | string | `release_body.md`                                                          | Announcement body file; usually the `body_file` output of release-changelog                                                                                                   |
| `title`         | string | `[发版公告] {{VERSION}}`                                                   | Title template that determines uniqueness; cleanup modes use it to recognize announcements                                                                                    |
| `labels`        | string | `发版公告`                                                                 | Labels applied when creating an `issue` announcement, comma-separated; ignored by GitHub if missing                                                                           |
| `category`      | string | `General`                                                                  | Discussion category name for `discussions` mode                                                                                                                               |
| `category_id`   | string | empty                                                                      | Category node id for `discussions` mode; when set, used directly to skip the category lookup                                                                                  |
| `skip_versions` | string | empty                                                                      | Comma-separated regexes for versions to skip; a match skips the announcement (exits successfully)                                                                             |
| `days`          | int    | `30`                                                                       | Retention days in cleanup modes: open announcements created earlier are closed or deleted; `0` processes all                                                                  |
| `config_file`   | string | tries `.github/release-announce.yml`, then `.github/release-announce.yaml` | Path to the YAML config file, `.yml` / `.yaml` only; ignored when the file does not exist                                                                                     |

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
body_file: release_body.md # global config, applies to every mode
title: '[发版公告] {{VERSION}}'
labels:
  - 发版公告
category: General

# Version skip rules: comma-separated regexes; a match skips the announcement (exits successfully)
skip_versions: nightly

# Retention days for cleanup modes: open announcements created earlier are closed or deleted
days: 30

issue: # mode-specific config for publishing to Issues, overrides global
  labels:
    - 发版公告
    - 更新日志

discussions: # mode-specific config for publishing to Discussions, overrides global
  category: Announcements
  # category_id: DIC_kwDOxxxx

close_issue: # mode-specific config for closing expired Issue announcements, overrides global
  days: 30

close_discussions: # mode-specific config for closing expired discussion announcements, overrides global
  days: 30

delete_issue: # mode-specific config for deleting expired Issue announcements, overrides global; cannot be undone
  days: 30

delete_discussions: # mode-specific config for deleting expired discussion announcements, overrides global; cannot be undone
  days: 30
```

The file has two layers: top-level keys are global, and the `issue` / `discussions` / `close_issue` / `close_discussions` / `delete_issue` / `delete_discussions` sections are mode-specific.

Precedence: `with` inputs > config file section of the current mode > config file global > built-in defaults.

- `mode` can only be set through `with` inputs; putting it in the config file is an error.
- A mode section only accepts the keys that mode uses: the `issue` section supports `body_file`, `title`, `labels` and `skip_versions`; the `discussions` section supports `body_file`, `title`, `category`, `category_id` and `skip_versions`; the four cleanup sections (`close_issue` / `close_discussions` / `delete_issue` / `delete_discussions`) support `title` and `days`. Keys that would have no effect are reported as errors instead of being silently ignored.
- The config file is optional: a missing file (default candidates or an explicit path) is ignored without an error.
- A file that exists but fails to parse (including unknown fields or wrongly indented mode sections) is an error, so typos are not silently dropped.
- The `config_file` line in the log shows the file actually read, `(未使用)` when no default config was found, or `<path>(未找到)` when an explicitly specified file does not exist.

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

## Clean Up Expired Announcements

`mode: close_issue` / `close_discussions` closes announcements created more than `days` days ago; `mode: delete_issue` / `delete_discussions` deletes them outright. Both share the same recognition and expiry rules and fit a scheduled workflow:

```yaml
- name: Clean up expired announcements
  uses: dtapps/release-announce-action@main
  with:
    mode: close_discussions # switch to delete_discussions to delete instead
    days: 30
```

This step only needs `mode` and `days`, not `version` or `body_file`; `title` must match the one used when publishing.

- **Recognition rule**: only open Issues / Discussions whose title matches the `title` template are processed. When the template contains a placeholder, the fixed text before the first placeholder is used as a prefix and every title starting with it counts as an announcement (the prefix of `[发版公告] {{VERSION}}` is `[发版公告]`); when the template has no placeholder, the title must match exactly. Other Issues / Discussions are never closed or deleted.
- **Expiry rule**: based on the creation time; anything created before "now minus `days` days" is closed or deleted. `days: 0` processes every open announcement.
- **`title` template requirement**: it must start with fixed text. A template that starts with a placeholder, such as `{{VERSION}} announcement`, cannot recognize announcements reliably and is rejected with an error.
- **Closed, not deleted**: in close modes, expired announcements are only closed and can still be searched and reopened. In `issue` / `discussions` mode, title matching still finds closed announcements and updates their body instead of creating a duplicate.
- **Deletion cannot be undone**: in delete modes, the announcement (a Discussion together with all of its replies) is permanently deleted. Start with a large `days` value, or use a close mode first to confirm the scope.
- **Failure handling**: one failed close or delete does not stop the rest; failures are summarized at the end and the step exits non-zero. Announcements whose creation time cannot be parsed are skipped with a warning in the log.

If you change the `title` template, note that cleanup only recognizes the prefix of the current template; historical announcements published with a different prefix are not cleaned up.

> GitHub only exposes deletion through the GraphQL API (`deleteIssue` for Issues, `deleteDiscussion` for Discussions); there is no REST endpoint for it, so the delete modes use GraphQL internally.

## Permissions

Issue modes (including `close_issue` / `delete_issue`):

```yaml
permissions:
  contents: read
  issues: write
```

Discussions modes (including `close_discussions` / `delete_discussions`):

```yaml
permissions:
  contents: read
  discussions: write
```

Under some repository or organization policies, `GITHUB_TOKEN` cannot read Discussions (the API returns 404, which looks like Discussions are not enabled). In that case, configure a PAT with `Discussions: Read and write` permission to override `token`, or use `category_id` to skip the category lookup.

When the token lacks permission, each close / delete fails individually and the failures are summarized at the end; the reason for each one is in the log.

## Outputs

| Output            | Description                                                                                                  |
|-------------------|--------------------------------------------------------------------------------------------------------------|
| `number`          | `issue` / `discussions` modes: number of the Issue / Discussion created or updated in this run               |
| `action`          | `issue` / `discussions` modes: `created`, `updated`, or `skipped` (when the version matches `skip_versions`) |
| `url`             | `issue` / `discussions` modes: URL of the announcement created or updated in this run                        |
| `closed_count`    | `close_issue` / `close_discussions` modes: number of expired announcements closed in this run                |
| `closed_numbers`  | `close_issue` / `close_discussions` modes: closed announcement numbers, comma-separated, ascending           |
| `deleted_count`   | `delete_issue` / `delete_discussions` modes: number of expired announcements deleted in this run             |
| `deleted_numbers` | `delete_issue` / `delete_discussions` modes: deleted announcement numbers, comma-separated, ascending        |

Publishing modes only write `number` / `action` / `url`, close modes only write `closed_count` / `closed_numbers`, and delete modes only write `deleted_count` / `deleted_numbers`; outputs that were not written are empty.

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

To close expired announcements, pass `Mode: announce.ModeCloseIssue` (or `announce.ModeCloseDiscussions`) and `Days`; `Version` and `BodyFile` are not needed. The closed announcement numbers are available in `result.ClosedNumbers`.

To delete expired announcements, switch `Mode` to `announce.ModeDeleteIssue` / `announce.ModeDeleteDiscussions`; the deleted announcement numbers are available in `result.DeletedNumbers`. Deletion is GraphQL-only, so `delete_issue` mode needs both `Client` (to list Issues) and `GraphQL` (to delete).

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

### Expired announcements were not closed / deleted

Check:

1. Whether `mode` is `close_issue` / `close_discussions` / `delete_issue` / `delete_discussions` and whether `days` is smaller than the age of the announcements.
2. Whether `title` matches the one used when publishing: cleanup only recognizes the fixed prefix of the current `title` template, so historical announcements with a different prefix are not recognized.
3. The "发现 N 个过期公告" (found N expired announcements) log line and any warnings about unrecognized creation times.

### Error: title template must start with fixed text

In cleanup modes, announcements are recognized by the fixed text before the first placeholder of the `title` template. A template that starts with a placeholder cannot be used; switch to one with a fixed prefix, such as `[发版公告] {{VERSION}}`.

### Close / delete failed

Every failed announcement is listed with its reason in the log. It is usually a token permission problem: make sure the workflow or job `permissions` include `issues: write` or `discussions: write`, and that a custom token has write access to the target.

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
