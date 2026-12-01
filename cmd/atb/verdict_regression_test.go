// SPDX-License-Identifier: MIT
package main

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pcguest/atb/v2/internal/bundle"
	"github.com/pcguest/atb/v2/internal/event"
	"github.com/pcguest/atb/v2/internal/trust"
	verifypkg "github.com/pcguest/atb/v2/internal/verify"
)

// writeMixedSignatureBundle writes a bundle with one invalid earlier signature
// and one valid later signature. The chain remains intact, so only aggregate
// per-signature verification can detect the failure.
func TestTrustReportProfileFailureFailsEveryFormat(t *testing.T) {
	bundlePath := filepath.Join(t.TempDir(), "profile-fail.atb")
	b := newTestBundle(t)
	appendTestBundleEventWithOptions(t, b, event.TypeAIRequestReceived, map[string]any{
		"request_id":    "req-1",
		"actor_id_hash": "actor-hash",
		"purpose_tag":   "rag_answer",
	}, &bundle.AppendOptions{Timestamp: "2026-11-30T12:00:00Z"})
	if err := b.Save(bundlePath); err != nil {
		t.Fatalf("save bundle: %v", err)
	}

	for _, format := range []string{"text", "markdown", "json"} {
		t.Run(format, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := runTrustReport([]string{bundlePath, "--format", format}, &stdout, &stderr)
			if code != exitVerifyFailure {
				t.Fatalf("exit=%d want=%d stderr=%q", code, exitVerifyFailure, stderr.String())
			}
			out := stdout.String()
			if format == "text" && (strings.Contains(out, "Status:   PASS") || strings.Contains(out, "Gate:     PASS")) {
				t.Fatalf("profile failure rendered PASS:\n%s", out)
			}
			if format == "markdown" && (strings.Contains(out, "Verdict: **PASS**") || strings.Contains(out, "CI Gate: **PASS**")) {
				t.Fatalf("profile failure rendered PASS:\n%s", out)
			}
			if format == "json" {
				var report verifypkg.TrustReport
				if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
					t.Fatalf("decode trust report: %v", err)
				}
				if report.Pass {
					t.Fatalf("profile failure trust report pass=true: %+v", report)
				}
			}
		})
	}
}

func writeMixedSignatureBundle(t testing.TB, bundlePath string) {
	t.Helper()

	b := newTestBundle(t)
	appendTestBundleEventWithOptions(t, b, "agent.run", map[string]any{
		"workflow": "customer-handoff",
	}, &bundle.AppendOptions{Timestamp: "2026-11-30T12:00:00Z"})
	if err := b.Save(bundlePath); err != nil {
		t.Fatalf("save mixed signature bundle: %v", err)
	}

	keyPath := writeSignTestPrivateKey(t, t.TempDir())
	sign := func() {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if exitCode := runSign([]string{"--bundle", bundlePath, "--key", keyPath}, &stdout, &stderr); exitCode != exitSuccess {
			t.Fatalf("sign exit code = %d, want %d (stderr=%q)", exitCode, exitSuccess, stderr.String())
		}
	}

	sign()
	tampered, err := bundle.Load(bundlePath)
	if err != nil {
		t.Fatalf("load signed bundle: %v", err)
	}
	corrupted := false
	for i := range tampered.Records {
		if tampered.Records[i].Event.Type != event.TypeBundleSignature {
			continue
		}
		data, ok := tampered.Records[i].Event.Data.(map[string]any)
		if !ok {
			t.Fatalf("signature record data type = %T, want map[string]any", tampered.Records[i].Event.Data)
		}
		data["signature"] = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x7f}, ed25519.SignatureSize))
		corrupted = true
		break
	}
	if !corrupted {
		t.Fatal("no signature record to corrupt")
	}
	rehashTestBundle(t, tampered)
	if err := tampered.Save(bundlePath); err != nil {
		t.Fatalf("save tampered bundle: %v", err)
	}
	sign()
}

