# repo-inspector

Inspects how a GitHub repository is run, starting with its review patterns: who
approves and merges pull requests, and how that changes week to week.

Review patterns say a lot about a project's health and its key person risk,
which makes them useful for due diligence and audits, and when considering
projects to join.

## Quick start

Install the latest release:

| Platform              | Install command                                                                                                                                                   |
|-----------------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| macOS (Apple silicon) | `curl -fsSL https://github.com/wkalt/repo-inspector/releases/latest/download/repo-inspector_darwin_arm64.tar.gz \| sudo tar -xz -C /usr/local/bin repo-inspector` |
| Linux (x86-64)        | `curl -fsSL https://github.com/wkalt/repo-inspector/releases/latest/download/repo-inspector_linux_amd64.tar.gz \| sudo tar -xz -C /usr/local/bin repo-inspector`  |

Intel Mac and ARM Linux builds are on the
[releases page](https://github.com/wkalt/repo-inspector/releases/latest).

Then run it on any repository:

```sh
repo-inspector owner/repo
```

For example, `repo-inspector apache/parquet-java`. When it finishes, the report
opens in your browser. It covers the last 90 days.

Running it needs the [GitHub CLI](https://cli.github.com/), signed in with
`gh auth login`. Run the install line again to upgrade.

## Example

The report for `apache/parquet-java` over 90 days, run with `-anonymize`. The
page opens with the approval flows for the selected week and a timeline to pick
the week:

![Approval flows and weekly timeline](docs/example-flows.png)

Below that are the statistics and tables for the repository:

![Statistics and approver table](docs/example-stats.png)

## Output

- `report.html`: one page that opens in your browser when the run finishes. At
  the top is an interactive approver to author flow diagram for each week, with
  a weekly timeline to pick the week. Below are the tables for approvers,
  authors, and the largest approver and author pairs.
- `report.md`: the same tables as markdown.
- `summary.json`: the same numbers for other tools.

The output names real accounts. To share it more widely, run with `-anonymize`,
which replaces account names with pseudonyms such as `user-1`, numbered from the
most active account down. Repository names are kept, and the cache on your own
machine still holds real names. Anyone with access to the repository can match
the numbers back to accounts, so this hides names from a reader, not from an
investigator.

Add `&solo=1` to the report's URL hash to show only the flow diagram, for a
still image of one week.

## Options

```sh
repo-inspector owner/repo [owner/repo ...] [flags]
```

| Flag           | Meaning                                                              |
|----------------|----------------------------------------------------------------------|
| `-days N`      | Look back N days from `-until` (default 90)                          |
| `-since DATE`  | First merge date, overrides `-days`                                  |
| `-until DATE`  | Last merge date (default today)                                      |
| `-base BRANCH` | Only count PRs merged into this branch                               |
| `-out DIR`     | Output directory (default `repo-inspection`)                         |
| `-refresh`     | Fetch the whole range again, replacing cached data                   |
| `-cache PATH`  | Cache database to use, instead of the default location               |
| `-anonymize`   | Replace account names with pseudonyms such as `user-1`               |
| `-open=false`  | Do not open the report in a browser when done                        |
| `-serve ADDR`  | Serve the report on this address, such as `:8080`, until interrupted |

A repository that has been renamed or moved to another owner is followed to
its current name, which is the name the report uses.

Flags and repository names can be mixed in any order. Several repositories can
be given at once and are reported side by side.

Instead of the GitHub CLI, a token can be supplied in `GH_TOKEN` or
`GITHUB_TOKEN`.

## Caching

Fetched pull requests are kept in a SQLite database in your user cache
directory (`~/.cache/repo-inspector/cache.db` on Linux,
`~/Library/Caches/repo-inspector/cache.db` on macOS). The cache records which
days have been fetched for each repository, so repeating a run makes no API
calls, and widening the date range only fetches the days that are new.

The current day is always fetched again, since more pull requests can still
merge. Reviews added to an older pull request after it was fetched are not
picked up until you run with `-refresh`.

## Building from source

With Go 1.26+, `go run . owner/repo` runs it straight from a checkout, and
`go build -o repo-inspector .` builds the binary. The page templates are
embedded, so the binary is self-contained.

## Releases

Pushing a tag such as `v0.1.0` builds Linux and macOS binaries (Intel and ARM)
and attaches them to a GitHub release, which is what the install line fetches.

## What it measures

- **Approval**: an `APPROVED` review from a non-bot account, once per approver
  per PR.
- **Empty approval**: the approver left no review text and no inline comments.
- **UTC hours used**: how many of the 24 clock hours contain an approval by
  that account.
- **Bursts**: consecutive approvals by one account less than 10 seconds apart.
- **Stale approval**: the approval was on a commit other than the merged head.

## Limits

- At most 50 reviews are read per PR.
- A single day with more than 1,000 merged PRs is truncated by GitHub's search
  limit.
- Projects that approve by comment command, or merge without GitHub approvals,
  show few approvals here.
- It cannot tell whether an approval was submitted by a person or by software.
