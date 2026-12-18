package main

import (
	"context"
	"flag"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/nichidori/redm/internal/redmineapi"
)

const issuePageSize = 25

var CommandIssue = Command{
	Name:        "issue",
	Description: "List, show, or update issues",
	Usage:       "redm issue [options]\n       redm issue <id>\n       redm issue <id> update",
	Setup: func(fs *flag.FlagSet, s *state) func() error {
		var (
			project      string
			status       string
			allAssignees bool
			page         int
		)

		fs.StringVar(&project, "p", "", "Filter by project ID or name")
		fs.StringVar(&status, "s", "", "Filter by status ID or name")
		fs.BoolVar(&allAssignees, "a", false, "Show issues for all assignees")
		fs.IntVar(&page, "page", 1, "Page number (25 issues per page)")

		return func() error {
			if s.config == nil {
				return fmt.Errorf("not logged in")
			}

			args := fs.Args()
			if len(args) == 0 {
				return listIssues(s, project, status, allAssignees, page)
			}

			issueID, err := strconv.Atoi(args[0])
			if err != nil {
				return fmt.Errorf("invalid issue ID: %s", args[0])
			}

			switch {
			case len(args) == 1:
				return showIssue(s, issueID)
			case len(args) == 2 && args[1] == "update":
				return runIssueUpdate(s, issueID)
			default:
				return fmt.Errorf("usage: redm issue [<issue-id> [update]]")
			}
		}
	},
}

func listIssues(s *state, project, status string, allAssignees bool, page int) error {
	if page < 1 {
		return fmt.Errorf("page must be 1 or greater")
	}

	var filterProjectID int
	if project != "" {
		if id, err := strconv.Atoi(project); err == nil {
			filterProjectID = id
		} else {
			projects, err := s.client.GetProjects(context.Background(), 0, 100)
			if err != nil {
				return fmt.Errorf("failed to fetch projects: %w", err)
			}
			found := false
			for _, p := range projects.Projects {
				if strings.EqualFold(p.Name, project) {
					filterProjectID = p.ID
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("project not found: %s", project)
			}
		}
	}

	var filterStatusID string
	if status != "" {
		if _, err := strconv.Atoi(status); err == nil {
			filterStatusID = status
		} else {
			statuses, err := s.client.GetIssueStatuses(context.Background())
			if err != nil {
				return fmt.Errorf("failed to fetch issue statuses: %w", err)
			}
			found := false
			for _, st := range statuses.IssueStatuses {
				if strings.EqualFold(st.Name, status) {
					filterStatusID = strconv.Itoa(st.ID)
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("status not found: %s", status)
			}
		}
	}

	filterAssignedToID := "me"
	if allAssignees {
		filterAssignedToID = ""
	}

	resp, err := s.client.GetIssues(context.Background(), redmineapi.IssueFilter{
		ProjectID:    filterProjectID,
		AssignedToID: filterAssignedToID,
		StatusID:     filterStatusID,
		Offset:       (page - 1) * issuePageSize,
		Limit:        issuePageSize,
	})
	if err != nil {
		return fmt.Errorf("failed to fetch issues: %w", err)
	}

	if len(resp.Issues) == 0 {
		fmt.Println("No issues found.")
		return nil
	}

	issues := resp.Issues
	cols := []Column{
		NewColumn("ID", 4, func(i int) string { return strconv.Itoa(issues[i].ID) }),
		NewColumn("Project", 16, func(i int) string { return issues[i].Project.Name }),
		NewColumn("Subject", 40, func(i int) string { return issues[i].Subject }),
		NewColumn("Tracker", 12, func(i int) string { return issues[i].Tracker.Name }),
		NewColumn("Assignee", 12, func(i int) string {
			if issues[i].AssignedTo == nil {
				return ""
			}
			return issues[i].AssignedTo.Name
		}),
		NewColumn("Start Date", 12, func(i int) string { return issues[i].StartDate }),
		NewColumn("Due Date", 12, func(i int) string { return issues[i].DueDate }),
		NewColumn("Status", 12, func(i int) string { return issues[i].Status.Name }),
		NewColumn("Progress", 15, func(i int) string { return FormatProgressBar(issues[i].DoneRatio) }),
	}
	PrintTable(cols, len(issues))

	return nil
}

func showIssue(s *state, issueID int) error {
	issue, err := s.client.GetIssue(context.Background(), issueID)
	if err != nil {
		return fmt.Errorf("failed to fetch issue: %w", err)
	}

	parent := ""
	if issue.Parent != nil {
		parent = fmt.Sprintf("#%d", issue.Parent.ID)
	}

	fields := []Field{
		{"ID", strconv.Itoa(issue.ID)},
		{"Project", issue.Project.Name},
		{"Tracker", issue.Tracker.Name},
		{"Status", issue.Status.Name},
		{"Priority", issue.Priority.Name},
		{"Author", issue.Author.Name},
		{"Assignee", formatIDName(issue.AssignedTo)},
		{"Category", formatIDName(issue.Category)},
		{"Fixed Version", formatIDName(issue.FixedVersion)},
		{"Parent", parent},
		{"Subject", issue.Subject},
		{"Start Date", issue.StartDate},
		{"Due Date", issue.DueDate},
		{"Progress", fmt.Sprintf("%d%%", issue.DoneRatio)},
		{"Estimated Hours", formatHours(issue.EstimatedHours)},
		{"Private", strconv.FormatBool(issue.IsPrivate)},
		{"Created", formatDateTime(issue.CreatedOn)},
		{"Updated", formatDateTime(issue.UpdatedOn)},
		{"Closed", formatDateTimePtr(issue.ClosedOn)},
		{"Description", issue.Description},
	}
	PrintFields(fields)

	if len(issue.CustomFields) > 0 {
		fmt.Println()
		fmt.Println("Custom Fields:")
		custom := make([]Field, 0, len(issue.CustomFields))
		for _, cf := range issue.CustomFields {
			custom = append(custom, Field{"  " + cf.Name, formatCustomFieldValue(cf.Value)})
		}
		PrintFields(custom)
	}

	return nil
}

func formatIDName(v *redmineapi.IDName) string {
	if v == nil {
		return ""
	}
	return v.Name
}

func formatHours(h *float64) string {
	if h == nil {
		return ""
	}
	return strconv.FormatFloat(*h, 'f', -1, 64)
}

func formatDateTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format("2006-01-02 15:04:05")
}

func formatDateTimePtr(t *time.Time) string {
	if t == nil {
		return ""
	}
	return formatDateTime(*t)
}

func formatCustomFieldValue(v any) string {
	switch val := v.(type) {
	case nil:
		return ""
	case []any:
		parts := make([]string, 0, len(val))
		for _, item := range val {
			parts = append(parts, fmt.Sprintf("%v", item))
		}
		return strings.Join(parts, ", ")
	default:
		return fmt.Sprintf("%v", val)
	}
}