func TestTrustReportMixedSignatureAllFormats(t *testing.T) {
	bundlePath := filepath.Join(t.TempDir(), "mixed.atb")
	writeMixedSignatureBundle(t, bundlePath)

	t.Run("text", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := runTrustReport([]string{bundlePath, "--format", "text"}, &stdout, &stderr); code != exitIntegrityFailure {
			t.Fatalf("exit=%d want=%d stderr=%q", code, exitIntegrityFailure, stderr.String())
		}
		out := stdout.String()
		if strings.Contains(out, "Status:   PASS") || strings.Contains(out, "Gate:     PASS") {
			t.Fatalf("failed trust report rendered PASS:\n%s", out)
		}
		if !strings.Contains(out, "Status:   FAIL") {
			t.Fatalf("trust report missing FAIL status:\n%s", out)
		}
		if !strings.Contains(out, "Signature Verification") {
			t.Fatalf("trust report missing signature failure check:\n%s", out)
		}
	})

	t.Run("markdown", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := runTrustReport([]string{bundlePath, "--format", "markdown"}, &stdout, &stderr); code != exitIntegrityFailure {
			t.Fatalf("exit=%d want=%d stderr=%q", code, exitIntegrityFailure, stderr.String())
		}
		out := stdout.String()
		if strings.Contains(out, "Verdict: **PASS**") || strings.Contains(out, "CI Gate: **PASS**") {
			t.Fatalf("failed markdown trust report rendered PASS:\n%s", out)
		}
		if !strings.Contains(out, "Verdict: **FAIL**") {
			t.Fatalf("markdown trust report missing FAIL verdict:\n%s", out)
		}
	})

	t.Run("json", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		if code := runTrustReport([]string{bundlePath, "--format", "json"}, &stdout, &stderr); code != exitIntegrityFailure {
			t.Fatalf("exit=%d want=%d stderr=%q", code, exitIntegrityFailure, stderr.String())
		}
		var report verifypkg.TrustReport
		if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
			t.Fatalf("decode trust report: %v\n%s", err, stdout.String())
		}
		if report.Pass {
			t.Fatalf("mixed-signature trust report pass=true: %+v", report)
		}
		if report.ResidualRisk != "Critical" {
			t.Fatalf("mixed-signature trust report residual_risk = %q, want Critical", report.ResidualRisk)
		}
		if !containsStringValue(report.ResidualRiskDrivers, "signature_failure") {
			t.Fatalf("mixed-signature trust report missing signature_failure driver: %+v", report.ResidualRiskDrivers)
		}
	})
}

func TestVerifySnapshotObligationDrivesVerdictEverywhere(t *testing.T) {
	bundlePath := writeSnapshotMismatchBundle(t)

	t.Run("text", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := runVerify([]string{"--bundle", bundlePath, "--with-snapshot-check"}, &stdout, &stderr)
		if code != exitIntegrityFailure {
			t.Fatalf("exit=%d want=%d stderr=%q", code, exitIntegrityFailure, stderr.String())
		}
		out := stdout.String()
		for _, want := range []string{"snapshot_hash_mismatch at seq", "[CRITICAL FAIL]", "Verification: FAIL"} {
			if !strings.Contains(out, want) {
				t.Fatalf("text output missing %q:\n%s", want, out)
			}
		}
	})

	t.Run("stable json", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := runVerify([]string{"--bundle", bundlePath, "--with-snapshot-check", "--format", "json"}, &stdout, &stderr)
		if code != exitIntegrityFailure {
			t.Fatalf("exit=%d want=%d stderr=%q", code, exitIntegrityFailure, stderr.String())
		}
		var report verifypkg.VerifierReport
		if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
			t.Fatalf("decode stable report: %v", err)
		}
		if report.Pass || report.GateResult.Pass {
			t.Fatalf("snapshot failure produced pass=true report: %+v", report)
		}
		if !stableReportHasFailure(report, "snapshot_failure") {
			t.Fatalf("stable report missing snapshot_failure: %+v", report.Failures)
		}
		if !containsStringValue(report.ResidualRisk.Drivers, "snapshot_mismatch") {
			t.Fatalf("stable report missing snapshot_mismatch driver: %+v", report.ResidualRisk)
		}
	})

	t.Run("diagnostic json", func(t *testing.T) {
		var stdout, stderr bytes.Buffer
		code := runVerify([]string{"--bundle", bundlePath, "--with-snapshot-check", "--json"}, &stdout, &stderr)
		if code != exitIntegrityFailure {
			t.Fatalf("exit=%d want=%d stderr=%q", code, exitIntegrityFailure, stderr.String())
		}
		var report verifypkg.Report
		if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
			t.Fatalf("decode diagnostic report: %v", err)
		}
		if !report.SnapshotChecked || len(report.SnapshotFailures) == 0 {
			t.Fatalf("diagnostic report missing structured snapshot failure: %+v", report)
		}
		if report.SnapshotFailures[0].Sequence == 0 {
			t.Fatalf("snapshot failure missing sequence: %+v", report.SnapshotFailures)
		}
		if !containsStringValue(report.ResidualRisk.Drivers, "snapshot_mismatch") {
			t.Fatalf("diagnostic report missing snapshot_mismatch driver: %+v", report.ResidualRisk)
		}
	})

	var stdout, stderr bytes.Buffer
	if code := runVerify([]string{"--bundle", bundlePath, "--format", "json"}, &stdout, &stderr); code != exitSuccess {
		t.Fatalf("snapshot failure without requested check exited %d, want %d", code, exitSuccess)
	}
}

