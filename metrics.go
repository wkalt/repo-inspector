package main

import (
	"sort"
	"strings"
	"time"
)

/*
Everything here is a pure function of the fetched PRs. No account is treated
specially: concentration shows up through rankings and shares.

	approval  an APPROVED review from a non-bot account, one per approver per PR
	empty     the approver left no body text and no inline comments on that PR
	stale     the approver's last approval was on a commit other than the merged head
	burst     consecutive approvals by one account less than burstGap apart
*/
const (
	burstGap    = 10 * time.Second
	botType     = "Bot"
	ghost       = "ghost"
	classNone   = "none"
	classEmpty  = "empty"
	classEngage = "engaged"
)

type Approval struct {
	Approver  string
	Author    string
	At        time.Time
	Empty     bool
	Stale     bool
	WaitHours float64
}

type Overview struct {
	Merged           int            `json:"merged"`
	Authors          int            `json:"authors"`
	Approvals        int            `json:"approvals"`
	Approvers        int            `json:"approvers"`
	MedianLines      *float64       `json:"median_lines"`
	TotalLines       int            `json:"total_lines"`
	MedianWaitHours  *float64       `json:"median_wait_hours"`
	MedianMergeHours *float64       `json:"median_merge_hours"`
	SelfMerged       int            `json:"self_merged"`
	Classes          map[string]int `json:"classes"`
	Stale            int            `json:"stale"`
	TopApprover      string         `json:"top_approver"`
	TopApprovals     int            `json:"top_approvals"`
	TopTwoApprovals  int            `json:"top_two_approvals"`
}

type ApproverRow struct {
	Approver         string   `json:"approver"`
	Approved         int      `json:"approved"`
	Share            float64  `json:"share"`
	Empty            int      `json:"empty"`
	UTCHours         int      `json:"utc_hours"`
	Weekend          int      `json:"weekend"`
	BurstGaps        int      `json:"burst_gaps"`
	LargestBurst     int      `json:"largest_burst"`
	ChangesRequested int      `json:"changes_requested"`
	MedianWaitHours  *float64 `json:"median_wait_hours"`
}

type AuthorRow struct {
	Author           string   `json:"author"`
	Bot              bool     `json:"bot"`
	Merged           int      `json:"merged"`
	Lines            int      `json:"lines"`
	MedianWaitHours  *float64 `json:"median_wait_hours"`
	MedianMergeHours *float64 `json:"median_merge_hours"`
	TopApprover      string   `json:"top_approver"`
	TopApproverShare float64  `json:"top_approver_share"`
	NoApproval       int      `json:"no_approval"`
}

type PairRow struct {
	Approver      string  `json:"approver"`
	Author        string  `json:"author"`
	Approvals     int     `json:"approvals"`
	ShareOfAuthor float64 `json:"share_of_author"`
	ShareOfRepo   float64 `json:"share_of_repo"`
}

type Count struct {
	Name string `json:"name"`
	N    int    `json:"n"`
}

type Summary struct {
	Overview  Overview      `json:"overview"`
	Approvers []ApproverRow `json:"approvers"`
	Authors   []AuthorRow   `json:"authors"`
	Pairs     []PairRow     `json:"pairs"`
	Bots      []Count       `json:"bots"`
	Signals   Signals       `json:"signals"`
	Verdict   Verdict       `json:"verdict"`
}

func login(a *Actor) string {
	if a == nil || a.Login == "" {
		return ghost
	}
	return a.Login
}

func isBot(a *Actor) bool { return a != nil && a.Type == botType }

func hoursBetween(start, end time.Time) float64 { return end.Sub(start).Hours() }

