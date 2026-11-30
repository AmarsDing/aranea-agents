package main

import (
	"context"
	"strings"
	"testing"
)

func TestTeamDefinitionsCompileAsSafeLinearGraphs(t *testing.T) {
	available := make(map[string]bool, len(workerDepartments))
	for slug := range workerDepartments {
		available["ccgs-"+slug+"__general"] = true
	}
	minimal := minimalTeamDefinitions()
	full := fullTeamDefinitions()
	if len(minimal) != 2 || len(full) != 12 {
		t.Fatalf("team counts = %d minimal, %d full", len(minimal), len(full))
	}
	if err := validateTeamDefinitions(context.Background(), allTeamDefinitions(), available); err != nil {
		t.Fatal(err)
	}
	if err := validateTeamPackSpecs(allTeamDefinitions()); err != nil {
		t.Fatal(err)
	}
}

func TestTeamDefinitionsRejectGovernanceDuplicateAndMissingAgents(t *testing.T) {
	available := make(map[string]bool, len(workerDepartments))
	for slug := range workerDepartments {
		available["ccgs-"+slug+"__general"] = true
	}
	tests := []struct {
		name string
		edit func(*teamDefinition)
		want string
	}{
		{name: "governance", edit: func(d *teamDefinition) { d.Stages[0].Agent = "producer" }, want: "governance role"},
		{name: "duplicate", edit: func(d *teamDefinition) { d.Stages[1].Agent = d.Stages[0].Agent }, want: "repeats worker"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			defs := minimalTeamDefinitions()[:1]
			tc.edit(&defs[0])
			err := validateTeamDefinitions(context.Background(), defs, available)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("error = %v, want %q", err, tc.want)
			}
		})
	}
	defs := minimalTeamDefinitions()[:1]
	delete(available, "ccgs-systems-designer__general")
	if err := validateTeamDefinitions(context.Background(), defs, available); err == nil || !strings.Contains(err.Error(), "unavailable agent") {
		t.Fatalf("missing agent error = %v", err)
	}
}

func TestReleaseAndLiveOpsPromptsDisableExternalSideEffects(t *testing.T) {
	for _, def := range allTeamDefinitions() {
		if def.Source != "team-release" && def.Source != "team-live-ops" {
			continue
		}
		for _, stage := range def.Stages {
			prompt := renderStagePrompt(def, stage)
			for _, forbidden := range []string{"do not create git tags", "push commits", "deploy", "publish", "contact players", "send external messages"} {
				if !strings.Contains(prompt, forbidden) {
					t.Errorf("team %s prompt missing %q", def.Key, forbidden)
				}
			}
		}
	}
}

func TestTeamLoweringRecordsCoverNineWorkflows(t *testing.T) {
	records := teamLoweringRecords()
	if len(records) != 9 {
		t.Fatalf("lowering records = %d, want 9", len(records))
	}
	generated := 0
	for _, record := range records {
		generated += len(record.Generated)
	}
	if generated != 14 {
		t.Fatalf("generated team mappings = %d, want 14", generated)
	}
}
