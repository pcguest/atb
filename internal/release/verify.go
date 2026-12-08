// SPDX-License-Identifier: MIT

package release

import (
	"bytes"
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"fmt"
	"sort"
	"strings"
)

// ErrSignature identifies a missing, malformed, or invalid signature.
var ErrSignature = errors.New("release manifest signature")

// ErrVersion identifies an expected-version mismatch.
var ErrVersion = errors.New("release manifest version")

// ErrCommit identifies an expected-commit mismatch.
var ErrCommit = errors.New("release manifest commit")

// ErrArtefact identifies an artefact set, presence, size, or digest problem.
var ErrArtefact = errors.New("release artefact")

// VerifyOptions describes the local expectations for one verification run.
type VerifyOptions struct {
	ExpectedVersion string
	ExpectedCommit  string
	Artefacts       map[string]string
	RequireAll      bool
}

// VerifyResult reports exactly what verification established.
type VerifyResult struct {
	Version             string
	SourceCommit        string
	SignerKeyID         string
	SignerDERSHA256     string
	ArtefactsVerified   int
	ArtefactsInManifest int
}

// ParseDetachedSignature accepts either 64 raw signature bytes or base64 text
// with surrounding ASCII whitespace. The decoded signature must be 64 bytes.
func ParseDetachedSignature(raw []byte) ([]byte, error) {
	if len(raw) == ed25519.SignatureSize {
		return append([]byte(nil), raw...), nil
	}
	trimmed := bytes.Trim(raw, " \t\r\n\v\f")
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("signature is empty")
	}
	decoded, err := base64.StdEncoding.DecodeString(string(trimmed))
	if err != nil {
		return nil, fmt.Errorf("signature is not base64: %v", err)
	}
	if len(decoded) != ed25519.SignatureSize {
		return nil, fmt.Errorf("signature has length %d, want %d", len(decoded), ed25519.SignatureSize)
	}
	return decoded, nil
}

// Verify checks the manifest bytes, the signer allowlist, the detached
// signature, the expected version and commit, and the supplied artefacts.
func Verify(manifestRaw, signatureRaw, signersRaw []byte, opts VerifyOptions) (VerifyResult, error) {
	manifest, err := ParseManifest(manifestRaw)
	if err != nil {
		return VerifyResult{}, err
	}
	signers, err := ParseSigners(signersRaw)
	if err != nil {
		return VerifyResult{}, err
	}
	entry, err := LoadSigner(signers, manifest.Signer.KeyID)
	if err != nil {
		return VerifyResult{}, err
	}
	if entry.DERSHA256 != manifest.Signer.DERSHA256 {
		return VerifyResult{}, fmt.Errorf("%w: manifest fingerprint %s does not match allowlist entry %s for key %q", ErrSigner, manifest.Signer.DERSHA256, entry.DERSHA256, manifest.Signer.KeyID)
	}
	publicKey, err := entry.PublicKey()
	if err != nil {
		return VerifyResult{}, err
	}
	signature, err := ParseDetachedSignature(signatureRaw)
	if err != nil {
		return VerifyResult{}, fmt.Errorf("%w: %v", ErrSignature, err)
	}
	if !ed25519.Verify(publicKey, manifestRaw, signature) {
		return VerifyResult{}, fmt.Errorf("%w: verification failed", ErrSignature)
	}
	if normalizeVersion(opts.ExpectedVersion) != manifest.Version {
		return VerifyResult{}, fmt.Errorf("%w mismatch: manifest=%s expected=%s", ErrVersion, manifest.Version, opts.ExpectedVersion)
	}
	if strings.ToLower(opts.ExpectedCommit) != manifest.SourceCommit {
		return VerifyResult{}, fmt.Errorf("%w mismatch: manifest=%s expected=%s", ErrCommit, manifest.SourceCommit, opts.ExpectedCommit)
	}
	verified, err := verifyArtefacts(manifest, opts.Artefacts, opts.RequireAll)
	if err != nil {
		return VerifyResult{}, err
	}
	return VerifyResult{
		Version:             manifest.Version,
		SourceCommit:        manifest.SourceCommit,
		SignerKeyID:         manifest.Signer.KeyID,
		SignerDERSHA256:     manifest.Signer.DERSHA256,
		ArtefactsVerified:   verified,
		ArtefactsInManifest: len(manifest.Artefacts),
	}, nil
}

func normalizeVersion(version string) string {
	return strings.TrimPrefix(version, "v")
}

func verifyArtefacts(manifest Manifest, supplied map[string]string, requireAll bool) (int, error) {
	if len(supplied) == 0 {
		return 0, fmt.Errorf("%w: no artefacts supplied", ErrArtefact)
	}
	listed := make(map[string]Artefact, len(manifest.Artefacts))
	for _, artefact := range manifest.Artefacts {
		listed[artefact.Name] = artefact
	}
	names := make([]string, 0, len(supplied))
	for name := range supplied {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		artefact, ok := listed[name]
		if !ok {
			return 0, fmt.Errorf("%w %q: not listed in manifest", ErrArtefact, name)
		}
		digest, size, err := hashFile(supplied[name])
		if err != nil {
			return 0, fmt.Errorf("%w %q: %v", ErrArtefact, name, err)
		}
		if size != artefact.Size {
			return 0, fmt.Errorf("%w %q: size mismatch: manifest=%d actual=%d", ErrArtefact, name, artefact.Size, size)
		}
		if digest != artefact.SHA256 {
			return 0, fmt.Errorf("%w %q: sha256 mismatch", ErrArtefact, name)
		}
	}
	if requireAll {
		if len(supplied) != len(manifest.Artefacts) {
			return 0, fmt.Errorf("%w: supplied %d of %d artefacts", ErrArtefact, len(supplied), len(manifest.Artefacts))
		}
		for _, artefact := range manifest.Artefacts {
			if _, ok := supplied[artefact.Name]; !ok {
				return 0, fmt.Errorf("%w: missing %q", ErrArtefact, artefact.Name)
			}
		}
	}
	return len(supplied), nil
}
