// SPDX-License-Identifier: MIT

package release_test

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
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

const testCommit = "0123456789abcdef0123456789abcdef01234567"

type testKey struct {
	entry   release.SignerEntry
	private ed25519.PrivateKey
}

func newTestKey(t *testing.T, keyID string) testKey {
	t.Helper()
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	der, err := x509.MarshalPKIXPublicKey(public)
	if err != nil {
		t.Fatalf("marshal public key: %v", err)
	}
	return testKey{
		entry: release.SignerEntry{
			KeyID:        keyID,
			PublicKeyPEM: string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})),
			DERSHA256:    derFingerprint(der),
		},
		private: private,
	}
}

func derFingerprint(der []byte) string {
	sum := sha256.Sum256(der)
	return hex.EncodeToString(sum[:])
}

func signersFile(entries ...release.SignerEntry) release.SignersFile {
	return release.SignersFile{Schema: release.SignersSchema, Signers: entries}
}

func signersJSON(t *testing.T, file release.SignersFile) []byte {
	t.Helper()
	raw, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		t.Fatalf("marshal signers: %v", err)
	}
	return append(raw, byte(10))
}

func writeArtefact(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write artefact: %v", err)
	}
	return path
}

func buildTestManifest(t *testing.T, key testKey, version, commit string, inputs ...release.ArtefactInput) (release.Manifest, []byte) {
	t.Helper()
	manifest, err := release.BuildManifest(version, commit, key.entry.KeyID, signersFile(key.entry), inputs)
	if err != nil {
		t.Fatalf("build manifest: %v", err)
	}
	raw, err := manifest.MarshalCanonical()
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	return manifest, raw
}

func mustCanonical(t *testing.T, manifest release.Manifest) []byte {
	t.Helper()
	raw, err := manifest.MarshalCanonical()
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	return raw
}

func TestParseArtefactSpec(t *testing.T) {
	tests := []struct {
		name     string
		spec     string
		wantName string
		wantPath string
		wantErr  bool
	}{
		{name: "valid", spec: "atb-linux-amd64=./dist/atb", wantName: "atb-linux-amd64", wantPath: "./dist/atb"},
		{name: "first equals sign", spec: "name=a=b", wantName: "name", wantPath: "a=b"},
		{name: "missing equals", spec: "name", wantErr: true},
		{name: "empty name", spec: "=path", wantErr: true},
		{name: "empty path", spec: "name=", wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			input, err := release.ParseArtefactSpec(tc.spec)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("ParseArtefactSpec(%q) error = nil, want error", tc.spec)
				}
				return
			}
			if err != nil {
				t.Fatalf("ParseArtefactSpec(%q) error = %v", tc.spec, err)
			}
			if input.Name != tc.wantName || input.Path != tc.wantPath {
				t.Fatalf("ParseArtefactSpec(%q) = %+v, want name=%q path=%q", tc.spec, input, tc.wantName, tc.wantPath)
			}
		})
	}
}

