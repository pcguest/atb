// SPDX-License-Identifier: MIT

package release_test

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pcguest/atb/v2/internal/release"
)

type verifyFixture struct {
	key          testKey
	manifest     release.Manifest
	manifestRaw  []byte
	signature    []byte
	signersRaw   []byte
	artefactName string
	artefactPath string
}

func newVerifyFixture(t *testing.T) verifyFixture {
	t.Helper()
	key := newTestKey(t, "atb-release-2026")
	dir := t.TempDir()
	name := "atb-linux-amd64"
	path := writeArtefact(t, dir, name, "binary payload")
	manifest, raw := buildTestManifest(t, key, "2.0.0", testCommit, release.ArtefactInput{Name: name, Path: path})
	return verifyFixture{
		key:          key,
		manifest:     manifest,
		manifestRaw:  raw,
		signature:    ed25519.Sign(key.private, raw),
		signersRaw:   signersJSON(t, signersFile(key.entry)),
		artefactName: name,
		artefactPath: path,
	}
}

func (f verifyFixture) options() release.VerifyOptions {
	return release.VerifyOptions{
		ExpectedVersion: "2.0.0",
		ExpectedCommit:  testCommit,
		Artefacts:       map[string]string{f.artefactName: f.artefactPath},
	}
}

func TestVerify(t *testing.T) {
	t.Run("valid", func(t *testing.T) {
		fixture := newVerifyFixture(t)
		opts := fixture.options()
		opts.ExpectedVersion = "v2.0.0"
		opts.ExpectedCommit = strings.ToUpper(testCommit)
		result, err := release.Verify(fixture.manifestRaw, fixture.signature, fixture.signersRaw, opts)
		if err != nil {
			t.Fatalf("Verify error = %v", err)
		}
		if result.Version != "2.0.0" || result.SourceCommit != testCommit {
			t.Fatalf("result = %+v", result)
		}
		if result.SignerKeyID != fixture.key.entry.KeyID || result.SignerDERSHA256 != fixture.key.entry.DERSHA256 {
			t.Fatalf("result signer = %+v", result)
		}
		if result.ArtefactsVerified != 1 {
			t.Fatalf("ArtefactsVerified = %d, want 1", result.ArtefactsVerified)
		}
		if result.ArtefactsInManifest != 1 {
			t.Fatalf("ArtefactsInManifest = %d, want 1", result.ArtefactsInManifest)
		}
	})

	t.Run("missing signature", func(t *testing.T) {
		fixture := newVerifyFixture(t)
		_, err := release.Verify(fixture.manifestRaw, nil, fixture.signersRaw, fixture.options())
		if !errors.Is(err, release.ErrSignature) {
			t.Fatalf("Verify error = %v, want ErrSignature", err)
		}
	})

	t.Run("empty signature", func(t *testing.T) {
		fixture := newVerifyFixture(t)
		_, err := release.Verify(fixture.manifestRaw, []byte(""), fixture.signersRaw, fixture.options())
		if !errors.Is(err, release.ErrSignature) {
			t.Fatalf("Verify error = %v, want ErrSignature", err)
		}
	})

	t.Run("short signature", func(t *testing.T) {
		fixture := newVerifyFixture(t)
		_, err := release.Verify(fixture.manifestRaw, []byte("not a signature"), fixture.signersRaw, fixture.options())
		if !errors.Is(err, release.ErrSignature) {
			t.Fatalf("Verify error = %v, want ErrSignature", err)
		}
	})

	t.Run("wrong decoded signature length", func(t *testing.T) {
		fixture := newVerifyFixture(t)
		short := base64.StdEncoding.EncodeToString([]byte("only thirty-two bytes of signature"))
		_, err := release.Verify(fixture.manifestRaw, []byte(short), fixture.signersRaw, fixture.options())
		if !errors.Is(err, release.ErrSignature) {
			t.Fatalf("Verify error = %v, want ErrSignature", err)
		}
	})

	t.Run("bad base64 signature", func(t *testing.T) {
		fixture := newVerifyFixture(t)
		_, err := release.Verify(fixture.manifestRaw, []byte("!!!!"), fixture.signersRaw, fixture.options())
		if !errors.Is(err, release.ErrSignature) {
			t.Fatalf("Verify error = %v, want ErrSignature", err)
		}
	})

	t.Run("wrong signer", func(t *testing.T) {
		fixture := newVerifyFixture(t)
		other := newTestKey(t, "other-key")
		wrongSignature := ed25519.Sign(other.private, fixture.manifestRaw)
		_, err := release.Verify(fixture.manifestRaw, wrongSignature, fixture.signersRaw, fixture.options())
		if !errors.Is(err, release.ErrSignature) {
			t.Fatalf("Verify error = %v, want ErrSignature", err)
		}
	})

	t.Run("unknown signer key id", func(t *testing.T) {
		fixture := newVerifyFixture(t)
		manifest := fixture.manifest
		manifest.Signer.KeyID = "missing-key"
		raw := mustCanonical(t, manifest)
		_, err := release.Verify(raw, fixture.signature, fixture.signersRaw, fixture.options())
		if !errors.Is(err, release.ErrSigner) {
			t.Fatalf("Verify error = %v, want ErrSigner", err)
		}
	})

	t.Run("manifest fingerprint mismatch", func(t *testing.T) {
		fixture := newVerifyFixture(t)
		other := newTestKey(t, "other-key")
		manifest := fixture.manifest
		manifest.Signer.DERSHA256 = other.entry.DERSHA256
		raw := mustCanonical(t, manifest)
		_, err := release.Verify(raw, fixture.signature, fixture.signersRaw, fixture.options())
		if !errors.Is(err, release.ErrSigner) {
			t.Fatalf("Verify error = %v, want ErrSigner", err)
		}
	})

	t.Run("altered manifest version", func(t *testing.T) {
		fixture := newVerifyFixture(t)
		manifest := fixture.manifest
		manifest.Version = "2.0.1"
		raw := mustCanonical(t, manifest)
		_, err := release.Verify(raw, fixture.signature, fixture.signersRaw, fixture.options())
		if !errors.Is(err, release.ErrSignature) {
			t.Fatalf("Verify error = %v, want ErrSignature", err)
		}
	})

	t.Run("altered artefact hash", func(t *testing.T) {
		fixture := newVerifyFixture(t)
		manifest := fixture.manifest
		manifest.Artefacts[0].SHA256 = strings.Repeat("a", 64)
		raw := mustCanonical(t, manifest)
		_, err := release.Verify(raw, fixture.signature, fixture.signersRaw, fixture.options())
		if !errors.Is(err, release.ErrSignature) {
			t.Fatalf("Verify error = %v, want ErrSignature", err)
		}
	})

	t.Run("altered artefact bytes", func(t *testing.T) {
		fixture := newVerifyFixture(t)
		if err := os.WriteFile(fixture.artefactPath, []byte("tampered"), 0o644); err != nil {
			t.Fatalf("write tampered artefact: %v", err)
		}
		_, err := release.Verify(fixture.manifestRaw, fixture.signature, fixture.signersRaw, fixture.options())
		if !errors.Is(err, release.ErrArtefact) {
			t.Fatalf("Verify error = %v, want ErrArtefact", err)
		}
	})

	t.Run("wrong expected commit", func(t *testing.T) {
		fixture := newVerifyFixture(t)
		opts := fixture.options()
		opts.ExpectedCommit = strings.Repeat("f", 40)
		_, err := release.Verify(fixture.manifestRaw, fixture.signature, fixture.signersRaw, opts)
		if !errors.Is(err, release.ErrCommit) {
			t.Fatalf("Verify error = %v, want ErrCommit", err)
		}
	})

	t.Run("wrong expected version", func(t *testing.T) {
		fixture := newVerifyFixture(t)
		opts := fixture.options()
		opts.ExpectedVersion = "3.0.0"
		_, err := release.Verify(fixture.manifestRaw, fixture.signature, fixture.signersRaw, opts)
		if !errors.Is(err, release.ErrVersion) {
			t.Fatalf("Verify error = %v, want ErrVersion", err)
		}
	})

	t.Run("extra unlisted artefact", func(t *testing.T) {
		fixture := newVerifyFixture(t)
		opts := fixture.options()
		opts.Artefacts["extra"] = fixture.artefactPath
		_, err := release.Verify(fixture.manifestRaw, fixture.signature, fixture.signersRaw, opts)
		if !errors.Is(err, release.ErrArtefact) {
			t.Fatalf("Verify error = %v, want ErrArtefact", err)
		}
	})

	t.Run("missing artefact file", func(t *testing.T) {
		fixture := newVerifyFixture(t)
		opts := fixture.options()
		opts.Artefacts = map[string]string{fixture.artefactName: filepath.Join(t.TempDir(), "absent")}
		_, err := release.Verify(fixture.manifestRaw, fixture.signature, fixture.signersRaw, opts)
		if !errors.Is(err, release.ErrArtefact) {
			t.Fatalf("Verify error = %v, want ErrArtefact", err)
		}
	})

	t.Run("no artefacts supplied", func(t *testing.T) {
		fixture := newVerifyFixture(t)
		opts := fixture.options()
		opts.Artefacts = nil
		_, err := release.Verify(fixture.manifestRaw, fixture.signature, fixture.signersRaw, opts)
		if !errors.Is(err, release.ErrArtefact) {
			t.Fatalf("Verify error = %v, want ErrArtefact", err)
		}
	})

	t.Run("require all rejects subset", func(t *testing.T) {
		key := newTestKey(t, "atb-release-2026")
		dir := t.TempDir()
		first := writeArtefact(t, dir, "first", "one")
		second := writeArtefact(t, dir, "second", "two")
		_, raw := buildTestManifest(t, key, "2.0.0", testCommit,
			release.ArtefactInput{Name: "atb-a", Path: first},
			release.ArtefactInput{Name: "atb-b", Path: second},
		)
		signature := ed25519.Sign(key.private, raw)
		opts := release.VerifyOptions{
			ExpectedVersion: "2.0.0",
			ExpectedCommit:  testCommit,
			Artefacts:       map[string]string{"atb-a": first},
			RequireAll:      true,
		}
		_, err := release.Verify(raw, signature, signersJSON(t, signersFile(key.entry)), opts)
		if !errors.Is(err, release.ErrArtefact) {
			t.Fatalf("Verify error = %v, want ErrArtefact", err)
		}
	})

	t.Run("require all accepts exact set", func(t *testing.T) {
		key := newTestKey(t, "atb-release-2026")
		dir := t.TempDir()
		first := writeArtefact(t, dir, "first", "one")
		second := writeArtefact(t, dir, "second", "two")
		_, raw := buildTestManifest(t, key, "2.0.0", testCommit,
			release.ArtefactInput{Name: "atb-a", Path: first},
			release.ArtefactInput{Name: "atb-b", Path: second},
		)
		signature := ed25519.Sign(key.private, raw)
		opts := release.VerifyOptions{
			ExpectedVersion: "2.0.0",
			ExpectedCommit:  testCommit,
			Artefacts:       map[string]string{"atb-a": first, "atb-b": second},
			RequireAll:      true,
		}
		result, err := release.Verify(raw, signature, signersJSON(t, signersFile(key.entry)), opts)
		if err != nil {
			t.Fatalf("Verify error = %v", err)
		}
		if result.ArtefactsVerified != 2 {
			t.Fatalf("ArtefactsVerified = %d, want 2", result.ArtefactsVerified)
		}
		if result.ArtefactsInManifest != 2 {
			t.Fatalf("ArtefactsInManifest = %d, want 2", result.ArtefactsInManifest)
		}
	})

	t.Run("subset reports manifest total", func(t *testing.T) {
		key := newTestKey(t, "atb-release-2026")
		dir := t.TempDir()
		first := writeArtefact(t, dir, "first", "one")
		second := writeArtefact(t, dir, "second", "two")
		_, raw := buildTestManifest(t, key, "2.0.0", testCommit,
			release.ArtefactInput{Name: "atb-a", Path: first},
			release.ArtefactInput{Name: "atb-b", Path: second},
		)
		signature := ed25519.Sign(key.private, raw)
		opts := release.VerifyOptions{
			ExpectedVersion: "2.0.0",
			ExpectedCommit:  testCommit,
			Artefacts:       map[string]string{"atb-a": first},
		}
		result, err := release.Verify(raw, signature, signersJSON(t, signersFile(key.entry)), opts)
		if err != nil {
			t.Fatalf("Verify error = %v", err)
		}
		if result.ArtefactsVerified != 1 {
			t.Fatalf("ArtefactsVerified = %d, want 1", result.ArtefactsVerified)
		}
		if result.ArtefactsInManifest != 2 {
			t.Fatalf("ArtefactsInManifest = %d, want 2", result.ArtefactsInManifest)
		}
	})
}

