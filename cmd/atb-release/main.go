// SPDX-License-Identifier: MIT

// atb-release is maintainer-only, offline supply-chain tooling. It generates
// canonical release manifests and verifies detached Ed25519 signatures over
// those exact bytes. It never reads a private key, never signs, and performs
// no network, cloud, or registry access.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/pcguest/atb/v2/internal/release"
)

const (
	exitSuccess      = 0
	exitUsage        = 1
	exitVerification = 2

	manifestReadLimit  = 1 << 20
	signatureReadLimit = 4 << 10
)

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return exitUsage
	}
	switch args[0] {
	case "manifest":
		return runManifest(args[1:], stdout, stderr)
	case "verify":
		return runVerify(args[1:], stdout, stderr)
	case "help", "-h", "--help":
		printUsage(stdout)
		return exitSuccess
	default:
		fmt.Fprintf(stderr, "atb-release: unknown command %q\n", args[0])
		printUsage(stderr)
		return exitUsage
	}
}

func printUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage:")
	fmt.Fprintln(w, "  atb-release manifest --version <v> --commit <sha> --signers <path> --key-id <id> --artefact <name=path> [--artefact ...] [--output <path>|-]")
	fmt.Fprintln(w, "  atb-release verify --manifest <path> --signature <path> --signers <path> --version <v> --commit <sha> --artefact <name=path> [--artefact ...] [--require-all-artefacts] [--format text|json]")
	fmt.Fprintln(w, "  atb-release help")
	fmt.Fprintln(w)
	fmt.Fprintln(w, "Exit codes: 0 verified or manifest written; 1 usage error; 2 verification failure.")
}

type stringList []string

func (l *stringList) String() string {
	return strings.Join(*l, ",")
}

func (l *stringList) Set(value string) error {
	*l = append(*l, value)
	return nil
}

func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() {}
	return fs
}

func runManifest(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("manifest", stderr)
	version := fs.String("version", "", "release version")
	commit := fs.String("commit", "", "source commit")
	signersPath := fs.String("signers", "", "signer allowlist path")
	keyID := fs.String("key-id", "", "signer key id")
	output := fs.String("output", "-", "manifest output path or -")
	var artefacts stringList
	fs.Var(&artefacts, "artefact", "artefact name=path")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printUsage(stdout)
			return exitSuccess
		}
		return exitUsage
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(stderr, "atb-release manifest: unexpected argument %q\n", fs.Arg(0))
		return exitUsage
	}
	if *version == "" || *commit == "" || *signersPath == "" || *keyID == "" || len(artefacts) == 0 {
		fmt.Fprintln(stderr, "atb-release manifest: --version, --commit, --signers, --key-id, and at least one --artefact are required")
		return exitUsage
	}
	inputs, err := parseArtefactFlags(artefacts)
	if err != nil {
		fmt.Fprintf(stderr, "atb-release manifest: %v\n", err)
		return exitUsage
	}
	signersRaw, err := readFileLimited(*signersPath, manifestReadLimit)
	if err != nil {
		fmt.Fprintf(stderr, "atb-release manifest: read signers: %v\n", err)
		return exitUsage
	}
	signers, err := release.ParseSigners(signersRaw)
	if err != nil {
		fmt.Fprintf(stderr, "atb-release manifest: %v\n", err)
		return exitUsage
	}
	manifest, err := release.BuildManifest(*version, *commit, *keyID, signers, inputs)
	if err != nil {
		fmt.Fprintf(stderr, "atb-release manifest: %v\n", err)
		return exitUsage
	}
	canonical, err := manifest.MarshalCanonical()
	if err != nil {
		fmt.Fprintf(stderr, "atb-release manifest: %v\n", err)
		return exitUsage
	}
	if *output == "-" {
		if _, err := stdout.Write(canonical); err != nil {
			fmt.Fprintf(stderr, "atb-release manifest: write stdout: %v\n", err)
			return exitUsage
		}
		return exitSuccess
	}
	if err := writeFileAtomic(*output, canonical); err != nil {
		fmt.Fprintf(stderr, "atb-release manifest: write %s: %v\n", *output, err)
		return exitUsage
	}
	fmt.Fprintf(stderr, "wrote release manifest: %s\n", *output)
	return exitSuccess
}

func parseArtefactFlags(specs []string) ([]release.ArtefactInput, error) {
	inputs := make([]release.ArtefactInput, 0, len(specs))
	seen := make(map[string]struct{}, len(specs))
	for _, spec := range specs {
		input, err := release.ParseArtefactSpec(spec)
		if err != nil {
			return nil, err
		}
		if _, exists := seen[input.Name]; exists {
			return nil, fmt.Errorf("duplicate artefact name %q", input.Name)
		}
		seen[input.Name] = struct{}{}
		inputs = append(inputs, input)
	}
	return inputs, nil
}

func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".atb-release-manifest-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(data); err != nil {
		return errors.Join(err, tmp.Close())
	}
	if err := tmp.Chmod(0o644); err != nil {
		return errors.Join(err, tmp.Close())
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}

