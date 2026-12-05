package scan

import (
	"testing"

	"github.com/google/uuid"
)

func TestValidScanTransitions(t *testing.T) {
	valid := [][2]Status{
		{StatusPending, StatusRunning},
		{StatusPending, StatusCancelled},
		{StatusRunning, StatusCompleted},
		{StatusRunning, StatusPartiallyCompleted},
		{StatusRunning, StatusFailed},
		{StatusRunning, StatusCancelled},
	}
	for _, pair := range valid {
		if !ValidScanTransition(pair[0], pair[1]) {
			t.Fatalf("expected %s -> %s to be valid", pair[0], pair[1])
		}
	}
}

func TestInvalidScanTransitions(t *testing.T) {
	invalid := [][2]Status{
		{StatusPending, StatusCompleted},
		{StatusCompleted, StatusRunning},
		{StatusFailed, StatusRunning},
		{StatusCancelled, StatusPending},
		{StatusPartiallyCompleted, StatusCompleted},
		{StatusRunning, StatusPending},
	}
	for _, pair := range invalid {
		if ValidScanTransition(pair[0], pair[1]) {
			t.Fatalf("expected %s -> %s to be invalid", pair[0], pair[1])
		}
	}
}

func TestValidStageTransitions(t *testing.T) {
	valid := [][2]StageStatus{
		{StagePending, StageRunning},
		{StagePending, StageSkipped},
		{StagePending, StageCancelled},
		{StageRunning, StageSucceeded},
		{StageRunning, StagePending},
		{StageRunning, StageFailed},
		{StageRunning, StageCancelled},
	}
	for _, pair := range valid {
		if !ValidStageTransition(pair[0], pair[1]) {
			t.Fatalf("expected %s -> %s to be valid", pair[0], pair[1])
		}
	}

	invalid := [][2]StageStatus{
		{StageSucceeded, StageRunning},
		{StageFailed, StagePending},
		{StageSkipped, StageRunning},
		{StageRunning, StageSkipped},
	}
	for _, pair := range invalid {
		if ValidStageTransition(pair[0], pair[1]) {
			t.Fatalf("expected %s -> %s to be invalid", pair[0], pair[1])
		}
	}
}

func TestNewStagesOrderAndRequirements(t *testing.T) {
	scanID := uuid.New()
	stages := NewStages(scanID)
	if len(stages) != len(StageDefinitions) {
		t.Fatalf("stage count = %d", len(stages))
	}
	for i, stage := range stages {
		if stage.ScanID != scanID {
			t.Fatalf("stage %d has wrong scan id", i)
		}
		if stage.Stage != string(StageDefinitions[i].Stage) {
			t.Fatalf("stage %d = %s, want %s", i, stage.Stage, StageDefinitions[i].Stage)
		}
		if stage.Required != StageDefinitions[i].Required {
			t.Fatalf("stage %s required = %v", stage.Stage, stage.Required)
		}
		if stage.Status != string(StagePending) {
			t.Fatalf("stage %s status = %s", stage.Stage, stage.Status)
		}
	}
}

func TestTerminalStatuses(t *testing.T) {
	for _, status := range []Status{StatusCompleted, StatusPartiallyCompleted, StatusFailed, StatusCancelled} {
		if !IsTerminalScanStatus(status) {
			t.Fatalf("%s should be terminal", status)
		}
	}
	for _, status := range []Status{StatusPending, StatusRunning} {
		if IsTerminalScanStatus(status) {
			t.Fatalf("%s should not be terminal", status)
		}
	}
}
