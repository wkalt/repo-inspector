package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func hoursPtr(v float64) *float64 { return &v }

// base is an unremarkable project: spread-out approvals, slow review of
// large changes, nobody approving around the clock.
func base() Signals {
	return Signals{
		Merged: 400, NoApproval: 8, Approvals: 420, TopTwo: 180,
		PairPRs: 90, PairCross: 20, LargePRs: 60, LargeEmpty: 9,
		LargeWaitHours: hoursPtr(70), NoQuiet: 0,
	}
}

func levels(v Verdict) map[string]Level {
	out := map[string]Level{}
	for _, c := range v.Checks {
		out[c.Name] = c.Level
	}
	return out
}

func TestAssess(t *testing.T) {
	const (
		conc  = "Concentration of approvals"
		loop  = "Top approvers approving each other"
		large = "Review of large changes"
		clock = "Round-the-clock approval"
		cover = "Merges without approval"
	)
	cases := []struct {
		name   string
		change func(*Signals)
		want   map[string]Level
	}{
		{"unremarkable project", func(s *Signals) {}, map[string]Level{
			conc: LevelNormal, loop: LevelNormal, large: LevelNormal, clock: LevelNormal, cover: LevelNormal}},
		{"two maintainers do nearly all the reviewing, slowly", func(s *Signals) { s.TopTwo = 400 },
			map[string]Level{conc: LevelNotable}},
		{"concentrated and round the clock", func(s *Signals) { s.TopTwo, s.NoQuiet = 400, 400 },
			map[string]Level{conc: LevelHigh, clock: LevelHigh}},
		{"concentrated with large changes waved through quickly",
			func(s *Signals) { s.TopTwo, s.LargeEmpty, s.LargeWaitHours = 400, 40, hoursPtr(3) },
			map[string]Level{conc: LevelHigh, large: LevelHigh}},
		{"large changes without comment but slow", func(s *Signals) { s.LargeEmpty = 40 },
			map[string]Level{large: LevelNotable}},
		{"large changes fast but discussed", func(s *Signals) { s.LargeWaitHours = hoursPtr(2) },
			map[string]Level{large: LevelNotable}},
		{"too few large changes", func(s *Signals) { s.LargePRs, s.LargeEmpty = 4, 4 },
			map[string]Level{large: LevelNA}},
		{"top two approve nearly all of each other's work", func(s *Signals) { s.PairCross = 88 },
			map[string]Level{loop: LevelHigh}},
		{"top approvers write few PRs", func(s *Signals) { s.PairPRs, s.PairCross = 12, 12 },
			map[string]Level{loop: LevelNA}},
		{"a fifth of approvals around the clock", func(s *Signals) { s.NoQuiet = 100 },
			map[string]Level{clock: LevelNotable}},
		{"some merges skip approval", func(s *Signals) { s.NoApproval = 80 },
			map[string]Level{cover: LevelNotable}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := base()
			tc.change(&s)
			v := Assess(s)
			require.True(t, v.Applicable)
			got := levels(v)
			for name, want := range tc.want {
				assert.Equal(t, want, got[name], name)
			}
		})
	}
}

func TestAssessNotApplicable(t *testing.T) {
	cases := []struct {
		name   string
		change func(*Signals)
		note   string
	}{
		{"too few PRs", func(s *Signals) { s.Merged = 12 }, "Too few merged PRs (12)"},
		{"project does not use GitHub approvals", func(s *Signals) { s.NoApproval = 300 }, "review some other way"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := base()
			tc.change(&s)
			v := Assess(s)
			assert.False(t, v.Applicable)
			assert.Empty(t, v.Checks)
			assert.Contains(t, v.Headline(), tc.note)
		})
	}
}

func TestHeadline(t *testing.T) {
	assert.Equal(t, "None of the 5 checks stood out.", Assess(base()).Headline())
	s := base()
	s.TopTwo, s.NoQuiet, s.NoApproval = 400, 400, 80
	assert.Equal(t, "2 of 5 checks rated high, 1 notable.", Assess(s).Headline())
}

func approvalsAt(hours ...int) []Approval {
	var out []Approval
	for i, h := range hours {
		out = append(out, Approval{At: time.Date(2026, 1, 1+i%28, h, 0, 0, 0, time.UTC)})
	}
	return out
}

func spread(n int, hours ...int) []int {
	var out []int
	for i := 0; i < n; i++ {
		out = append(out, hours[i%len(hours)])
	}
	return out
}

func TestNoQuietPeriod(t *testing.T) {
	allDay := make([]int, hoursPerDay)
	for h := range allDay {
		allDay[h] = h
	}
	cases := []struct {
		name  string
		hours []int
		want  bool
	}{
		{"working hours only", spread(60, 9, 10, 11, 13, 14, 15, 16, 17), false},
		{"long days with a night's sleep", spread(90, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17, 18, 19, 20, 21, 22, 23), false},
		{"quiet period that wraps past midnight UTC", spread(60, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 17), false},
		{"every hour of the day", spread(96, allDay...), true},
		{"every hour but too few approvals to judge", spread(24, allDay...), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, noQuietPeriod(approvalsAt(tc.hours...)))
		})
	}
}

func TestSignals(t *testing.T) {
	by := func(author string, lines int, reviews ...Review) PR {
		pr := newPR(reviews...)
		pr.Author, pr.Additions, pr.Deletions = &Actor{Login: author, Type: "User"}, lines, 0
		return pr
	}
	prs := []PR{
		by("bob", 900, newReview("cy", "APPROVED")),
		by("cy", 20, newReview("bob", "APPROVED", withBody("ok"))),
		by("cy", 700, newReview("dee", "APPROVED", withBody("looks right"))),
		by("ann", 10, newReview("bob", "APPROVED")),
		by("ann", 10, newReview("cy", "APPROVED")),
		by("ann", 10),
	}
	s := signals(prs)
	assert.Equal(t, 6, s.Merged)
	assert.Equal(t, 1, s.NoApproval)
	assert.Equal(t, 5, s.Approvals)
	assert.Equal(t, 4, s.TopTwo, "bob and cy gave two approvals each")
	assert.Equal(t, 3, s.PairPRs, "PRs written by bob or cy")
	assert.Equal(t, 2, s.PairCross, "the third was approved by someone else")
	assert.Equal(t, 2, s.LargePRs)
	assert.Equal(t, 1, s.LargeEmpty)
	assert.Equal(t, 0, s.NoQuiet)
}