func runVerify(args []string, stdout, stderr io.Writer) int {
	fs := newFlagSet("verify", stderr)
	manifestPath := fs.String("manifest", "", "release manifest path")
	signaturePath := fs.String("signature", "", "detached signature path")
	signersPath := fs.String("signers", "", "signer allowlist path")
	version := fs.String("version", "", "expected release version")
	commit := fs.String("commit", "", "expected source commit")
	requireAll := fs.Bool("require-all-artefacts", false, "require the supplied artefact set to equal the manifest set")
	format := fs.String("format", "text", "output format: text or json")
	var artefacts stringList
	fs.Var(&artefacts, "artefact", "artefact name=path")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			printUsage(stdout)
			return exitSuccess
		}
		return exitUsage
	}
	if fs.NArg() != 0 {
		fmt.Fprintf(stderr, "atb-release verify: unexpected argument %q\n", fs.Arg(0))
		return exitUsage
	}
	if *format != "text" && *format != "json" {
		fmt.Fprintf(stderr, "atb-release verify: invalid format %q (expected text|json)\n", *format)
		return exitUsage
	}
	if *manifestPath == "" || *signaturePath == "" || *signersPath == "" || *version == "" || *commit == "" || len(artefacts) == 0 {
		fmt.Fprintln(stderr, "atb-release verify: --manifest, --signature, --signers, --version, --commit, and at least one --artefact are required")
		return exitUsage
	}
	supplied, err := artefactMap(artefacts)
	if err != nil {
		fmt.Fprintf(stderr, "atb-release verify: %v\n", err)
		return exitUsage
	}
	result, err := verifyFiles(*manifestPath, *signaturePath, *signersPath, release.VerifyOptions{
		ExpectedVersion: *version,
		ExpectedCommit:  *commit,
		Artefacts:       supplied,
		RequireAll:      *requireAll,
	})
	if err != nil {
		printVerifyFailure(stdout, stderr, *format, err)
		return exitVerification
	}
	if err := printVerifySuccess(stdout, *format, *manifestPath, result); err != nil {
		fmt.Fprintf(stderr, "atb-release verify: write output: %v\n", err)
		return exitUsage
	}
	return exitSuccess
}

func artefactMap(specs []string) (map[string]string, error) {
	supplied := make(map[string]string, len(specs))
	for _, spec := range specs {
		input, err := release.ParseArtefactSpec(spec)
		if err != nil {
			return nil, err
		}
		if _, exists := supplied[input.Name]; exists {
			return nil, fmt.Errorf("duplicate artefact name %q", input.Name)
		}
		supplied[input.Name] = input.Path
	}
	return supplied, nil
}

func verifyFiles(manifestPath, signaturePath, signersPath string, opts release.VerifyOptions) (release.VerifyResult, error) {
	manifestRaw, err := readFileLimited(manifestPath, manifestReadLimit)
	if err != nil {
		return release.VerifyResult{}, fmt.Errorf("read manifest: %w", err)
	}
	signatureRaw, err := readFileLimited(signaturePath, signatureReadLimit)
	if err != nil {
		return release.VerifyResult{}, fmt.Errorf("read signature: %w", err)
	}
	signersRaw, err := readFileLimited(signersPath, manifestReadLimit)
	if err != nil {
		return release.VerifyResult{}, fmt.Errorf("read signers: %w", err)
	}
	return release.Verify(manifestRaw, signatureRaw, signersRaw, opts)
}

func readFileLimited(path string, limit int64) ([]byte, error) {
	file, err := os.Open(path) // #nosec G304 -- explicit local manifest, signature, or signers path; the OS resolves the supplied path, including symlinks, and reads are bounded by limit.
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("file exceeds %d bytes", limit)
	}
	return data, nil
}

type verifyJSON struct {
	Status              string `json:"status"`
	Manifest            string `json:"manifest"`
	Version             string `json:"version"`
	SourceCommit        string `json:"source_commit"`
	SignerKeyID         string `json:"signer_key_id"`
	SignerDERSHA256     string `json:"signer_der_sha256"`
	SignatureVerified   bool   `json:"signature_verified"`
	ArtefactsVerified   int    `json:"artefacts_verified"`
	ArtefactsInManifest int    `json:"artefacts_in_manifest"`
}

type verifyFailureJSON struct {
	Status string `json:"status"`
	Error  string `json:"error"`
}

func printVerifySuccess(stdout io.Writer, format, manifestPath string, result release.VerifyResult) error {
	if format == "json" {
		payload := verifyJSON{
			Status:              "verified",
			Manifest:            manifestPath,
			Version:             result.Version,
			SourceCommit:        result.SourceCommit,
			SignerKeyID:         result.SignerKeyID,
			SignerDERSHA256:     result.SignerDERSHA256,
			SignatureVerified:   true,
			ArtefactsVerified:   result.ArtefactsVerified,
			ArtefactsInManifest: result.ArtefactsInManifest,
		}
		return json.NewEncoder(stdout).Encode(payload)
	}
	if _, err := fmt.Fprintf(stdout, "manifest: %s\n", manifestPath); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(stdout, "version: %s\n", result.Version); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(stdout, "source_commit: %s\n", result.SourceCommit); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(stdout, "signer_key_id: %s\n", result.SignerKeyID); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(stdout, "signer_der_sha256: %s\n", result.SignerDERSHA256); err != nil {
		return err
	}
	if _, err := fmt.Fprintln(stdout, "signature: verified over the exact manifest bytes"); err != nil {
		return err
	}
	if _, err := fmt.Fprintf(stdout, "artefacts: %d of %d verified\n", result.ArtefactsVerified, result.ArtefactsInManifest); err != nil {
		return err
	}
	if result.ArtefactsVerified != result.ArtefactsInManifest {
		if _, err := fmt.Fprintln(stdout, "note: partial artefact check; pass --require-all-artefacts to require every manifest entry"); err != nil {
			return err
		}
	}
	_, err := fmt.Fprintln(stdout, "status: verified")
	return err
}

func printVerifyFailure(stdout, stderr io.Writer, format string, err error) {
	if format == "json" {
		payload := verifyFailureJSON{Status: "failed", Error: err.Error()}
		_ = json.NewEncoder(stdout).Encode(payload)
		return
	}
	fmt.Fprintln(stderr, "status: failed")
	fmt.Fprintf(stderr, "error: %v\n", err)
}
