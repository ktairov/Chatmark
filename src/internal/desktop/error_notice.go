package desktop

import (
	"context"
	"errors"
	"io/fs"
	"net"
	"regexp"
	"strconv"
	"strings"

	"chatmark/internal/provider"
	"github.com/egoist/mygo/ui"
)

const errorToastID = "chatmark-error"

type errorNotice struct {
	resolved                            func() bool
	urgent                              bool
	title, reason, guidance, technical  string
	operation, provider, model, outcome string
	action                              string
	canAct                              func() bool
	act                                 func()
}

type noticeField struct{ label, value string }

func (n errorNotice) fields() []noticeField {
	var fields []noticeField
	for _, field := range []noticeField{{"Operation", n.operation}, {"Provider", n.provider}, {"Model", n.model}, {"Result", n.outcome}} {
		if field.value != "" {
			fields = append(fields, field)
		}
	}
	return fields
}

func (n errorNotice) hasDetails() bool { return n.technical != "" || len(n.fields()) > 0 }

var noticeHTTPStatus = regexp.MustCompile(`\bProvider returned HTTP ([0-9]{3})\b`)
var diagnosticURL = regexp.MustCompile(`https?://[^\s"'<>]+`)

// Keep short validation errors intact. Only recognized failures gain a more
// specific explanation; unknown diagnostics are never replaced with a guess.
func describeError(err error) errorNotice {
	raw := strings.TrimSpace(err.Error())
	first, rest, _ := strings.Cut(raw, "\n")
	n := errorNotice{title: strings.Join(strings.Fields(first), " "), technical: strings.TrimSpace(rest)}
	if len([]rune(n.title)) > 160 {
		n.title = string([]rune(n.title)[:160]) + "…"
		n.technical = raw
	}
	var network net.Error
	var pathError *fs.PathError
	fileError := errors.As(err, &pathError) || err == fs.ErrPermission || err == fs.ErrNotExist
	switch {
	case fileError && errors.Is(err, fs.ErrPermission):
		n.title, n.reason, n.guidance = "File access was denied", "The application does not have permission to access the file or folder.", "Check file and folder permissions, then try again."
	case fileError && errors.Is(err, fs.ErrNotExist):
		n.title, n.reason, n.guidance = "The file or folder was not found", "A required file or folder is missing.", "Check that the file and its folder still exist."
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &network) && network.Timeout(), strings.Contains(raw, "context deadline exceeded"):
		n.title, n.reason, n.guidance = "The operation timed out", "The operation did not finish within the allowed time.", "Try again. For model requests, check the provider timeout setting."
	case errors.Is(err, context.Canceled), raw == "context canceled", strings.HasSuffix(raw, ": context canceled"):
		n.title, n.reason, n.guidance = "The request was cancelled unexpectedly", "The operation ended before completion.", "Try again. If it keeps happening, copy the diagnostics."
	default:
		if match := noticeHTTPStatus.FindStringSubmatch(raw); len(match) > 0 {
			code, _ := strconv.Atoi(match[1])
			switch code {
			case 401, 403:
				n.title, n.reason, n.guidance = "Provider access was denied", "The provider rejected the request credentials or permissions.", "Check the provider connection, API key and account permissions."
			case 404:
				n.title, n.reason, n.guidance = "The model or endpoint was not found", "The provider could not find the requested model or endpoint.", "Check the model ID and provider base URL."
			case 429:
				n.title, n.reason, n.guidance = "The provider limit was reached", "The provider rejected the request because of a rate or quota limit.", "Wait before retrying, or check your provider quota."
			case 500, 502, 503, 504, 529:
				n.title, n.reason, n.guidance = "The provider is temporarily unavailable", "The provider could not complete the request.", "Try again in a moment."
			}
		} else if raw == "EOF" || strings.HasSuffix(raw, "unexpected EOF") || errors.As(err, &network) {
			n.title, n.reason, n.guidance = "The connection was interrupted", "The connection ended before the operation completed.", "Check your connection and try again."
		}
	}
	if n.reason != "" {
		n.technical = raw
	}
	if strings.Join(strings.Fields(n.technical), " ") == n.title {
		n.technical = ""
	}
	return n
}

