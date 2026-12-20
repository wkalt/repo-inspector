package main

import (
	_ "embed"
	"fmt"
	"html/template"
	"strings"
)

/*
The report is one self-contained page: the charts read a JSON payload, and the
tables are rendered ahead of time. The page shell is filled by plain marker
replacement because it is mostly script, which html/template would escape.
*/
const (
	dataMarker     = "__DATA__"
	tablesMarker   = "__TABLES__"
	verdictsMarker = "__VERDICTS__"
)

//go:embed page.template.html
var pageTemplate string

//go:embed tables.template.html
var tablesTemplate string

type tablesData struct {
	Repos  []RepoReport
	Method []string
}

// isNumeric marks cells to right-align: counts, percentages and missing values.
func isNumeric(cell string) bool {
	if cell == notAvailable {
		return true
	}
	return cell != "" && cell[0] >= '0' && cell[0] <= '9'
}

// numericColumn aligns a header with its column, judged by the first row.
func numericColumn(t Table, col int) bool {
	return len(t.Rows) > 0 && col < len(t.Rows[0]) && isNumeric(t.Rows[0][col])
}

// renderBlock relies on html/template escaping, since repository and account
// names come from GitHub.
func renderBlock(name string, reports []RepoReport) (string, error) {
	funcs := template.FuncMap{"numeric": isNumeric, "numericColumn": numericColumn}
	tmpl, err := template.New("tables").Funcs(funcs).Parse(tablesTemplate)
	if err != nil {
		return "", fmt.Errorf("failed to parse tables template: %w", err)
	}
	var b strings.Builder
	if err := tmpl.ExecuteTemplate(&b, name, tablesData{reports, methodNotes}); err != nil {
		return "", fmt.Errorf("failed to render %s: %w", name, err)
	}
	return b.String(), nil
}

/*
RenderHTML fills the markers in the reverse of their order in the page. Each
replacement takes the first occurrence, so text inserted for a later marker
can never be mistaken for an earlier one.
*/
func RenderHTML(reports []RepoReport, flows map[string]FlowData) (string, error) {
	order := make([]string, len(reports))
	for i, r := range reports {
		order[i] = r.Repo
	}
	payload, err := flowsPayload(flows, order)
	if err != nil {
		return "", err
	}
	tables, err := renderBlock("tables", reports)
	if err != nil {
		return "", err
	}
	verdicts, err := renderBlock("verdicts", reports)
	if err != nil {
		return "", err
	}
	page := strings.Replace(pageTemplate, dataMarker, payload, 1)
	page = strings.Replace(page, tablesMarker, tables, 1)
	return strings.Replace(page, verdictsMarker, verdicts, 1), nil
}