// median returns the upper median, and nil for no values.
func median(values []float64) *float64 {
	if len(values) == 0 {
		return nil
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	return &sorted[len(sorted)/2]
}

func (pr PR) lines() int { return pr.Additions + pr.Deletions }

func engaged(pr PR, who string) bool {
	for _, r := range pr.Reviews {
		if login(r.Author) == who && (strings.TrimSpace(r.Body) != "" || r.Comments.TotalCount > 0) {
			return true
		}
	}
	return false
}

// approvalsOf returns one Approval per human approver, timed at their first
// approval and marked stale by their last.
func approvalsOf(pr PR) []Approval {
	index := map[string]int{}
	var out []Approval
	for _, r := range pr.Reviews {
		if r.State != "APPROVED" || isBot(r.Author) {
			continue
		}
		who := login(r.Author)
		stale := r.Commit == nil || r.Commit.Oid != pr.HeadRefOid
		if i, ok := index[who]; ok {
			out[i].Stale = stale
			continue
		}
		index[who] = len(out)
		out = append(out, Approval{
			Approver:  who,
			Author:    login(pr.Author),
			At:        r.SubmittedAt,
			Empty:     !engaged(pr, who),
			Stale:     stale,
			WaitHours: hoursBetween(pr.CreatedAt, r.SubmittedAt),
		})
	}
	return out
}

func approvalClass(pr PR) string {
	found := approvalsOf(pr)
	if len(found) == 0 {
		return classNone
	}
	for _, a := range found {
		if !a.Empty {
			return classEngage
		}
	}
	return classEmpty
}

// bursts returns the number of gaps under burstGap and the longest such run.
func bursts(times []time.Time) (gaps, largest int) {
	if len(times) == 0 {
		return 0, 0
	}
	sorted := append([]time.Time(nil), times...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Before(sorted[j]) })
	run, largest := 1, 1
	for i := 1; i < len(sorted); i++ {
		if sorted[i].Sub(sorted[i-1]) >= burstGap {
			run = 1
			continue
		}
		gaps++
		run++
		largest = max(largest, run)
	}
	return gaps, largest
}

func firstWait(found []Approval) float64 {
	wait := found[0].WaitHours
	for _, a := range found[1:] {
		wait = min(wait, a.WaitHours)
	}
	return wait
}

func overview(prs []PR) Overview {
	o := Overview{Merged: len(prs), Classes: map[string]int{}}
	authors, approvers := map[string]bool{}, map[string]int{}
	var lines, waits, merges []float64
	for _, pr := range prs {
		found := approvalsOf(pr)
		authors[login(pr.Author)] = true
		o.Classes[approvalClass(pr)]++
		o.TotalLines += pr.lines()
		o.Approvals += len(found)
		lines = append(lines, float64(pr.lines()))
		merges = append(merges, hoursBetween(pr.CreatedAt, pr.MergedAt))
		if pr.MergedBy != nil && pr.MergedBy.Login == login(pr.Author) {
			o.SelfMerged++
		}
		if len(found) > 0 {
			waits = append(waits, firstWait(found))
		}
		for _, a := range found {
			approvers[a.Approver]++
			if a.Stale {
				o.Stale++
			}
		}
	}
	o.Authors, o.Approvers = len(authors), len(approvers)
	// The top two are counted as well as the top one: a pair that splits the
	// approvals between them looks unremarkable on the single-account figure.
	for i, c := range ranked(approvers, 2) {
		if i == 0 {
			o.TopApprover, o.TopApprovals = c.Name, c.N
		}
		o.TopTwoApprovals += c.N
	}
	o.MedianLines, o.MedianWaitHours, o.MedianMergeHours = median(lines), median(waits), median(merges)
	return o
}

func approverRow(who string, found []Approval, merged, requested int) ApproverRow {
	row := ApproverRow{Approver: who, Approved: len(found), Share: float64(len(found)) / float64(merged), ChangesRequested: requested}
	hours := map[int]bool{}
	var times []time.Time
	var waits []float64
	for _, a := range found {
		at := a.At.UTC()
		hours[at.Hour()] = true
		times = append(times, at)
		waits = append(waits, a.WaitHours)
		if a.Empty {
			row.Empty++
		}
		if wd := at.Weekday(); wd == time.Saturday || wd == time.Sunday {
			row.Weekend++
		}
	}
	row.UTCHours = len(hours)
	row.BurstGaps, row.LargestBurst = bursts(times)
	row.MedianWaitHours = median(waits)
	return row
}

