package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

/*
GitHub's search API returns at most searchLimit results per query, so the date
range is walked in windows and any window that overflows is split in half.
A single day that still overflows is returned truncated: there is no smaller
unit to split on with a date-only merged: qualifier.
*/
const (
	apiURL      = "https://api.github.com"
	searchLimit = 1000
	windowDays  = 7
	retries     = 4
	bodyLimit   = 400
	dayFormat   = "2006-01-02"
	day         = 24 * time.Hour
)

const searchQuery = `
query($q: String!, $cursor: String) {
  search(query: $q, type: ISSUE, first: 50, after: $cursor) {
    issueCount
    pageInfo { hasNextPage endCursor }
    nodes { ... on PullRequest {
      number title createdAt mergedAt additions deletions headRefOid baseRefName
      author { login __typename }
      mergedBy { login }
      reviews(first: 50) { nodes {
        author { login __typename }
        state submittedAt body
        commit { oid }
        comments { totalCount }
      } }
    } }
  }
}`

type Actor struct {
	Login string `json:"login"`
	Type  string `json:"__typename,omitempty"`
}

type Review struct {
	Author      *Actor    `json:"author"`
	State       string    `json:"state"`
	SubmittedAt time.Time `json:"submittedAt"`
	Body        string    `json:"body"`
	Commit      *struct {
		Oid string `json:"oid"`
	} `json:"commit"`
	Comments struct {
		TotalCount int `json:"totalCount"`
	} `json:"comments"`
}

type PR struct {
	Number      int       `json:"number"`
	Title       string    `json:"title"`
	CreatedAt   time.Time `json:"createdAt"`
	MergedAt    time.Time `json:"mergedAt"`
	Additions   int       `json:"additions"`
	Deletions   int       `json:"deletions"`
	HeadRefOid  string    `json:"headRefOid"`
	BaseRefName string    `json:"baseRefName"`
	Author      *Actor    `json:"author"`
	MergedBy    *Actor    `json:"mergedBy"`
	Reviews     []Review  `json:"reviews"`
}

// searchNode is a PR as GraphQL returns it, with reviews one level deeper.
type searchNode struct {
	PR
	Reviews struct {
		Nodes []Review `json:"nodes"`
	} `json:"reviews"`
}

type searchPage struct {
	IssueCount int `json:"issueCount"`
	PageInfo   struct {
		HasNextPage bool   `json:"hasNextPage"`
		EndCursor   string `json:"endCursor"`
	} `json:"pageInfo"`
	Nodes []searchNode `json:"nodes"`
}

type window struct{ start, end time.Time }

type Client struct {
	token string
	http  *http.Client
}

// NewClient takes the token from the environment, then from the gh CLI.
func NewClient() (*Client, error) {
	for _, name := range []string{"GH_TOKEN", "GITHUB_TOKEN"} {
		if token := os.Getenv(name); token != "" {
			return &Client{token: token, http: &http.Client{Timeout: time.Minute}}, nil
		}
	}
	out, err := exec.Command("gh", "auth", "token").Output()
	if err != nil {
		return nil, fmt.Errorf("failed to find a GitHub token (set GH_TOKEN or sign in with gh): %w", err)
	}
	return &Client{token: strings.TrimSpace(string(out)), http: &http.Client{Timeout: time.Minute}}, nil
}

