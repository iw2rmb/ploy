package logs

import (
	"encoding/json"
	"fmt"
	"strings"
)

type healEvent struct {
	fileChangeRows           string
	timestamp                string
	headline                 string
	prompt                   string
	summary                  string
	detail                   string
	stream                   string
	detailMarkdown           string
	commandStart, commandEnd int
	codex                    bool
	flow, execution          string
	index                    int
	part, parts              int
	fragment                 string
	itemID, itemEvent        string
	label                    string
}

func decodeHealEvent(line string) (healEvent, bool) {
	var wire struct {
		Kind           string
		At             string
		RunID          string `json:"run_id"`
		Status         string
		ExecutionLabel string `json:"execution_label"`
		Stream         string
		Summary        string
		Detail         json.RawMessage
		Part, Parts    int
		Failure        struct{ Message string }
		Step           *struct {
			Flow       string
			Index      int
			Type       string
			Status     string
			ExitCode   *int `json:"exit_code"`
			Error      struct{ Message string }
			Descriptor struct {
				Primary      string   `json:"primary_text"`
				Details      []string `json:"detail_text"`
				FinalSummary []string `json:"final_summary_details"`
			}
		}
	}
	if err := json.Unmarshal([]byte(line), &wire); err != nil {
		return healEvent{}, false
	}
	event := healEvent{timestamp: wire.At}
	var failure string
	switch wire.Kind {
	case "run_started", "run_resumed", "run_finished":
		event.headline = strings.TrimSpace(strings.Join([]string{wire.Kind, wire.RunID, wire.Status}, " "))
		failure = wire.Failure.Message
	case "step_output":
		if wire.Step == nil || wire.Step.Type == "" || len(wire.Detail) == 0 {
			return healEvent{}, false
		}
		label := fmt.Sprintf("%s[%d] %s", wire.Step.Flow, wire.Step.Index, wire.Step.Type)
		if wire.ExecutionLabel != "" {
			label += " " + wire.ExecutionLabel
		}
		if wire.Summary != "" {
			event.headline = label
			event.summary = wire.Summary
		}
		detail := string(wire.Detail)
		if wire.Detail[0] == '"' {
			if err := json.Unmarshal(wire.Detail, &detail); err != nil {
				return healEvent{}, false
			}
		}
		if wire.Step.Type == "codex" {
			event.codex = true
			event.flow, event.index, event.execution = wire.Step.Flow, wire.Step.Index, wire.ExecutionLabel
			event.label = label
			event.part, event.parts = wire.Part, wire.Parts
			if event.part > 0 {
				event.fragment = detail
			}
		}
		if wire.Parts > 0 {
			label += fmt.Sprintf(" [%d/%d]", wire.Part, wire.Parts)
		} else if wire.Part > 0 {
			label += fmt.Sprintf(" [%d]", wire.Part)
		}
		event.stream = wire.Stream
		event.detail = label + " " + detail
		if event.codex && event.part == 0 && wire.Detail[0] == '{' {
			event.setCodexItem(wire.Detail)
		}
	case "step_started", "step_finished":
		step := wire.Step
		if step == nil || step.Type == "" {
			return healEvent{}, false
		}
		event.headline = fmt.Sprintf("%s[%d] %s %s", step.Flow, step.Index, step.Type, step.Status)
		summary := step.Descriptor.Primary
		if wire.Kind == "step_finished" {
			if step.ExitCode != nil {
				summary = fmt.Sprintf("exit %d", *step.ExitCode)
			} else if len(step.Descriptor.FinalSummary) > 0 {
				summary = strings.Join(step.Descriptor.FinalSummary, " ")
			}
		}
		if summary != "" {
			event.headline += " " + summary
		}
		switch step.Type {
		case "codex", "claude", "crush", "nessy":
			if wire.Kind == "step_started" {
				event.prompt = strings.Join(step.Descriptor.Details, "\n")
			}
		}
		failure = step.Error.Message
	default:
		return healEvent{}, false
	}
	if failure != "" {
		event.headline += "\n" + failure
	}
	return event, true
}

func (e *healEvent) setCodexItem(raw []byte) bool {
	var payload struct {
		Type string
		Item struct {
			Changes                         []fileChange
			ID, Type, Command, Status, Text string
			Output                          string `json:"aggregated_output"`
		}
	}
	if err := json.Unmarshal(raw, &payload); err != nil || payload.Item.Type == "" {
		return false
	}
	if payload.Type != "item.started" && payload.Type != "item.completed" {
		return false
	}
	item := payload.Item
	e.itemID, e.itemEvent = item.ID, payload.Type
	header := e.label + " " + item.Type
	switch item.Type {
	case "command_execution":
		e.commandStart = len(header) + 1
		e.commandEnd = e.commandStart + len(item.Command)
		body := item.Output
		if payload.Type == "item.started" {
			body = item.Status
		}
		e.detail = header + "\n" + item.Command + "\n" + body
	case "file_change":
		e.detail = header
		e.fileChangeRows = renderFileChanges(item.Changes)
	case "reasoning":
		e.detail = header
		e.detailMarkdown = item.Text
	default:
		e.detail = e.label + " " + string(raw)
	}
	return true
}
