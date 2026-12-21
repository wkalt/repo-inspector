// repo-inspector reports who approves and merges pull requests in one or
// more GitHub repositories.
//
//	repo-inspector owner/repo [owner/repo ...] [-days 90] [-out DIR]
//
// It writes report.html (one page with the weekly approver to author flows
// and the tables), report.md and summary.json to the output directory.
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
	repos     []string
	since     time.Time
	until     time.Time
	base      string
	out       string
	refresh   bool
	open      bool
	serve     string
	anonymize bool
	cache     string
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
	fs.BoolVar(&o.refresh, "refresh", false, "fetch the whole range again, replacing cached PR data")
	fs.StringVar(&o.cache, "cache", "", "cache database path (default: repo-inspector/cache.db in the user cache directory)")
	fs.BoolVar(&o.open, "open", true, "open the report in a browser when done (-open=false to skip)")
	fs.BoolVar(&o.anonymize, "anonymize", false, "replace account and repository names with pseudonyms such as user-1 and repo-1")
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

// logf reports progress on stderr, keeping stdout free for piping.
func logf(format string, args ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", args...)
}

func load(c *Client, cache *Cache, repo string, o options) ([]PR, error) {
	prs, err := Sync(c, cache, repo, o.since, o.until, o.refresh)
	if err != nil {
		return nil, err
	}
	if o.base == "" {
		return prs, nil
	}
	kept := prs[:0]
	for _, pr := range prs {
		if pr.BaseRefName == o.base {
			kept = append(kept, pr)
		}
	}
	return kept, nil
}

func openCache(o options) (*Cache, error) {
	path := o.cache
	if path == "" {
		var err error
		if path, err = defaultCachePath(); err != nil {
			return nil, err
		}
	}
	logf("cache: %s", path)
	return OpenCache(path)
}

// loadAll fetches every repository before any analysis, so pseudonyms can be
// assigned consistently across them. It returns the names to report under,
// which are pseudonyms too when anonymizing.
func loadAll(c *Client, cache *Cache, o options) ([]string, map[string][]PR, error) {
	all := map[string][]PR{}
	for _, repo := range o.repos {
		prs, err := load(c, cache, repo, o)
		if err != nil {
			return nil, nil, err
		}
		logf("%s: %s merged PRs", repo, count(len(prs)))
		all[repo] = prs
	}
	if !o.anonymize {
		return o.repos, all, nil
	}
	logf("replacing account and repository names with pseudonyms")
	anon := NewAnonymizer(all)
	for _, prs := range all {
		anon.Apply(prs)
	}
	names, all := anon.Repos(o.repos, all)
	return names, all, nil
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
	page, err := RenderHTML(reports, flows)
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
	return writeFile(o.out, "summary.json", data)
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
	logf("report: %s", path)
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
	if o.repos, err = c.ResolveAll(o.repos); err != nil {
		return err
	}
	cache, err := openCache(o)
	if err != nil {
		return err
	}
	defer cache.Close()
	var all map[string][]PR
	if o.repos, all, err = loadAll(c, cache, o); err != nil {
		return err
	}
	summaries, flows := map[string]Summary{}, map[string]FlowData{}
	for _, repo := range o.repos {
		summaries[repo] = Summarize(all[repo])
		flows[repo] = BuildFlows(all[repo], o.since, o.until)
	}
	if err := writeOutputs(o, summaries, flows); err != nil {
		return err
	}
	logf("wrote report.html, report.md and summary.json to %s", o.out)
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
