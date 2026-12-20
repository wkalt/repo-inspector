package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func sampleReports() []RepoReport {
	prs := []PR{newPR(newReview("bob", "APPROVED")), newPR(newReview("<b>cy</b>", "APPROVED", withBody("ok")))}
	until := opened.Add(7 * 24 * time.Hour)
	return []RepoReport{
		NewRepoReport("acme/widgets", opened, until, Summarize(prs)),
		NewRepoReport("acme/idle", opened, until, Summarize(nil)),
	}
}

func TestRenderMarkdown(t *testing.T) {
	md := RenderMarkdown(sampleReports())
	assert.Contains(t, md, "## acme/widgets")
	assert.Contains(t, md, "| bob | 1 | 50% | 100% | 1 of 24 |")
	assert.Contains(t, md, "No merged pull requests between 2026-01-05 and 2026-01-12.")
	assert.Contains(t, md, "| Approvals from the top approver | 50% |")
	assert.Contains(t, md, "## Method")
}

func TestRenderHTML(t *testing.T) {
	reports := sampleReports()
	flows := map[string]FlowData{}
	for _, r := range reports {
		flows[r.Repo] = FlowData{Approvers: []string{"</script>"}}
	}
	page, err := RenderHTML(reports, flows)
	require.NoError(t, err)
	assert.Contains(t, page, `<section class="report" data-repo="acme/widgets" hidden>`)
	assert.Contains(t, page, `<td class="num">50%</td>`)
	assert.Contains(t, page, "&lt;b&gt;cy&lt;/b&gt;", "account names are escaped in the tables")
	assert.NotContains(t, page, "<b>cy</b>")
	assert.Contains(t, page, `"acme/widgets":{`, "chart data is embedded")
	assert.Contains(t, page, `["\u003c/script\u003e"]`, "names cannot close the script tag")
	assert.NotContains(t, page, dataMarker)
	assert.NotContains(t, page, tablesMarker)
}

func TestIsNumeric(t *testing.T) {
	cases := []struct {
		name string
		cell string
		want bool
	}{
		{"count", "1,181", true},
		{"percentage", "82%", true},
		{"missing value", notAvailable, true},
		{"hours of day", "24 of 24", true},
		{"account name", "bob", false},
		{"empty", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, isNumeric(tc.cell))
		})
	}
}

func TestHandlerServesOnlyTheOutputs(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{reportFile, "prs__acme__widgets.jsonl"} {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644))
	}
	cases := []struct {
		name string
		path string
		want int
	}{
		{"root is the report", "/", http.StatusOK},
		{"report by name", "/report.html", http.StatusOK},
		{"the old chart page is gone", "/flows.html", http.StatusNotFound},
		{"cached PR data is not served", "/prs__acme__widgets.jsonl", http.StatusNotFound},
		{"path traversal", "/../main.go", http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			newHandler(dir).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
			assert.Equal(t, tc.want, rec.Code)
		})
	}
}
