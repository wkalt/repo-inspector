package main

import "fmt"

/*
The findings turn the signals into a short list of checks, each rated normal,
notable or high. There is deliberately no overall score: a score hides its
reasons, and every number here needs the reader's judgement.

The thresholds were set against a month of activity in ten projects. They
separate the projects known to approve at high volume with little visible
review from ordinary ones, but they are judgement calls, not measurements, and
they are stated in the report so a reader can disagree.

Findings never name accounts and describe behaviour, not intent: the data
cannot tell a person from software.
*/
type Level string

const (
	LevelNormal  Level = "normal"
	LevelNotable Level = "notable"
	LevelHigh    Level = "high"
	LevelNA      Level = "n/a"
)

const (
	minVerdictPRs   = 30
	minPairPRs      = 10
	minPairShare    = 0.10
	minLargePRs     = 10
	notApplicableAt = 0.50

	coverageNotable      = 0.10
	concentrationNotable = 0.65
	concentrationHigh    = 0.85
	loopNotable          = 0.60
	loopHigh             = 0.90
	largeEmptyShare      = 0.50
	largeFastHours       = 8.0
	clockNotable         = 0.20
	clockHigh            = 0.50
)

type Check struct {
	Name   string `json:"name"`
	Level  Level  `json:"level"`
	Value  string `json:"value"`
	Detail string `json:"detail"`
}

type Verdict struct {
	Applicable bool    `json:"applicable"`
	Note       string  `json:"note,omitempty"`
	Checks     []Check `json:"checks"`
}

func share(part, whole int) float64 {
	if whole == 0 {
		return 0
	}
	return float64(part) / float64(whole)
}

func rate(v, notable, high float64) Level {
	switch {
	case v >= high:
		return LevelHigh
	case v >= notable:
		return LevelNotable
	}
	return LevelNormal
}

func coverageCheck(s Signals) Check {
	v := share(s.NoApproval, s.Merged)
	level := LevelNormal
	if v >= coverageNotable {
		level = LevelNotable
	}
	return Check{"Merges without approval", level, pct(v, 1),
		fmt.Sprintf("%s of %s merged PRs had no approval from a person.", count(s.NoApproval), count(s.Merged))}
}

func loopCheck(s Signals) Check {
	name := "Top approvers approving each other"
	if s.PairPRs < minPairPRs || share(s.PairPRs, s.Merged) < minPairShare {
		return Check{name, LevelNA, notAvailable, "The top two approvers wrote too few of the merged PRs to say."}
	}
	v := share(s.PairCross, s.PairPRs)
	return Check{name, rate(v, loopNotable, loopHigh), pct(v, 1),
		fmt.Sprintf("Of %s PRs written by the top two approvers, %s were approved by the other one.",
			count(s.PairPRs), count(s.PairCross))}
}

// largeCheck is high only when large changes are both waved through without
// comment and approved quickly. Either alone is common in healthy projects.
func largeCheck(s Signals) Check {
	name := "Review of large changes"
	if s.LargePRs < minLargePRs || s.LargeWaitHours == nil {
		return Check{name, LevelNA, notAvailable, fmt.Sprintf("Fewer than %d approved PRs of %d+ lines.", minLargePRs, largeLines)}
	}
	v := share(s.LargeEmpty, s.LargePRs)
	empty, fast := v >= largeEmptyShare, *s.LargeWaitHours < largeFastHours
	level := LevelNormal
	switch {
	case empty && fast:
		level = LevelHigh
	case empty || fast:
		level = LevelNotable
	}
	return Check{name, level, pct(v, 1),
		fmt.Sprintf("Of %s approved PRs of %d+ lines, %s had no review text or inline comments from an approver. Median %s hours from open to first approval.",
			count(s.LargePRs), largeLines, count(s.LargeEmpty), num(s.LargeWaitHours, 1))}
}

func clockCheck(s Signals) Check {
	v := share(s.NoQuiet, s.Approvals)
	level := rate(v, clockNotable, clockHigh)
	detail := fmt.Sprintf("%s of %s approvals came from accounts with no daily quiet period.", count(s.NoQuiet), count(s.Approvals))
	if level != LevelNormal {
		detail += " That is consistent with automated approval, or with an account used across time zones."
	}
	return Check{"Round-the-clock approval", level, pct(v, 1), detail}
}

/*
concentrationCheck is capped at notable unless approvals are also fast and
unremarked, or round the clock. Two maintainers doing most of the reviewing is
normal for a small project, so concentration on its own is not rated high.
*/
func concentrationCheck(s Signals, large, clock Check) Check {
	v := share(s.TopTwo, s.Approvals)
	level := rate(v, concentrationNotable, concentrationHigh)
	detail := fmt.Sprintf("The top two approvers gave %s of %s approvals.", count(s.TopTwo), count(s.Approvals))
	if level == LevelHigh && large.Level != LevelHigh && clock.Level != LevelHigh {
		level = LevelNotable
		detail += " Rated notable, not high: concentration alone is common in small projects."
	}
	return Check{"Concentration of approvals", level, pct(v, 1), detail}
}

func Assess(s Signals) Verdict {
	if s.Merged < minVerdictPRs {
		return Verdict{Note: fmt.Sprintf("Too few merged PRs (%d) for findings; at least %d are needed.", s.Merged, minVerdictPRs)}
	}
	if share(s.NoApproval, s.Merged) >= notApplicableAt {
		return Verdict{Note: fmt.Sprintf("%s of merged PRs have no GitHub approval, so this project appears to review some other way. The checks do not apply.",
			pct(float64(s.NoApproval), float64(s.Merged)))}
	}
	large, clock := largeCheck(s), clockCheck(s)
	return Verdict{Applicable: true, Checks: []Check{
		concentrationCheck(s, large, clock), loopCheck(s), large, clock, coverageCheck(s),
	}}
}

func (v Verdict) tally(level Level) int {
	n := 0
	for _, c := range v.Checks {
		if c.Level == level {
			n++
		}
	}
	return n
}

func (v Verdict) Headline() string {
	if !v.Applicable {
		return v.Note
	}
	high, notable := v.tally(LevelHigh), v.tally(LevelNotable)
	if high+notable == 0 {
		return fmt.Sprintf("None of the %d checks stood out.", len(v.Checks))
	}
	return fmt.Sprintf("%d of %d checks rated high, %d notable.", high, len(v.Checks), notable)
}
