# repo-inspector

Inspects how a GitHub repository is run, starting with its review patterns: who
approves and merges pull requests, and how that changes week to week.

Review patterns say a lot about a project's health and its key person risk,
which makes them useful for due diligence and audits, and when considering
projects to join.

## Quick start

Install the latest release (macOS or Linux):

```sh
curl -fsSL https://raw.githubusercontent.com/wkalt/repo-inspector/main/install.sh | sh
```

Then run it on any repository:

```sh
repo-inspector owner/repo
```

For example, `repo-inspector apache/parquet-java`. When it finishes, the report
opens in your browser. It covers the last 90 days.

Running it needs the [GitHub CLI](https://cli.github.com/), signed in with
`gh auth login`. Run the install line again to upgrade.

The installer picks the build for your machine, checks it against the
release's checksum, and puts `repo-inspector` in `/usr/local/bin`, asking for
your password if that needs it. Set `INSTALL_DIR` to install elsewhere, or
download a build yourself from the
[releases page](https://github.com/wkalt/repo-inspector/releases/latest).

## Example

The report for `apache/parquet-java` over 90 days, run with `-anonymize`, which
is why it appears as `repo-1`. The page opens with the findings, then the
approval flows for the selected week and a timeline to pick the week:

![Findings, approval flows and weekly timeline](docs/example-flows.png)

Below that are the statistics and tables for the repository:

![Statistics and approver table](docs/example-stats.png)

## Output

- `report.html`: one page that opens in your browser when the run finishes. At
  the top are the findings, then an interactive approver to author flow diagram
  for each week, with a weekly timeline to pick the week. Below are the tables
  for approvers, authors, and the largest approver and author pairs.
- `report.md`: the same tables as markdown.
- `summary.json`: the same numbers for other tools.

The output names real accounts. To share it more widely, run with `-anonymize`,
which replaces account names with pseudonyms such as `user-1`, numbered from the
most active account down, and repository names with `repo-1`, `repo-2` and so
on, in the order given. The cache on your own machine still holds real names.
Anyone who suspects which repository it is, and has access to it, can match the
numbers back to accounts, so this hides names from a reader, not from an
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
| `-anonymize`   | Replace account and repository names with pseudonyms                 |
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

## Findings

The report opens with five checks, each rated normal, notable or high. There is
no overall score: each check states its number and the evidence behind it, and
leaves the judgement to the reader.

| Check | What it looks at | Notable | High |
|---|---|---|---|
| Concentration of approvals | Share of approvals given by the top two approvers | 65% | 85%, and only if large changes or round-the-clock is also high |
| Top approvers approving each other | Share of the top two approvers' own PRs approved by the other | 60% | 90% |
| Review of large changes | PRs of 500+ lines approved with no review text, and how fast | Half or more without text, or median first approval within 8 hours | Both |
| Round-the-clock approval | Approvals from accounts with no daily quiet period | 20% | 50% |
| Merges without approval | Merged PRs with no approval from a person | 10% | Never |

An account has no daily quiet period when its quietest six hours of the day
still hold 8% or more of its approvals. Ordinary reviewers show 0 to 2%.

How to read them:

- The thresholds are judgement calls. They were set against a month of
  activity in ten projects, where they separate projects known to approve at
  high volume with little visible review from ordinary ones.
- Findings describe behaviour, not intent, and never name accounts. The data
  cannot tell a person from software.
- Concentration alone is normal for a small project, which is why it is capped
  at notable unless approvals are also fast or round the clock.
- No findings are given for fewer than 30 merged PRs, or when half or more of
  merged PRs have no GitHub approval, since that project reviews some other
  way.

## What it measures

- **Approval**: an `APPROVED` review from a non-bot account, once per approver
  per PR.
- **Approvals from the top approver, and from the top two**: the share of all
  approvals given by the one or two accounts that gave the most. The second
  figure catches a pair that splits the approvals between them.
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