func TestParseDetachedSignature(t *testing.T) {
	signature := make([]byte, ed25519.SignatureSize)
	for i := range signature {
		signature[i] = byte(i)
	}

	t.Run("raw bytes", func(t *testing.T) {
		parsed, err := release.ParseDetachedSignature(signature)
		if err != nil {
			t.Fatalf("ParseDetachedSignature error = %v", err)
		}
		if string(parsed) != string(signature) {
			t.Fatalf("parsed signature differs from raw bytes")
		}
	})

	t.Run("base64 with whitespace", func(t *testing.T) {
		encoded := base64.StdEncoding.EncodeToString(signature)
		parsed, err := release.ParseDetachedSignature([]byte(" \n" + encoded + "\t"))
		if err != nil {
			t.Fatalf("ParseDetachedSignature error = %v", err)
		}
		if string(parsed) != string(signature) {
			t.Fatalf("parsed signature differs from encoded bytes")
		}
	})

	t.Run("empty", func(t *testing.T) {
		if _, err := release.ParseDetachedSignature(nil); err == nil {
			t.Fatalf("ParseDetachedSignature error = nil, want error")
		}
	})

	t.Run("bad base64", func(t *testing.T) {
		if _, err := release.ParseDetachedSignature([]byte("!!!!")); err == nil {
			t.Fatalf("ParseDetachedSignature error = nil, want error")
		}
	})

	t.Run("wrong decoded length", func(t *testing.T) {
		encoded := base64.StdEncoding.EncodeToString([]byte("short"))
		if _, err := release.ParseDetachedSignature([]byte(encoded)); err == nil {
			t.Fatalf("ParseDetachedSignature error = nil, want error")
		}
	})
}
