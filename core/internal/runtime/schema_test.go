package runtime

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestNormalizeSchemaHandlesUnionsAndStrictObjects(t *testing.T) {
	raw := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"nullable": map[string]any{
				"description": "optional string",
				"anyOf": []any{
					map[string]any{"type": "string"},
					map[string]any{"type": "null"},
				},
			},
			"typeArray": map[string]any{
				"type": []any{"integer", "null"},
			},
			"unionObj": map[string]any{
				"oneOf": []any{
					map[string]any{"type": "object", "properties": map[string]any{"a": map[string]string{"type": "string"}}},
					map[string]any{"type": "object", "properties": map[string]any{"b": map[string]any{"type": "boolean"}}},
				},
			},
			"bareArray": map[string]any{
				"type": "array",
			},
		},
		"required": []string{"nullable", "nonexistent", "nullable"},
	}

	got := NormalizeSchema(raw, true)
	props := got["properties"].(map[string]any)

	nullable := props["nullable"].(map[string]any)
	if nullable["type"] != "string" || nullable["description"] != "optional string" || nullable["anyOf"] != nil {
		t.Fatalf("nullable not flattened: %+v", nullable)
	}
	if typeArr := props["typeArray"].(map[string]any); typeArr["type"] != "integer" {
		t.Fatalf("type array not flattened: %+v", typeArr)
	}
	unionObj := props["unionObj"].(map[string]any)
	unionProps := unionObj["properties"].(map[string]any)
	if unionObj["type"] != "object" || unionObj["oneOf"] != nil || unionProps["a"] == nil || unionProps["b"] == nil {
		t.Fatalf("object union not merged: %+v", unionObj)
	}
	bareArr := props["bareArray"].(map[string]any)
	if items, ok := bareArr["items"].(map[string]any); !ok || items["type"] != "string" {
		t.Fatalf("array missing default items: %+v", bareArr)
	}
	req := got["required"].([]string)
	if !slices.Equal(req, []string{"nullable"}) {
		t.Fatalf("required not cleaned: %+v", req)
	}
	if got["additionalProperties"] != false {
		t.Fatalf("strict additionalProperties missing: %+v", got)
	}
	// Mutating normalized output must not mutate raw input.
	nullable["type"] = "number"
	if orig := raw["properties"].(map[string]any)["nullable"].(map[string]any); orig["anyOf"] == nil {
		t.Fatal("input schema was mutated")
	}
}

func TestMinimalToolsExposeOnlyApplicableCapabilities(t *testing.T) {
	noop := func(string, json.RawMessage) (string, error) { return "{}", nil }
	names := func(team *Team) []string {
		var out []string
		for _, tool := range team.Tools() {
			out = append(out, tool.Name)
		}
		return out
	}

	soloNoDir := &Team{MinimalTools: true, Call: noop}
	gotSolo := names(soloNoDir)
	if !slices.Equal(gotSolo, []string{"tomo_ask_user"}) {
		t.Fatalf("solo direct chat without workdir exposed extra tools: %v", gotSolo)
	}

	withDirAndTeam := &Team{
		MinimalTools: true, HasWorkDir: true, CanDelegate: true,
		CanVerify: true, CanHandoff: true, HasTasks: true, HasCheckpoint: true,
		Call: noop,
	}
	gotTeam := names(withDirAndTeam)
	if slices.Contains(gotTeam, "tomo_retry") || slices.Contains(gotTeam, "tomo_send") || slices.Contains(gotTeam, "tomo_terminal") {
		t.Fatalf("unexpected tools exposed when not needed: %v", gotTeam)
	}
	for _, want := range []string{"tomo_files", "tomo_delegate", "tomo_tasks", "tomo_verify", "tomo_checkpoint", "tomo_handoff", "tomo_ask_user"} {
		if !slices.Contains(gotTeam, want) {
			t.Fatalf("missing expected tool %s in %v", want, gotTeam)
		}
	}
}
