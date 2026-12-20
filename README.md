# repo-inspector

Inspects how a GitHub repository is run, starting with its review patterns: who
approves and merges pull requests, and how that changes week to week.

Review patterns say a lot about a project's health and its key person risk,
which makes them useful for due diligence and audits.

## Quick start

```sh
go run . owner/repo
```

For example, `go run . apache/parquet-java`. When it finishes, the report opens
in your browser. It covers the last 90 days.

You need [Go](https://go.dev/dl/) and the [GitHub CLI](https://cli.github.com/),
signed in with `gh auth login`.

## Output

- `report.html`: per-repository tables for approvers, authors, and the largest
  approver and author pairs. It opens in your browser when the run finishes.
- `report.md`: the same tables as markdown.
- `flows.html`: an interactive page with a weekly timeline, an approver to
  author flow diagram, and a grid per week. Add `&solo=1` to the URL hash to
  show only the flow diagram.
- `summary.json`: the same numbers for other tools.
- `prs__*.jsonl`: the fetched PR data, reused on the next run over the same
  dates.

The output names real accounts. Treat it accordingly before sharing.

## Options

To build a standalone binary, run `go build -o repo-inspector .`. The page
templates are embedded, so the binary is self-contained. It needs Go 1.21+ to
build.

```sh
./repo-inspector owner/repo [owner/repo ...] [flags]
```

| Flag | Meaning |
|---|---|
| `-days N` | Look back N days from `-until` (default 90) |
| `-since DATE` | First merge date, overrides `-days` |
| `-until DATE` | Last merge date (default today) |
| `-base BRANCH` | Only count PRs merged into this branch |
| `-out DIR` | Output directory (default `repo-inspection`) |
| `-refresh` | Ignore cached PR data and fetch again |
| `-open=false` | Do not open the report in a browser when done |
| `-serve ADDR` | Serve the report on this address, such as `:8080`, until interrupted |

Flags and repository names can be mixed in any order. Several repositories can
be given at once and are reported side by side.

Instead of the GitHub CLI, a token can be supplied in `GH_TOKEN` or
`GITHUB_TOKEN`.

## Releases

Pushing a tag such as `v0.1.0` builds Linux and macOS binaries (Intel and ARM)
and attaches them to a GitHub release. A downloaded binary needs only the
GitHub CLI sign-in, not Go.

## What it measures

- **Approval**: an `APPROVED` review from a non-bot account, once per approver
  per PR.
- **Empty approval**: the approver left no review text and no inline comments.
- **UTC hours used**: how many of the 24 clock hours contain an approval by
  that account.
- **Bursts**: consecutive approvals by one account less than 10 seconds apart.
- **Stale approval**: the approval was on a commit other than the merged head.

No account is treated specially. Charts are coloured by approval volume.

## Limits

- At most 50 reviews are read per PR.
- A single day with more than 1,000 merged PRs is truncated by GitHub's search
  limit.
- Projects that approve by comment command, or merge without GitHub approvals,
  show few approvals here.
- It cannot tell whether an approval was submitted by a person or by software.

## Layout

| File | Role |
|---|---|
| `main.go` | Flags and wiring |
| `github.go` | Fetching and caching PR data |
| `metrics.go` | Pure functions over the PR data |
| `report.go` | Report tables and markdown rendering |
| `html.go`, `report.template.html` | HTML rendering of the report |
| `open.go` | Opening the browser and serving the output |
| `flows.go`, `flows.template.html` | Weekly flows and the page that draws them |
| `metrics_test.go`, `report_test.go` | Tests: `go test ./...` |