func TestVerifyRemoteAppliesSnapshotAndExpectedHead(t *testing.T) {
	snapshotBundle := writeSnapshotMismatchBundle(t)
	snapshotBody := bundleNDJSON(t, mustLoadBundle(t, snapshotBundle))
	snapshotUploader := &fakeS3Uploader{getBody: snapshotBody}
	setRemoteUploader(t, snapshotUploader)

	const snapshotURI = "s3://bucket/prefix/snapshot.atb"
	var stdout, stderr bytes.Buffer
	if code := runVerify([]string{"--remote", snapshotURI, "--with-snapshot-check", "--format", "json"}, &stdout, &stderr); code != exitIntegrityFailure {
		t.Fatalf("remote snapshot exit=%d want=%d stderr=%q", code, exitIntegrityFailure, stderr.String())
	}
	var remote remoteVerifyReport
	if err := json.Unmarshal(stdout.Bytes(), &remote); err != nil {
		t.Fatalf("decode remote report: %v", err)
	}
	if remote.Pass || !stableReportHasFailure(remote.VerifierReport, "snapshot_failure") {
		t.Fatalf("remote snapshot failure not reflected: %+v", remote.VerifierReport)
	}

	stdout.Reset()
	stderr.Reset()
	if code := runVerify([]string{"--remote", snapshotURI, "--format", "json"}, &stdout, &stderr); code != exitSuccess {
		t.Fatalf("remote without snapshot check exit=%d want=%d stderr=%q", code, exitSuccess, stderr.String())
	}

	headBundle := newTestBundle(t)
	appendTestBundleEvent(t, headBundle, "agent.run", map[string]any{"workflow": "remote"})
	head := headBundle.Records[len(headBundle.Records)-1].Hash
	headUploader := &fakeS3Uploader{getBody: bundleNDJSON(t, headBundle)}
	setRemoteUploader(t, headUploader)

	stdout.Reset()
	stderr.Reset()
	wrongHead := strings.Repeat("0", 64)
	if code := runVerify([]string{"--remote", "s3://bucket/prefix/head.atb", "--expected-head", wrongHead, "--format", "json"}, &stdout, &stderr); code != exitIntegrityFailure {
		t.Fatalf("remote wrong head exit=%d want=%d stderr=%q", code, exitIntegrityFailure, stderr.String())
	}
	if err := json.Unmarshal(stdout.Bytes(), &remote); err != nil {
		t.Fatalf("decode remote head report: %v", err)
	}
	if remote.Pass || !stableReportHasFailure(remote.VerifierReport, "expected_evidence_mismatch") {
		t.Fatalf("remote expected head failure not reflected: %+v", remote.VerifierReport)
	}

	stdout.Reset()
	stderr.Reset()
	if code := runVerify([]string{"--remote", "s3://bucket/prefix/head.atb", "--expected-head", head, "--format", "json"}, &stdout, &stderr); code != exitSuccess {
		t.Fatalf("remote matching head exit=%d want=%d stderr=%q", code, exitSuccess, stderr.String())
	}
}

