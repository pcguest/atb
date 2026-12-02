// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pcguest/atb/v2/internal/release"
)

type cliKey struct {
	entry   release.SignerEntry
	private ed25519.PrivateKey
}

func newCLIKey(t *testing.T) cliKey {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	der, err := x509.MarshalPKIXPublicKey(public)
	if err != nil {
		t.Fatalf("marshal public key: %v", err)
	}
	sum := sha256.Sum256(der)
	return cliKey{
		entry: release.SignerEntry{
			KeyID:        "atb-release-2026",
			PublicKeyPEM: string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})),
			DERSHA256:    hex.EncodeToString(sum[:]),
		},
		private: private,
	}
}

func writeSigners(t *testing.T, path string, entry release.SignerEntry) {
	t.Helper()
	raw, err := json.MarshalIndent(release.SignersFile{
		Schema:  release.SignersSchema,
		Signers: []release.SignerEntry{entry},
	}, "", "  ")
	if err != nil {
		t.Fatalf("marshal signers: %v", err)
	}
	raw = append(raw, byte(10))
	if err := os.WriteFile(path, raw, 0o644); err != nil {
		t.Fatalf("write signers: %v", err)
	}
}

type cliFixture struct {
	dir           string
	version       string
	commit        string
	key           cliKey
	signersPath   string
	artefactName  string
	artefactPath  string
	manifestPath  string
	signaturePath string
	manifestRaw   []byte
}

func newCLIFixture(t *testing.T) cliFixture {
	t.Helper()
	dir := t.TempDir()
	key := newCLIKey(t)
	artefactName := "atb-linux-amd64"
	artefactPath := filepath.Join(dir, artefactName)
	if err := os.WriteFile(artefactPath, []byte("binary payload"), 0o644); err != nil {
		t.Fatalf("write artefact: %v", err)
	}
	signersPath := filepath.Join(dir, "signers.json")
	writeSigners(t, signersPath, key.entry)
	return cliFixture{
		dir:          dir,
		version:      "2.0.0",
		commit:       "0123456789abcdef0123456789abcdef01234567",
		key:          key,
		signersPath:  signersPath,
		artefactName: artefactName,
		artefactPath: artefactPath,
	}
}

func (f cliFixture) manifestArgs(output string) []string {
	return []string{
		"manifest",
		"--version", f.version,
		"--commit", f.commit,
		"--signers", f.signersPath,
		"--key-id", f.key.entry.KeyID,
		"--artefact", f.artefactName + "=" + f.artefactPath,
		"--output", output,
	}
}

func (f cliFixture) withSignedManifest(t *testing.T) cliFixture {
	t.Helper()
	f.manifestPath = filepath.Join(f.dir, "release-manifest.json")
	var stdout, stderr bytes.Buffer
	if code := run(f.manifestArgs(f.manifestPath), &stdout, &stderr); code != exitSuccess {
		t.Fatalf("manifest exit code = %d, want %d, stderr=%s", code, exitSuccess, stderr.String())
	}
	raw, err := os.ReadFile(f.manifestPath)
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	f.manifestRaw = raw
	f.signaturePath = filepath.Join(f.dir, "release-manifest.sig")
	if err := os.WriteFile(f.signaturePath, ed25519.Sign(f.key.private, raw), 0o644); err != nil {
		t.Fatalf("write signature: %v", err)
	}
	return f
}

func (f cliFixture) verifyArgs() []string {
	return f.verifyArgsWith(f.version, f.commit)
}

func (f cliFixture) verifyArgsWith(version, commit string) []string {
	return []string{
		"verify",
		"--manifest", f.manifestPath,
		"--signature", f.signaturePath,
		"--signers", f.signersPath,
		"--version", version,
		"--commit", commit,
		"--artefact", f.artefactName + "=" + f.artefactPath,
	}
}

