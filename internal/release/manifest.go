// SPDX-License-Identifier: MIT

// Package release builds and verifies the offline ATB release manifest.
//
// A release manifest binds a stable version, an exact source commit, an
// Ed25519 signer allowlist entry, and the SHA-256 digest and size of every
// shipped artefact. The manifest is signed as exact canonical bytes; there is
// no domain prefix, so verification must use the same bytes.
//
// This package performs no network, cloud, or registry access. It never reads
// a private key and never signs anything.
package release

import (
	"bytes"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"sort"
	"strings"
)

const (
	// ManifestSchema is the schema identifier for release manifests.
	ManifestSchema = "atb.release.manifest.v1"
	// SignersSchema is the schema identifier for signer allowlists.
	SignersSchema = "atb.release.signers.v1"

	maxManifestArtefacts = 4096
	maxSignerEntries     = 32
)

// ErrManifest identifies a malformed, non-canonical, or invalid manifest.
var ErrManifest = errors.New("release manifest")

// ErrSigner identifies a signer allowlist problem.
var ErrSigner = errors.New("release manifest signer")

var (
	versionPattern    = regexp.MustCompile(`^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)
	commitPattern     = regexp.MustCompile(`^[0-9a-f]{40}$`)
	keyIDPattern      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
	sha256HexPattern  = regexp.MustCompile(`^[0-9a-f]{64}$`)
	artefactNameRegex = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,254}$`)
)

// Artefact describes one shipped file by label, digest, and size.
type Artefact struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// ManifestSigner identifies the allowlist entry that signed the manifest.
type ManifestSigner struct {
	KeyID     string `json:"key_id"`
	DERSHA256 string `json:"der_sha256"`
}

// Manifest is the canonical release manifest document.
type Manifest struct {
	Schema       string         `json:"schema"`
	Version      string         `json:"version"`
	SourceCommit string         `json:"source_commit"`
	Signer       ManifestSigner `json:"signer"`
	Artefacts    []Artefact     `json:"artefacts"`
}

// SignerEntry is one public key in the signer allowlist.
type SignerEntry struct {
	KeyID        string `json:"key_id"`
	PublicKeyPEM string `json:"public_key_pem"`
	DERSHA256    string `json:"der_sha256"`
}

// SignersFile is the canonical signer allowlist document.
type SignersFile struct {
	Schema  string        `json:"schema"`
	Signers []SignerEntry `json:"signers"`
}

// ArtefactInput pairs an artefact label with the local file to hash.
type ArtefactInput struct {
	Name string
	Path string
}

// MarshalCanonical returns the exact bytes that are signed: two-space
// indented JSON in field order plus a trailing newline.
func (m Manifest) MarshalCanonical() ([]byte, error) {
	if err := m.validate(); err != nil {
		return nil, fmt.Errorf("%w: %v", ErrManifest, err)
	}
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrManifest, err)
	}
	return append(raw, '\n'), nil
}

// ParseManifest strictly parses a manifest and requires the bytes to already
// be canonical. Duplicate JSON keys and unknown fields are rejected.
func ParseManifest(raw []byte) (Manifest, error) {
	var m Manifest
	if err := decodeStrict(raw, &m); err != nil {
		return Manifest{}, fmt.Errorf("%w: %v", ErrManifest, err)
	}
	canonical, err := m.MarshalCanonical()
	if err != nil {
		return Manifest{}, err
	}
	if !bytes.Equal(raw, canonical) {
		return Manifest{}, fmt.Errorf("%w: not canonical; regenerate it", ErrManifest)
	}
	return m, nil
}

