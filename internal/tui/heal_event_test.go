package tui

import "testing"

func TestDecodeHealEvent(t *testing.T) {
	for _, tc := range []struct {
		name, line string
		want       healEvent
	}{
		{"agent prompt", `{"at":"2026-11-25T08:14:30Z","kind":"step_started","step":{"flow":"repair","index":2,"type":"codex","status":"running","descriptor":{"primary_text":"gpt:high","detail_text":["# Fix","\nRun tests."]}}}`, healEvent{"2026-11-25T08:14:30Z", "repair[2] codex running gpt:high", "# Fix\n\nRun tests."}},
		{"shell completion", `{"kind":"step_finished","step":{"flow":"main","index":0,"type":"shell","status":"failed","descriptor":{"primary_text":"make test","final_summary_details":["exit 2"]},"error":{"message":"command failed"}}}`, healEvent{headline: "main[0] shell failed exit 2\ncommand failed"}},
		{"run completion", `{"kind":"run_finished","run_id":"run-id","status":"failed","failure":{"message":"build failed"}}`, healEvent{headline: "run_finished run-id failed\nbuild failed"}},
		{"plain line", "[amata] starting amata run", healEvent{}},
		{"unknown JSON", `{"kind":"other"}`, healEvent{}},
		{"missing step", `{"kind":"step_started"}`, healEvent{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := decodeHealEvent(tc.line)
			if got != tc.want || ok != (tc.want.headline != "") {
				t.Fatalf("decodeHealEvent() = %+v, %v, want %+v", got, ok, tc.want)
			}
		})
	}
}
