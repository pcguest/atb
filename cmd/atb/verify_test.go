// SPDX-License-Identifier: MIT
package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/pcguest/atb/v2/internal/bundle"
	"github.com/pcguest/atb/v2/internal/event"
	verifypkg "github.com/pcguest/atb/v2/internal/verify"
)

func TestRunVerify_JSONOutput(t *testing.T) {
	path := writeVerifyTestBundle(t, buildCLIPrivilegedToolActionBundle(t))

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	exitCode := runVerify([]string{"--bundle", path, "--json"}, &stdout, &stderr)
	if exitCode != exitSuccess {
		t.Fatalf("unexpected exit code: got %d want %d (stderr=%q)", exitCode, exitSuccess, stderr.String())
	}

	var report verifypkg.Report
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal verify report: %v", err)
	}
	if !report.Integrity.ChainValid {
		t.Fatalf("expected integrity pass, got %+v", report.Integrity)
	}
}

func TestRunVerify_ExitCodeContract(t *testing.T) {
	tests := []struct {
		name      string
		setupPath func(t *testing.T) string
		wantCode  int
	}{
		{
			name: "success",
			setupPath: func(t *testing.T) string {
				b, err := bundle.New()
				if err != nil {
					t.Fatalf("bundle.New() error = %v", err)
				}
				return writeVerifyTestBundle(t, b)
			},
			wantCode: exitSuccess,
		},
		{
			name: "missing file is user error",
			setupPath: func(t *testing.T) string {
				return filepath.Join(t.TempDir(), "missing.atb")
			},
			wantCode: exitUserError,
		},
		{
			name: "bad json is user error",
			setupPath: func(t *testing.T) string {
				return writeRawVerifyFile(t, "{not json}\n")
			},
			wantCode: exitUserError,
		},
		{
			name: "valid json missing manifest is user error",
			setupPath: func(t *testing.T) string {
				return writeRawVerifyFile(t, "{}\n")
			},
			wantCode: exitUserError,
		},
		{
			name: "broken chain is tamper error",
			setupPath: func(t *testing.T) string {
				b := newTestBundle(t)
				appendTestBundleEvent(t, b, event.TypeDevSession, map[string]any{"event_id": "evt-1"})
				b.Records[1].Event.Type = "dev.session.tampered"
				return writeVerifyTestBundle(t, b)
			},
			wantCode: exitIntegrityFailure,
		},
		{
			name: "read failure is system error",
			setupPath: func(t *testing.T) string {
				if runtime.GOOS == "windows" {
					t.Skip("permission-bit read failure is not portable on Windows")
				}
				path := writeRawVerifyFile(t, "")
				if err := os.Chmod(path, 0000); err != nil {
					t.Fatalf("chmod unreadable bundle: %v", err)
				}
				t.Cleanup(func() { _ = os.Chmod(path, 0600) })
				return path
			},
			wantCode: exitSystemError,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := tc.setupPath(t)

			var stdout bytes.Buffer
			var stderr bytes.Buffer
			exitCode := runVerify([]string{"--bundle", path}, &stdout, &stderr)
			if exitCode != tc.wantCode {
				t.Fatalf("runVerify() exit code = %d, want %d (stdout=%q stderr=%q)", exitCode, tc.wantCode, stdout.String(), stderr.String())
			}
		})
	}
}

func TestRunVerify_JSONOutput_AllBuiltInProfilesEmitCAS(t *testing.T) {
	for _, tc := range snapshotProfileCases() {
		tc := tc
		t.Run(tc.profileID, func(t *testing.T) {
			bundlePath := buildSnapshotBundle(t, tc.events)

			var stdout bytes.Buffer
			var stderr bytes.Buffer
			exitCode := runVerify([]string{"--bundle", bundlePath, "--profile", tc.profileID, "--json"}, &stdout, &stderr)
			if exitCode != exitSuccess {
				t.Fatalf("unexpected exit code: got %d want %d (stderr=%q)", exitCode, exitSuccess, stderr.String())
			}

			var report verifypkg.Report
			if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
				t.Fatalf("unmarshal verify report: %v", err)
			}
			if len(report.Profiles) != 1 {
				t.Fatalf("expected one evaluated profile, got %d", len(report.Profiles))
			}
			if report.Profiles[0].ProfileID != tc.profileID {
				t.Fatalf("ProfileID = %q, want %q", report.Profiles[0].ProfileID, tc.profileID)
			}
			if report.CAS == nil {
				t.Fatalf("expected CAS output for %q", tc.profileID)
			}
		})
	}
}

func TestRunVerify_ProfileNotFoundExitsUserError(t *testing.T) {
	path := writeVerifyTestBundle(t, buildCLIPrivilegedToolActionBundle(t))

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	exitCode := runVerify([]string{"--bundle", path, "--profile=nonexistent"}, &stdout, &stderr)
	if exitCode != exitUserError {
		t.Fatalf("runVerify() exit code = %d, want %d (stderr=%q)", exitCode, exitUserError, stderr.String())
	}
	if stdout.Len() != 0 {
		t.Fatalf("stdout = %q, want empty", stdout.String())
	}
	want := "verify: profile \"nonexistent\" not found in config\n"
	if stderr.String() != want {
		t.Fatalf("stderr = %q, want %q", stderr.String(), want)
	}
}

func TestRunVerify_FormatJSONOutput(t *testing.T) {
	path := writeVerifyTestBundle(t, buildCLIPrivilegedToolActionBundle(t))

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	exitCode := runVerify([]string{"--bundle", path, "--format", "json"}, &stdout, &stderr)
	if exitCode != exitSuccess {
		t.Fatalf("unexpected exit code: got %d want %d (stderr=%q)", exitCode, exitSuccess, stderr.String())
	}

	var report verifypkg.VerifierReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal verifier report: %v", err)
	}
	if report.ProfileID != "atb.profile.privileged_tool_action" {
		t.Fatalf("unexpected profile ID: got %q", report.ProfileID)
	}
	if !report.Pass {
		t.Fatalf("expected verifier report pass, got %+v", report)
	}
	if report.CASGrade == "" {
		t.Fatalf("expected CAS grade, got %+v", report)
	}
	if report.ResidualRisk.Level == "" {
		t.Fatalf("expected residual risk, got %+v", report)
	}
}

func TestRunVerify_DryRunOutputsVerifierReport(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	exitCode := runVerify([]string{"--dry-run"}, &stdout, &stderr)
	if exitCode != exitSuccess {
		t.Fatalf("unexpected exit code: got %d want %d (stderr=%q)", exitCode, exitSuccess, stderr.String())
	}

	var report verifypkg.VerifierReport
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal dry-run verifier report: %v", err)
	}
	if len(report.Notes) != 1 || report.Notes[0] != "dry-run: no evaluation performed" {
		t.Fatalf("unexpected dry-run notes: %+v", report.Notes)
	}
}