func TestCLIEndToEnd(t *testing.T) {
	fixture := newCLIFixture(t).withSignedManifest(t)
	var stdout, stderr bytes.Buffer
	code := run(fixture.verifyArgsWith("v"+fixture.version, strings.ToUpper(fixture.commit)), &stdout, &stderr)
	if code != exitSuccess {
		t.Fatalf("verify exit code = %d, want %d, stderr=%s", code, exitSuccess, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("verify stderr = %q, want empty", stderr.String())
	}
	output := stdout.String()
	for _, want := range []string{
		"manifest: " + fixture.manifestPath,
		"version: 2.0.0",
		"source_commit: " + fixture.commit,
		"signer_key_id: " + fixture.key.entry.KeyID,
		"signer_der_sha256: " + fixture.key.entry.DERSHA256,
		"signature: verified over the exact manifest bytes",
		"artefacts: 1 of 1 verified",
		"status: verified",
	} {
		if !strings.Contains(output, want) {
			t.Fatalf("verify output missing %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, "note: partial artefact check") {
		t.Fatalf("verify output contains partial-check note for a complete check:\n%s", output)
	}
}

func TestManifestStdoutIsCanonical(t *testing.T) {
	fixture := newCLIFixture(t)
	var stdout, stderr bytes.Buffer
	code := run(fixture.manifestArgs("-"), &stdout, &stderr)
	if code != exitSuccess {
		t.Fatalf("manifest exit code = %d, want %d, stderr=%s", code, exitSuccess, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("manifest stderr = %q, want empty", stderr.String())
	}
	parsed, err := release.ParseManifest(stdout.Bytes())
	if err != nil {
		t.Fatalf("stdout is not a canonical manifest: %v", err)
	}
	canonical, err := parsed.MarshalCanonical()
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	if !bytes.Equal(stdout.Bytes(), canonical) {
		t.Fatalf("stdout bytes are not canonical")
	}
}

func replaceArg(args []string, flagName, value string) []string {
	out := append([]string(nil), args...)
	for i := 0; i+1 < len(out); i++ {
		if out[i] == flagName {
			out[i+1] = value
			return out
		}
	}
	return out
}

func TestUsageErrors(t *testing.T) {
	fixture := newCLIFixture(t)
	tests := []struct {
		name string
		args []string
	}{
		{name: "no arguments", args: nil},
		{name: "unknown command", args: []string{"unknown"}},
		{
			name: "manifest missing version",
			args: []string{"manifest", "--commit", fixture.commit, "--signers", fixture.signersPath, "--key-id", fixture.key.entry.KeyID, "--artefact", fixture.artefactName + "=" + fixture.artefactPath},
		},
		{
			name: "manifest no artefacts",
			args: []string{"manifest", "--version", fixture.version, "--commit", fixture.commit, "--signers", fixture.signersPath, "--key-id", fixture.key.entry.KeyID},
		},
		{
			name: "verify no artefacts",
			args: []string{"verify", "--manifest", "m", "--signature", "s", "--signers", "x", "--version", fixture.version, "--commit", fixture.commit},
		},
		{name: "verify bad format", args: []string{"verify", "--format", "yaml"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(tc.args, &stdout, &stderr)
			if code != exitUsage {
				t.Fatalf("run() exit code = %d, want %d, stderr=%s", code, exitUsage, stderr.String())
			}
		})
	}
}

func TestHelpExitsZero(t *testing.T) {
	tests := [][]string{{"help"}, {"--help"}, {"-h"}, {"manifest", "--help"}, {"verify", "--help"}}
	for _, args := range tests {
		var stdout, stderr bytes.Buffer
		code := run(args, &stdout, &stderr)
		if code != exitSuccess {
			t.Fatalf("run(%v) exit code = %d, want %d, stderr=%s", args, code, exitSuccess, stderr.String())
		}
		if !strings.Contains(stdout.String(), "atb-release manifest") {
			t.Fatalf("run(%v) stdout missing usage: %q", args, stdout.String())
		}
	}
}

func TestVerifyFailuresExitTwo(t *testing.T) {
	t.Run("altered artefact", func(t *testing.T) {
		fixture := newCLIFixture(t).withSignedManifest(t)
		if err := os.WriteFile(fixture.artefactPath, []byte("tampered payload"), 0o644); err != nil {
			t.Fatalf("write tampered artefact: %v", err)
		}
		var stdout, stderr bytes.Buffer
		code := run(fixture.verifyArgs(), &stdout, &stderr)
		if code != exitVerification {
			t.Fatalf("verify exit code = %d, want %d", code, exitVerification)
		}
		got := stderr.String()
		if !strings.Contains(got, "status: failed") || !strings.Contains(got, "error:") {
			t.Fatalf("verify stderr = %q", got)
		}
		if !strings.Contains(got, "sha256 mismatch") && !strings.Contains(got, "size mismatch") {
			t.Fatalf("verify stderr = %q, want sha256 or size mismatch", got)
		}
	})

	t.Run("wrong version", func(t *testing.T) {
		fixture := newCLIFixture(t).withSignedManifest(t)
		var stdout, stderr bytes.Buffer
		code := run(fixture.verifyArgsWith("9.9.9", fixture.commit), &stdout, &stderr)
		if code != exitVerification {
			t.Fatalf("verify exit code = %d, want %d", code, exitVerification)
		}
		if !strings.Contains(stderr.String(), "version mismatch") {
			t.Fatalf("verify stderr = %q, want version mismatch", stderr.String())
		}
	})

	t.Run("missing manifest", func(t *testing.T) {
		fixture := newCLIFixture(t).withSignedManifest(t)
		args := replaceArg(fixture.verifyArgs(), "--manifest", filepath.Join(fixture.dir, "absent.json"))
		var stdout, stderr bytes.Buffer
		code := run(args, &stdout, &stderr)
		if code != exitVerification {
			t.Fatalf("verify exit code = %d, want %d", code, exitVerification)
		}
		if !strings.Contains(stderr.String(), "read manifest") {
			t.Fatalf("verify stderr = %q, want read manifest", stderr.String())
		}
	})

	t.Run("missing signature", func(t *testing.T) {
		fixture := newCLIFixture(t).withSignedManifest(t)
		args := replaceArg(fixture.verifyArgs(), "--signature", filepath.Join(fixture.dir, "absent.sig"))
		var stdout, stderr bytes.Buffer
		code := run(args, &stdout, &stderr)
		if code != exitVerification {
			t.Fatalf("verify exit code = %d, want %d", code, exitVerification)
		}
		if !strings.Contains(stderr.String(), "read signature") {
			t.Fatalf("verify stderr = %q, want read signature", stderr.String())
		}
	})

	t.Run("non-canonical manifest", func(t *testing.T) {
		fixture := newCLIFixture(t).withSignedManifest(t)
		raw := append(append([]byte(nil), fixture.manifestRaw...), byte(10))
		if err := os.WriteFile(fixture.manifestPath, raw, 0o644); err != nil {
			t.Fatalf("write non-canonical manifest: %v", err)
		}
		var stdout, stderr bytes.Buffer
		code := run(fixture.verifyArgs(), &stdout, &stderr)
		if code != exitVerification {
			t.Fatalf("verify exit code = %d, want %d", code, exitVerification)
		}
		if !strings.Contains(stderr.String(), "not canonical") {
			t.Fatalf("verify stderr = %q, want not canonical", stderr.String())
		}
	})
}

func TestVerifyJSON(t *testing.T) {
	fixture := newCLIFixture(t).withSignedManifest(t)
	args := append(fixture.verifyArgs(), "--format", "json")
	var stdout, stderr bytes.Buffer
	code := run(args, &stdout, &stderr)
	if code != exitSuccess {
		t.Fatalf("verify exit code = %d, want %d, stderr=%s", code, exitSuccess, stderr.String())
	}
	var payload map[string]any
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal verify JSON: %v, output=%s", err, stdout.String())
	}
	if payload["status"] != "verified" {
		t.Fatalf("status = %v", payload["status"])
	}
	if payload["manifest"] != fixture.manifestPath {
		t.Fatalf("manifest = %v", payload["manifest"])
	}
	if payload["version"] != fixture.version || payload["source_commit"] != fixture.commit {
		t.Fatalf("version/commit = %v/%v", payload["version"], payload["source_commit"])
	}
	if payload["signer_key_id"] != fixture.key.entry.KeyID || payload["signer_der_sha256"] != fixture.key.entry.DERSHA256 {
		t.Fatalf("signer = %v/%v", payload["signer_key_id"], payload["signer_der_sha256"])
	}
	if payload["signature_verified"] != true {
		t.Fatalf("signature_verified = %v", payload["signature_verified"])
	}
	if payload["artefacts_verified"] != float64(1) {
		t.Fatalf("artefacts_verified = %v", payload["artefacts_verified"])
	}
	if payload["artefacts_in_manifest"] != float64(1) {
		t.Fatalf("artefacts_in_manifest = %v", payload["artefacts_in_manifest"])
	}

	stdout.Reset()
	stderr.Reset()
	failureArgs := append(fixture.verifyArgsWith("9.9.9", fixture.commit), "--format", "json")
	code = run(failureArgs, &stdout, &stderr)
	if code != exitVerification {
		t.Fatalf("verify exit code = %d, want %d", code, exitVerification)
	}
	payload = nil
	if err := json.Unmarshal(stdout.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal failure JSON: %v, output=%s", err, stdout.String())
	}
	if payload["status"] != "failed" {
		t.Fatalf("status = %v", payload["status"])
	}
	if message, ok := payload["error"].(string); !ok || message == "" {
		t.Fatalf("error = %v", payload["error"])
	}
}

type failingWriter struct {
	err error
}

func (w failingWriter) Write(p []byte) (int, error) {
	return 0, w.err
}

func TestVerifyOutputWriteFailure(t *testing.T) {
	fixture := newCLIFixture(t).withSignedManifest(t)
	for _, format := range []string{"text", "json"} {
		t.Run(format, func(t *testing.T) {
			args := append(fixture.verifyArgs(), "--format", format)
			var stderr bytes.Buffer
			code := run(args, failingWriter{err: errors.New("stdout unavailable")}, &stderr)
			if code == exitSuccess {
				t.Fatalf("verify exit code = %d, want non-zero when stdout fails", code)
			}
			if code != exitUsage {
				t.Fatalf("verify exit code = %d, want %d", code, exitUsage)
			}
			if !strings.Contains(stderr.String(), "write output") {
				t.Fatalf("verify stderr = %q, want write output", stderr.String())
			}
		})
	}
}
