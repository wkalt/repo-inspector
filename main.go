// repo-inspector reports who approves and merges pull requests in one or
// more GitHub repositories.
//
//	repo-inspector owner/repo [owner/repo ...] [-days 90] [-out DIR]
//
// It writes report.html and report.md (tables per repository), flows.html (interactive weekly
// approver to author flows) and summary.json to the output directory.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const (
	defaultDays = 90
	defaultOut  = "repo-inspection"
)

type options struct {
	repos   []string
	since   time.Time
	until   time.Time
	base    string
	out     string
	refresh bool
	open    bool
	serve   string
}

/*
parseArgs lets flags and repository names be mixed in any order. The flag
package stops at the first positional argument, so parsing resumes after each
one until nothing is left.
*/
func parseArgs(args []string) (options, error) {
	var o options
	var since, until string
	days := defaultDays
	fs := flag.NewFlagSet("repo-inspector", flag.ContinueOnError)
	fs.IntVar(&days, "days", defaultDays, "look back this many days")
	fs.StringVar(&since, "since", "", "first merge date, YYYY-MM-DD (overrides -days)")
	fs.StringVar(&until, "until", "", "last merge date, YYYY-MM-DD (default today)")
	fs.StringVar(&o.base, "base", "", "only count PRs merged into this branch")
	fs.StringVar(&o.out, "out", defaultOut, "output directory")
	fs.BoolVar(&o.refresh, "refresh", false, "ignore cached PR data and fetch again")
	fs.BoolVar(&o.open, "open", true, "open the report in a browser when done (-open=false to skip)")
	fs.StringVar(&o.serve, "serve", "", "serve the report on this address, such as :8080, until interrupted")
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), "usage: repo-inspector owner/repo [owner/repo ...] [flags]")
		fs.PrintDefaults()
	}
	for len(args) > 0 {
		if err := fs.Parse(args); err != nil {
			return o, err
		}
		if fs.NArg() == 0 {
			break
		}
		o.repos = append(o.repos, fs.Arg(0))
		args = fs.Args()[1:]
	}
	if len(o.repos) == 0 {
		fs.Usage()
		return o, errors.New("at least one owner/repo is required")
	}
	return o, o.setDates(since, until, days)
}

func (o *options) setDates(since, until string, days int) error {
	o.until = time.Now().UTC().Truncate(day)
	if until != "" {
		t, err := time.Parse(dayFormat, until)
		if err != nil {
			return fmt.Errorf("failed to parse -until: %w", err)
		}
		o.until = t
	}
	o.since = o.until.Add(-time.Duration(days) * day)
	if since != "" {
		t, err := time.Parse(dayFormat, since)
		if err != nil {
			return fmt.Errorf("failed to parse -since: %w", err)
		}
		o.since = t
	}
	return nil
}

func inspect(c *Client, repo string, o options) (Summary, FlowData, error) {
	if err := c.CheckRepo(repo); err != nil {
		return Summary{}, FlowData{}, err
	}
	prs, err := c.LoadOrFetch(repo, o.since, o.until, o.out, o.refresh)
	if err != nil {
		return Summary{}, FlowData{}, err
	}
	if o.base != "" {
		kept := prs[:0]
		for _, pr := range prs {
			if pr.BaseRefName == o.base {
				kept = append(kept, pr)
			}
		}
		prs = kept
	}
	fmt.Fprintf(os.Stderr, "%s: %s merged PRs\n", repo, count(len(prs)))
	return Summarize(prs), BuildFlows(prs, o.since, o.until), nil
}

func writeFile(dir, name string, data []byte) error {
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
		return fmt.Errorf("failed to write %s: %w", name, err)
	}
	return nil
}

func writeOutputs(o options, summaries map[string]Summary, flows map[string]FlowData) error {
	var reports []RepoReport
	for _, repo := range o.repos {
		reports = append(reports, NewRepoReport(repo, o.since, o.until, summaries[repo]))
	}
	page, err := RenderHTML(reports)
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(summaries, "", " ")
	if err != nil {
		return fmt.Errorf("failed to encode summary: %w", err)
	}
	if err := writeFile(o.out, reportFile, []byte(page)); err != nil {
		return err
	}
	if err := writeFile(o.out, "report.md", []byte(RenderMarkdown(reports))); err != nil {
		return err
	}
	if err := writeFile(o.out, "summary.json", data); err != nil {
		return err
	}
	return WriteFlowsPage(flows, o.repos, filepath.Join(o.out, "flows.html"))
}

// present shows the finished report: served over HTTP when asked, otherwise
// straight from the file.
func present(o options) error {
	if o.serve != "" {
		return serve(o.serve, o.out, o.open)
	}
	path, err := filepath.Abs(filepath.Join(o.out, reportFile))
	if err != nil {
		return fmt.Errorf("failed to resolve report path: %w", err)
	}
	show(path, o.open)
	return nil
}

func run(args []string) error {
	o, err := parseArgs(args)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(o.out, 0o755); err != nil {
		return fmt.Errorf("failed to create output directory: %w", err)
	}
	c, err := NewClient()
	if err != nil {
		return err
	}
	summaries, flows := map[string]Summary{}, map[string]FlowData{}
	for _, repo := range o.repos {
		if summaries[repo], flows[repo], err = inspect(c, repo, o); err != nil {
			return err
		}
	}
	if err := writeOutputs(o, summaries, flows); err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "wrote report.html, report.md, flows.html and summary.json to %s\n", o.out)
	return present(o)
}

func main() {
	err := run(os.Args[1:])
	if err == nil || errors.Is(err, flag.ErrHelp) {
		return
	}
	fmt.Fprintln(os.Stderr, "error:", err)
	os.Exit(1)
}
