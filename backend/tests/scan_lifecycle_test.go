package tests

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

func TestRepositoryValidationAndCRUD(t *testing.T) {
	truncate(t)
	client := newClient(t)
	client.register("repo@example.com", "correct horse battery staple")
	client.login("repo@example.com", "correct horse battery staple")

	resp, body := client.do(http.MethodPost, "/api/v1/repositories/validate", map[string]string{
		"url": "https://github.com/Acme/Widgets.git",
	}, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("validate status %d body %s", resp.StatusCode, body)
	}
	var parsed struct {
		Owner        string `json:"owner"`
		Name         string `json:"name"`
		CanonicalURL string `json:"canonical_url"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		t.Fatal(err)
	}
	if parsed.Owner != "Acme" || parsed.Name != "Widgets" || parsed.CanonicalURL != "https://github.com/Acme/Widgets" {
		t.Fatalf("unexpected validation: %s", body)
	}

	resp, body = client.do(http.MethodPost, "/api/v1/repositories/validate", map[string]string{
		"url": "http://github.com/acme/widgets",
	}, nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid URL status %d body %s", resp.StatusCode, body)
	}
	if code, _ := decodeError(t, body); code != "invalid_input" {
		t.Fatalf("invalid URL code = %q", code)
	}

	repoID := client.createRepository("https://github.com/acme/widgets")
	resp, body = client.do(http.MethodPost, "/api/v1/repositories", map[string]string{
		"url": "https://github.com/acme/widgets/",
	}, nil)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("duplicate repo status %d body %s", resp.StatusCode, body)
	}

	resp, body = client.do(http.MethodGet, "/api/v1/repositories", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), repoID) {
		t.Fatalf("list repositories status %d body %s", resp.StatusCode, body)
	}

	resp, body = client.do(http.MethodGet, "/api/v1/repositories/"+repoID, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get repository status %d body %s", resp.StatusCode, body)
	}

	other := newClient(t)
	other.register("other@example.com", "correct horse battery staple")
	other.login("other@example.com", "correct horse battery staple")
	resp, _ = other.do(http.MethodGet, "/api/v1/repositories/"+repoID, nil, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-user get status %d", resp.StatusCode)
	}
	resp, _ = other.do(http.MethodDelete, "/api/v1/repositories/"+repoID, nil, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-user delete status %d", resp.StatusCode)
	}

	resp, body = client.do(http.MethodDelete, "/api/v1/repositories/"+repoID, nil, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete repository status %d body %s", resp.StatusCode, body)
	}
	resp, _ = client.do(http.MethodGet, "/api/v1/repositories/"+repoID, nil, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("get deleted repository status %d", resp.StatusCode)
	}
}

func TestScanLifecycleIdempotencyAndCancellation(t *testing.T) {
	truncate(t)
	client := newClient(t)
	client.register("scan@example.com", "correct horse battery staple")
	client.login("scan@example.com", "correct horse battery staple")
	repoID := client.createRepository("https://github.com/acme/scan-app")

	resp, body := client.do(http.MethodPost, "/api/v1/scans", map[string]string{"repository_id": repoID}, nil)
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing idempotency key status %d body %s", resp.StatusCode, body)
	}
	if code, _ := decodeError(t, body); code != "idempotency_key_required" {
		t.Fatalf("missing idempotency code = %q", code)
	}

	created := client.createScan(repoID, "scan-key-1")
	scanID, _ := created["id"].(string)
	if scanID == "" {
		t.Fatalf("scan response has no id: %v", created)
	}
	if created["status"] != "PENDING" || created["current_stage"] != "CLONING" {
		t.Fatalf("unexpected scan state: %v", created)
	}
	stages, ok := created["stages"].([]any)
	if !ok || len(stages) != 10 {
		t.Fatalf("stage count = %v", created["stages"])
	}

	resp, body = client.do(http.MethodPost, "/api/v1/scans", map[string]string{"repository_id": repoID}, map[string]string{"Idempotency-Key": "scan-key-1"})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("idempotent replay status %d body %s", resp.StatusCode, body)
	}
	if resp.Header.Get("Idempotent-Replayed") != "true" {
		t.Fatalf("missing replay header")
	}
	var replay map[string]any
	if err := json.Unmarshal(body, &replay); err != nil {
		t.Fatal(err)
	}
	if replay["id"] != scanID {
		t.Fatalf("replay id = %v, want %s", replay["id"], scanID)
	}

	resp, body = client.do(http.MethodGet, "/api/v1/scans/"+scanID, nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get scan status %d body %s", resp.StatusCode, body)
	}

	resp, body = client.do(http.MethodGet, "/api/v1/scans?status=PENDING", nil, nil)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), scanID) {
		t.Fatalf("list scans status %d body %s", resp.StatusCode, body)
	}

	resp, body = client.do(http.MethodDelete, "/api/v1/repositories/"+repoID, nil, nil)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("delete repo with active scan status %d body %s", resp.StatusCode, body)
	}
	if code, _ := decodeError(t, body); code != "active_scans" {
		t.Fatalf("active scan code = %q", code)
	}

	resp, body = client.do(http.MethodPost, "/api/v1/scans/"+scanID+"/cancel", nil, nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("cancel scan status %d body %s", resp.StatusCode, body)
	}
	var cancelled map[string]any
	if err := json.Unmarshal(body, &cancelled); err != nil {
		t.Fatal(err)
	}
	if cancelled["status"] != "CANCELLED" {
		t.Fatalf("cancelled status = %v", cancelled["status"])
	}
	for _, stage := range cancelled["stages"].([]any) {
		stageMap := stage.(map[string]any)
		if stageMap["status"] != "CANCELLED" {
			t.Fatalf("stage %v status = %v", stageMap["stage"], stageMap["status"])
		}
	}

	resp, body = client.do(http.MethodPost, "/api/v1/scans/"+scanID+"/cancel", nil, nil)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("cancel terminal scan status %d body %s", resp.StatusCode, body)
	}
	if code, _ := decodeError(t, body); code != "invalid_state" {
		t.Fatalf("terminal cancel code = %q", code)
	}

	resp, body = client.do(http.MethodDelete, "/api/v1/repositories/"+repoID, nil, nil)
	if resp.StatusCode != http.StatusNoContent {
		t.Fatalf("delete repo after cancel status %d body %s", resp.StatusCode, body)
	}
}

func TestCrossUserScanIsolation(t *testing.T) {
	truncate(t)
	alice := newClient(t)
	alice.register("alice-scan@example.com", "correct horse battery staple")
	alice.login("alice-scan@example.com", "correct horse battery staple")
	repoID := alice.createRepository("https://github.com/acme/private-app")
	scan := alice.createScan(repoID, "alice-scan-key")
	scanID := scan["id"].(string)

	bob := newClient(t)
	bob.register("bob-scan@example.com", "correct horse battery staple")
	bob.login("bob-scan@example.com", "correct horse battery staple")

	resp, _ := bob.do(http.MethodGet, "/api/v1/scans/"+scanID, nil, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-user get scan status %d", resp.StatusCode)
	}
	resp, _ = bob.do(http.MethodPost, "/api/v1/scans/"+scanID+"/cancel", nil, nil)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-user cancel scan status %d", resp.StatusCode)
	}
	resp, _ = bob.do(http.MethodPost, "/api/v1/scans", map[string]string{"repository_id": repoID}, map[string]string{"Idempotency-Key": "bob-scan-key"})
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("cross-user create scan status %d", resp.StatusCode)
	}
}
