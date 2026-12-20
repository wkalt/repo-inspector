package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

/*
A report is built once as plain tables and then rendered twice, as markdown
and as HTML, so the two outputs cannot drift apart.
*/
const (
	topRows      = 15
	topBots      = 6
	minAuthorPRs = 5
	notAvailable = "n/a"
	reportTitle  = "Pull request review patterns"
)

var methodNotes = []string{
	"Source: merged pull requests and their reviews from the GitHub API, up to 50 reviews per PR.",
	"Approval: a review with state APPROVED from a non-bot account, counted once per approver per PR.",
	"Empty approval: the approver left no review text and no inline comments on that PR.",
	"Approvals from the top approver, or top two: the share of all approvals given by the one or two accounts that gave the most.",
	"UTC hours used: how many of the 24 clock hours contain at least one approval by that account.",
	"Gaps under 10s: consecutive approvals by one account less than 10 seconds apart. Largest burst is the longest such run.",
	"Times are measured from when the PR was opened, so time spent in draft is included.",
	"Findings rate five checks as normal, notable or high against fixed thresholds. They are judgement calls set against a month of activity in ten projects, they describe behaviour and not intent, and they never name accounts.",
	"Concentration: the top two approvers' share of approvals, notable from 65% and high from 85%. It is capped at notable unless the large-change or round-the-clock check is also high.",
	"Top approvers approving each other: the share of the top two approvers' own PRs approved by the other, notable from 60% and high from 90%.",
	"Review of large changes: PRs of 500+ lines. Notable when at least half had no review text from an approver, or when the median first approval came within 8 hours; high when both.",
	"Round-the-clock approval: approvals from accounts with at least 30 approvals whose quietest six hours of the day (UTC) still hold 8% or more of them. Ordinary reviewers show 0 to 2%. Notable from 20% of approvals and high from 50%.",
	"Merges without approval: notable from 10% of merged PRs. At 50% or more the project is taken to review some other way and no findings are given.",
	"Projects that approve by comment command or merge without GitHub approvals will show few approvals here.",
}

type Table struct {
	Header []string
	Rows   [][]string
}

type Section struct {
	Title string
	Note  string
	Table Table
}

type RepoReport struct {
	Repo     string
	Period   string
	Sections []Section
	Bots     string
	Verdict  Verdict
}

func pct(part, whole float64) string {
	if whole == 0 {
		return notAvailable
	}
	return fmt.Sprintf("%.0f%%", 100*part/whole)
}

func num(v *float64, digits int) string {
	if v == nil {
		return notAvailable
	}
	return commas(strconv.FormatFloat(*v, 'f', digits, 64))
}

