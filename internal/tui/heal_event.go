package tui

import (
	"encoding/json"
	"fmt"
	"strings"
)

type healEvent struct {
	timestamp string
	headline  string
	prompt    string
}

func decodeHealEvent(line string) (healEvent, bool) {
	var wire struct {
		Kind    string
		At      string
		RunID   string `json:"run_id"`
		Status  string
		Failure struct{ Message string }
		Step    *struct {
			Flow       string
			Index      int
			Type       string
			Status     string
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
	case "step_started", "step_finished":
		step := wire.Step
		if step == nil || step.Type == "" {
			return healEvent{}, false
		}
		event.headline = fmt.Sprintf("%s[%d] %s %s", step.Flow, step.Index, step.Type, step.Status)
		summary := step.Descriptor.Primary
		if wire.Kind == "step_finished" && len(step.Descriptor.FinalSummary) > 0 {
			summary = strings.Join(step.Descriptor.FinalSummary, " ")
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
