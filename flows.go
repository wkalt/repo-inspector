package main

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

const (
	topApprovers = 8
	topAuthors   = 10
	otherName    = "Other"
	dataMarker   = "__DATA__"
)

//go:embed flows.template.html
var flowsTemplate string

// FlowData is the shape the page script reads. Each edge is
// [approver index, author index, approvals, empty approvals].
type FlowData struct {
	Weeks     []string   `json:"weeks"`
	Approvers []string   `json:"approvers"`
	Authors   []string   `json:"authors"`
	Edges     [][][4]int `json:"edges"`
}

func monday(t time.Time) time.Time {
	d := t.UTC().Truncate(day)
	return d.Add(-time.Duration((int(d.Weekday())+6)%7) * day)
}

func weekList(since, until time.Time) []time.Time {
	var weeks []time.Time
	for w := monday(since); !w.After(until); w = w.Add(7 * day) {
		weeks = append(weeks, w)
	}
	return weeks
}

// names returns the top accounts followed by the catch-all bucket, and each
// name's position.
func names(counts map[string]int, limit int) ([]string, map[string]int) {
	var list []string
	for _, c := range ranked(counts, limit) {
		list = append(list, c.Name)
	}
	list = append(list, otherName)
	index := map[string]int{}
	for i, name := range list {
		index[name] = i
	}
	return list, index
}

func position(index map[string]int, name string) int {
	if i, ok := index[name]; ok {
		return i
	}
	return index[otherName]
}

func BuildFlows(prs []PR, since, until time.Time) FlowData {
	weeks := weekList(since, until)
	weekIndex := map[time.Time]int{}
	for i, w := range weeks {
		weekIndex[w] = i
	}
	type placed struct {
		week int
		a    Approval
	}
	var all []placed
	byApprover, byAuthor := map[string]int{}, map[string]int{}
	for _, pr := range prs {
		for _, a := range approvalsOf(pr) {
			w, ok := weekIndex[monday(a.At)]
			if !ok {
				continue
			}
			all = append(all, placed{w, a})
			byApprover[a.Approver]++
			byAuthor[a.Author]++
		}
	}
	approvers, ai := names(byApprover, topApprovers)
	authors, bi := names(byAuthor, topAuthors)
	cells := make([]map[[2]int][2]int, len(weeks))
	for i := range cells {
		cells[i] = map[[2]int][2]int{}
	}
	for _, p := range all {
		key := [2]int{position(ai, p.a.Approver), position(bi, p.a.Author)}
		cell := cells[p.week][key]
		cell[0]++
		if p.a.Empty {
			cell[1]++
		}
		cells[p.week][key] = cell
	}
	data := FlowData{Approvers: approvers, Authors: authors, Edges: make([][][4]int, len(weeks))}
	for i, w := range weeks {
		data.Weeks = append(data.Weeks, w.Format(dayFormat))
		data.Edges[i] = sortedEdges(cells[i])
	}
	return data
}

func sortedEdges(cells map[[2]int][2]int) [][4]int {
	edges := make([][4]int, 0, len(cells))
	for key, cell := range cells {
		edges = append(edges, [4]int{key[0], key[1], cell[0], cell[1]})
	}
	sort.Slice(edges, func(i, j int) bool {
		if edges[i][0] != edges[j][0] {
			return edges[i][0] < edges[j][0]
		}
		return edges[i][1] < edges[j][1]
	})
	return edges
}

// WriteFlowsPage embeds the data in the page. "</" is escaped so no
// repository or account name can close the script tag.
func WriteFlowsPage(data map[string]FlowData, order []string, path string) error {
	var b strings.Builder
	b.WriteString("{")
	for i, repo := range order {
		key, _ := json.Marshal(repo)
		value, err := json.Marshal(data[repo])
		if err != nil {
			return fmt.Errorf("failed to encode flows for %s: %w", repo, err)
		}
		if i > 0 {
			b.WriteString(",")
		}
		b.Write(key)
		b.WriteString(":")
		b.Write(value)
	}
	b.WriteString("}")
	payload := strings.ReplaceAll(b.String(), "</", `<\/`)
	page := strings.Replace(flowsTemplate, dataMarker, payload, 1)
	if err := os.WriteFile(path, []byte(page), 0o644); err != nil {
		return fmt.Errorf("failed to write flows page: %w", err)
	}
	return nil
}