// commas groups the integer part of a formatted non-negative number.
func commas(s string) string {
	whole, frac, hasFrac := strings.Cut(s, ".")
	var b strings.Builder
	for i, c := range whole {
		if i > 0 && (len(whole)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	if hasFrac {
		b.WriteString("." + frac)
	}
	return b.String()
}

func count(n int) string { return commas(strconv.Itoa(n)) }

func overviewTable(o Overview) Table {
	merged := float64(o.Merged)
	return Table{[]string{"Measure", "Value"}, [][]string{
		{"Merged PRs", count(o.Merged)},
		{"PR authors", count(o.Authors)},
		{"Approvals", count(o.Approvals)},
		{"Approving accounts", count(o.Approvers)},
		{"Approvals from the top approver", pct(float64(o.TopApprovals), float64(o.Approvals))},
		{"Approvals from the top two approvers", pct(float64(o.TopTwoApprovals), float64(o.Approvals))},
		{"Lines changed", count(o.TotalLines)},
		{"Median lines per PR", num(o.MedianLines, 0)},
		{"Median hours from open to first approval", num(o.MedianWaitHours, 1)},
		{"Median hours from open to merge", num(o.MedianMergeHours, 1)},
		{"Merged by the author", pct(float64(o.SelfMerged), merged)},
		{"PRs with no approval", pct(float64(o.Classes[classNone]), merged)},
		{"PRs where every approval was empty", pct(float64(o.Classes[classEmpty]), merged)},
		{"PRs with review text or inline comments from an approver", pct(float64(o.Classes[classEngage]), merged)},
		{"Approvals on a commit that was not the merged head", pct(float64(o.Stale), float64(o.Approvals))},
	}}
}

func approverTable(rows []ApproverRow) Table {
	t := Table{Header: []string{"Approver", "PRs approved", "Share of merged PRs", "Empty approvals", "UTC hours used",
		"Weekend approvals", "Gaps under 10s", "Largest burst", "Changes requested", "Median hours to approve"}}
	for _, r := range rows[:min(topRows, len(rows))] {
		t.Rows = append(t.Rows, []string{
			r.Approver, count(r.Approved), pct(r.Share, 1), pct(float64(r.Empty), float64(r.Approved)),
			fmt.Sprintf("%d of 24", r.UTCHours), count(r.Weekend), count(r.BurstGaps), count(r.LargestBurst),
			count(r.ChangesRequested), num(r.MedianWaitHours, 1),
		})
	}
	return t
}

func authorTable(rows []AuthorRow) Table {
	t := Table{Header: []string{"Author", "Merged PRs", "Lines changed", "Median hours to approval", "Median hours to merge",
		"Most frequent approver", "Their share of this author's PRs", "No approval"}}
	for _, r := range rows[:min(topRows, len(rows))] {
		if r.Merged < minAuthorPRs {
			continue
		}
		name, top := r.Author, r.TopApprover
		if r.Bot {
			name += " (bot)"
		}
		if top == "" {
			top = notAvailable
		}
		t.Rows = append(t.Rows, []string{
			name, count(r.Merged), count(r.Lines), num(r.MedianWaitHours, 1), num(r.MedianMergeHours, 1),
			top, pct(r.TopApproverShare, 1), count(r.NoApproval),
		})
	}
	return t
}

func pairTable(rows []PairRow) Table {
	t := Table{Header: []string{"Approver", "Author", "Approvals", "Share of the author's PRs", "Share of all merged PRs"}}
	for _, r := range rows[:min(topRows, len(rows))] {
		t.Rows = append(t.Rows, []string{r.Approver, r.Author, count(r.Approvals), pct(r.ShareOfAuthor, 1), pct(r.ShareOfRepo, 1)})
	}
	return t
}

func botList(bots []Count) string {
	if len(bots) == 0 {
		return "none"
	}
	var parts []string
	for _, b := range bots[:min(topBots, len(bots))] {
		parts = append(parts, fmt.Sprintf("%s (%s reviews)", b.Name, count(b.N)))
	}
	return strings.Join(parts, ", ")
}

// NewRepoReport leaves Sections empty for a repository with no merged PRs.
func NewRepoReport(repo string, since, until time.Time, s Summary) RepoReport {
	from, to := since.Format(dayFormat), until.Format(dayFormat)
	if s.Overview.Merged == 0 {
		return RepoReport{Repo: repo, Period: fmt.Sprintf("No merged pull requests between %s and %s.", from, to)}
	}
	return RepoReport{
		Repo:   repo,
		Period: fmt.Sprintf("Merged pull requests from %s to %s.", from, to),
		Sections: []Section{
			{Title: "Overview", Table: overviewTable(s.Overview)},
			{Title: "Approvers", Table: approverTable(s.Approvers)},
			{Title: "Authors", Note: fmt.Sprintf("Authors with at least %d merged PRs.", minAuthorPRs), Table: authorTable(s.Authors)},
			{Title: "Largest approver and author pairs", Table: pairTable(s.Pairs)},
		},
		Bots:    botList(s.Bots),
		Verdict: s.Verdict,
	}
}

func (t Table) markdown() string {
	var b strings.Builder
	b.WriteString("| " + strings.Join(t.Header, " | ") + " |\n|" + strings.Repeat("---|", len(t.Header)))
	for _, row := range t.Rows {
		b.WriteString("\n| " + strings.Join(row, " | ") + " |")
	}
	return b.String()
}

func (v Verdict) table() Table {
	t := Table{Header: []string{"Check", "Rating", "Value", "Detail"}}
	for _, c := range v.Checks {
		t.Rows = append(t.Rows, []string{c.Name, string(c.Level), c.Value, c.Detail})
	}
	return t
}

func (r RepoReport) markdown() string {
	parts := []string{"## " + r.Repo, r.Period}
	if len(r.Sections) > 0 {
		parts = append(parts, "### Findings", r.Verdict.Headline())
		if r.Verdict.Applicable {
			parts = append(parts, r.Verdict.table().markdown())
		}
	}
	for _, s := range r.Sections {
		parts = append(parts, "### "+s.Title)
		if s.Note != "" {
			parts = append(parts, s.Note)
		}
		parts = append(parts, s.Table.markdown())
	}
	if len(r.Sections) > 0 {
		parts = append(parts, "### Bot reviewers", r.Bots)
	}
	return strings.Join(parts, "\n\n")
}

func RenderMarkdown(reports []RepoReport) string {
	parts := []string{"# " + reportTitle}
	for _, r := range reports {
		parts = append(parts, r.markdown())
	}
	parts = append(parts, "## Method", "- "+strings.Join(methodNotes, "\n- "))
	return strings.Join(parts, "\n\n") + "\n"
}
