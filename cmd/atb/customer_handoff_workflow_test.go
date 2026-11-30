// SPDX-License-Identifier: MIT
package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/pcguest/atb/v2/internal/bundle"
	"github.com/pcguest/atb/v2/internal/event"
	"github.com/pcguest/atb/v2/internal/trust"
	verifypkg "github.com/pcguest/atb/v2/internal/verify"
)

func TestCustomerHandoffWorkflow(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping customer handoff workflow in short mode")
	}

	repoRoot := repoRootForInstalledBinarySmoke(t)
	binaryPath := buildInstalledBinary(t, repoRoot)
	senderDir := t.TempDir()
	recipientDir := t.TempDir()
	passwordEnv := []string{"ATB_PASSWORD=shared-review-secret"}

	runCLI(t, binaryPath, senderDir, "init")

	first := runCLIJSON[mutationResult](
		t,
		binaryPath,
		senderDir,
		"append",
		"agent.run",
		"--data",
		`{"workflow":"claims-triage","customer":"acme","ticket_id":"handoff-204"}`,
		"--format",
		"json",
	)
	if first.EventType != "agent.run" || first.Sequence != 1 {
		t.Fatalf("unexpected first handoff event: %+v", first)
	}

	second := runCLIJSON[mutationResult](
		t,
		binaryPath,
		senderDir,
		"append",
		"workflow.decision",
		"--data",
		`{"action":"route_to_manual_review","reason":"confidence_below_threshold","customer":"acme"}`,
		"--format",
		"json",
	)
	if second.EventType != "workflow.decision" || second.Sequence != 2 {
		t.Fatalf("unexpected second handoff event: %+v", second)
	}

	snapshot := runCLIJSON[mutationResult](
		t,
		binaryPath,
		senderDir,
		"snapshot",
		"customer.handoff",
		"--format",
		"json",
	)
	if snapshot.EventType != event.TypeSnapshot {
		t.Fatalf("unexpected handoff snapshot: %+v", snapshot)
	}

	senderVerify := runCLIJSON[verifypkg.VerifierReport](t, binaryPath, senderDir, "verify", "--format", "json")
	if senderVerify.BundlePath != bundle.DefaultPath() {
		t.Fatalf("unexpected sender verify bundle path: got %q want %q", senderVerify.BundlePath, bundle.DefaultPath())
	}
	if senderVerify.ProfileID != "" || senderVerify.Pass || len(senderVerify.Failures) != 0 {
		t.Fatalf("unexpected sender verify result: %+v", senderVerify)
	}

	senderTrust := runCLIJSONExpectExitCode[verifypkg.TrustReport](t, exitSuccess, binaryPath, senderDir, "trust-report", "--format", "json")
	if senderTrust.Pass {
		t.Fatalf("unexpected sender trust report: %+v", senderTrust)
	}
	if senderTrust.ProfileID != "" {
		t.Fatalf("expected no matched profile, got %+v", senderTrust)
	}
	if senderTrust.Chain.RecordCount != 4 {
		t.Fatalf("unexpected sender trust chain length: got %d want 4", senderTrust.Chain.RecordCount)
	}

	encryptedRelativePath := filepath.Join("handoff", "acme-review.atb.enc")
	evidenceRelativePath := filepath.Join("handoff", "acme-review-evidence.zip")
	runCLIWithEnv(
		t,
		binaryPath,
		senderDir,
		passwordEnv,
		"encrypt",
		bundle.DefaultPath(),
		"--output",
		encryptedRelativePath,
	)
	runCLI(
		t,
		binaryPath,
		senderDir,
		"export",
		"--format",
		"compliance",
		"--output",
		evidenceRelativePath,
	)

	encryptedBytes, err := os.ReadFile(filepath.Join(senderDir, encryptedRelativePath))
	if err != nil {
		t.Fatalf("read encrypted handoff bundle: %v", err)
	}
	if bytes.Contains(encryptedBytes, []byte("claims-triage")) {
		t.Fatalf("expected encrypted handoff artefact to avoid plaintext event payloads")
	}

	zr, err := zip.OpenReader(filepath.Join(senderDir, evidenceRelativePath))
	if err != nil {
		t.Fatalf("open handoff evidence zip: %v", err)
	}
	defer zr.Close()

	requiredEntries := []string{
		"evidence/reports/trust-report.json",
		"evidence/reports/verify.json",
		"evidence/docs/specification/bundle-v1.md",
	}
	for _, entry := range requiredEntries {
		if !containsString(zipNames(zr.File), entry) {
			t.Fatalf("missing handoff evidence entry %q", entry)
		}
	}

	var exportedTrustReport trust.Report
	if err := json.Unmarshal(readZipFile(t, zr.File, "evidence/reports/trust-report.json"), &exportedTrustReport); err != nil {
		t.Fatalf("decode handoff trust report: %v", err)
	}
	if exportedTrustReport.Status != trust.StatusNotEvaluated || exportedTrustReport.Gate.Status != trust.StatusNotEvaluated {
		t.Fatalf("unexpected exported handoff trust report: %+v", exportedTrustReport)
	}

	recipientEncryptedPath := filepath.Join(recipientDir, "incoming", "acme-review.atb.enc")
	if err := copyTestFile(filepath.Join(senderDir, encryptedRelativePath), recipientEncryptedPath); err != nil {
		t.Fatalf("copy encrypted handoff artefact: %v", err)
	}

	recipientBundleRelativePath := filepath.Join("review", "acme-review.atb")
	runCLIWithEnv(
		t,
		binaryPath,
		recipientDir,
		passwordEnv,
		"decrypt",
		filepath.Join("incoming", "acme-review.atb.enc"),
		"--output",
		recipientBundleRelativePath,
	)

	recipientVerify := runCLIJSON[verifypkg.VerifierReport](
		t,
		binaryPath,
		recipientDir,
		"verify",
		recipientBundleRelativePath,
		"--format",
		"json",
	)
	if recipientVerify.BundlePath != recipientBundleRelativePath {
		t.Fatalf("unexpected recipient verify bundle path: got %q want %q", recipientVerify.BundlePath, recipientBundleRelativePath)
	}
	if recipientVerify.ProfileID != "" || recipientVerify.Pass || len(recipientVerify.Failures) != 0 {
		t.Fatalf("unexpected recipient verify result: %+v", recipientVerify)
	}

	recipientTrust := runCLIJSONExpectExitCode[verifypkg.TrustReport](
		t,
		exitSuccess,
		binaryPath,
		recipientDir,
		"trust-report",
		recipientBundleRelativePath,
		"--format",
		"json",
	)
	if recipientTrust.Pass {
		t.Fatalf("unexpected recipient trust report: %+v", recipientTrust)
	}
	if recipientTrust.ProfileID != "" {
		t.Fatalf("expected no matched profile, got %+v", recipientTrust)
	}
	if recipientTrust.Chain.RecordCount != 4 {
		t.Fatalf("unexpected recipient trust chain length: got %d want 4", recipientTrust.Chain.RecordCount)
	}

	receivedBundle, err := bundle.Load(filepath.Join(recipientDir, recipientBundleRelativePath))
	if err != nil {
		t.Fatalf("load recipient bundle: %v", err)
	}
	if len(receivedBundle.Records) != 4 {
		t.Fatalf("unexpected recipient bundle length: got %d want 4", len(receivedBundle.Records))
	}
	last := receivedBundle.Records[len(receivedBundle.Records)-1]
	if last.Event.Type != event.TypeSnapshot {
		t.Fatalf("unexpected recipient final event type: %q", last.Event.Type)
	}
}

func copyTestFile(src string, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dst), 0750); err != nil { // #nosec G301 -- test helper creates private temp dirs
		return err
	}
	return os.WriteFile(dst, data, 0600)
}