func (c *Client) do(method, url string, body []byte) ([]byte, error) {
	req, err := http.NewRequest(method, url, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("failed to build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("User-Agent", "repo-inspector")
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to send request: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("failed to read response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub returned %s: %s", resp.Status, apiMessage(data))
	}
	return data, nil
}

// apiMessage prefers the message field of GitHub's JSON error body.
func apiMessage(data []byte) string {
	var body struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(data, &body) == nil && body.Message != "" {
		return body.Message
	}
	line, _, _ := strings.Cut(strings.TrimSpace(string(data)), "\n")
	return line
}

// CheckRepo exists because search returns zero results for a repository that
// is missing or unreadable, which would otherwise look like an idle one.
func (c *Client) CheckRepo(repo string) error {
	if _, err := c.do(http.MethodGet, apiURL+"/repos/"+repo, nil); err != nil {
		return fmt.Errorf("failed to read repository %s: %w", repo, err)
	}
	return nil
}

func (c *Client) search(query, cursor string) (*searchPage, error) {
	vars := map[string]any{"q": query}
	if cursor != "" {
		vars["cursor"] = cursor
	}
	body, err := json.Marshal(map[string]any{"query": searchQuery, "variables": vars})
	if err != nil {
		return nil, fmt.Errorf("failed to encode query: %w", err)
	}
	var last error
	for i := 0; i < retries; i++ {
		page, err := c.searchOnce(body)
		if err == nil {
			return page, nil
		}
		last = err
		time.Sleep(time.Duration(i+1) * time.Second)
	}
	return nil, fmt.Errorf("failed to search for %q: %w", query, last)
}

func (c *Client) searchOnce(body []byte) (*searchPage, error) {
	data, err := c.do(http.MethodPost, apiURL+"/graphql", body)
	if err != nil {
		return nil, err
	}
	var out struct {
		Data struct {
			Search searchPage `json:"search"`
		} `json:"data"`
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, fmt.Errorf("failed to decode response: %w", err)
	}
	if len(out.Errors) > 0 {
		return nil, fmt.Errorf("GraphQL error: %s", out.Errors[0].Message)
	}
	return &out.Data.Search, nil
}

func windows(since, until time.Time) []window {
	var out []window
	for start := since; !start.After(until); {
		end := start.Add((windowDays - 1) * day)
		if end.After(until) {
			end = until
		}
		out = append(out, window{start, end})
		start = end.Add(day)
	}
	return out
}

func flatten(node searchNode) PR {
	pr := node.PR
	pr.Reviews = node.Reviews.Nodes
	for i := range pr.Reviews {
		if len(pr.Reviews[i].Body) > bodyLimit {
			pr.Reviews[i].Body = pr.Reviews[i].Body[:bodyLimit]
		}
	}
	return pr
}

// fetchWindow reports overflow when the window holds more than the search cap
// and can still be split.
func (c *Client) fetchWindow(repo string, w window) (prs []PR, overflow bool, err error) {
	query := fmt.Sprintf("repo:%s is:pr is:merged merged:%s..%s", repo, w.start.Format(dayFormat), w.end.Format(dayFormat))
	cursor := ""
	for {
		page, err := c.search(query, cursor)
		if err != nil {
			return nil, false, err
		}
		if page.IssueCount > searchLimit && w.start.Before(w.end) {
			return nil, true, nil
		}
		for _, node := range page.Nodes {
			if node.Number != 0 {
				prs = append(prs, flatten(node))
			}
		}
		if !page.PageInfo.HasNextPage {
			return prs, false, nil
		}
		cursor = page.PageInfo.EndCursor
	}
}

func (c *Client) FetchMerged(repo string, since, until time.Time) ([]PR, error) {
	stack := windows(since, until)
	seen := map[int]bool{}
	var prs []PR
	for len(stack) > 0 {
		w := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		found, overflow, err := c.fetchWindow(repo, w)
		if err != nil {
			return nil, err
		}
		if overflow {
			mid := w.start.Add(w.end.Sub(w.start) / 2).Truncate(day)
			stack = append(stack, window{w.start, mid}, window{mid.Add(day), w.end})
			continue
		}
		for _, pr := range found {
			if !seen[pr.Number] {
				seen[pr.Number] = true
				prs = append(prs, pr)
			}
		}
	}
	return prs, nil
}

func cachePath(out, repo string, since, until time.Time) string {
	name := fmt.Sprintf("prs__%s__%s__%s.jsonl", strings.ReplaceAll(repo, "/", "__"), since.Format(dayFormat), until.Format(dayFormat))
	return filepath.Join(out, name)
}

func readCache(path string) ([]PR, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var prs []PR
	dec := json.NewDecoder(bufio.NewReader(f))
	for dec.More() {
		var pr PR
		if err := dec.Decode(&pr); err != nil {
			return nil, fmt.Errorf("failed to decode cache %s: %w", path, err)
		}
		prs = append(prs, pr)
	}
	return prs, nil
}

func writeCache(path string, prs []PR) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, pr := range prs {
		if err := enc.Encode(pr); err != nil {
			return fmt.Errorf("failed to encode PR %d: %w", pr.Number, err)
		}
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		return fmt.Errorf("failed to write cache: %w", err)
	}
	return nil
}

// LoadOrFetch reuses cached PR data for the same repository and dates, so a
// rerun makes no API calls unless refresh is set.
func (c *Client) LoadOrFetch(repo string, since, until time.Time, out string, refresh bool) ([]PR, error) {
	path := cachePath(out, repo, since, until)
	if !refresh {
		if prs, err := readCache(path); err == nil {
			return prs, nil
		} else if !os.IsNotExist(err) {
			return nil, err
		}
	}
	prs, err := c.FetchMerged(repo, since, until)
	if err != nil {
		return nil, err
	}
	return prs, writeCache(path, prs)
}