// ParseSigners strictly parses a signer allowlist. Every entry must carry a
// valid Ed25519 public key whose fingerprint matches der_sha256.
func ParseSigners(raw []byte) (SignersFile, error) {
	var s SignersFile
	if err := decodeStrict(raw, &s); err != nil {
		return SignersFile{}, fmt.Errorf("%w: %v", ErrSigner, err)
	}
	if s.Schema != SignersSchema {
		return SignersFile{}, fmt.Errorf("%w: schema %q is not %q", ErrSigner, s.Schema, SignersSchema)
	}
	if len(s.Signers) < 1 || len(s.Signers) > maxSignerEntries {
		return SignersFile{}, fmt.Errorf("%w: signers must contain between 1 and %d entries", ErrSigner, maxSignerEntries)
	}
	seenKeyIDs := make(map[string]struct{}, len(s.Signers))
	seenFingerprints := make(map[string]struct{}, len(s.Signers))
	for i, entry := range s.Signers {
		if !keyIDPattern.MatchString(entry.KeyID) {
			return SignersFile{}, fmt.Errorf("%w: signer %d: invalid key_id %q", ErrSigner, i, entry.KeyID)
		}
		if !sha256HexPattern.MatchString(entry.DERSHA256) {
			return SignersFile{}, fmt.Errorf("%w: signer %q: invalid der_sha256 %q", ErrSigner, entry.KeyID, entry.DERSHA256)
		}
		if _, exists := seenKeyIDs[entry.KeyID]; exists {
			return SignersFile{}, fmt.Errorf("%w: duplicate key_id %q", ErrSigner, entry.KeyID)
		}
		seenKeyIDs[entry.KeyID] = struct{}{}
		if _, exists := seenFingerprints[entry.DERSHA256]; exists {
			return SignersFile{}, fmt.Errorf("%w: duplicate der_sha256 %q", ErrSigner, entry.DERSHA256)
		}
		seenFingerprints[entry.DERSHA256] = struct{}{}
		if _, err := entry.PublicKey(); err != nil {
			return SignersFile{}, err
		}
	}
	return s, nil
}

// LoadSigner returns the allowlist entry for keyID.
func LoadSigner(signers SignersFile, keyID string) (SignerEntry, error) {
	for _, entry := range signers.Signers {
		if entry.KeyID == keyID {
			return entry, nil
		}
	}
	return SignerEntry{}, fmt.Errorf("%w: key %q is not in the allowlist", ErrSigner, keyID)
}

// PublicKey parses the PEM public key of the entry as PKIX Ed25519 material
// and checks that its DER fingerprint matches der_sha256.
func (e SignerEntry) PublicKey() (ed25519.PublicKey, error) {
	block, rest := pem.Decode([]byte(e.PublicKeyPEM))
	if block == nil {
		return nil, fmt.Errorf("%w: key %q: public_key_pem is not valid PEM", ErrSigner, e.KeyID)
	}
	if block.Type != "PUBLIC KEY" {
		return nil, fmt.Errorf("%w: key %q: PEM type %q is not %q", ErrSigner, e.KeyID, block.Type, "PUBLIC KEY")
	}
	if len(bytes.TrimSpace(rest)) != 0 {
		return nil, fmt.Errorf("%w: key %q: public_key_pem has trailing data", ErrSigner, e.KeyID)
	}
	sum := sha256.Sum256(block.Bytes)
	fingerprint := hex.EncodeToString(sum[:])
	if fingerprint != e.DERSHA256 {
		return nil, fmt.Errorf("%w: key %q: der_sha256 mismatch: computed=%s declared=%s", ErrSigner, e.KeyID, fingerprint, e.DERSHA256)
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("%w: key %q: parse public key: %v", ErrSigner, e.KeyID, err)
	}
	pub, ok := parsed.(ed25519.PublicKey)
	if !ok {
		return nil, fmt.Errorf("%w: key %q: public key is not Ed25519", ErrSigner, e.KeyID)
	}
	if len(pub) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("%w: key %q: Ed25519 public key has length %d", ErrSigner, e.KeyID, len(pub))
	}
	return pub, nil
}