func TestBuildManifest(t *testing.T) {
	key := newTestKey(t, "atb-release-2026")
	signers := signersFile(key.entry)

	t.Run("valid sorts artefacts", func(t *testing.T) {
		dir := t.TempDir()
		first := writeArtefact(t, dir, "first", "one")
		second := writeArtefact(t, dir, "second", "two-two")
		manifest, err := release.BuildManifest("2.0.0", testCommit, key.entry.KeyID, signers, []release.ArtefactInput{
			{Name: "z-last", Path: second},
			{Name: "a-first", Path: first},
		})
		if err != nil {
			t.Fatalf("BuildManifest error = %v", err)
		}
		if manifest.Schema != release.ManifestSchema {
			t.Fatalf("schema = %q", manifest.Schema)
		}
		if len(manifest.Artefacts) != 2 || manifest.Artefacts[0].Name != "a-first" || manifest.Artefacts[1].Name != "z-last" {
			t.Fatalf("artefacts = %+v, want sorted names", manifest.Artefacts)
		}
		if manifest.Artefacts[0].Size != 3 {
			t.Fatalf("a-first size = %d, want 3", manifest.Artefacts[0].Size)
		}
		sum := sha256.Sum256([]byte("one"))
		if manifest.Artefacts[0].SHA256 != hex.EncodeToString(sum[:]) {
			t.Fatalf("a-first sha256 = %q", manifest.Artefacts[0].SHA256)
		}
		if manifest.Signer.DERSHA256 != key.entry.DERSHA256 {
			t.Fatalf("signer fingerprint = %q, want %q", manifest.Signer.DERSHA256, key.entry.DERSHA256)
		}
	})

	dir := t.TempDir()
	artefactPath := writeArtefact(t, dir, "atb", "payload")
	validInputs := []release.ArtefactInput{{Name: "atb-linux-amd64", Path: artefactPath}}

	t.Run("bad version", func(t *testing.T) {
		for _, version := range []string{"v2.0.0", "2.0", "02.0.0", "2.0.0-rc1"} {
			if _, err := release.BuildManifest(version, testCommit, key.entry.KeyID, signers, validInputs); err == nil {
				t.Fatalf("BuildManifest(%q) error = nil, want error", version)
			}
		}
	})

	t.Run("bad commit", func(t *testing.T) {
		for _, commit := range []string{"abc", strings.Repeat("A", 40), strings.Repeat("g", 40)} {
			if _, err := release.BuildManifest("2.0.0", commit, key.entry.KeyID, signers, validInputs); err == nil {
				t.Fatalf("BuildManifest commit %q error = nil, want error", commit)
			}
		}
	})

	t.Run("duplicate names", func(t *testing.T) {
		inputs := []release.ArtefactInput{
			{Name: "same", Path: artefactPath},
			{Name: "same", Path: artefactPath},
		}
		if _, err := release.BuildManifest("2.0.0", testCommit, key.entry.KeyID, signers, inputs); err == nil {
			t.Fatalf("BuildManifest duplicate names error = nil, want error")
		}
	})

	t.Run("empty artefacts", func(t *testing.T) {
		if _, err := release.BuildManifest("2.0.0", testCommit, key.entry.KeyID, signers, nil); err == nil {
			t.Fatalf("BuildManifest empty artefacts error = nil, want error")
		}
	})

	t.Run("missing file", func(t *testing.T) {
		inputs := []release.ArtefactInput{{Name: "atb-linux-amd64", Path: filepath.Join(dir, "absent")}}
		if _, err := release.BuildManifest("2.0.0", testCommit, key.entry.KeyID, signers, inputs); err == nil {
			t.Fatalf("BuildManifest missing file error = nil, want error")
		}
	})

	t.Run("path-like names", func(t *testing.T) {
		for _, name := range []string{"../atb", "dir/name", "dir\name"} {
			inputs := []release.ArtefactInput{{Name: name, Path: artefactPath}}
			if _, err := release.BuildManifest("2.0.0", testCommit, key.entry.KeyID, signers, inputs); err == nil {
				t.Fatalf("BuildManifest name %q error = nil, want error", name)
			}
		}
	})

	t.Run("unknown key id", func(t *testing.T) {
		_, err := release.BuildManifest("2.0.0", testCommit, "missing-key", signers, validInputs)
		if !errors.Is(err, release.ErrSigner) {
			t.Fatalf("BuildManifest unknown key error = %v, want ErrSigner", err)
		}
	})
}

func TestParseManifest(t *testing.T) {
	key := newTestKey(t, "atb-release-2026")
	dir := t.TempDir()
	path := writeArtefact(t, dir, "atb", "payload")
	_, raw := buildTestManifest(t, key, "2.0.0", testCommit, release.ArtefactInput{Name: "atb-linux-amd64", Path: path})

	t.Run("canonical", func(t *testing.T) {
		parsed, err := release.ParseManifest(raw)
		if err != nil {
			t.Fatalf("ParseManifest error = %v", err)
		}
		if parsed.Version != "2.0.0" || parsed.SourceCommit != testCommit {
			t.Fatalf("parsed = %+v", parsed)
		}
		if string(mustCanonical(t, parsed)) != string(raw) {
			t.Fatalf("canonical bytes changed after parse")
		}
	})

	lines := strings.Split(string(raw), "\n")
	if len(lines) < 3 {
		t.Fatalf("canonical manifest has %d lines", len(lines))
	}
	reordered := append([]string(nil), lines...)
	reordered[1], reordered[2] = reordered[2], reordered[1]

	tests := []struct {
		name string
		raw  []byte
	}{
		{name: "extra trailing newline", raw: append(append([]byte(nil), raw...), byte(10))},
		{name: "trailing data", raw: append(append([]byte(nil), raw...), []byte("{}")...)},
		{name: "reordered keys", raw: []byte(strings.Join(reordered, "\n"))},
		{name: "unknown field", raw: []byte(strings.Replace(string(raw), "{\n", "{\n  \"extra\": true,\n", 1))},
		{name: "duplicate key", raw: []byte(strings.Replace(string(raw), "{\n", "{\n  \"schema\": \"atb.release.manifest.v1\",\n", 1))},
		{name: "empty", raw: nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := release.ParseManifest(tc.raw); !errors.Is(err, release.ErrManifest) {
				t.Fatalf("ParseManifest error = %v, want ErrManifest", err)
			}
		})
	}
}