func TestVerifyCaptureRunRoundTrip(t *testing.T) {
	tmp := t.TempDir()
	bundlePath := filepath.Join(tmp, "bundle.atb")
	b, err := bundle.New()
	if err != nil {
		t.Fatalf("bundle.New() error = %v", err)
	}
	if err := b.Save(bundlePath); err != nil {
		t.Fatalf("bundle.Save() error = %v", err)
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	captureExit := runCaptureRun([]string{
		"--bundle", bundlePath,
		"--snapshot", "after_capture",
		"--",
		"sh", "-c", "true",
	}, bytes.NewBuffer(nil), &stdout, &stderr)
	if captureExit != exitSuccess {
		t.Fatalf("runCaptureRun() exit code = %d, want %d (stdout=%q stderr=%q)", captureExit, exitSuccess, stdout.String(), stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	verifyExit := runVerify([]string{"--bundle", bundlePath}, &stdout, &stderr)
	if verifyExit != exitSuccess {
		t.Fatalf("runVerify() exit code = %d, want %d (stdout=%q stderr=%q)", verifyExit, exitSuccess, stdout.String(), stderr.String())
	}
}

func TestRunVerify_InvalidBundleSignatureFails(t *testing.T) {
	bundlePath := writeVerifyTestBundle(t, buildCLIPrivilegedToolActionBundle(t))
	keyPath := writeSignTestPrivateKey(t, t.TempDir())

	var signStdout bytes.Buffer
	var signStderr bytes.Buffer
	exitCode := runSign([]string{"--bundle", bundlePath, "--key", keyPath}, &signStdout, &signStderr)
	if exitCode != exitSuccess {
		t.Fatalf("unexpected sign exit code: got %d want %d (stderr=%q)", exitCode, exitSuccess, signStderr.String())
	}

	signedBundle, err := bundle.Load(bundlePath)
	if err != nil {
		t.Fatalf("load signed bundle: %v", err)
	}
	for i := range signedBundle.Records {
		if signedBundle.Records[i].Event.Type != event.TypeBundleSignature {
			continue
		}
		data, ok := signedBundle.Records[i].Event.Data.(map[string]any)
		if !ok {
			t.Fatalf("signature record data type = %T, want map[string]any", signedBundle.Records[i].Event.Data)
		}
		data["signature"] = base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x7f}, ed25519.SignatureSize))
		break
	}
	rehashTestBundle(t, signedBundle)
	if err := signedBundle.Save(bundlePath); err != nil {
		t.Fatalf("save tampered signed bundle: %v", err)
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	exitCode = runVerify([]string{"--bundle", bundlePath, "--json"}, &stdout, &stderr)
	if exitCode != exitIntegrityFailure {
		t.Fatalf("unexpected verify exit code: got %d want %d (stderr=%q)", exitCode, exitIntegrityFailure, stderr.String())
	}

	var report verifypkg.Report
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal verify report: %v", err)
	}
	if report.BundleSignature == nil {
		t.Fatalf("expected bundle signature result")
	}
	if report.BundleSignature.Verified {
		t.Fatalf("expected invalid bundle signature, got %+v", *report.BundleSignature)
	}
	if !strings.Contains(report.BundleSignature.Error, "signature mismatch") {
		t.Fatalf("expected signature mismatch error, got %+v", *report.BundleSignature)
	}
}

func TestRunVerify_EarlierInvalidSignatureFailsExit(t *testing.T) {
	bundlePath := writeVerifyTestBundle(t, buildCLIPrivilegedToolActionBundle(t))
	keyPath := writeSignTestPrivateKey(t, t.TempDir())

	sign := func() {
		t.Helper()
		var stdout bytes.Buffer
		var stderr bytes.Buffer
		if exitCode := runSign([]string{"--bundle", bundlePath, "--key", keyPath}, &stdout, &stderr); exitCode != exitSuccess {
			t.Fatalf("sign exit code = %d, want %d (stderr=%q)", exitCode, exitSuccess, stderr.String())
		}
	}

	// First signature, then corrupt only that earlier record. Rehashing keeps
	// the hash chain valid so the failure must come from signature evidence.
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

	// A later signature over the now-tampered prefix is genuinely valid, so
	// only a whole-bundle signature check can catch the earlier failure.
	sign()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	exitCode := runVerify([]string{"--bundle", bundlePath, "--json"}, &stdout, &stderr)
	if exitCode != exitIntegrityFailure {
		t.Fatalf("verify exit code = %d, want %d (stderr=%q)", exitCode, exitIntegrityFailure, stderr.String())
	}

	var report verifypkg.Report
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal verify report: %v", err)
	}
	if report.BundleSignature == nil || !report.BundleSignature.Present || !report.BundleSignature.Verified {
		t.Fatalf("latest signature should remain valid, got %+v", report.BundleSignature)
	}
	if len(report.Signatures) != 2 {
		t.Fatalf("expected two signature evidence entries, got %d: %+v", len(report.Signatures), report.Signatures)
	}
	if report.Signatures[0].Valid {
		t.Fatalf("earlier signature should be invalid, got %+v", report.Signatures[0])
	}
	if !report.Signatures[1].Valid {
		t.Fatalf("later signature should be valid, got %+v", report.Signatures[1])
	}

	earlierSequence := report.Signatures[0].Sequence
	laterSequence := report.Signatures[1].Sequence

	for _, tc := range []struct {
		name string
		args []string
	}{
		{"diagnostic json", []string{"--bundle", bundlePath, "--json"}},
		{"stable json", []string{"--bundle", bundlePath, "--format", "json"}},
		{"text", []string{"--bundle", bundlePath}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			var errOut bytes.Buffer
			if code := runVerify(tc.args, &out, &errOut); code != exitIntegrityFailure {
				t.Fatalf("exit code = %d, want %d (stderr=%q)", code, exitIntegrityFailure, errOut.String())
			}

			switch tc.name {
			case "text":
				text := out.String()
				if !strings.Contains(text, "Verification: FAIL") {
					t.Fatalf("terminal text does not fail closed:\n%s", text)
				}
				if strings.Contains(text, "Verification: PASS") {
					t.Fatalf("terminal text claims PASS:\n%s", text)
				}
				if !strings.Contains(text, "Signature failure at sequence") {
					t.Fatalf("terminal text lacks signature failure line:\n%s", text)
				}
			case "stable json":
				var stable verifypkg.VerifierReport
				if err := json.Unmarshal(out.Bytes(), &stable); err != nil {
					t.Fatalf("unmarshal stable report: %v", err)
				}
				if stable.Pass {
					t.Fatal("stable report pass=true with an earlier invalid signature")
				}
				if stable.GateResult.Pass {
					t.Fatal("stable gate_result.pass=true with an earlier invalid signature")
				}
				wantID := fmt.Sprintf("signature:%d", earlierSequence)
				found := false
				for _, failure := range stable.Failures {
					if failure.Kind == "signature_failure" && strings.Contains(failure.ID, wantID) {
						found = true
					}
				}
				if !found {
					t.Fatalf("stable critical_failures = %+v, want signature_failure %q", stable.Failures, wantID)
				}
				laterValid := false
				for _, sig := range stable.Signatures {
					if sig.Sequence == laterSequence && sig.Valid {
						laterValid = true
					}
				}
				if !laterValid {
					t.Fatalf("stable signatures = %+v, want later valid entry retained", stable.Signatures)
				}
			default:
				var diagnostic verifypkg.Report
				if err := json.Unmarshal(out.Bytes(), &diagnostic); err != nil {
					t.Fatalf("unmarshal diagnostic report: %v", err)
				}
				if diagnostic.ResidualRisk.Level != "Critical" {
					t.Fatalf("diagnostic residual_risk.level = %q, want Critical", diagnostic.ResidualRisk.Level)
				}
			}
		})
	}
}

func TestRunVerify_ExpectedSignerAndHeadMatch(t *testing.T) {
	bundlePath := writeVerifyTestBundle(t, buildCLIPrivilegedToolActionBundle(t))
	keyPath, publicKey := writeVerifyTestKeypair(t)
	signVerifyTestBundle(t, bundlePath, keyPath)
	head := verifyTestBundleHead(t, bundlePath)

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	exitCode := runVerify([]string{
		"--bundle=" + bundlePath,
		"--expected-signer=" + publicKey,
		"--expected-head=" + head,
	}, &stdout, &stderr)
	if exitCode != exitSuccess {
		t.Fatalf("exit code = %d, want %d (stderr=%q)", exitCode, exitSuccess, stderr.String())
	}
}

