package rp

import (
	"encoding/json"
	"testing"
)

// The fixture mirrors the shape of a real GET /mesocycles/:key payload —
// including the fields a clone must ignore (ids, sets, statuses, timestamps).
const cloneFixture = `{
  "id": 1240160,
  "key": "bhim6pbxto8p",
  "name": "Cycle 28: Powerbuilding",
  "days": 4,
  "unit": "lb",
  "microRirs": "32108",
  "sourceTemplateId": 96986,
  "weeks": [
    {"days": [
      {"id": 1, "label": "Monday", "exercises": [
        {"id": 11, "exerciseId": 221, "sets": [{"id": 1, "repsTarget": "11"}]},
        {"id": 12, "exerciseId": 17, "sets": []}
      ]},
      {"id": 2, "label": "Tuesday", "exercises": [
        {"id": 13, "exerciseId": 183, "sets": []}
      ]}
    ]},
    {"days": [{"id": 3, "label": "Monday", "exercises": [{"id": 14, "exerciseId": 99}]}]}
  ],
  "priorities": {
    "1": {"id": 10199440, "muscleGroupId": 1, "mgPriorityType": "grow"},
    "2": {"id": 10199441, "muscleGroupId": 2, "mgPriorityType": "emphasize"}
  }
}`

func decodeClone(t *testing.T, payload json.RawMessage) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(payload, &out); err != nil {
		t.Fatalf("payload is not valid JSON: %v", err)
	}
	return out
}

func TestBuildClonePayloadCopiesStructureAndSource(t *testing.T) {
	payload, err := BuildClonePayload(json.RawMessage(cloneFixture), CloneOptions{})
	if err != nil {
		t.Fatalf("BuildClonePayload: %v", err)
	}
	got := decodeClone(t, payload)

	if got["name"] != "Cycle 28: Powerbuilding" {
		t.Errorf("name = %v, want source name", got["name"])
	}
	if got["unit"] != "lb" {
		t.Errorf("unit = %v, want lb", got["unit"])
	}
	if got["weeks"] != float64(2) {
		t.Errorf("weeks = %v, want 2 (source week count)", got["weeks"])
	}
	if got["sourceMesoId"] != float64(1240160) {
		t.Errorf("sourceMesoId = %v, want 1240160", got["sourceMesoId"])
	}
	if got["sourceTemplateId"] != nil {
		t.Errorf("sourceTemplateId = %v, want nil (mutually exclusive with sourceMesoId)", got["sourceTemplateId"])
	}
	if got["sourceMesoMicroIndex"] != float64(0) {
		t.Errorf("sourceMesoMicroIndex = %v, want 0", got["sourceMesoMicroIndex"])
	}
	if got["getRecced"] != true {
		t.Errorf("getRecced = %v, want true by default", got["getRecced"])
	}
	if _, ok := got["microRirs"]; ok {
		t.Error("microRirs must not be sent: the new cycle inherits the source's progression")
	}

	days, ok := got["days"].([]any)
	if !ok || len(days) != 2 {
		t.Fatalf("days = %v, want 2 day objects", got["days"])
	}
	monday := days[0].(map[string]any)
	if monday["label"] != "Monday" {
		t.Errorf("day label = %v, want Monday", monday["label"])
	}
	exs := monday["exercises"].([]any)
	if len(exs) != 2 {
		t.Fatalf("monday exercises = %d, want 2", len(exs))
	}
	if exs[0].(map[string]any)["exerciseId"] != float64(221) {
		t.Errorf("first exerciseId = %v, want 221", exs[0])
	}
	// Only exerciseId travels; slot ids and set prescriptions must not.
	if len(exs[0].(map[string]any)) != 1 {
		t.Errorf("exercise entry carries extra keys: %v", exs[0])
	}
}

func TestBuildClonePayloadAppliesPriorityOverrides(t *testing.T) {
	payload, err := BuildClonePayload(json.RawMessage(cloneFixture), CloneOptions{
		Name:  "Cycle 29: Powerbuilding",
		Weeks: 5,
		Priorities: map[string]string{
			"1":      "emphasize", // chest up from grow
			"7":      "maintain",  // glutes added
			"glutes": "maintain",  // alias must resolve to the same key
		},
	})
	if err != nil {
		t.Fatalf("BuildClonePayload: %v", err)
	}
	got := decodeClone(t, payload)

	if got["name"] != "Cycle 29: Powerbuilding" {
		t.Errorf("name = %v", got["name"])
	}
	if got["weeks"] != float64(5) {
		t.Errorf("weeks = %v, want 5", got["weeks"])
	}

	pr := got["priorities"].(map[string]any)
	if len(pr) != 3 {
		t.Fatalf("priorities = %d entries, want 3 (chest, back, glutes)", len(pr))
	}
	if pr["1"].(map[string]any)["mgPriorityType"] != "emphasize" {
		t.Errorf("chest tier = %v, want emphasize", pr["1"])
	}
	if pr["2"].(map[string]any)["mgPriorityType"] != "emphasize" {
		t.Errorf("back tier = %v, want emphasize (unchanged from source)", pr["2"])
	}
	if pr["7"].(map[string]any)["mgPriorityType"] != "maintain" {
		t.Errorf("glutes tier = %v, want maintain", pr["7"])
	}
}

func TestBuildClonePayloadRejectsBadInput(t *testing.T) {
	cases := map[string]struct {
		source string
		opts   CloneOptions
	}{
		"no id":             {`{"name":"x","weeks":[{"days":[{"label":"Mon","exercises":[{"exerciseId":1}]}]}]}`, CloneOptions{}},
		"no weeks":          {`{"id":1,"name":"x","weeks":[]}`, CloneOptions{}},
		"week out of range": {cloneFixture, CloneOptions{SourceWeek: 9}},
		"empty slot":        {`{"id":1,"weeks":[{"days":[{"label":"Mon","exercises":[{}]}]}]}`, CloneOptions{}},
		"bad tier":          {cloneFixture, CloneOptions{Priorities: map[string]string{"1": "yuge"}}},
	}
	for name, tc := range cases {
		if _, err := BuildClonePayload(json.RawMessage(tc.source), tc.opts); err == nil {
			t.Errorf("%s: expected an error, got none", name)
		}
	}
}

func TestBuildClonePayloadSourceWeek(t *testing.T) {
	payload, err := BuildClonePayload(json.RawMessage(cloneFixture), CloneOptions{SourceWeek: 1})
	if err != nil {
		t.Fatalf("BuildClonePayload: %v", err)
	}
	got := decodeClone(t, payload)
	if got["sourceMesoMicroIndex"] != float64(1) {
		t.Errorf("sourceMesoMicroIndex = %v, want 1", got["sourceMesoMicroIndex"])
	}
	days := got["days"].([]any)
	if len(days) != 1 {
		t.Fatalf("days = %d, want 1 (week 2 has a single day)", len(days))
	}
	if days[0].(map[string]any)["exercises"].([]any)[0].(map[string]any)["exerciseId"] != float64(99) {
		t.Errorf("copied the wrong week's slot: %v", days[0])
	}
}
