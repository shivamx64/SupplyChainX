package scan

import (
	"github.com/google/uuid"

	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/database"
)

type Status string

const (
	StatusPending            Status = "PENDING"
	StatusRunning            Status = "RUNNING"
	StatusCompleted          Status = "COMPLETED"
	StatusPartiallyCompleted Status = "PARTIALLY_COMPLETED"
	StatusFailed             Status = "FAILED"
	StatusCancelled          Status = "CANCELLED"
)

type Stage string

const (
	StageCloning               Stage = "CLONING"
	StageAnalyzing             Stage = "ANALYZING"
	StageSBOMGeneration        Stage = "SBOM_GENERATION"
	StageVulnerabilityScanning Stage = "VULNERABILITY_SCANNING"
	StageImageBuild            Stage = "IMAGE_BUILD"
	StageImageScanning         Stage = "IMAGE_SCANNING"
	StageSignatureVerification Stage = "SIGNATURE_VERIFICATION"
	StagePolicyEvaluation      Stage = "POLICY_EVALUATION"
	StageAIAnalysis            Stage = "AI_ANALYSIS"
	StageReportGeneration      Stage = "REPORT_GENERATION"
)

type StageStatus string

const (
	StagePending   StageStatus = "PENDING"
	StageRunning   StageStatus = "RUNNING"
	StageSucceeded StageStatus = "SUCCEEDED"
	StageFailed    StageStatus = "FAILED"
	StageSkipped   StageStatus = "SKIPPED"
	StageCancelled StageStatus = "CANCELLED"
)

type StageDefinition struct {
	Stage    Stage
	Required bool
}

// StageDefinitions is the fixed Phase 1 pipeline order. Optional stages are
// skipped when their preconditions are not met; they are not failures.
var StageDefinitions = []StageDefinition{
	{Stage: StageCloning, Required: true},
	{Stage: StageAnalyzing, Required: true},
	{Stage: StageSBOMGeneration, Required: true},
	{Stage: StageVulnerabilityScanning, Required: true},
	{Stage: StageImageBuild, Required: false},
	{Stage: StageImageScanning, Required: false},
	{Stage: StageSignatureVerification, Required: false},
	{Stage: StagePolicyEvaluation, Required: true},
	{Stage: StageAIAnalysis, Required: false},
	{Stage: StageReportGeneration, Required: true},
}

func NewStages(scanID uuid.UUID) []database.ScanStage {
	stages := make([]database.ScanStage, 0, len(StageDefinitions))
	for i, def := range StageDefinitions {
		stages = append(stages, database.ScanStage{
			ID:          uuid.New(),
			ScanID:      scanID,
			Position:    i,
			Stage:       string(def.Stage),
			Status:      string(StagePending),
			Attempt:     0,
			MaxAttempts: 2,
			Required:    def.Required,
		})
	}
	return stages
}

func ValidScanTransition(from, to Status) bool {
	switch from {
	case StatusPending:
		return to == StatusRunning || to == StatusCancelled
	case StatusRunning:
		return to == StatusCompleted || to == StatusPartiallyCompleted ||
			to == StatusFailed || to == StatusCancelled
	default:
		return false
	}
}

func ValidStageTransition(from, to StageStatus) bool {
	switch from {
	case StagePending:
		return to == StageRunning || to == StageSkipped || to == StageCancelled
	case StageRunning:
		return to == StageSucceeded || to == StagePending || to == StageFailed || to == StageCancelled
	default:
		return false
	}
}

func IsTerminalScanStatus(status Status) bool {
	switch status {
	case StatusCompleted, StatusPartiallyCompleted, StatusFailed, StatusCancelled:
		return true
	default:
		return false
	}
}

func IsTerminalStageStatus(status StageStatus) bool {
	switch status {
	case StageSucceeded, StageFailed, StageSkipped, StageCancelled:
		return true
	default:
		return false
	}
}