func TestRunVerify_ExpectedSignerMismatchFailsClosed(t *testing.T) {
	bundlePath := writeVerifyTestBundle(t, buildCLIPrivilegedToolActionBundle(t))
	keyPath, _ := writeVerifyTestKeypair(t)
	signVerifyTestBundle(t, bundlePath, keyPath)
	_, otherPublicKey := writeVerifyTestKeypair(t)
	head := verifyTestBundleHead(t, bundlePath)

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	exitCode := runVerify([]string{
		"--bundle", bundlePath,
		"--expected-signer", otherPublicKey,
		"--expected-head", head,
		"--json",
	}, &stdout, &stderr)
	if exitCode != exitIntegrityFailure {
		t.Fatalf("exit code = %d, want %d (stderr=%q)", exitCode, exitIntegrityFailure, stderr.String())
	}
	if !strings.Contains(stderr.String(), "signer mismatch") {
		t.Fatalf("stderr = %q, want signer mismatch", stderr.String())
	}
	var report verifypkg.Report
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("expected JSON report on expected-signer failure: %v (stdout=%q)", err, stdout.String())
	}

	assertExpectedEvidenceFailureStableAndText(t, bundlePath, otherPublicKey, head)
}

func TestRunVerify_ExpectedHeadMismatchFailsClosed(t *testing.T) {
	bundlePath := writeVerifyTestBundle(t, buildCLIPrivilegedToolActionBundle(t))
	keyPath, publicKey := writeVerifyTestKeypair(t)
	signVerifyTestBundle(t, bundlePath, keyPath)

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	wrongHead := strings.Repeat("0", 64)
	exitCode := runVerify([]string{
		"--bundle", bundlePath,
		"--expected-signer", publicKey,
		"--expected-head", wrongHead,
	}, &stdout, &stderr)
	if exitCode != exitIntegrityFailure {
		t.Fatalf("exit code = %d, want %d (stderr=%q)", exitCode, exitIntegrityFailure, stderr.String())
	}
	if !strings.Contains(stderr.String(), "expected final head") || !strings.Contains(stderr.String(), "does not match bundle head") {
		t.Fatalf("stderr = %q, want expected-final-head mismatch", stderr.String())
	}

	assertExpectedEvidenceFailureStableAndText(t, bundlePath, publicKey, wrongHead)
}

// assertExpectedEvidenceFailureStableAndText asserts that both machine-readable
// contracts fail closed when an operator-supplied expected signer or head does
// not match: the stable report must not say pass:true, and the terminal report
// must print FAIL rather than PASS.
func assertExpectedEvidenceFailureStableAndText(t *testing.T, bundlePath, expectedSigner, expectedHead string) {
	t.Helper()

	var structuredOut bytes.Buffer
	var structuredErr bytes.Buffer
	if code := runVerify([]string{
		"--bundle", bundlePath,
		"--expected-signer", expectedSigner,
		"--expected-head", expectedHead,
		"--format", "json",
	}, &structuredOut, &structuredErr); code != exitIntegrityFailure {
		t.Fatalf("stable exit = %d, want %d (stderr=%q)", code, exitIntegrityFailure, structuredErr.String())
	}

	var stable verifypkg.VerifierReport
	if err := json.Unmarshal(structuredOut.Bytes(), &stable); err != nil {
		t.Fatalf("decode stable report: %v (stdout=%q)", err, structuredOut.String())
	}
	if stable.Pass {
		t.Fatal("stable report pass=true on expected-evidence mismatch")
	}
	if stable.GateResult.Pass {
		t.Fatal("stable gate_result.pass=true on expected-evidence mismatch")
	}
	found := false
	for _, failure := range stable.Failures {
		if failure.Kind == "expected_evidence_mismatch" {
			found = true
		}
	}
	if !found {
		t.Fatalf("stable failures = %+v, want expected_evidence_mismatch", stable.Failures)
	}

	var textOut bytes.Buffer
	var textErr bytes.Buffer
	if code := runVerify([]string{
		"--bundle", bundlePath,
		"--expected-signer", expectedSigner,
		"--expected-head", expectedHead,
	}, &textOut, &textErr); code != exitIntegrityFailure {
		t.Fatalf("text exit = %d, want %d (stderr=%q)", code, exitIntegrityFailure, textErr.String())
	}
	if !strings.Contains(textOut.String(), "Verification: FAIL") || strings.Contains(textOut.String(), "Verification: PASS") {
		t.Fatalf("text report does not fail closed:\n%s", textOut.String())
	}
	if !strings.Contains(textOut.String(), "Expected Evidence") {
		t.Fatalf("text report lacks expected-evidence section:\n%s", textOut.String())
	}
}

func TestRunVerify_ExpectedHeadMismatchRiskParity(t *testing.T) {
	bundlePath := writeVerifyTestBundle(t, buildCLIPrivilegedToolActionBundle(t))
	keyPath, publicKey := writeVerifyTestKeypair(t)
	signVerifyTestBundle(t, bundlePath, keyPath)
	wrongHead := strings.Repeat("0", 64)

	run := func(args []string) (int, []byte, string) {
		var out bytes.Buffer
		var errOut bytes.Buffer
		code := runVerify(args, &out, &errOut)
		return code, out.Bytes(), errOut.String()
	}

	diagCode, diagOut, diagErr := run([]string{
		"--bundle", bundlePath,
		"--expected-signer", publicKey,
		"--expected-head", wrongHead,
		"--json",
	})
	if diagCode != exitIntegrityFailure {
		t.Fatalf("diagnostic exit = %d, want %d (stderr=%q)", diagCode, exitIntegrityFailure, diagErr)
	}
	var diagnostic verifypkg.Report
	if err := json.Unmarshal(diagOut, &diagnostic); err != nil {
		t.Fatalf("unmarshal diagnostic report: %v", err)
	}

	stableCode, stableOut, stableErr := run([]string{
		"--bundle", bundlePath,
		"--expected-signer", publicKey,
		"--expected-head", wrongHead,
		"--format", "json",
	})
	if stableCode != exitIntegrityFailure {
		t.Fatalf("stable exit = %d, want %d (stderr=%q)", stableCode, exitIntegrityFailure, stableErr)
	}
	var stable verifypkg.VerifierReport
	if err := json.Unmarshal(stableOut, &stable); err != nil {
		t.Fatalf("unmarshal stable report: %v", err)
	}

	if diagnostic.ResidualRisk.Level != "Critical" {
		t.Fatalf("diagnostic residual_risk.level = %q, want Critical", diagnostic.ResidualRisk.Level)
	}
	if stable.ResidualRisk.Level != "Critical" {
		t.Fatalf("stable residual_risk.level = %q, want Critical", stable.ResidualRisk.Level)
	}
	if stable.Pass {
		t.Fatal("stable report pass=true on expected-head mismatch")
	}
	if stable.GateResult.Pass {
		t.Fatal("stable gate_result.pass=true on expected-head mismatch")
	}

	toSet := func(values []string) map[string]struct{} {
		set := make(map[string]struct{}, len(values))
		for _, value := range values {
			set[value] = struct{}{}
		}
		return set
	}
	diagnosticDrivers := toSet(diagnostic.ResidualRisk.Drivers)
	stableDrivers := toSet(stable.ResidualRisk.Drivers)
	if _, ok := diagnosticDrivers["expected_evidence_mismatch"]; !ok {
		t.Fatalf("diagnostic drivers = %v, want expected_evidence_mismatch", diagnostic.ResidualRisk.Drivers)
	}
	if _, ok := stableDrivers["expected_evidence_mismatch"]; !ok {
		t.Fatalf("stable drivers = %v, want expected_evidence_mismatch", stable.ResidualRisk.Drivers)
	}
	if len(diagnosticDrivers) != len(stableDrivers) {
		t.Fatalf("driver sets differ: diagnostic=%v stable=%v", diagnostic.ResidualRisk.Drivers, stable.ResidualRisk.Drivers)
	}
	for driver := range diagnosticDrivers {
		if _, ok := stableDrivers[driver]; !ok {
			t.Fatalf("driver sets differ: diagnostic=%v stable=%v", diagnostic.ResidualRisk.Drivers, stable.ResidualRisk.Drivers)
		}
	}
}

