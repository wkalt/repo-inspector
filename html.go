package main

import (
	_ "embed"
	"fmt"
	"html/template"
	"strings"
)

//go:embed report.template.html
var reportTemplate string

type reportPage struct {
	Title  string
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

// RenderHTML relies on html/template escaping, since repository and account
// names come from GitHub.
func RenderHTML(reports []RepoReport) (string, error) {
	funcs := template.FuncMap{"numeric": isNumeric, "numericColumn": numericColumn}
	tmpl, err := template.New("report").Funcs(funcs).Parse(reportTemplate)
	if err != nil {
		return "", fmt.Errorf("failed to parse report template: %w", err)
	}
	var b strings.Builder
	if err := tmpl.Execute(&b, reportPage{reportTitle, reports, methodNotes}); err != nil {
		return "", fmt.Errorf("failed to render report: %w", err)
	}
	return b.String(), nil
}