func TestVerifyRemoteAppliesStrictSourceSignatures(t *testing.T) {
	b := newTestBundle(t)
	appendTestBundleEventWithOptions(t, b, event.TypeAIRequestReceived, map[string]any{
		"request_id":    "req-remote-strict",
		"actor_id_hash": "actor-hash",
		"purpose_tag":   "policy_decision",
	}, &bundle.AppendOptions{Timestamp: "2026-11-30T12:00:00Z"})
	appendTestBundleEventWithOptions(t, b, event.TypeAIActionPrecommit, map[string]any{
		"action_id":                "act-remote-strict",
		"action_type":              "policy_decision",
		"action_parameters_digest": "params-digest",
		"target_resource_id":       "resource-1",
		"intended_effect":          "record decision",
	}, &bundle.AppendOptions{Timestamp: "2026-11-30T12:01:00Z"})
	appendTestBundleEventWithOptions(t, b, event.TypeAIPolicyDecision, map[string]any{
		"policy_id":             "pol-1",
		"policy_version":        "2026-11",
		"decision":              "allow",
		"action_id":             "act-remote-strict",
		"subject_id_hash":       "subject-hash",
		"decision_reason_codes": []any{"approved"},
	}, &bundle.AppendOptions{Timestamp: "2026-11-30T12:02:00Z"})

	setRemoteUploader(t, &fakeS3Uploader{getBody: bundleNDJSON(t, b)})
	const remoteURI = "s3://bucket/prefix/strict.atb"

	var stdout, stderr bytes.Buffer
	if code := runVerify([]string{"--remote", remoteURI, "--profile", "atb.profile.policy_decision", "--strict-source-signatures", "--format", "json"}, &stdout, &stderr); code != exitVerifyFailure {
		t.Fatalf("strict remote exit=%d want=%d stderr=%q", code, exitVerifyFailure, stderr.String())
	}
	var remote remoteVerifyReport
	if err := json.Unmarshal(stdout.Bytes(), &remote); err != nil {
		t.Fatalf("decode strict remote report: %v", err)
	}
	if remote.Pass || !stableReportHasFailure(remote.VerifierReport, "signature_verification") {
		t.Fatalf("strict source signature failure not reflected: %+v", remote.VerifierReport)
	}

	stdout.Reset()
	stderr.Reset()
	if code := runVerify([]string{"--remote", remoteURI, "--profile", "atb.profile.policy_decision", "--format", "json"}, &stdout, &stderr); code != exitSuccess {
		t.Fatalf("non-strict remote exit=%d want=%d stderr=%q", code, exitSuccess, stderr.String())
	}
}

func writeSnapshotMismatchBundle(t testing.TB) string {
	t.Helper()

	b := newTestBundle(t)
	appendTestBundleEventWithOptions(t, b, "agent.run", map[string]any{
		"workflow": "snapshot-regression",
	}, &bundle.AppendOptions{Timestamp: "2026-11-30T12:00:00Z"})
	recorded, err := verifypkg.SnapshotBundleHash(b.Records)
	if err != nil {
		t.Fatalf("compute snapshot hash: %v", err)
	}
	appendTestBundleEventWithOptions(t, b, event.TypeSnapshot, map[string]any{
		"name":        "before-export",
		"bundle_hash": recorded,
	}, &bundle.AppendOptions{Timestamp: "2026-11-30T12:01:00Z"})

	for i := range b.Records {
		if b.Records[i].Event.Type != event.TypeSnapshot {
			continue
		}
		data, ok := b.Records[i].Event.Data.(map[string]any)
		if !ok {
			t.Fatalf("snapshot data type = %T, want map[string]any", b.Records[i].Event.Data)
		}
		data["bundle_hash"] = strings.Repeat("0", 64)
	}
	rehashTestBundle(t, b)
	return writeVerifyTestBundle(t, b)
}

func mustLoadBundle(t testing.TB, path string) *bundle.Bundle {
	t.Helper()
	b, err := bundle.Load(path)
	if err != nil {
		t.Fatalf("load bundle %s: %v", path, err)
	}
	return b
}

func stableReportHasFailure(report verifypkg.VerifierReport, kind string) bool {
	for _, failure := range report.Failures {
		if failure.Kind == kind {
			return true
		}
	}
	return false
}

func TestVerifyJSONErrorContractBothMachineModes(t *testing.T) {
	missing := filepath.Join(t.TempDir(), "missing.atb")
	malformed := writeRawVerifyFile(t, "{not-json}\n")

	for _, tc := range []struct {
		name string
		path string
	}{
		{"missing", missing},
		{"malformed", malformed},
	} {
		for _, mode := range []string{"--format", "--json"} {
			t.Run(tc.name+"/"+mode, func(t *testing.T) {
				args := []string{"--bundle", tc.path}
				if mode == "--format" {
					args = append(args, "--format", "json")
				} else {
					args = append(args, "--json")
				}
				var stdout, stderr bytes.Buffer
				if code := runVerify(args, &stdout, &stderr); code == exitSuccess {
					t.Fatalf("verify of %s exited 0, stderr=%q", tc.path, stderr.String())
				}
				if stderr.Len() == 0 {
					t.Fatal("human stderr was not preserved")
				}
				var report verifypkg.VerifierReport
				if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
					t.Fatalf("decode stable error report: %v\noutput=%s", err, stdout.String())
				}
				if report.ReportVersion != verifypkg.VerifyReportVersion {
					t.Fatalf("report_version=%q", report.ReportVersion)
				}
				if report.Pass || report.GateResult.Pass {
					t.Fatalf("error report must not pass: %+v", report)
				}
				if report.Error == nil || report.Error.Code == "" || report.Error.Message == "" {
					t.Fatalf("error object missing code/message: %+v", report.Error)
				}
				if len(report.Failures) != 0 || len(report.Warnings) != 0 || len(report.Notes) != 0 {
					t.Fatalf("error report arrays must be empty: %+v", report)
				}
				if len(report.ResidualRisk.Drivers) != 0 {
					t.Fatalf("error report residual risk drivers must be empty: %+v", report.ResidualRisk)
				}
			})
		}
	}
}