func TestParseSigners(t *testing.T) {
	key := newTestKey(t, "atb-release-2026")
	valid := signersJSON(t, signersFile(key.entry))

	t.Run("valid", func(t *testing.T) {
		parsed, err := release.ParseSigners(valid)
		if err != nil {
			t.Fatalf("ParseSigners error = %v", err)
		}
		if len(parsed.Signers) != 1 || parsed.Signers[0].KeyID != key.entry.KeyID {
			t.Fatalf("parsed = %+v", parsed)
		}
	})

	t.Run("duplicate key", func(t *testing.T) {
		raw := []byte(`{"schema":"atb.release.signers.v1","schema":"atb.release.signers.v1","signers":[]}`)
		if _, err := release.ParseSigners(raw); !errors.Is(err, release.ErrSigner) {
			t.Fatalf("ParseSigners error = %v, want ErrSigner", err)
		}
	})

	t.Run("unknown field", func(t *testing.T) {
		raw := []byte(strings.Replace(string(valid), "{\n", "{\n  \"extra\": true,\n", 1))
		if _, err := release.ParseSigners(raw); !errors.Is(err, release.ErrSigner) {
			t.Fatalf("ParseSigners error = %v, want ErrSigner", err)
		}
	})

	t.Run("schema mismatch", func(t *testing.T) {
		raw := []byte(strings.Replace(string(valid), "atb.release.signers.v1", "atb.release.other.v1", 1))
		if _, err := release.ParseSigners(raw); !errors.Is(err, release.ErrSigner) {
			t.Fatalf("ParseSigners error = %v, want ErrSigner", err)
		}
	})

	t.Run("non-Ed25519 key", func(t *testing.T) {
		private, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatalf("generate ECDSA key: %v", err)
		}
		der, err := x509.MarshalPKIXPublicKey(&private.PublicKey)
		if err != nil {
			t.Fatalf("marshal ECDSA key: %v", err)
		}
		entry := release.SignerEntry{
			KeyID:        "ecdsa-key",
			PublicKeyPEM: string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})),
			DERSHA256:    derFingerprint(der),
		}
		if _, err := release.ParseSigners(signersJSON(t, signersFile(entry))); !errors.Is(err, release.ErrSigner) {
			t.Fatalf("ParseSigners error = %v, want ErrSigner", err)
		}
	})

	t.Run("fingerprint mismatch", func(t *testing.T) {
		entry := key.entry
		entry.DERSHA256 = strings.Repeat("0", 64)
		if _, err := release.ParseSigners(signersJSON(t, signersFile(entry))); !errors.Is(err, release.ErrSigner) {
			t.Fatalf("ParseSigners error = %v, want ErrSigner", err)
		}
	})

	t.Run("duplicate key id", func(t *testing.T) {
		second := newTestKey(t, key.entry.KeyID)
		if _, err := release.ParseSigners(signersJSON(t, signersFile(key.entry, second.entry))); !errors.Is(err, release.ErrSigner) {
			t.Fatalf("ParseSigners error = %v, want ErrSigner", err)
		}
	})

	t.Run("duplicate fingerprint", func(t *testing.T) {
		second := key.entry
		second.KeyID = "other-key"
		if _, err := release.ParseSigners(signersJSON(t, signersFile(key.entry, second))); !errors.Is(err, release.ErrSigner) {
			t.Fatalf("ParseSigners error = %v, want ErrSigner", err)
		}
	})

	t.Run("empty signers", func(t *testing.T) {
		if _, err := release.ParseSigners(signersJSON(t, signersFile())); !errors.Is(err, release.ErrSigner) {
			t.Fatalf("ParseSigners error = %v, want ErrSigner", err)
		}
	})
}
