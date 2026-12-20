package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const head = "abc"

var opened = time.Date(2026, 1, 5, 8, 0, 0, 0, time.UTC)

type reviewOpt func(*Review)

func withBody(body string) reviewOpt { return func(r *Review) { r.Body = body } }
func withInline(n int) reviewOpt     { return func(r *Review) { r.Comments.TotalCount = n } }
func asBot() reviewOpt               { return func(r *Review) { r.Author.Type = botType } }
func onCommit(oid string) reviewOpt  { return func(r *Review) { r.Commit.Oid = oid } }
func after(d time.Duration) reviewOpt {
	return func(r *Review) { r.SubmittedAt = opened.Add(d) }
}

func newReview(who, state string, opts ...reviewOpt) Review {
	r := Review{Author: &Actor{Login: who, Type: "User"}, State: state, SubmittedAt: opened.Add(2 * time.Hour)}
	r.Commit = &struct {
		Oid string `json:"oid"`
	}{head}
	for _, opt := range opts {
		opt(&r)
	}
	return r
}

func newPR(reviews ...Review) PR {
	author := &Actor{Login: "ann", Type: "User"}
	return PR{
		Number: 1, CreatedAt: opened, MergedAt: opened.Add(4 * time.Hour), Additions: 10, Deletions: 5,
		HeadRefOid: head, BaseRefName: "main", Author: author, MergedBy: author, Reviews: reviews,
	}
}

func TestApprovalClass(t *testing.T) {
	cases := []struct {
		name    string
		reviews []Review
		want    string
	}{
		{"no reviews", nil, classNone},
		{"comment only is not an approval", []Review{newReview("bob", "COMMENTED", withBody("hm"))}, classNone},
		{"bot approval does not count", []Review{newReview("gate", "APPROVED", asBot())}, classNone},
		{"approval with no text", []Review{newReview("bob", "APPROVED")}, classEmpty},
		{"approval with body", []Review{newReview("bob", "APPROVED", withBody("lgtm"))}, classEngage},
		{"inline comments in an earlier review count",
			[]Review{newReview("bob", "COMMENTED", withInline(2)), newReview("bob", "APPROVED")}, classEngage},
		{"one engaged approver is enough",
			[]Review{newReview("bob", "APPROVED"), newReview("cy", "APPROVED", withBody("ok"))}, classEngage},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, approvalClass(newPR(tc.reviews...)))
		})
	}
}

func TestApprovalsOf(t *testing.T) {
	cases := []struct {
		name    string
		reviews []Review
		stale   bool
		wait    float64
	}{
		{"approved the merged head", []Review{newReview("bob", "APPROVED", after(time.Hour))}, false, 1},
		{"approved an earlier commit", []Review{newReview("bob", "APPROVED", onCommit("old"))}, true, 2},
		{"re-approval keeps the first time and the last commit",
			[]Review{newReview("bob", "APPROVED", after(time.Hour), onCommit("old")), newReview("bob", "APPROVED")}, false, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			found := approvalsOf(newPR(tc.reviews...))
			require.Len(t, found, 1)
			assert.Equal(t, tc.stale, found[0].Stale)
			assert.Equal(t, tc.wait, found[0].WaitHours)
		})
	}
}

func TestBursts(t *testing.T) {
	cases := []struct {
		name        string
		offsets     []int
		gaps, large int
	}{
		{"no approvals", nil, 0, 0},
		{"single approval", []int{0}, 0, 1},
		{"spaced out", []int{0, 60, 120}, 0, 1},
		{"two bursts, largest is three", []int{0, 2, 4, 600, 601}, 3, 3},
		{"exactly the threshold is not a burst", []int{0, 10}, 0, 1},
		{"unsorted input", []int{601, 0, 600, 4, 2}, 3, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var times []time.Time
			for _, s := range tc.offsets {
				times = append(times, opened.Add(time.Duration(s)*time.Second))
			}
			gaps, large := bursts(times)
			assert.Equal(t, tc.gaps, gaps)
			assert.Equal(t, tc.large, large)
		})
	}
}

func TestSummarizeRanksApproversAndPairs(t *testing.T) {
	prs := []PR{
		newPR(newReview("bob", "APPROVED")),
		newPR(newReview("bob", "APPROVED")),
		newPR(newReview("cy", "APPROVED", withBody("ok"))),
	}
	s := Summarize(prs)
	require.Len(t, s.Approvers, 2)
	assert.Equal(t, "bob", s.Approvers[0].Approver)
	assert.Equal(t, 2, s.Pairs[0].Approvals)
	assert.Equal(t, map[string]int{classEmpty: 2, classEngage: 1}, s.Overview.Classes)
	assert.Equal(t, "bob", s.Overview.TopApprover)
	assert.Equal(t, 2, s.Overview.TopApprovals)
	assert.Equal(t, 3, s.Overview.TopTwoApprovals)
}

func TestMonday(t *testing.T) {
	cases := []struct {
		name string
		in   time.Time
		want string
	}{
		{"monday stays", time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC), "2026-12-14"},
		{"sunday belongs to the week before", time.Date(2026, 12, 20, 23, 59, 0, 0, time.UTC), "2026-12-14"},
		{"midweek", time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC), "2026-12-14"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, monday(tc.in).Format(dayFormat))
		})
	}
}

func TestParseArgsAllowsFlagsAfterRepos(t *testing.T) {
	o, err := parseArgs([]string{"a/b", "-days", "7", "c/d", "-until", "2026-12-19", "-out", "x"})
	require.NoError(t, err)
	assert.Equal(t, []string{"a/b", "c/d"}, o.repos)
	assert.Equal(t, "x", o.out)
	assert.Equal(t, "2026-12-12", o.since.Format(dayFormat))
}