// Use the same redacted text for display and clipboard diagnostics.
func (a *app) safeDiagnostic(text string) string {
	secrets := []string{a.config.APIKey, a.preferences.BraveSearchKey}
	for _, value := range a.config.Headers {
		secrets = append(secrets, value)
	}
	for _, connection := range a.preferences.Providers {
		secrets = append(secrets, connection.APIKey)
		for _, value := range connection.Headers {
			secrets = append(secrets, value)
		}
	}
	for _, secret := range secrets {
		if len(secret) >= 4 {
			text = strings.ReplaceAll(text, secret, "[redacted]")
		}
	}
	return diagnosticURL.ReplaceAllStringFunc(text, func(raw string) string {
		if safe := provider.ToolPreviewURL(raw); safe != "" {
			return safe
		}
		return "[URL omitted]"
	})
}

func (a *app) describeProblem(err error) errorNotice {
	// Preserve typed error classification before sanitizing any displayed fields.
	n := describeError(err)
	n.title, n.reason, n.technical = a.safeDiagnostic(n.title), a.safeDiagnostic(n.reason), a.safeDiagnostic(n.technical)
	return n
}

func (a *app) reportError(operation string, err error) {
	n := a.describeProblem(err)
	n.operation = operation
	a.status, a.problem, a.problemNotice = n.title, n.title, &n
}

func (a *app) publishProblem(c *ui.Context) {
	if a.problem == "" {
		return
	}
	notice := a.problemNotice
	if notice == nil || notice.title != a.problem {
		n := a.describeProblem(errors.New(a.problem))
		notice = &n
	}
	c.AddToast(ui.Toast{ID: errorToastID, Title: a.t(notice.title), Description: a.t(notice.reason), Data: *notice, Timeout: -1})
	a.problem, a.problemNotice = "", nil
}

func (a *app) providerLabel(id string) string {
	for _, connection := range a.preferences.Providers {
		if connection.ID == id && connection.Name != "" {
			return connection.Name
		}
	}
	return id
}

func (a *app) noticeDiagnostics(n errorNotice) string {
	lines := []string{a.t(n.title)}
	if n.reason != "" {
		lines = append(lines, a.t(n.reason))
	}
	for _, field := range n.fields() {
		lines = append(lines, a.t(field.label)+": "+a.noticeFieldValue(field))
	}
	if n.guidance != "" {
		lines = append(lines, a.t("Next step")+": "+a.t(n.guidance))
	}
	if n.technical != "" {
		lines = append(lines, a.t("Technical details")+":\n"+n.technical)
	}
	return a.safeDiagnostic(strings.Join(lines, "\n"))
}

func (a *app) reportReplySaveError(saveErr, requestErr error) {
	n := a.describeProblem(saveErr)
	if n.reason == "" {
		n.reason = n.title
	}
	n.technical = a.safeDiagnostic(saveErr.Error())
	n.title, n.operation, n.urgent = "Could not save the response", "Saving response", true
	if requestErr != nil {
		n.technical = a.safeDiagnostic(errors.Join(requestErr, saveErr).Error())
	}
	if n.guidance == "" {
		n.guidance = "Retry saving. If the chat changed externally, review the disk version first."
	}
	if len(a.pending) > 0 {
		n.outcome = "The reply is kept in memory. It has not been saved to disk."
		store, key := a.store, a.key()
		n.action = "Retry saving"
		n.resolved = func() bool { return a.store == store && a.key() == key && !a.busy && len(a.pending) == 0 }
		n.canAct = func() bool { return a.store == store && a.key() == key && !a.busy && len(a.pending) > 0 }
		n.act = func() {
			if n.canAct() {
				a.retry()
			}
		}
	}
	a.status, a.problem, a.problemNotice = n.title, n.title, &n
}

func (a *app) noticeFieldValue(field noticeField) string {
	if field.label == "Provider" || field.label == "Model" {
		return field.value
	}
	return a.t(field.value)
}
