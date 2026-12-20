package main

/*
Signals are the raw counts the findings are judged from. They are kept apart
from the judgement so the thresholds can be tested, and changed, without
touching how anything is counted.
*/
const (
	largeLines     = 500
	quietHours     = 6
	quietShare     = 0.08
	quietMinSample = 30
	hoursPerDay    = 24
)

type Signals struct {
	Merged         int      `json:"merged"`
	NoApproval     int      `json:"no_approval"`
	Approvals      int      `json:"approvals"`
	TopTwo         int      `json:"top_two_approvals"`
	PairPRs        int      `json:"pair_prs"`
	PairCross      int      `json:"pair_cross_approved"`
	LargePRs       int      `json:"large_prs"`
	LargeEmpty     int      `json:"large_empty"`
	LargeWaitHours *float64 `json:"large_wait_hours"`
	NoQuiet        int      `json:"no_quiet_approvals"`
}

/*
noQuietPeriod reports whether an account approves around the clock. A person
has some stretch of the day, asleep, when they approve almost nothing; the
quietest six-hour block of an ordinary reviewer holds 0 to 2% of their
approvals. An account spread evenly over the day would have 25% there.

Unlike counting distinct hours, this does not drift upward as the date range
grows. Accounts with few approvals are skipped: their hours are too sparse to
say anything.
*/
func noQuietPeriod(found []Approval) bool {
	if len(found) < quietMinSample {
		return false
	}
	var hours [hoursPerDay]int
	for _, a := range found {
		hours[a.At.UTC().Hour()]++
	}
	quietest := len(found)
	for start := 0; start < hoursPerDay; start++ {
		block := 0
		for i := 0; i < quietHours; i++ {
			block += hours[(start+i)%hoursPerDay]
		}
		quietest = min(quietest, block)
	}
	return float64(quietest)/float64(len(found)) >= quietShare
}

func allEmpty(found []Approval) bool {
	for _, a := range found {
		if !a.Empty {
			return false
		}
	}
	return true
}

// crossApproved reports whether a PR by one of the pair was approved by the
// other.
func crossApproved(author string, found []Approval, pair map[string]bool) bool {
	for _, a := range found {
		if pair[a.Approver] && a.Approver != author {
			return true
		}
	}
	return false
}

func signals(prs []PR) Signals {
	s := Signals{Merged: len(prs)}
	byApprover := map[string][]Approval{}
	perPR := make([][]Approval, len(prs))
	for i, pr := range prs {
		perPR[i] = approvalsOf(pr)
		s.Approvals += len(perPR[i])
		if len(perPR[i]) == 0 {
			s.NoApproval++
		}
		for _, a := range perPR[i] {
			byApprover[a.Approver] = append(byApprover[a.Approver], a)
		}
	}
	counts := map[string]int{}
	for who, found := range byApprover {
		counts[who] = len(found)
		if noQuietPeriod(found) {
			s.NoQuiet += len(found)
		}
	}
	pair := map[string]bool{}
	for _, c := range ranked(counts, 2) {
		pair[c.Name] = true
		s.TopTwo += c.N
	}
	var waits []float64
	for i, pr := range prs {
		author, found := login(pr.Author), perPR[i]
		if len(pair) == 2 && pair[author] {
			s.PairPRs++
			if crossApproved(author, found, pair) {
				s.PairCross++
			}
		}
		if pr.lines() < largeLines || len(found) == 0 {
			continue
		}
		s.LargePRs++
		waits = append(waits, firstWait(found))
		if allEmpty(found) {
			s.LargeEmpty++
		}
	}
	s.LargeWaitHours = median(waits)
	return s
}
