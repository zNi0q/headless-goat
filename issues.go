package main

import (
	"bytes"
	"errors"
	"fmt"
	"strings"

	"github.com/zNi0q/headless-goat/internal/project"
	"github.com/zNi0q/headless-goat/internal/report"
	"github.com/zNi0q/headless-goat/internal/script"
)

func siteBugIssue(r Result, proj *project.Project, base string) (title, body string) {
	title = fmt.Sprintf("[goat] %s fails: %s", r.Path, report.Clip(report.Redact(r.Step.Text), 80))
	var b bytes.Buffer
	fmt.Fprintf(&b, "goat test **%s** failed against `%s`.\n\n", r.Path, base)
	fmt.Fprintf(&b, "Failing step (line %d):\n```\n%s\n```\n", r.Step.Line, report.Redact(r.Step.Text))
	fmt.Fprintf(&b, "Error:\n```\n%s\n```\n", r.Err)
	if len(r.Passed) > 0 {
		fmt.Fprintf(&b, "Steps that passed before it:\n```\n%s\n```\n", strings.Join(r.Passed, "\n"))
	}
	fmt.Fprintf(&b, "\nReproduce: `cd %s && goat %s`", proj.Name(), r.Path)
	return title, b.String()
}

func crashIssue(r Result, proj *project.Project) (title, body string) {
	var c *crashError
	errors.As(r.Err, &c)
	title = "[goat] crash: " + report.Clip(fmt.Sprint(c.val), 90)
	body = fmt.Sprintf("goat panicked in project **%s**, %s line %d:\n```\n%s\n```\n\nPanic: `%v`\n```\n%s\n```",
		proj.Name(), r.Path, r.Step.Line, report.Redact(r.Step.Text), c.val, c.stack)
	return title, body
}

func requestIssue(u *script.UnknownError, line, path string, proj *project.Project) (title, body string) {
	title = fmt.Sprintf("[goat] request: %s %q", u.Kind, u.Name)
	body = fmt.Sprintf("A test in project **%s** uses a %s goat doesn't have yet.\n\n%s:\n```\n%s\n```",
		proj.Name(), u.Kind, path, report.Redact(line))
	return title, body
}

func missingIssue(feature string, r Result, proj *project.Project) (title, body string) {
	title = "[goat] request: js " + report.Clip(feature, 80)
	body = fmt.Sprintf("Page JS in project **%s** needs `%s`, which goat doesn't implement yet, so %s can't pass.\n\nWhat goat saw:\n```\n%s\n```",
		proj.Name(), feature, r.Path, r.Err)
	return title, body
}