func TestRunVerify_ExpectedSignerOnUnsignedBundleFailsClosed(t *testing.T) {
	bundlePath := writeVerifyTestBundle(t, buildCLIPrivilegedToolActionBundle(t))
	_, publicKey := writeVerifyTestKeypair(t)

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	exitCode := runVerify([]string{"--bundle", bundlePath, "--expected-signer", publicKey}, &stdout, &stderr)
	if exitCode != exitIntegrityFailure {
		t.Fatalf("exit code = %d, want %d (stderr=%q)", exitCode, exitIntegrityFailure, stderr.String())
	}
	if !strings.Contains(stderr.String(), "no recorded signatures") {
		t.Fatalf("stderr = %q, want missing-signature failure", stderr.String())
	}
}

func TestRunVerify_ExpectedEvidenceUnsupportedCombinations(t *testing.T) {
	bundlePath := writeVerifyTestBundle(t, buildCLIPrivilegedToolActionBundle(t))
	_, publicKey := writeVerifyTestKeypair(t)
	head := strings.Repeat("a", 64)
	schemaOut := filepath.Join(t.TempDir(), "verify.schema.json")

	tests := []struct {
		name string
		args []string
	}{
		{"dry-run with expected signer", []string{"--bundle", bundlePath, "--dry-run", "--expected-signer", publicKey}},
		{"dry-run with expected head", []string{"--bundle", bundlePath, "--dry-run", "--expected-head", head}},
		{"schema with expected signer", []string{"--schema", "--expected-signer", publicKey}},
		{"schema with expected head", []string{"--schema", "--expected-head", head}},
		{"schema-out with expected signer", []string{"--schema-out", schemaOut, "--expected-signer", publicKey}},
		{"schema-out with expected head", []string{"--schema-out", schemaOut, "--expected-head", head}},
		{"remote with anchor", []string{"--remote", "s3://bucket/bundle.atb", "--with-anchor"}},
		{"remote with roots", []string{"--remote", "s3://bucket/bundle.atb", "--roots", filepath.Join(t.TempDir(), "roots.pem")}},
		{"remote with corroboration policy", []string{"--remote", "s3://bucket/bundle.atb", "--corroboration-policy", filepath.Join(t.TempDir(), "policy.json")}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var stdout bytes.Buffer
			var stderr bytes.Buffer
			exitCode := runVerify(tc.args, &stdout, &stderr)
			if exitCode != exitUserError {
				t.Fatalf("exit code = %d, want %d (stderr=%q)", exitCode, exitUserError, stderr.String())
			}
			if !strings.Contains(stderr.String(), "cannot be used with") && !strings.Contains(stderr.String(), "not supported with --remote") {
				t.Fatalf("stderr = %q, want unsupported-combination error", stderr.String())
			}
		})
	}
}

func TestRunVerify_ExpectedEvidenceMatchesProfileFailureStillExitVerify(t *testing.T) {
	b := newTestBundle(t)
	appendTestBundleEvent(t, b, "ai.request.received", map[string]any{
		"request_id":    "req-1",
		"actor_id_hash": "actor-hash",
		"purpose_tag":   "approve-change",
	})
	appendTestBundleEvent(t, b, "ai.action.precommit", map[string]any{
		"action_id":                "act-1",
		"action_type":              "deploy_change",
		"action_parameters_digest": "params-digest",
		"target_resource_id":       "svc-1",
		"intended_effect":          "deploy build 42",
	})
	bundlePath := writeVerifyTestBundle(t, b)
	keyPath, publicKey := writeVerifyTestKeypair(t)
	signVerifyTestBundle(t, bundlePath, keyPath)
	head := verifyTestBundleHead(t, bundlePath)

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	exitCode := runVerify([]string{
		"--bundle", bundlePath,
		"--expected-signer", publicKey,
		"--expected-head", head,
	}, &stdout, &stderr)
	if exitCode != exitVerifyFailure {
		t.Fatalf("exit code = %d, want %d (stderr=%q)", exitCode, exitVerifyFailure, stderr.String())
	}
}

func TestRunVerify_ExpectedSignerRequiresAllRecordedSigners(t *testing.T) {
	bundlePath := writeVerifyTestBundle(t, buildCLIPrivilegedToolActionBundle(t))
	firstKeyPath, firstPublicKey := writeVerifyTestKeypair(t)
	secondKeyPath, secondPublicKey := writeVerifyTestKeypair(t)
	signVerifyTestBundle(t, bundlePath, firstKeyPath)
	signVerifyTestBundle(t, bundlePath, secondKeyPath)
	head := verifyTestBundleHead(t, bundlePath)

	for _, tc := range []struct {
		name      string
		publicKey string
	}{
		{"first recorded key", firstPublicKey},
		{"second recorded key", secondPublicKey},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout bytes.Buffer
			var stderr bytes.Buffer
			exitCode := runVerify([]string{
				"--bundle", bundlePath,
				"--expected-signer", tc.publicKey,
				"--expected-head", head,
			}, &stdout, &stderr)
			if exitCode != exitIntegrityFailure {
				t.Fatalf("exit code = %d, want %d (stderr=%q)", exitCode, exitIntegrityFailure, stderr.String())
			}
			if !strings.Contains(stderr.String(), "signer mismatch") {
				t.Fatalf("stderr = %q, want signer mismatch", stderr.String())
			}
		})
	}
}

func TestRunVerify_IntegrityFail_ExitCode(t *testing.T) {
	b := newTestBundle(t)
	appendTestBundleEvent(t, b, "dev.session", map[string]any{"event_id": "evt-1"})
	appendTestBundleEvent(t, b, "dev.session", map[string]any{"event_id": "evt-2"})
	b.Records[1].Event.Type = "dev.session.tampered"

	path := writeVerifyTestBundle(t, b)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	exitCode := runVerify([]string{"--bundle", path}, &stdout, &stderr)
	if exitCode != exitIntegrityFailure {
		t.Fatalf("unexpected exit code: got %d want %d", exitCode, exitIntegrityFailure)
	}
}