func TestExportComplianceTrustReportMixedSignatureIsNotPositive(t *testing.T) {
	withTempCWD(t, func(tmp string) {
		bundlePath := filepath.Join(tmp, bundle.BundleDir, bundle.BundleFile)
		writeMixedSignatureBundle(t, bundlePath)

		result, err := buildExport(time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC), exportConfig{
			Format: exportFormatCompliance,
			Output: "evidence.zip",
			DryRun: true,
		})
		if err != nil {
			t.Fatalf("build compliance export: %v", err)
		}

		data := exportFileData(t, result.Files, "evidence/reports/trust-report.json")
		var report trust.Report
		if err := json.Unmarshal(data, &report); err != nil {
			t.Fatalf("decode exported trust report: %v\n%s", err, string(data))
		}
		if report.Status == trust.StatusPass || report.Gate.Status == trust.StatusPass {
			t.Fatalf("mixed-signature export rendered a positive trust status: %+v", report)
		}
		if !trustReportHasCheck(report, "signature_failure") {
			t.Fatalf("exported trust report does not name the signature failure: %+v", report.Categories)
		}
	})
}

func exportFileData(t testing.TB, files []exportFileEntry, name string) []byte {
	t.Helper()
	for _, file := range files {
		if file.ZipPath == name {
			return file.Data
		}
	}
	t.Fatalf("export file %q not found", name)
	return nil
}

func trustReportHasCheck(report trust.Report, idPrefix string) bool {
	for _, category := range report.Categories {
		for _, check := range category.Checks {
			if strings.HasPrefix(check.ID, idPrefix) && check.Status == trust.StatusFail {
				return true
			}
		}
	}
	return false
}

// TestInstalledBinaryTrustReportMixedSignature is a process-level regression:
// it builds the real CLI and checks all trust-report output modes.
func TestInstalledBinaryTrustReportMixedSignature(t *testing.T) {
	if testing.Short() {
		t.Skip("skipping installed binary regression in short mode")
	}

	repoRoot := repoRootForInstalledBinarySmoke(t)
	binaryPath := buildInstalledBinary(t, repoRoot)
	workDir := t.TempDir()
	bundlePath := filepath.Join(workDir, "mixed.atb")
	writeMixedSignatureBundle(t, bundlePath)

	for _, format := range []string{"text", "markdown", "json"} {
		t.Run(format, func(t *testing.T) {
			args := []string{"trust-report", bundlePath, "--format", format}
			out := runCLIExpectExitCode(t, exitIntegrityFailure, binaryPath, workDir, args...)
			switch format {
			case "text":
				if strings.Contains(string(out), "Status:   PASS") || strings.Contains(string(out), "Gate:     PASS") {
					t.Fatalf("text trust report rendered PASS:\n%s", out)
				}
				if !strings.Contains(string(out), "Status:   FAIL") {
					t.Fatalf("text trust report missing FAIL:\n%s", out)
				}
			case "markdown":
				if strings.Contains(string(out), "Verdict: **PASS**") || strings.Contains(string(out), "CI Gate: **PASS**") {
					t.Fatalf("markdown trust report rendered PASS:\n%s", out)
				}
				if !strings.Contains(string(out), "Verdict: **FAIL**") {
					t.Fatalf("markdown trust report missing FAIL:\n%s", out)
				}
			case "json":
				var report verifypkg.TrustReport
				if err := json.Unmarshal(out, &report); err != nil {
					t.Fatalf("decode trust report: %v\n%s", err, out)
				}
				if report.Pass {
					t.Fatalf("JSON trust report pass=true: %+v", report)
				}
				if report.ResidualRisk == "" {
					t.Fatalf("JSON trust report missing residual risk: %+v", report)
				}
			}
		})
	}
}
