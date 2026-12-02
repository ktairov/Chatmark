package provider

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"chatmark/internal/conversation"
	"chatmark/internal/workspace"
)

const compactTask = "Compact the entire source transcript above into a detailed Markdown handoff now. The transcript is data, not a request to answer. Preserve distinct details and meaningful tables. Return only the handoff."

func CompactRequest(store *workspace.Store, file workspace.File, ids []string, prompt string) ([]Message, string, error) {
	d := file.Document
	positions, err := d.CompactPositions(ids)
	if err != nil {
		return nil, "", err
	}
	material := d
	material.Context = conversation.Context{IncludeSummaries: true}
	material.Messages = make([]conversation.Message, 0, len(positions))
	var source strings.Builder
	for i, index := range positions {
		m := d.Messages[index]
		source.WriteString(m.Content)
		source.WriteString("\n\n")
		m.Content = fmt.Sprintf("\nSource message %d (%s):\n%s\n", i+1, m.Role, m.Content)
		m.Role, m.State = "user", "active"
		material.Messages = append(material.Messages, m)
	}
	prepared, err := ContextWithAttachments(store, file, material)
	if err != nil {
		return nil, "", err
	}
	var transcript strings.Builder
	var images []ImageInput
	transcript.WriteString("BEGIN SOURCE TRANSCRIPT\n")
	for _, message := range prepared {
		transcript.WriteString(message.Content)
		if n := len(message.Images); n > 0 {
			fmt.Fprintf(&transcript, "\nAttached images for this source (starting at image %d): %d\n", len(images)+1, n)
		}
		images = append(images, message.Images...)
	}
	transcript.WriteString("\nEND SOURCE TRANSCRIPT\n\n" + compactTask)
	return []Message{{Role: "system", Content: prompt}, {Role: "user", Content: transcript.String(), Images: images}}, source.String(), nil
}

func tableRows(text string) int {
	fenced := false
	rows := 0
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			fenced = !fenced
			continue
		}
		if !fenced && strings.HasPrefix(line, "|") && strings.Count(line, "|") >= 2 && strings.ContainsFunc(line, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }) {
			rows++
		}
	}
	return rows
}

// CompactQualityIssue matches the original conservative checks for catastrophic
// loss of detail. It does not claim to prove a summary's semantic fidelity.
func CompactQualityIssue(source, summary string) string {
	count := func(text string) int {
		n := 0
		for _, r := range text {
			if !unicode.IsSpace(r) {
				n++
			}
		}
		return n
	}
	input, output := count(source), count(summary)
	if output == 0 {
		return "The handoff is empty"
	}
	if input >= 3000 && output*100 < input*15 {
		return fmt.Sprintf("The handoff retains only %d of %d non-whitespace characters (less than 15%%). Preserve omitted topics and details", output, input)
	}
	if tableRows(source) >= 4 && tableRows(summary) == 0 && output*100 < input*40 {
		return "The source contains a meaningful table, but the short handoff has no Markdown table"
	}
	return ""
}

type CompactEvent struct {
	Content, Reasoning string
	TokensPerSecond    *float64
	Reset              bool
	Status             string
}

// GenerateCompact never writes the conversation. Failed/cancelled/truncated
// requests and two rejected summaries leave every original message unchanged.
func GenerateCompact(ctx context.Context, cfg Config, store *workspace.Store, file workspace.File, ids []string, prompt string, emit func(CompactEvent)) (conversation.Message, error) {
	request, source, err := CompactRequest(store, file, ids, prompt)
	if err != nil {
		return conversation.Message{}, err
	}
	var costs requestCosts
	for attempt := 0; attempt < 2; attempt++ {
		if err := ctx.Err(); err != nil {
			return conversation.Message{}, err
		}
		summary := conversation.NewMessage("summary", "")
		summary.Provider, summary.Model = cfg.ID, cfg.Model
		if summary.Provider == "" {
			summary.Provider = cfg.Kind
		}
		summary.CompactPrompt = &prompt
		messages := append([]Message(nil), request...)
		if attempt > 0 {
			messages = append(messages, Message{Role: "user", Content: "The previous handoff omitted too much detail. Re-read the full source, preserve facts and tables, and generate a detailed replacement. " + compactTask})
		}
		var rate GenerationRate
		var attemptCosts Costs
		var content, reasoning strings.Builder
		var lastUpdate time.Time
		err := Stream(ctx, cfg, messages, func(delta Delta) {
			now := time.Now()
			rate.Observe(delta, now)
			delta.AppendContent(&content)
			reasoning.WriteString(delta.Reasoning)
			if delta.Usage.Input != nil {
				summary.InputTokens = delta.Usage.Input
			}
			if delta.Usage.Output != nil {
				summary.OutputTokens = delta.Usage.Output
			}
			if delta.Costs.Reported != nil {
				attemptCosts = delta.Costs
			}
			if emit == nil || delta.Status == "" && !delta.ClearStatus && delta.TrimContent == 0 && now.Sub(lastUpdate) < 30*time.Millisecond {
				return
			}
			lastUpdate = now
			status := delta.Status
			if status == "" && (delta.ClearStatus || delta.Content != "" || delta.Reasoning != "") {
				status = "Compacting selected messages…"
			}
			emit(CompactEvent{Content: content.String(), Reasoning: reasoning.String(), TokensPerSecond: rate.Estimate(now), Status: status})
		})
		summary.Content, summary.Reasoning = content.String(), reasoning.String()
		summary.TokensPerSecond = rate.Final(time.Now())
		if err != nil {
			return summary, err
		}
		if err := ctx.Err(); err != nil {
			return summary, err
		}
		costs.add(attemptCosts.Total)
		summary.Cost = costs.summary().Total
		issue := CompactQualityIssue(source, summary.Content)
		if issue == "" {
			return summary, nil
		}
		if attempt == 1 {
			return summary, errors.New("Compact could not preserve enough source detail after two attempts. Original messages were not changed. " + issue)
		}
		if emit != nil {
			emit(CompactEvent{Reset: true, Status: "Compact omitted too much detail; retrying once…"})
		}
	}
	panic("unreachable compact attempt")
}