func approverRows(prs []PR) []ApproverRow {
	by, requested := map[string][]Approval{}, map[string]int{}
	for _, pr := range prs {
		for _, a := range approvalsOf(pr) {
			by[a.Approver] = append(by[a.Approver], a)
		}
		for _, r := range pr.Reviews {
			if r.State == "CHANGES_REQUESTED" && !isBot(r.Author) {
				requested[login(r.Author)]++
			}
		}
	}
	rows := make([]ApproverRow, 0, len(by))
	for who, found := range by {
		rows = append(rows, approverRow(who, found, len(prs), requested[who]))
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Approved != rows[j].Approved {
			return rows[i].Approved > rows[j].Approved
		}
		return rows[i].Approver < rows[j].Approver
	})
	return rows
}

func authorRow(who string, mine []PR) AuthorRow {
	row := AuthorRow{Author: who, Bot: isBot(mine[0].Author), Merged: len(mine)}
	givers := map[string]int{}
	var waits, merges []float64
	for _, pr := range mine {
		found := approvalsOf(pr)
		row.Lines += pr.lines()
		merges = append(merges, hoursBetween(pr.CreatedAt, pr.MergedAt))
		if len(found) == 0 {
			row.NoApproval++
			continue
		}
		waits = append(waits, firstWait(found))
		for _, a := range found {
			givers[a.Approver]++
		}
	}
	if top := ranked(givers, 1); len(top) > 0 {
		row.TopApprover = top[0].Name
		row.TopApproverShare = float64(top[0].N) / float64(len(mine))
	}
	row.MedianWaitHours, row.MedianMergeHours = median(waits), median(merges)
	return row
}

func authorRows(prs []PR) []AuthorRow {
	by := map[string][]PR{}
	for _, pr := range prs {
		by[login(pr.Author)] = append(by[login(pr.Author)], pr)
	}
	rows := make([]AuthorRow, 0, len(by))
	for who, mine := range by {
		rows = append(rows, authorRow(who, mine))
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Merged != rows[j].Merged {
			return rows[i].Merged > rows[j].Merged
		}
		return rows[i].Author < rows[j].Author
	})
	return rows
}

func pairRows(prs []PR) []PairRow {
	type pair struct{ approver, author string }
	counts, authored := map[pair]int{}, map[string]int{}
	for _, pr := range prs {
		authored[login(pr.Author)]++
		for _, a := range approvalsOf(pr) {
			counts[pair{a.Approver, a.Author}]++
		}
	}
	rows := make([]PairRow, 0, len(counts))
	for p, n := range counts {
		rows = append(rows, PairRow{p.approver, p.author, n, float64(n) / float64(authored[p.author]), float64(n) / float64(len(prs))})
	}
	sort.Slice(rows, func(i, j int) bool {
		a, b := rows[i], rows[j]
		if a.Approvals != b.Approvals {
			return a.Approvals > b.Approvals
		}
		return a.Approver+"\x00"+a.Author < b.Approver+"\x00"+b.Author
	})
	return rows
}

// ranked orders names by count, then by name so ties are deterministic.
// A limit of zero or less returns every name.
func ranked(counts map[string]int, limit int) []Count {
	out := make([]Count, 0, len(counts))
	for name, n := range counts {
		out = append(out, Count{name, n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].N != out[j].N {
			return out[i].N > out[j].N
		}
		return out[i].Name < out[j].Name
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func botReviewers(prs []PR) []Count {
	counts := map[string]int{}
	for _, pr := range prs {
		for _, r := range pr.Reviews {
			if isBot(r.Author) {
				counts[login(r.Author)]++
			}
		}
	}
	return ranked(counts, 0)
}

func Summarize(prs []PR) Summary {
	sig := signals(prs)
	return Summary{
		Signals:   sig,
		Verdict:   Assess(sig),
		Overview:  overview(prs),
		Approvers: approverRows(prs),
		Authors:   authorRows(prs),
		Pairs:     pairRows(prs),
		Bots:      botReviewers(prs),
	}
}