// BuildManifest hashes inputs, derives the signer fingerprint from the
// allowlist, sorts artefacts by name, and validates the result.
func BuildManifest(version, commit, keyID string, signers SignersFile, inputs []ArtefactInput) (Manifest, error) {
	if err := validateVersion(version); err != nil {
		return Manifest{}, fmt.Errorf("%w: %v", ErrManifest, err)
	}
	if err := validateCommit(commit); err != nil {
		return Manifest{}, fmt.Errorf("%w: %v", ErrManifest, err)
	}
	if err := validateKeyID(keyID); err != nil {
		return Manifest{}, fmt.Errorf("%w: %v", ErrManifest, err)
	}
	if len(inputs) == 0 {
		return Manifest{}, fmt.Errorf("%w: at least one artefact is required", ErrManifest)
	}
	if len(inputs) > maxManifestArtefacts {
		return Manifest{}, fmt.Errorf("%w: at most %d artefacts are allowed", ErrManifest, maxManifestArtefacts)
	}
	entry, err := LoadSigner(signers, keyID)
	if err != nil {
		return Manifest{}, err
	}
	if _, err := entry.PublicKey(); err != nil {
		return Manifest{}, err
	}
	artefacts := make([]Artefact, 0, len(inputs))
	seenNames := make(map[string]struct{}, len(inputs))
	for _, input := range inputs {
		if err := validateArtefactName(input.Name); err != nil {
			return Manifest{}, fmt.Errorf("%w: %v", ErrManifest, err)
		}
		if _, exists := seenNames[input.Name]; exists {
			return Manifest{}, fmt.Errorf("%w: duplicate artefact name %q", ErrManifest, input.Name)
		}
		seenNames[input.Name] = struct{}{}
		digest, size, err := hashFile(input.Path)
		if err != nil {
			return Manifest{}, fmt.Errorf("%w: artefact %q: %v", ErrManifest, input.Name, err)
		}
		artefacts = append(artefacts, Artefact{Name: input.Name, SHA256: digest, Size: size})
	}
	sort.Slice(artefacts, func(i, j int) bool { return artefacts[i].Name < artefacts[j].Name })
	m := Manifest{
		Schema:       ManifestSchema,
		Version:      version,
		SourceCommit: commit,
		Signer: ManifestSigner{
			KeyID:     entry.KeyID,
			DERSHA256: entry.DERSHA256,
		},
		Artefacts: artefacts,
	}
	if err := m.validate(); err != nil {
		return Manifest{}, fmt.Errorf("%w: %v", ErrManifest, err)
	}
	return m, nil
}

const (
	delimObjectOpen  = json.Delim('{') // {
	delimObjectClose = json.Delim('}') // }
	delimArrayOpen   = json.Delim('[') // [
	delimArrayClose  = json.Delim(']') // ]
)

// ParseArtefactSpec parses name=path on the first equals sign.
func ParseArtefactSpec(spec string) (ArtefactInput, error) {
	idx := strings.IndexByte(spec, '=')
	if idx < 0 {
		return ArtefactInput{}, fmt.Errorf("artefact spec %q must be name=path", spec)
	}
	name, path := spec[:idx], spec[idx+1:]
	if name == "" {
		return ArtefactInput{}, fmt.Errorf("artefact spec %q has an empty name", spec)
	}
	if path == "" {
		return ArtefactInput{}, fmt.Errorf("artefact spec %q has an empty path", spec)
	}
	return ArtefactInput{Name: name, Path: path}, nil
}

