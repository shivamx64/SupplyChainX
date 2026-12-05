package tests

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/shivamx64/secure-software-delivery-platform/backend/internal/jobs"
)

func TestQueueClaimCompleteRetryAndFinalize(t *testing.T) {
	truncate(t)
	client := newClient(t)
	client.register("queue@example.com", "correct horse battery staple")
	client.login("queue@example.com", "correct horse battery staple")
	repoID := client.createRepository("https://github.com/acme/queue-app")
	scan := client.createScan(repoID, "queue-scan-key")
	scanID := scan["id"].(string)

	ctx := context.Background()
	queue := jobs.NewQueue(testApp.Store, testApp.Logger, testApp.Metrics)

	claim, err := queue.Claim(ctx)
	if err != nil {
		t.Fatalf("claim cloning: %v", err)
	}
	if claim.Stage != "CLONING" || claim.Attempt != 1 || !claim.Required {
		t.Fatalf("unexpected claim: %+v", claim)
	}
	if err := queue.Heartbeat(ctx, claim); err != nil {
		t.Fatalf("heartbeat: %v", err)
	}
	if err := queue.CompleteStage(ctx, claim, json.RawMessage(`{"files":3}`)); err != nil {
		t.Fatalf("complete cloning: %v", err)
	}

	scanState := getScan(t, client, scanID)
	if scanState["status"] != "RUNNING" || scanState["current_stage"] != "ANALYZING" {
		t.Fatalf("scan after cloning = %v %v", scanState["status"], scanState["current_stage"])
	}

	claim, err = queue.Claim(ctx)
	if err != nil || claim.Stage != "ANALYZING" || claim.Attempt != 1 {
		t.Fatalf("claim analyzing: %+v %v", claim, err)
	}
	if err := queue.FailStage(ctx, claim, "TEST_ERROR", "synthetic failure"); err != nil {
		t.Fatalf("fail analyzing: %v", err)
	}
	stage := findStage(t, client, scanID, "ANALYZING")
	if stage["status"] != "PENDING" || stage["attempt"].(float64) != 1 {
		t.Fatalf("retry stage state = %v", stage)
	}

	claim, err = queue.Claim(ctx)
	if err != nil || claim.Stage != "ANALYZING" || claim.Attempt != 2 {
		t.Fatalf("claim analyzing retry: %+v %v", claim, err)
	}
	if err := queue.FailStage(ctx, claim, "TEST_ERROR", "synthetic failure"); err != nil {
		t.Fatalf("fail analyzing retry: %v", err)
	}
	stage = findStage(t, client, scanID, "ANALYZING")
	if stage["status"] != "FAILED" {
		t.Fatalf("analyzing status = %v", stage["status"])
	}
	scanState = getScan(t, client, scanID)
	if scanState["current_stage"] != "SBOM_GENERATION" {
		t.Fatalf("scan current stage = %v", scanState["current_stage"])
	}

	required := map[string]bool{
		"SBOM_GENERATION":        true,
		"VULNERABILITY_SCANNING": true,
		"POLICY_EVALUATION":      true,
		"REPORT_GENERATION":      true,
	}
	for i := 0; i < 8; i++ {
		claim, err = queue.Claim(ctx)
		if err != nil {
			t.Fatalf("claim stage %d: %v", i, err)
		}
		if required[claim.Stage] {
			if err := queue.CompleteStage(ctx, claim, nil); err != nil {
				t.Fatalf("complete %s: %v", claim.Stage, err)
			}
		} else {
			if err := queue.SkipStage(ctx, claim, "optional stage not enabled in Phase 1"); err != nil {
				t.Fatalf("skip %s: %v", claim.Stage, err)
			}
		}
	}
	if _, err := queue.Claim(ctx); !errors.Is(err, jobs.ErrNoClaim) {
		t.Fatalf("expected no claim, got %v", err)
	}

	scanState = getScan(t, client, scanID)
	if scanState["status"] != "FAILED" {
		t.Fatalf("final scan status = %v", scanState["status"])
	}
	if scanState["finished_at"] == nil {
		t.Fatal("final scan has no finished_at")
	}
	if scanState["current_stage"] != "COMPLETED" {
		t.Fatalf("final current_stage = %v", scanState["current_stage"])
	}
}

func TestQueueRequeuesStaleLease(t *testing.T) {
	truncate(t)
	client := newClient(t)
	client.register("stale@example.com", "correct horse battery staple")
	client.login("stale@example.com", "correct horse battery staple")
	repoID := client.createRepository("https://github.com/acme/stale-app")
	scan := client.createScan(repoID, "stale-scan-key")
	scanID := scan["id"].(string)

	ctx := context.Background()
	queue := jobs.NewQueue(testApp.Store, testApp.Logger, testApp.Metrics)
	claim, err := queue.Claim(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := testApp.Store.Pool.Exec(ctx, `
		UPDATE scan_stages SET heartbeat_at = now() - interval '10 minutes' WHERE id = $1
	`, claim.StageID); err != nil {
		t.Fatal(err)
	}
	requeued, err := queue.RequeueStale(ctx, time.Minute)
	if err != nil {
		t.Fatalf("requeue: %v", err)
	}
	if requeued != 1 {
		t.Fatalf("requeued = %d", requeued)
	}
	stage := findStage(t, client, scanID, "CLONING")
	if stage["status"] != "PENDING" {
		t.Fatalf("stage status = %v", stage["status"])
	}
}

func getScan(t *testing.T, client *testClient, scanID string) map[string]any {
	t.Helper()
	resp, body := client.do(http.MethodGet, "/api/v1/scans/"+scanID, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get scan status %d body %s", resp.StatusCode, body)
	}
	var scan map[string]any
	if err := json.Unmarshal(body, &scan); err != nil {
		t.Fatal(err)
	}
	return scan
}

func findStage(t *testing.T, client *testClient, scanID, stageName string) map[string]any {
	t.Helper()
	scan := getScan(t, client, scanID)
	for _, raw := range scan["stages"].([]any) {
		stage := raw.(map[string]any)
		if stage["stage"] == stageName {
			return stage
		}
	}
	t.Fatalf("stage %s not found", stageName)
	return nil
}