func TestRunVerify_WithSnapshotCheckDetectsTamperedPrefix(t *testing.T) {
	tmp := t.TempDir()
	oldWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(tmp); err != nil {
		t.Fatalf("chdir tmp: %v", err)
	}
	defer func() {
		_ = os.Chdir(oldWD)
	}()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if exitCode := runInit(nil, &stdout, &stderr); exitCode != exitSuccess {
		t.Fatalf("runInit() exit code = %d, want %d (stderr=%q)", exitCode, exitSuccess, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if exitCode := runAppend([]string{"dev.session", `{"state":"before-snapshot","message":"original"}`}, &stdout, &stderr); exitCode != exitSuccess {
		t.Fatalf("runAppend() exit code = %d, want %d (stderr=%q)", exitCode, exitSuccess, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if exitCode := runSnapshot([]string{"before-export"}, &stdout, &stderr); exitCode != exitSuccess {
		t.Fatalf("runSnapshot() exit code = %d, want %d (stderr=%q)", exitCode, exitSuccess, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if exitCode := runAppend([]string{"dev.session", `{"state":"after-snapshot"}`}, &stdout, &stderr); exitCode != exitSuccess {
		t.Fatalf("runAppend() after snapshot exit code = %d, want %d (stderr=%q)", exitCode, exitSuccess, stderr.String())
	}

	b, err := bundle.Load(bundle.DefaultPath())
	if err != nil {
		t.Fatalf("load bundle: %v", err)
	}
	fields, ok := b.Records[1].Event.Data.(map[string]any)
	if !ok {
		t.Fatalf("event data type = %T, want map[string]any", b.Records[1].Event.Data)
	}
	fields["message"] = "tampered-after-snapshot"
	rehashTestBundle(t, b)
	if err := b.Save(bundle.DefaultPath()); err != nil {
		t.Fatalf("save tampered bundle: %v", err)
	}

	stdout.Reset()
	stderr.Reset()
	exitCode := runVerify([]string{"--bundle", bundle.DefaultPath(), "--with-snapshot-check", "--json"}, &stdout, &stderr)
	if exitCode != exitIntegrityFailure {
		t.Fatalf("unexpected exit code: got %d want %d (stderr=%q)", exitCode, exitIntegrityFailure, stderr.String())
	}

	var report verifypkg.Report
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal verify report: %v", err)
	}
	if !report.Integrity.ChainValid {
		t.Fatalf("expected chain integrity to remain valid, got %+v", report.Integrity)
	}
	if !containsVerifyNote(report.InformationalNotes, "snapshot_hash_mismatch at seq 2") {
		t.Fatalf("expected snapshot mismatch note, got %+v", report.InformationalNotes)
	}
	if report.ResidualRisk.Level != "Critical" {
		t.Fatalf("ResidualRisk.Level = %q, want %q", report.ResidualRisk.Level, "Critical")
	}

	stdout.Reset()
	stderr.Reset()
	exitCode = runVerify([]string{"--bundle", bundle.DefaultPath(), "--json"}, &stdout, &stderr)
	if exitCode != exitSuccess {
		t.Fatalf("verify without --with-snapshot-check should exit 0, got %d (stderr=%q)", exitCode, stderr.String())
	}
}

func TestRunVerify_ProfileFail_ExitCode(t *testing.T) {
	b := newTestBundle(t)
	appendTestBundleEvent(t, b, "ai.request.received", map[string]any{
		"request_id":    "req-1",
		"actor_id_hash": "actor-hash",
		"purpose_tag":   "approve-change",
	})
	appendTestBundleEvent(t, b, "ai.action.precommit", map[string]any{
		"action_id":                "act-1",
		"action_type":              "deploy_change",
		"action_parameters_digest": "params-digest",
		"target_resource_id":       "svc-1",
		"intended_effect":          "deploy build 42",
	})

	path := writeVerifyTestBundle(t, b)
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	exitCode := runVerify([]string{"--bundle", path}, &stdout, &stderr)
	if exitCode != exitVerifyFailure {
		t.Fatalf("unexpected exit code: got %d want %d", exitCode, exitVerifyFailure)
	}
}

func TestVerificationExitCode_UsesVerdict(t *testing.T) {
	base := verifypkg.Report{
		Integrity:  verifypkg.IntegrityResult{ChainValid: true},
		Profiles:   []verifypkg.ProfileResult{{Pass: true}},
		Signatures: []verifypkg.SignatureProvenance{{Sequence: 1, Valid: true}},
	}
	cases := []struct {
		name   string
		report verifypkg.Report
		want   int
	}{
		{"passing", base, exitSuccess},
		{"invalid earlier signature", func() verifypkg.Report {
			r := base
			r.Signatures = []verifypkg.SignatureProvenance{{Sequence: 1, Valid: false, Error: "mismatch"}, {Sequence: 2, Valid: true}}
			return r
		}(), exitIntegrityFailure},
		{"no profile is chain-only", func() verifypkg.Report { r := base; r.Profiles = nil; return r }(), exitSuccess},
		{"profile failure", func() verifypkg.Report { r := base; r.Profiles = []verifypkg.ProfileResult{{Pass: false}}; return r }(), exitVerifyFailure},
		{"required anchor unverified", func() verifypkg.Report {
			r := base
			r.Anchoring = verifypkg.AnchoringResult{AnchorRequired: true, Status: "failed"}
			return r
		}(), exitVerifyFailure},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := verificationExitCode(tc.report); got != tc.want {
				t.Fatalf("verificationExitCode() = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestRunVerify_ProfilePath_JSONOutput(t *testing.T) {
	bundlePath := writeVerifyTestBundle(t, buildCLIPrivilegedToolActionBundle(t))
	profilePath := filepath.Join(t.TempDir(), "profile.yaml")
	profileYAML := `
id: "org.example.my_profile"
version: 1
workflow_class: "custom_profile"
weights:
  EC: 0.20
  FC: 0.15
  RC: 0.20
  TC: 0.05
  SC: 0.10
  XC: 0.10
  AC: 0.10
  GC: 0.10
required:
  - type: "ai.action.precommit"
    fields:
      - "action_id"
    message: "Pre-commit record required"
    severity: "critical"
  - type: "ai.action.executed"
    fields:
      - "action_id"
    message: "Execution record required"
    severity: "critical"
optional:
  - type: "atb.bundle.anchor"
    fields: []
    message: "Anchor required"
    severity: "warning"
relations:
  - name: "precommit_to_execution"
    from: "ai.action.executed"
    to: "ai.action.precommit"
    field: "action_id"
    message: "Precommit must precede execution"
`
	if err := os.WriteFile(profilePath, []byte(profileYAML), 0600); err != nil {
		t.Fatalf("write profile fixture: %v", err)
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	exitCode := runVerify([]string{"--bundle", bundlePath, "--profile", profilePath, "--json"}, &stdout, &stderr)
	if exitCode != exitSuccess {
		t.Fatalf("unexpected exit code: got %d want %d (stderr=%q)", exitCode, exitSuccess, stderr.String())
	}

	var report verifypkg.Report
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal verify report: %v", err)
	}
	if len(report.Profiles) != 1 {
		t.Fatalf("expected one evaluated profile, got %d", len(report.Profiles))
	}
	if report.Profiles[0].ProfileID != "org.example.my_profile" {
		t.Fatalf("unexpected profile ID: got %q want %q", report.Profiles[0].ProfileID, "org.example.my_profile")
	}
	if !report.Profiles[0].Pass {
		t.Fatalf("expected custom profile pass, got failures %+v", report.Profiles[0].CriticalFailures)
	}
}

func TestRunVerify_ProfilePath_JSONOutput_LegacyFallback(t *testing.T) {
	bundlePath := writeVerifyTestBundle(t, buildCLIPrivilegedToolActionBundle(t))
	profilePath := filepath.Join(t.TempDir(), "profile.yaml")
	profileYAML := `
id: "org.example.legacy_profile"
display_name: "My Legacy Profile"
description: "Custom obligations for our deployment"
detect:
  event_types:
    - "ai.action.precommit"
obligations:
  critical:
    - event_type: "ai.action.precommit"
      message: "Pre-commit record required"
    - event_type: "ai.action.executed"
      message: "Execution record required"
  required:
    - event_type: "atb.bundle.anchor"
      message: "Anchor required"
relations:
  - from: "ai.action.precommit"
    to: "ai.action.executed"
    message: "Precommit must precede execution"
`
	if err := os.WriteFile(profilePath, []byte(profileYAML), 0600); err != nil {
		t.Fatalf("write profile fixture: %v", err)
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	exitCode := runVerify([]string{"--bundle", bundlePath, "--profile", profilePath, "--json"}, &stdout, &stderr)
	if exitCode != exitSuccess {
		t.Fatalf("unexpected exit code: got %d want %d (stderr=%q)", exitCode, exitSuccess, stderr.String())
	}

	var report verifypkg.Report
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal verify report: %v", err)
	}
	if len(report.Profiles) != 1 {
		t.Fatalf("expected one evaluated profile, got %d", len(report.Profiles))
	}
	if report.Profiles[0].ProfileID != "org.example.legacy_profile" {
		t.Fatalf("unexpected profile ID: got %q want %q", report.Profiles[0].ProfileID, "org.example.legacy_profile")
	}
	if !report.Profiles[0].Pass {
		t.Fatalf("expected legacy custom profile pass, got failures %+v", report.Profiles[0].CriticalFailures)
	}
}

func TestRunVerify_ProfileEqualsPath_FileNotFound(t *testing.T) {
	bundlePath := writeVerifyTestBundle(t, buildCLIPrivilegedToolActionBundle(t))
	profilePath := filepath.Join(t.TempDir(), "missing-profile.yaml")

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	exitCode := runVerify([]string{"--bundle", bundlePath, "--profile=" + profilePath}, &stdout, &stderr)
	if exitCode != exitUserError {
		t.Fatalf("unexpected exit code: got %d want %d (stderr=%q)", exitCode, exitUserError, stderr.String())
	}
	if stdout.Len() != 0 {
		t.Fatalf("expected no stdout output, got %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "load profile") {
		t.Fatalf("expected load profile error, got %q", stderr.String())
	}
}

func TestRunVerify_DSLProfile_WithCAS_JSONOutput(t *testing.T) {
	bundlePath := writeVerifyTestBundle(t, buildCLIPrivilegedToolActionBundle(t))
	profilePath := filepath.Join(t.TempDir(), "custom-support.yaml")
	profileYAML := `
id: "org.example.dsl_custom"
description: "DSL v1 test profile"
required_events:
  - "ai.action.precommit"
  - "ai.action.executed"
warning_events:
  - "ai.action.committed"
cas_weights:
  EC: 0.50
  FC: 0.25
  RC: 0.00
  TC: 0.00
  SC: 0.00
  XC: 0.10
  AC: 0.10
  GC: 0.05
`
	if err := os.WriteFile(profilePath, []byte(strings.TrimSpace(profileYAML)+"\n"), 0600); err != nil {
		t.Fatalf("write DSL profile: %v", err)
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	exitCode := runVerify([]string{"--bundle", bundlePath, "--profile", profilePath, "--json"}, &stdout, &stderr)
	if exitCode != exitSuccess {
		t.Fatalf("unexpected exit code: got %d want %d (stderr=%q)", exitCode, exitSuccess, stderr.String())
	}

	var report verifypkg.Report
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal verify report: %v", err)
	}
	if len(report.Profiles) != 1 {
		t.Fatalf("expected one evaluated profile, got %d", len(report.Profiles))
	}
	if report.Profiles[0].ProfileID != "org.example.dsl_custom" {
		t.Fatalf("profile ID = %q, want %q", report.Profiles[0].ProfileID, "org.example.dsl_custom")
	}
	if !report.Profiles[0].Pass {
		t.Fatalf("expected DSL profile pass, got failures %+v", report.Profiles[0].CriticalFailures)
	}
	if report.CAS == nil {
		t.Fatalf("expected CAS to be present for profile with cas_weights")
	}
	if report.CAS.Overall <= 0 {
		t.Fatalf("CAS overall = %f, want > 0", report.CAS.Overall)
	}
}

func TestRunVerify_DSLProfile_NoCAS_JSONOutput(t *testing.T) {
	bundlePath := writeVerifyTestBundle(t, buildCLIPrivilegedToolActionBundle(t))
	profilePath := filepath.Join(t.TempDir(), "no-cas.yaml")
	profileYAML := `
id: "org.example.dsl_nocas"
required_events:
  - "ai.action.precommit"
  - "ai.action.executed"
`
	if err := os.WriteFile(profilePath, []byte(strings.TrimSpace(profileYAML)+"\n"), 0600); err != nil {
		t.Fatalf("write DSL profile: %v", err)
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	exitCode := runVerify([]string{"--bundle", bundlePath, "--profile", profilePath, "--json"}, &stdout, &stderr)
	if exitCode != exitSuccess {
		t.Fatalf("unexpected exit code: got %d want %d (stderr=%q)", exitCode, exitSuccess, stderr.String())
	}

	var report verifypkg.Report
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal verify report: %v", err)
	}
	if report.CAS != nil {
		t.Fatalf("expected CAS to be nil for profile without cas_weights, got %+v", report.CAS)
	}
}

func TestRunVerify_DSLProfile_InvalidWeights(t *testing.T) {
	bundlePath := writeVerifyTestBundle(t, buildCLIPrivilegedToolActionBundle(t))
	profilePath := filepath.Join(t.TempDir(), "bad-weights.yaml")
	profileYAML := `
id: "org.example.dsl_bad"
required_events:
  - "ai.action.precommit"
cas_weights:
  EC: 0.50
  FC: 0.30
`
	if err := os.WriteFile(profilePath, []byte(strings.TrimSpace(profileYAML)+"\n"), 0600); err != nil {
		t.Fatalf("write DSL profile: %v", err)
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	exitCode := runVerify([]string{"--bundle", bundlePath, "--profile", profilePath}, &stdout, &stderr)
	if exitCode == exitSuccess {
		t.Fatalf("expected non-zero exit for invalid DSL profile")
	}
	if !strings.Contains(stderr.String(), "cas_weights must sum to 1.0") {
		t.Fatalf("expected sum-to-1 error, got stderr=%q", stderr.String())
	}
}

func TestRunVerify_DSLProfile_CollidesWithBuiltIn(t *testing.T) {
	bundlePath := writeVerifyTestBundle(t, buildCLIPrivilegedToolActionBundle(t))
	profilePath := filepath.Join(t.TempDir(), "collision.yaml")
	profileYAML := `
id: "atb.profile.privileged_tool_action"
required_events:
  - "ai.action.precommit"
`
	if err := os.WriteFile(profilePath, []byte(strings.TrimSpace(profileYAML)+"\n"), 0600); err != nil {
		t.Fatalf("write DSL profile: %v", err)
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	exitCode := runVerify([]string{"--bundle", bundlePath, "--profile", profilePath}, &stdout, &stderr)
	if exitCode == exitSuccess {
		t.Fatalf("expected non-zero exit for ID collision with built-in")
	}
	if !strings.Contains(stderr.String(), "collides with a built-in profile") {
		t.Fatalf("expected collision error, got stderr=%q", stderr.String())
	}
}

func TestVerifyWithAnchorUsesCustomRoots(t *testing.T) {
	bundlePath, originalHash := writeAnchorTestBundle(t)
	fixture, _, err := buildCLISignedAnchorFixture(originalHash)
	if err != nil {
		t.Fatalf("buildCLISignedAnchorFixture: %v", err)
	}
	stubTSATransport(t, fixture)

	if _, err := runAnchor(anchorConfig{
		BundlePath: bundlePath,
		TSAURL:     "http://tsa.example.test",
	}); err != nil {
		t.Fatalf("runAnchor: %v", err)
	}

	rootsPath := filepath.Join(t.TempDir(), "tsa-roots.pem")
	if err := os.WriteFile(rootsPath, buildUnrelatedRootPEM(t), 0600); err != nil {
		t.Fatalf("write roots pem: %v", err)
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	exitCode := runVerify([]string{"--bundle", bundlePath, "--with-anchor", "--roots", rootsPath}, &stdout, &stderr)
	if exitCode == exitSuccess {
		t.Fatalf("expected non-zero exit code")
	}
	if !strings.Contains(stderr.String(), "certificate") {
		t.Fatalf("expected certificate failure, got %q", stderr.String())
	}
}

func buildCLIPrivilegedToolActionBundle(t testing.TB) *bundle.Bundle {
	t.Helper()

	b := newTestBundle(t)
	appendTestBundleEventWithOptions(t, b, "ai.request.received", map[string]any{
		"request_id":    "req-1",
		"actor_id_hash": "actor-hash",
		"purpose_tag":   "approve-change",
	}, &bundle.AppendOptions{Timestamp: "2026-03-27T12:00:00Z"})
	appendTestBundleEventWithOptions(t, b, "ai.action.precommit", map[string]any{
		"action_id":                "act-1",
		"action_type":              "deploy_change",
		"action_parameters_digest": "params-digest",
		"target_resource_id":       "svc-1",
		"intended_effect":          "deploy build 42",
	}, &bundle.AppendOptions{Timestamp: "2026-03-27T12:01:00Z"})
	appendTestBundleEventWithOptions(t, b, "ai.policy.decision", map[string]any{
		"policy_id":             "pol-1",
		"policy_version":        "2026-03",
		"decision":              "allow",
		"decision_reason_codes": []any{"ticket_present"},
		"subject_id_hash":       "subject-hash",
		"action_id":             "act-1",
	}, &bundle.AppendOptions{Timestamp: "2026-03-27T12:02:00Z"})
	appendTestBundleEventWithOptions(t, b, "ai.human.approval", map[string]any{
		"approval_id":          "appr-1",
		"approver_id_hash":     "approver-hash",
		"approval_outcome":     "approved",
		"justification_digest": "just-digest",
		"action_id":            "act-1",
	}, &bundle.AppendOptions{Timestamp: "2026-03-27T12:04:30Z"})
	appendTestBundleEventWithOptions(t, b, "ai.action.executed", map[string]any{
		"action_id":           "act-1",
		"execution_outcome":   "success",
		"tool_receipt_digest": "tool-digest",
	}, &bundle.AppendOptions{Timestamp: "2026-03-27T12:05:00Z"})
	appendTestBundleEventWithOptions(t, b, "ai.action.committed", map[string]any{
		"action_id":           "act-1",
		"commit_outcome":      "success",
		"sink_receipt_digest": "sink-digest",
	}, &bundle.AppendOptions{Timestamp: "2026-03-27T12:06:00Z"})
	appendTestBundleEventWithOptions(
		t,
		b,
		bundle.AnchorEventType,
		`{"bundle_hash":"bundle-hash","tsr_hash":"tsr-hash","certified_time":"2026-03-27T12:06:30Z"}`,
		&bundle.AppendOptions{Timestamp: "2026-03-27T12:06:30Z"},
	)
	return b
}

// TestRunVerify_ByteCorruptionDetected writes a valid bundle to disk, corrupts
// a single byte in the event payload, and asserts that verify reports an
// integrity failure and identifies the corrupted record by sequence number.
func TestRunVerify_ByteCorruptionDetected(t *testing.T) {
	tmp := t.TempDir()
	oldWD, err := os.Getwd()
	if err != nil {
		t.Fatalf("getwd: %v", err)
	}
	if err := os.Chdir(tmp); err != nil {
		t.Fatalf("chdir tmp: %v", err)
	}
	defer func() { _ = os.Chdir(oldWD) }()

	var stdout bytes.Buffer
	var stderr bytes.Buffer

	if exitCode := runInit(nil, &stdout, &stderr); exitCode != exitSuccess {
		t.Fatalf("runInit() exit code = %d, want %d (stderr=%q)", exitCode, exitSuccess, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	if exitCode := runAppend([]string{"ai.request.received", `{"request_id":"req-1","actor_id_hash":"h1","purpose_tag":"test"}`}, &stdout, &stderr); exitCode != exitSuccess {
		t.Fatalf("runAppend() exit code = %d, want %d (stderr=%q)", exitCode, exitSuccess, stderr.String())
	}

	bundlePath := bundle.DefaultPath()
	content, err := os.ReadFile(bundlePath)
	if err != nil {
		t.Fatalf("read bundle file: %v", err)
	}

	// Flip one byte inside the event type string of the appended record (seq 1).
	// The stored hash will no longer match the recomputed hash of the modified event.
	corrupted := bytes.Replace(content, []byte(`"ai.request.received"`), []byte(`"Xi.request.received"`), 1)
	if bytes.Equal(corrupted, content) {
		t.Fatal("byte replacement had no effect; event type string not found in bundle file")
	}
	if err := os.WriteFile(bundlePath, corrupted, 0600); err != nil {
		t.Fatalf("write corrupted bundle: %v", err)
	}

	stdout.Reset()
	stderr.Reset()
	exitCode := runVerify([]string{"--bundle", bundlePath, "--json"}, &stdout, &stderr)
	if exitCode != exitIntegrityFailure {
		t.Fatalf("runVerify() exit code = %d, want %d (stdout=%q stderr=%q)", exitCode, exitIntegrityFailure, stdout.String(), stderr.String())
	}

	var report verifypkg.Report
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal verify report: %v", err)
	}
	if report.Integrity.ChainValid {
		t.Fatalf("expected chain integrity failure, got %+v", report.Integrity)
	}
	// The error must identify the corrupted record by sequence number.
	if !strings.Contains(report.Integrity.Error, "seq 1") {
		t.Fatalf("expected error to identify seq 1, got %q", report.Integrity.Error)
	}
}

func containsVerifyNote(notes []string, wantSubstring string) bool {
	for _, note := range notes {
		if strings.Contains(note, wantSubstring) {
			return true
		}
	}
	return false
}

// TestRunVerify_ManifestOnlyBundle asserts that a bundle containing only a
// manifest record (atb bundle new, no appended events) reports chain_valid=true,
// has exactly one record, and matches no profiles. This documents the behaviour
// for empty-ish bundles that have a valid chain but no workflow events.
func TestRunVerify_ManifestOnlyBundle(t *testing.T) {
	b, err := bundle.New()
	if err != nil {
		t.Fatalf("new bundle: %v", err)
	}
	// Only the manifest record — no events appended.
	if len(b.Records) != 1 {
		t.Fatalf("expected exactly 1 manifest record, got %d", len(b.Records))
	}
	path := writeVerifyTestBundle(t, b)

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	exitCode := runVerify([]string{"--bundle", path, "--json"}, &stdout, &stderr)
	if exitCode != exitSuccess {
		t.Fatalf("unexpected exit code: got %d want %d (stderr=%q)", exitCode, exitSuccess, stderr.String())
	}

	var report verifypkg.Report
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("unmarshal verify report: %v", err)
	}
	if !report.Integrity.ChainValid {
		t.Fatalf("expected chain_valid=true for manifest-only bundle, got %+v", report.Integrity)
	}
	if len(report.Profiles) != 0 {
		t.Fatalf("expected no matched profiles for manifest-only bundle, got %d", len(report.Profiles))
	}
}

func writeVerifyTestKeypair(t testing.TB) (keyPath, publicKeyBase64 string) {
	t.Helper()

	publicKey, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate Ed25519 keypair: %v", err)
	}
	privatePEM, err := marshalEd25519PrivateKeyPEM(privateKey)
	if err != nil {
		t.Fatalf("marshal private key: %v", err)
	}
	keyPath = filepath.Join(t.TempDir(), "atb-key.pem")
	if err := os.WriteFile(keyPath, privatePEM, 0600); err != nil {
		t.Fatalf("write private key: %v", err)
	}
	return keyPath, base64.StdEncoding.EncodeToString(publicKey)
}

func signVerifyTestBundle(t testing.TB, bundlePath, keyPath string) {
	t.Helper()

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	if exitCode := runSign([]string{"--bundle", bundlePath, "--key", keyPath}, &stdout, &stderr); exitCode != exitSuccess {
		t.Fatalf("sign exit code = %d, want %d (stderr=%q)", exitCode, exitSuccess, stderr.String())
	}
}

func verifyTestBundleHead(t testing.TB, bundlePath string) string {
	t.Helper()

	b, err := bundle.Load(bundlePath)
	if err != nil {
		t.Fatalf("load bundle: %v", err)
	}
	if len(b.Records) == 0 {
		t.Fatal("bundle has no records")
	}
	return b.Records[len(b.Records)-1].Hash
}

func writeVerifyTestBundle(t testing.TB, b *bundle.Bundle) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "bundle.atb")
	if err := b.Save(path); err != nil {
		t.Fatalf("save bundle: %v", err)
	}
	return path
}

func writeRawVerifyFile(t testing.TB, content string) string {
	t.Helper()

	path := filepath.Join(t.TempDir(), "bundle.atb")
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatalf("write raw verify file: %v", err)
	}
	return path
}

func buildUnrelatedRootPEM(t testing.TB) []byte {
	t.Helper()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate root key: %v", err)
	}
	template := &x509.Certificate{
		SerialNumber:          big.NewInt(100),
		Subject:               pkix.Name{CommonName: "ATB Unrelated TSA Root"},
		NotBefore:             time.Date(2026, 3, 27, 0, 0, 0, 0, time.UTC),
		NotAfter:              time.Date(2026, 3, 29, 0, 0, 0, 0, time.UTC),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatalf("create unrelated root cert: %v", err)
	}
	return pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
}

func TestRunVerify_SchemaOutput(t *testing.T) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	exitCode := runVerify([]string{"--schema"}, &stdout, &stderr)
	if exitCode != exitSuccess {
		t.Fatalf("exit=%d stderr=%q", exitCode, stderr.String())
	}
	var doc map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &doc); err != nil {
		t.Fatalf("schema is not valid JSON: %v", err)
	}
	if doc["$schema"] == nil {
		t.Fatal("schema missing $schema")
	}

	dir := t.TempDir()
	outPath := filepath.Join(dir, "verify.report.schema.json")
	exitCode = runVerify([]string{"--schema", "--schema-out", outPath}, &stdout, &stderr)
	if exitCode != exitSuccess {
		t.Fatalf("schema-out exit=%d", exitCode)
	}
	if _, err := os.Stat(outPath); err != nil {
		t.Fatalf("schema file missing: %v", err)
	}
	if runtime.GOOS != "windows" { // Unix permission bits are not enforced on Windows file modes
		info, err := os.Stat(outPath)
		if err != nil {
			t.Fatalf("stat schema file: %v", err)
		}
		if got := info.Mode().Perm(); got != 0o600 {
			t.Fatalf("schema file mode=%#o, want 0600", got)
		}
	}
}

func TestRunVerify_ExpectedMismatchReportDoesNotPass(t *testing.T) {
	bundlePath := writeVerifyTestBundle(t, buildCLIPrivilegedToolActionBundle(t))
	keyPath, publicKey := writeVerifyTestKeypair(t)
	signVerifyTestBundle(t, bundlePath, keyPath)
	wrongHead := strings.Repeat("0", 64)

	var structured bytes.Buffer
	var structuredErr bytes.Buffer
	exitCode := runVerify([]string{"--bundle", bundlePath, "--format", "json", "--expected-signer", publicKey, "--expected-head", wrongHead}, &structured, &structuredErr)
	if exitCode != exitIntegrityFailure {
		t.Fatalf("structured exit = %d, want %d", exitCode, exitIntegrityFailure)
	}
	var stable verifypkg.VerifierReport
	if err := json.Unmarshal(structured.Bytes(), &stable); err != nil {
		t.Fatalf("decode stable report: %v (stdout=%q)", err, structured.String())
	}
	if stable.Pass {
		t.Fatal("stable report pass=true on expected-head mismatch")
	}
	if stable.GateResult.Pass {
		t.Fatal("stable gate_result.pass=true on expected-head mismatch")
	}
	found := false
	for _, failure := range stable.Failures {
		if failure.Kind == "expected_evidence_mismatch" {
			found = true
		}
	}
	if !found {
		t.Fatalf("stable failures = %+v, want expected_evidence_mismatch", stable.Failures)
	}

	var text bytes.Buffer
	var textErr bytes.Buffer
	if code := runVerify([]string{"--bundle", bundlePath, "--expected-signer", publicKey, "--expected-head", wrongHead}, &text, &textErr); code != exitIntegrityFailure {
		t.Fatalf("text exit = %d, want %d", code, exitIntegrityFailure)
	}
	if !strings.Contains(text.String(), "Verification: FAIL") || strings.Contains(text.String(), "Verification: PASS") {
		t.Fatalf("text report does not fail closed:\n%s", text.String())
	}
	if !strings.Contains(text.String(), "Expected Evidence") {
		t.Fatalf("text report lacks expected-evidence section:\n%s", text.String())
	}
}

func TestRunVerify_ExpectedMismatchPrecedesProfileFailure(t *testing.T) {
	b := newTestBundle(t)
	appendTestBundleEvent(t, b, "ai.request.received", map[string]any{
		"request_id": "req-1", "actor_id_hash": "actor-hash", "purpose_tag": "approve-change",
	})
	appendTestBundleEvent(t, b, "ai.action.precommit", map[string]any{
		"action_id": "act-1", "action_type": "deploy_change", "action_parameters_digest": "params-digest",
		"target_resource_id": "svc-1", "intended_effect": "deploy",
	})
	bundlePath := writeVerifyTestBundle(t, b)
	keyPath, publicKey := writeVerifyTestKeypair(t)
	signVerifyTestBundle(t, bundlePath, keyPath)

	var stdout, stderr bytes.Buffer
	exitCode := runVerify([]string{"--bundle", bundlePath, "--expected-signer", publicKey, "--expected-head", strings.Repeat("0", 64)}, &stdout, &stderr)
	if exitCode != exitIntegrityFailure {
		t.Fatalf("exit = %d, want %d (stderr=%q)", exitCode, exitIntegrityFailure, stderr.String())
	}
}

func TestRunVerify_ExpectedFlagsDuplicateRejected(t *testing.T) {
	bundlePath := writeVerifyTestBundle(t, buildCLIPrivilegedToolActionBundle(t))
	_, publicKey := writeVerifyTestKeypair(t)
	head := strings.Repeat("a", 64)
	for _, args := range [][]string{
		{"--bundle", bundlePath, "--expected-head", head, "--expected-head", head},
		{"--bundle", bundlePath, "--expected-head=" + head, "--expected-head", head},
		{"--bundle", bundlePath, "--expected-head", head, "--expected-head=" + head},
		{"--bundle", bundlePath, "--expected-signer", publicKey, "--expected-signer", publicKey},
		{"--bundle", bundlePath, "--expected-signer=" + publicKey, "--expected-signer", publicKey},
		{"--bundle", bundlePath, "--expected-signer", publicKey, "--expected-signer=" + publicKey},
	} {
		var stdout, stderr bytes.Buffer
		if code := runVerify(args, &stdout, &stderr); code != exitUserError {
			t.Fatalf("duplicate flags exit = %d, want %d (stderr=%q)", code, exitUserError, stderr.String())
		}
		if !strings.Contains(stderr.String(), "already set") {
			t.Fatalf("stderr = %q, want already set", stderr.String())
		}
	}
}

func TestRunVerify_ExpectedSignerDoesNotBindTail(t *testing.T) {
	bundlePath := writeVerifyTestBundle(t, buildCLIPrivilegedToolActionBundle(t))
	keyPath, publicKey := writeVerifyTestKeypair(t)
	signVerifyTestBundle(t, bundlePath, keyPath)
	oldHead := verifyTestBundleHead(t, bundlePath)

	b, err := bundle.Load(bundlePath)
	if err != nil {
		t.Fatalf("load signed bundle: %v", err)
	}
	if err := b.Append("dev.note", map[string]any{"note": "unsigned tail"}); err != nil {
		t.Fatalf("append tail: %v", err)
	}
	if err := b.Save(bundlePath); err != nil {
		t.Fatalf("save tail: %v", err)
	}

	var stdout, stderr bytes.Buffer
	if code := runVerify([]string{"--bundle", bundlePath, "--expected-signer", publicKey, "--expected-head", oldHead}, &stdout, &stderr); code != exitIntegrityFailure {
		t.Fatalf("tail with old head exit = %d, want %d (stderr=%q)", code, exitIntegrityFailure, stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := runVerify([]string{"--bundle", bundlePath, "--expected-signer", publicKey}, &stdout, &stderr); code != exitSuccess {
		t.Fatalf("tail with signer-only exit = %d, want %d (stderr=%q)", code, exitSuccess, stderr.String())
	}
}