func (m Manifest) validate() error {
	if m.Schema != ManifestSchema {
		return fmt.Errorf("schema %q is not %q", m.Schema, ManifestSchema)
	}
	if err := validateVersion(m.Version); err != nil {
		return err
	}
	if err := validateCommit(m.SourceCommit); err != nil {
		return err
	}
	if err := validateKeyID(m.Signer.KeyID); err != nil {
		return err
	}
	if !sha256HexPattern.MatchString(m.Signer.DERSHA256) {
		return fmt.Errorf("signer.der_sha256 %q is not 64 lowercase hex characters", m.Signer.DERSHA256)
	}
	if len(m.Artefacts) < 1 || len(m.Artefacts) > maxManifestArtefacts {
		return fmt.Errorf("artefacts must contain between 1 and %d entries", maxManifestArtefacts)
	}
	previous := ""
	for i, artefact := range m.Artefacts {
		if err := validateArtefactName(artefact.Name); err != nil {
			return err
		}
		if i > 0 && artefact.Name <= previous {
			return fmt.Errorf("artefacts are not sorted strictly ascending by name at %q", artefact.Name)
		}
		previous = artefact.Name
		if !sha256HexPattern.MatchString(artefact.SHA256) {
			return fmt.Errorf("artefact %q: sha256 %q is not 64 lowercase hex characters", artefact.Name, artefact.SHA256)
		}
		if artefact.Size < 0 {
			return fmt.Errorf("artefact %q: size %d is negative", artefact.Name, artefact.Size)
		}
	}
	return nil
}

func validateVersion(version string) error {
	if !versionPattern.MatchString(version) {
		return fmt.Errorf("version %q is not stable SemVer", version)
	}
	return nil
}

func validateCommit(commit string) error {
	if !commitPattern.MatchString(commit) {
		return fmt.Errorf("source_commit %q is not 40 lowercase hex characters", commit)
	}
	return nil
}

func validateKeyID(keyID string) error {
	if !keyIDPattern.MatchString(keyID) {
		return fmt.Errorf("signer.key_id %q is invalid", keyID)
	}
	return nil
}

func validateArtefactName(name string) error {
	if !artefactNameRegex.MatchString(name) {
		return fmt.Errorf("artefact name %q is invalid", name)
	}
	if strings.ContainsAny(name, `/\`) {
		return fmt.Errorf("artefact name %q must not contain path separators", name)
	}
	return nil
}

func hashFile(path string) (string, int64, error) {
	file, err := os.Open(path) // #nosec G304 -- explicit operator-selected local artefact path; the OS resolves the supplied path, including symlinks, and the manifest hashes exactly the file it is given.
	if err != nil {
		return "", 0, err
	}
	defer file.Close()
	digest := sha256.New()
	size, err := io.Copy(digest, file)
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(digest.Sum(nil)), size, nil
}

func decodeStrict(raw []byte, dst any) error {
	if err := rejectDuplicateKeys(raw); err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		if err == nil {
			return errors.New("trailing data after JSON value")
		}
		return err
	}
	return nil
}

// rejectDuplicateKeys walks the whole JSON document and rejects a repeated
// object key at any depth.
func rejectDuplicateKeys(raw []byte) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := walkJSONValue(dec); err != nil {
		return err
	}
	if _, err := dec.Token(); err != io.EOF {
		if err == nil {
			return errors.New("trailing data after JSON value")
		}
		return err
	}
	return nil
}

func walkJSONValue(dec *json.Decoder) error {
	token, err := dec.Token()
	if err != nil {
		return err
	}
	delim, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	if delim == delimObjectOpen {
		keys := make(map[string]struct{})
		for dec.More() {
			keyToken, err := dec.Token()
			if err != nil {
				return err
			}
			key, ok := keyToken.(string)
			if !ok {
				return errors.New("object key is not a string")
			}
			if _, exists := keys[key]; exists {
				return fmt.Errorf("duplicate object key %q", key)
			}
			keys[key] = struct{}{}
			if err := walkJSONValue(dec); err != nil {
				return err
			}
		}
		end, err := dec.Token()
		if err != nil {
			return err
		}
		if end != delimObjectClose {
			return errors.New("object is not terminated")
		}
	} else if delim == delimArrayOpen {
		for dec.More() {
			if err := walkJSONValue(dec); err != nil {
				return err
			}
		}
		end, err := dec.Token()
		if err != nil {
			return err
		}
		if end != delimArrayClose {
			return errors.New("array is not terminated")
		}
	} else {
		return fmt.Errorf("unexpected delimiter %q", delim)
	}
	return nil
}
