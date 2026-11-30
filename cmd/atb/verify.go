// SPDX-License-Identifier: MIT
package main

import (
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pcguest/atb/v2/internal/bundle"
	"github.com/pcguest/atb/v2/internal/push"
	verifypkg "github.com/pcguest/atb/v2/internal/verify"
	custodypkg "github.com/pcguest/atb/v2/pkg/custody"
)

var errVerifyHelp = errors.New("verify help requested")

type verifyCLIConfig struct {
	BundlePath              string
	RemoteURI               string // --remote s3://bucket/key; mutually exclusive with BundlePath
	ProfileID               string
	JSON                    bool
	LegacyFormat            string
	Quiet                   bool
	Trace                   bool
	WithAnchor              bool
	WithSnapshotCheck       bool
	RootsPath               string
	StrictSourceSignatures  bool
	CorroborationPolicyPath string
	Schema                  bool
	SchemaOut               string
	ExpectedSigner          string // canonical base64-std Ed25519 public key
	ExpectedHead            string // 64 lowercase hex characters
}

type verifySelection struct {
	profiles          []verifypkg.Profile
	allApplicable     bool
	resolvedProfileID string
}

func cmdVerify() {
	os.Exit(runVerify(os.Args[2:], os.Stdout, os.Stderr))
}

// remoteVerifyUploader allows tests to inject a fake S3 client for --remote verify.
var remoteVerifyUploader push.S3Uploader

func runVerify(args []string, stdout, stderr io.Writer) int {
	cfg, dryRun, err := parseVerifyArgsWithDryRun(args)
	if err != nil {
		if errors.Is(err, errVerifyHelp) {
			if !cfg.Quiet {
				printVerifyUsage(stdout)
			}
			return exitSuccess
		}
		if !cfg.Quiet {
			fmt.Fprintf(stderr, "atb verify: %v\n", err)
			printVerifyUsage(stderr)
		}
		return exitUserError
	}

	if cfg.Schema {
		return writeVerifySchema(cfg, stdout, stderr)
	}

	// --remote: download from S3 and stream-verify, then check key hash.
	if cfg.RemoteURI != "" {
		return runVerifyRemote(cfg, stdout, stderr)
	}

	const opTimeout = 5 * time.Minute // Guard against hung bundle file operations.
	ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
	defer cancel()
	return runVerifyWithConfigContext(ctx, cfg, dryRun, stdout, stderr)
}

func runVerifyWithConfig(cfg verifyCLIConfig, dryRun bool, stdout, stderr io.Writer) int {
	const opTimeout = 5 * time.Minute // Guard against hung bundle file operations.
	ctx, cancel := context.WithTimeout(context.Background(), opTimeout)
	defer cancel()
	return runVerifyWithConfigContext(ctx, cfg, dryRun, stdout, stderr)
}

func runVerifyWithConfigContext(ctx context.Context, cfg verifyCLIConfig, dryRun bool, stdout, stderr io.Writer) int {
	if ctx == nil {
		ctx = context.Background()
	}
	if cfg.Quiet && !dryRun && !verifyWantsStructuredJSON(cfg) && !cfg.JSON {
		stdout = io.Discard
		stderr = io.Discard
	}

	selection, exitCode, err := resolveVerifySelection(cfg.ProfileID)
	if err != nil {
		writeVerifySelectionError(stderr, cfg.ProfileID, err)
		return exitCode
	}

	if dryRun {
		report := verifypkg.VerifierReport{
			ReportVersion: verifypkg.VerifyReportVersion,
			BundlePath:    cfg.BundlePath,
			ProfileID:     selection.resolvedProfileID,
			Pass:          false,
			GateResult: verifypkg.GateResult{
				Pass:           false,
				ChainValid:     false,
				ProfilePass:    false,
				AnchorRequired: false,
			},
			Failures: []verifypkg.ReportFailure{},
			Warnings: []string{},
			Notes:    []string{"dry-run: no evaluation performed"},
			ResidualRisk: verifypkg.ResidualRiskReport{
				Level:                   "Unknown",
				Drivers:                 []string{},
				RecommendedNextEvidence: []string{},
			},
		}
		if err := writeVerifierReportJSON(stdout, report); err != nil {
			fmt.Fprintf(stderr, "atb verify: encode json output: %v\n", err)
			return exitSystemError
		}
		return exitSuccess
	}

	b, err := bundle.Load(ctx, cfg.BundlePath)
	if err != nil {
		exitCode := classifyVerifyBundleLoadError(err)
		if verifyWantsMachineJSON(cfg) {
			if writeErr := writeVerifyErrorJSON(stdout, cfg.BundlePath, verifyLoadErrorCode(err), err); writeErr != nil {
				fmt.Fprintf(stderr, "atb verify: encode json output: %v\n", writeErr)
				return exitSystemError
			}
		}
		fmt.Fprintf(stderr, "atb verify: %v\n", err)
		return exitCode
	}
	if err := validateVerifyBundle(b); err != nil {
		if verifyWantsMachineJSON(cfg) {
			if writeErr := writeVerifyErrorJSON(stdout, cfg.BundlePath, "bundle_validation_error", err); writeErr != nil {
				fmt.Fprintf(stderr, "atb verify: encode json output: %v\n", writeErr)
				return exitSystemError
			}
		}
		fmt.Fprintf(stderr, "atb verify: %v\n", err)
		return exitUserError
	}

	// An expected final head is a commitment check, so a mismatch is an
	// integrity failure. It is applied after evaluation with the expected
	// signer so both local and remote verification share one implementation.

	if cfg.Trace {
		_ = verifyWithTrace(b, stderr)
	}

	corrOpt, err := buildCorroborationOption(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "atb verify: %v\n", err)
		return exitUserError
	}
	evalOpts := make([]verifypkg.EvaluateOption, 0, 3)
	if corrOpt != nil {
		evalOpts = append(evalOpts, corrOpt)
	}
	if cfg.StrictSourceSignatures {
		evalOpts = append(evalOpts, verifypkg.WithStrictSourceSignatures(true))
	}
	if cfg.WithSnapshotCheck {
		evalOpts = append(evalOpts, verifypkg.WithSnapshotCheck(true))
	}
	report, err := verifypkg.EvaluateBundle(verifypkg.EvaluateConfig{
		BundlePath:    cfg.BundlePath,
		Records:       b.Records,
		Profiles:      selection.profiles,
		AllApplicable: selection.allApplicable,
		SnapshotCheck: cfg.WithSnapshotCheck,
	}, evalOpts...)
	if err != nil {
		fmt.Fprintf(stderr, "atb verify: %v\n", err)
		return exitSystemError
	}
	verifyReport := *report
	applyExpectedEvidenceChecks(&verifyReport, b, cfg, stderr)
	// Fold the authoritative verdict into residual risk once, before any JSON
	// encoding path, so diagnostic and stable output agree.
	verifypkg.ApplyVerdict(&verifyReport)
	if cfg.WithAnchor && verifyReport.Integrity.ChainValid {
		roots, err := loadVerifyRoots(cfg.RootsPath)
		if err != nil {
			if verifyWantsMachineJSON(cfg) {
				_ = writeVerifyErrorJSON(stdout, cfg.BundlePath, "roots_load_error", err)
			}
			fmt.Fprintf(stderr, "atb verify: %v\n", err)
			return classifyVerifyRootsError(err)
		}
		prevRoots := verifyBundleAnchorRoots
		verifyBundleAnchorRoots = roots
		defer func() {
			verifyBundleAnchorRoots = prevRoots
		}()

		anchorOut := stdout
		if verifyWantsMachineJSON(cfg) {
			anchorOut = io.Discard
		}
		if err := verifyBundleAnchor(cfg.BundlePath, b, anchorOut); err != nil {
			if verifyWantsMachineJSON(cfg) {
				_ = writeVerifyErrorJSON(stdout, cfg.BundlePath, "anchor_verification_error", err)
			}
			fmt.Fprintf(stderr, "atb verify: %v\n", err)
			return exitIntegrityFailure
		}
	}

	if verifyWantsStructuredJSON(cfg) {
		verifierReport := verifypkg.ReportFromVerifyWithBundle(verifyReport, b)
		if err := writeVerifierReportJSON(stdout, verifierReport); err != nil {
			fmt.Fprintf(stderr, "atb verify: encode json output: %v\n", err)
			return exitSystemError
		}
		return verificationExitCode(verifyReport)
	}

	if cfg.JSON {
		if err := json.NewEncoder(stdout).Encode(verifyReport); err != nil {
			fmt.Fprintf(stderr, "atb verify: encode json output: %v\n", err)
			return exitSystemError
		}
		return verificationExitCode(verifyReport)
	}

	renderVerifyText(stdout, verifyReport)
	return verificationExitCode(verifyReport)
}

func parseVerifyArgsWithDryRun(args []string) (verifyCLIConfig, bool, error) {
	filtered := make([]string, 0, len(args))
	dryRun := false
	for _, arg := range args {
		if arg == "--dry-run" {
			dryRun = true
			continue
		}
		filtered = append(filtered, arg)
	}

	cfg, err := parseVerifyCommandArgs(filtered)
	if err != nil {
		return cfg, dryRun, err
	}
	if dryRun && (cfg.ExpectedSigner != "" || cfg.ExpectedHead != "") {
		return cfg, dryRun, fmt.Errorf("--expected-signer and --expected-head cannot be used with --dry-run")
	}
	return cfg, dryRun, nil
}

func parseVerifyCommandArgs(args []string) (verifyCLIConfig, error) {
	cfg := verifyCLIConfig{
		BundlePath:   bundle.DefaultPath(),
		LegacyFormat: formatText,
	}
	bundlePathSet := false

	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-h" || arg == "--help":
			return cfg, errVerifyHelp
		case arg == "--bundle" || arg == "-b":
			if i+1 >= len(args) {
				return cfg, fmt.Errorf("missing value for %s", arg)
			}
			if bundlePathSet {
				return cfg, fmt.Errorf("bundle path already set")
			}
			i++
			cfg.BundlePath = normalizeBundlePath(args[i])
			bundlePathSet = true
		case strings.HasPrefix(arg, "--bundle="):
			if bundlePathSet {
				return cfg, fmt.Errorf("bundle path already set")
			}
			cfg.BundlePath = normalizeBundlePath(strings.TrimPrefix(arg, "--bundle="))
			bundlePathSet = true
		case arg == "--profile" || arg == "-p":
			if i+1 >= len(args) {
				return cfg, fmt.Errorf("missing value for %s", arg)
			}
			i++
			cfg.ProfileID = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--profile="):
			cfg.ProfileID = strings.TrimSpace(strings.TrimPrefix(arg, "--profile="))
		case arg == "--json":
			cfg.JSON = true
		case arg == "--quiet":
			cfg.Quiet = true
		case arg == "--format":
			if i+1 >= len(args) {
				return cfg, fmt.Errorf("missing value for --format (expected text|json)")
			}
			i++
			cfg.LegacyFormat = strings.ToLower(strings.TrimSpace(args[i]))
		case arg == "-f":
			if i+1 >= len(args) {
				return cfg, fmt.Errorf("missing value for -f (expected text|json)")
			}
			i++
			cfg.LegacyFormat = strings.ToLower(strings.TrimSpace(args[i]))
		case strings.HasPrefix(arg, "--format="):
			cfg.LegacyFormat = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(arg, "--format=")))
		case strings.HasPrefix(arg, "-f="):
			cfg.LegacyFormat = strings.ToLower(strings.TrimSpace(strings.TrimPrefix(arg, "-f=")))
		case arg == "--trace":
			cfg.Trace = true
		case arg == "--with-anchor":
			cfg.WithAnchor = true
		case arg == "--with-snapshot-check":
			cfg.WithSnapshotCheck = true
		case arg == "--strict-source-signatures":
			cfg.StrictSourceSignatures = true
		case arg == "--roots":
			if i+1 >= len(args) {
				return cfg, fmt.Errorf("missing value for --roots")
			}
			i++
			cfg.RootsPath = filepath.Clean(strings.TrimSpace(args[i]))
		case strings.HasPrefix(arg, "--roots="):
			cfg.RootsPath = filepath.Clean(strings.TrimSpace(strings.TrimPrefix(arg, "--roots=")))
		case arg == "--corroboration-policy":
			if i+1 >= len(args) {
				return cfg, fmt.Errorf("missing value for --corroboration-policy")
			}
			i++
			cfg.CorroborationPolicyPath = filepath.Clean(strings.TrimSpace(args[i]))
		case strings.HasPrefix(arg, "--corroboration-policy="):
			cfg.CorroborationPolicyPath = filepath.Clean(strings.TrimSpace(strings.TrimPrefix(arg, "--corroboration-policy=")))
		case arg == "--remote":
			if i+1 >= len(args) {
				return cfg, fmt.Errorf("missing value for --remote (expected s3://bucket/key)")
			}
			i++
			cfg.RemoteURI = strings.TrimSpace(args[i])
		case strings.HasPrefix(arg, "--remote="):
			cfg.RemoteURI = strings.TrimSpace(strings.TrimPrefix(arg, "--remote="))
		case arg == "--schema":
			cfg.Schema = true
		case arg == "--schema-out":
			if i+1 >= len(args) {
				return cfg, fmt.Errorf("missing value for --schema-out")
			}
			i++
			cfg.SchemaOut = filepath.Clean(strings.TrimSpace(args[i]))
		case strings.HasPrefix(arg, "--schema-out="):
			cfg.SchemaOut = filepath.Clean(strings.TrimSpace(strings.TrimPrefix(arg, "--schema-out=")))
		case arg == "--expected-signer":
			if cfg.ExpectedSigner != "" {
				return cfg, fmt.Errorf("--expected-signer already set")
			}
			if i+1 >= len(args) {
				return cfg, fmt.Errorf("missing value for --expected-signer (expected base64-std Ed25519 public key)")
			}
			i++
			signer, err := parseExpectedSigner(args[i])
			if err != nil {
				return cfg, err
			}
			cfg.ExpectedSigner = signer
		case strings.HasPrefix(arg, "--expected-signer="):
			if cfg.ExpectedSigner != "" {
				return cfg, fmt.Errorf("--expected-signer already set")
			}
			signer, err := parseExpectedSigner(strings.TrimPrefix(arg, "--expected-signer="))
			if err != nil {
				return cfg, err
			}
			cfg.ExpectedSigner = signer
		case arg == "--expected-head":
			if cfg.ExpectedHead != "" {
				return cfg, fmt.Errorf("--expected-head already set")
			}
			if i+1 >= len(args) {
				return cfg, fmt.Errorf("missing value for --expected-head (expected 64 lowercase hex characters)")
			}
			i++
			head, err := parseExpectedHead(args[i])
			if err != nil {
				return cfg, err
			}
			cfg.ExpectedHead = head
		case strings.HasPrefix(arg, "--expected-head="):
			if cfg.ExpectedHead != "" {
				return cfg, fmt.Errorf("--expected-head already set")
			}
			head, err := parseExpectedHead(strings.TrimPrefix(arg, "--expected-head="))
			if err != nil {
				return cfg, err
			}
			cfg.ExpectedHead = head
		case strings.HasPrefix(arg, "-"):
			return cfg, fmt.Errorf("unknown flag %q", arg)
		default:
			if bundlePathSet {
				return cfg, fmt.Errorf("expected at most one bundle path")
			}
			cfg.BundlePath = normalizeBundlePath(arg)
			bundlePathSet = true
		}
	}

	if cfg.LegacyFormat != formatText && cfg.LegacyFormat != formatJSON {
		return cfg, fmt.Errorf("invalid format %q (expected text|json)", cfg.LegacyFormat)
	}
	if cfg.ProfileID != "" && strings.TrimSpace(cfg.ProfileID) == "" {
		return cfg, fmt.Errorf("--profile cannot be empty")
	}
	if cfg.RemoteURI != "" && bundlePathSet {
		return cfg, fmt.Errorf("--remote and --bundle are mutually exclusive")
	}
	if cfg.ExpectedSigner != "" || cfg.ExpectedHead != "" {
		if cfg.Schema || cfg.SchemaOut != "" {
			return cfg, fmt.Errorf("--expected-signer and --expected-head cannot be used with --schema or --schema-out")
		}
	}
	if cfg.RemoteURI != "" {
		if cfg.WithAnchor {
			return cfg, fmt.Errorf("--with-anchor is not supported with --remote")
		}
		if cfg.RootsPath != "" {
			return cfg, fmt.Errorf("--roots requires --with-anchor, which is not supported with --remote")
		}
		if cfg.CorroborationPolicyPath != "" {
			return cfg, fmt.Errorf("--corroboration-policy requires --with-anchor, which is not supported with --remote")
		}
	}
	return cfg, nil
}

func parseExpectedSigner(raw string) (string, error) {
	decoded, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		return "", fmt.Errorf("invalid --expected-signer: %v", err)
	}
	if len(decoded) != ed25519.PublicKeySize {
		return "", fmt.Errorf("invalid --expected-signer: decoded length %d, want %d bytes (Ed25519 public key)", len(decoded), ed25519.PublicKeySize)
	}
	return base64.StdEncoding.EncodeToString(decoded), nil
}

func parseExpectedHead(raw string) (string, error) {
	if len(raw) != 64 {
		return "", fmt.Errorf("invalid --expected-head %q: must be exactly 64 lowercase hex characters", raw)
	}
	for _, c := range raw {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return "", fmt.Errorf("invalid --expected-head %q: must be exactly 64 lowercase hex characters", raw)
		}
	}
	return raw, nil
}

func printVerifyUsage(w io.Writer) {
	fmt.Fprintln(w, "Usage: atb verify [bundle_path] [--bundle path/to/file.atb] [--remote s3://bucket/key] [--profile <id|path>] [--json] [--format text|json] [-f text|json] [--schema [--schema-out <path>]] [--dry-run] [--quiet] [--trace] [--with-anchor] [--with-snapshot-check] [--roots <pem-file>] [--expected-signer <base64-std Ed25519 public key>] [--expected-head <64 lowercase hex>]")
	fmt.Fprintln(w, "  --format json   stable automation contract: pass/fail, CAS (cas_score, cas_grade, sub_scores EC–GC), critical_failures")
	fmt.Fprintln(w, "  --schema        print frozen JSON Schema for verify.report.v1 (machine-readable custody contract)")
	fmt.Fprintln(w, "  --schema-out    write JSON Schema to path instead of stdout")
	fmt.Fprintln(w, "  --json          diagnostic report with nested integrity, anchoring, corroboration_bonus, effective_score")
	fmt.Fprintln(w, "  --remote s3://bucket/prefix/sha256-<hash>.atb  stream-verify a bundle stored on S3; checks key hash against computed head hash")
	fmt.Fprintln(w, "  --with-anchor  verify RFC 3161 timestamp token: digest, cert chain, and signature")
	fmt.Fprintln(w, "  --with-snapshot-check  verify each atb.snapshot bundle_hash against the recorded bundle prefix")
	fmt.Fprintln(w, "  --roots <pem-file>   PEM file containing trusted root certificates for TSA chain verification (default: system roots)")
	fmt.Fprintln(w, "  --corroboration-policy <json-file>   JSON file with CorroborationPolicy overrides (requires --with-anchor; default: built-in policy)")
	fmt.Fprintln(w, "  --expected-signer <base64-std Ed25519 public key>  fail (exit 2) unless every recorded signature uses this signer")
	fmt.Fprintln(w, "  --expected-head <64 lowercase hex>  fail (exit 2) unless the terminal record hash equals this expected final head")
	fmt.Fprintln(w, "")
	fmt.Fprintln(w, "CAS sub-scores: EC (event coverage), FC (field completeness), RC (relation consistency),")
	fmt.Fprintln(w, "  TC (temporal consistency), SC (source commitment), XC (external corroboration),")
	fmt.Fprintln(w, "  AC (anchor coverage), GC (gating completeness). See docs/evidence/cas.md.")
}

func writeVerifySchema(cfg verifyCLIConfig, stdout, stderr io.Writer) int {
	schema := custodypkg.VerifyReportSchemaJSON()
	if cfg.SchemaOut != "" {
		if err := os.WriteFile(cfg.SchemaOut, schema, 0o600); err != nil {
			fmt.Fprintf(stderr, "atb verify: write schema: %v\n", err)
			return exitSystemError
		}
		if !cfg.Quiet {
			fmt.Fprintf(stdout, "schema_version: %s\nschema_sha256: %s\nschema_path: %s\n",
				custodypkg.VerifyReportSchemaVersion,
				custodypkg.VerifyReportSchemaSHA256(),
				cfg.SchemaOut,
			)
		}
		return exitSuccess
	}
	if _, err := stdout.Write(schema); err != nil {
		fmt.Fprintf(stderr, "atb verify: write schema: %v\n", err)
		return exitSystemError
	}
	if len(schema) > 0 && schema[len(schema)-1] != '\n' {
		_, _ = stdout.Write([]byte("\n"))
	}
	return exitSuccess
}

func verificationExitCode(report verifypkg.Report) int {
	return verificationVerdictExitCode(report.Verdict())
}

// verificationVerdictExitCode is the single exit decision shared by verify and
// trust-report. Integrity, signature, expected-evidence and snapshot failures
// are integrity failures (2); a profile-only failure is 3; a chain-only bundle
// with no evaluated profile is a successful 0.
func verificationVerdictExitCode(v verifypkg.Verdict) int {
	if !v.IntegrityValid || !v.SignaturesValid || !v.ExpectedEvidenceMatched || !v.SnapshotPass {
		return exitIntegrityFailure
	}
	if !v.Evaluated {
		return exitSuccess
	}
	if !v.Passed {
		return exitVerifyFailure
	}
	return exitSuccess
}

// applyExpectedEvidenceChecks enforces operator-supplied expected signer and
// final head commitments. Both local and remote verification use it so a
// mismatch fails the same report, text output and exit code.
func applyExpectedEvidenceChecks(report *verifypkg.Report, b *bundle.Bundle, cfg verifyCLIConfig, stderr io.Writer) {
	if report == nil {
		return
	}
	detail := ""
	if cfg.ExpectedHead != "" {
		actualHead := ""
		if b != nil && len(b.Records) > 0 {
			actualHead = b.Records[len(b.Records)-1].Hash
		}
		if b == nil || len(b.Records) == 0 || actualHead != cfg.ExpectedHead {
			displayHead := actualHead
			if displayHead == "" {
				displayHead = "(none)"
			}
			detail = fmt.Sprintf("expected final head %s does not match bundle head %s", cfg.ExpectedHead, displayHead)
			fmt.Fprintf(stderr, "atb verify: %s\n", detail)
		}
	}
	if cfg.ExpectedSigner != "" {
		ok, signerDetail := verifyExpectedSignerMatches(report.Signatures, cfg.ExpectedSigner, stderr)
		if !ok {
			if detail != "" {
				detail += "; " + signerDetail
			} else {
				detail = signerDetail
			}
		}
	}
	if detail == "" {
		return
	}
	report.ExpectedEvidenceFailure = detail
	report.InformationalNotes = append(report.InformationalNotes, detail)
}

func verifyWantsMachineJSON(cfg verifyCLIConfig) bool {
	return cfg.JSON || verifyWantsStructuredJSON(cfg)
}

func verifyLoadErrorCode(err error) string {
	switch {
	case isBundleLocked(err):
		return "bundle_locked"
	case errors.Is(err, os.ErrNotExist):
		return "bundle_not_found"
	case errors.Is(err, os.ErrPermission):
		return "bundle_permission_denied"
	case errors.Is(err, bundle.ErrMalformed):
		return "bundle_parse_error"
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "unmarshal"),
		strings.Contains(msg, "parse manifest"),
		strings.Contains(msg, "unsupported manifest version"):
		return "bundle_parse_error"
	default:
		return "bundle_load_error"
	}
}

func writeVerifyErrorJSON(w io.Writer, bundlePath, code string, err error) error {
	message := ""
	if err != nil {
		message = err.Error()
	}
	return writeVerifierReportJSON(w, verifypkg.VerifierReport{
		ReportVersion: verifypkg.VerifyReportVersion,
		BundlePath:    bundlePath,
		Pass:          false,
		GateResult:    verifypkg.GateResult{Pass: false},
		Failures:      []verifypkg.ReportFailure{},
		Warnings:      []string{},
		Notes:         []string{},
		ResidualRisk:  verifypkg.ResidualRiskReport{Level: "Unknown", Drivers: []string{}, RecommendedNextEvidence: []string{}},
		Error:         &verifypkg.ReportError{Code: code, Message: message},
	})
}

func verifyExpectedSignerMatches(signatures []verifypkg.SignatureProvenance, expected string, stderr io.Writer) (bool, string) {
	if len(signatures) == 0 {
		detail := fmt.Sprintf("expected signer %s but bundle has no recorded signatures", expected)
		fmt.Fprintf(stderr, "atb verify: %s\n", detail)
		return false, detail
	}
	for _, signature := range signatures {
		if signature.PubKey == expected {
			continue
		}
		recorded := signature.PubKey
		if recorded == "" {
			recorded = "(none)"
		}
		detail := fmt.Sprintf("signer mismatch: recorded signer %s at sequence %d does not match expected signer %s", recorded, signature.Sequence, expected)
		fmt.Fprintf(stderr, "atb verify: %s\n", detail)
		return false, detail
	}
	return true, ""
}

func classifyVerifyBundleLoadError(err error) int {
	switch {
	case isBundleLocked(err):
		return exitLockContention
	case errors.Is(err, os.ErrNotExist):
		return exitUserError
	case errors.Is(err, os.ErrPermission):
		return exitSystemError
	case errors.Is(err, bundle.ErrMalformed):
		return exitUserError
	}

	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "unmarshal"),
		strings.Contains(msg, "parse manifest"),
		strings.Contains(msg, "unsupported manifest version"):
		return exitUserError
	case strings.Contains(msg, "scan"):
		return exitSystemError
	default:
		return exitSystemError
	}
}

func classifyVerifyRootsError(err error) int {
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, os.ErrPermission) {
		return exitSystemError
	}
	return exitUserError
}

func validateVerifyBundle(b *bundle.Bundle) error {
	if b == nil || len(b.Records) == 0 {
		return fmt.Errorf("bundle: missing manifest record")
	}
	if b.Records[0].Event.Type != bundle.ManifestEventType {
		return fmt.Errorf("bundle: missing manifest record")
	}
	if _, err := b.ManifestE(); err != nil {
		return err
	}
	return nil
}

func verifyWantsStructuredJSON(cfg verifyCLIConfig) bool {
	return !cfg.JSON && cfg.LegacyFormat == formatJSON
}

func writeVerifierReportJSON(w io.Writer, report verifypkg.VerifierReport) error {
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	_, err = w.Write(data)
	return err
}

func writeLegacyVerifyJSON(w io.Writer, result verifyResult, verifyErr error) error {
	if verifyErr != nil && verifyErr.Error() != "" {
		result.Error = verifyErr.Error()
	}
	return json.NewEncoder(w).Encode(result)
}

func isVerifyProfilePath(spec string) bool {
	if strings.ContainsAny(spec, `/\`) {
		return true
	}

	switch strings.ToLower(filepath.Ext(spec)) {
	case ".yaml", ".yml":
		return true
	default:
		return false
	}
}

func resolveVerifySelection(profileSpec string) (verifySelection, int, error) {
	profileSpec = strings.TrimSpace(profileSpec)
	if profileSpec == "" {
		return verifySelection{allApplicable: true}, exitSuccess, nil
	}

	if isVerifyProfilePath(profileSpec) {
		profile, err := verifypkg.ResolveProfile(profileSpec)
		if err != nil {
			return verifySelection{}, exitUserError, err
		}
		if profile == nil {
			return verifySelection{}, exitUserError, fmt.Errorf("unrecognised profile %q", profileSpec)
		}
		return verifySelection{
			profiles:          []verifypkg.Profile{profile},
			resolvedProfileID: profile.ID(),
		}, exitSuccess, nil
	}

	profile := verifypkg.ProfileByID(profileSpec)
	if profile == nil && !strings.HasPrefix(profileSpec, "atb.profile.") {
		profile = verifypkg.ProfileByID("atb.profile." + profileSpec)
	}
	if profile == nil {
		return verifySelection{}, exitUserError, fmt.Errorf("profile %q not found in config: %w", profileSpec, verifypkg.ErrProfileUnknown)
	}
	return verifySelection{
		profiles:          []verifypkg.Profile{profile},
		resolvedProfileID: profile.ID(),
	}, exitSuccess, nil
}

func writeVerifySelectionError(stderr io.Writer, profileSpec string, err error) {
	if errors.Is(err, verifypkg.ErrProfileUnknown) {
		fmt.Fprintf(stderr, "verify: profile %q not found in config\n", profileSpec)
		return
	}
	fmt.Fprintf(stderr, "atb verify: %v\n", err)
	printVerifyUsage(stderr)
}

func buildCorroborationOption(cfg verifyCLIConfig) (verifypkg.EvaluateOption, error) {
	if !cfg.WithAnchor {
		return nil, nil
	}
	if strings.TrimSpace(cfg.CorroborationPolicyPath) == "" {
		return verifypkg.WithCorroborationPolicy(verifypkg.DefaultCorroborationPolicy()), nil
	}
	data, err := os.ReadFile(cfg.CorroborationPolicyPath) // #nosec G304 -- operator explicitly selects the cleaned policy file via CLI.
	if err != nil {
		return nil, fmt.Errorf("corroboration-policy: read %s: %w", cfg.CorroborationPolicyPath, err)
	}
	var policy verifypkg.CorroborationPolicy
	if err := json.Unmarshal(data, &policy); err != nil {
		return nil, fmt.Errorf("corroboration-policy: parse %s: %w", cfg.CorroborationPolicyPath, err)
	}
	if err := policy.Validate(); err != nil {
		return nil, fmt.Errorf("corroboration-policy: %w", err)
	}
	return verifypkg.WithCorroborationPolicy(&policy), nil
}

func loadVerifyRoots(path string) (*x509.CertPool, error) {
	if strings.TrimSpace(path) == "" {
		return nil, nil
	}

	pemBytes, err := os.ReadFile(path) // #nosec G304 -- operator explicitly selects the cleaned trust-roots file via --roots.
	if err != nil {
		return nil, fmt.Errorf("roots: read %s: %w", path, err)
	}

	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(pemBytes) {
		return nil, fmt.Errorf("roots: no certificates found in %s", path)
	}
	return pool, nil
}

func renderVerifyText(w io.Writer, report verifypkg.Report) {
	renderVerifyTerminalReport(w, report)
}

// remoteVerifyReport wraps the normal VerifierReport with S3-specific fields for --remote.
type remoteVerifyReport struct {
	RemoteURI   string `json:"remote_uri"`
	KeyHashOK   bool   `json:"key_hash_ok"`
	KeyHashWarn string `json:"key_hash_warn,omitempty"`
	verifypkg.VerifierReport
}

// runVerifyRemote implements atb verify --remote s3://bucket/key.
// It downloads the bundle, runs the normal verify pipeline, then checks
// that the computed head hash matches the hash encoded in the S3 key name.
func runVerifyRemote(cfg verifyCLIConfig, stdout, stderr io.Writer) int {
	bucket, key, err := parseRemoteVerifyURI(cfg.RemoteURI)
	if err != nil {
		fmt.Fprintf(stderr, "atb verify: %v\n", err)
		return exitUserError
	}

	// Extract the expected head hash from the object key filename.
	expectedHash, hasHash := push.KeyHash(cfg.RemoteURI)

	// Resolve the S3 client (real or injected fake for tests).
	uploader := remoteVerifyUploader
	if uploader == nil {
		uploader, err = push.NewHTTPClient()
		if err != nil {
			fmt.Fprintf(stderr, "atb verify: credential error: %v\n", err)
			return exitSystemError
		}
	}

	// Download the bundle from S3.
	out, err := uploader.GetObject(context.Background(), push.GetObjectInput{
		Bucket: bucket,
		Key:    key,
	})
	if err != nil {
		code := exitSystemError
		if push.IsNotFound(err) {
			code = exitUserError
		}
		if verifyWantsMachineJSON(cfg) {
			_ = writeVerifyErrorJSON(stdout, cfg.RemoteURI, "remote_download_error", err)
		}
		fmt.Fprintf(stderr, "atb verify: download %s: %v\n", cfg.RemoteURI, err)
		return code
	}
	defer out.Body.Close()

	// Load bundle from the S3 response stream.
	b, err := bundle.LoadReader(out.Body)
	if err != nil {
		if verifyWantsMachineJSON(cfg) {
			_ = writeVerifyErrorJSON(stdout, cfg.RemoteURI, verifyLoadErrorCode(err), err)
		}
		fmt.Fprintf(stderr, "atb verify: load remote bundle: %v\n", err)
		return classifyVerifyBundleLoadError(err)
	}
	if err := validateVerifyBundle(b); err != nil {
		if verifyWantsMachineJSON(cfg) {
			_ = writeVerifyErrorJSON(stdout, cfg.RemoteURI, "bundle_validation_error", err)
		}
		fmt.Fprintf(stderr, "atb verify: load remote bundle: %v\n", err)
		return exitUserError
	}

	// Run the normal verification pipeline (profile, chain integrity, etc.).
	selection, exitCode, err := resolveVerifySelection(cfg.ProfileID)
	if err != nil {
		writeVerifySelectionError(stderr, cfg.ProfileID, err)
		return exitCode
	}

	corrOpt, err := buildCorroborationOption(cfg)
	if err != nil {
		fmt.Fprintf(stderr, "atb verify: %v\n", err)
		return exitUserError
	}
	remoteEvalOpts := make([]verifypkg.EvaluateOption, 0, 3)
	if corrOpt != nil {
		remoteEvalOpts = append(remoteEvalOpts, corrOpt)
	}
	if cfg.StrictSourceSignatures {
		remoteEvalOpts = append(remoteEvalOpts, verifypkg.WithStrictSourceSignatures(true))
	}
	if cfg.WithSnapshotCheck {
		remoteEvalOpts = append(remoteEvalOpts, verifypkg.WithSnapshotCheck(true))
	}
	report, err := verifypkg.EvaluateBundle(verifypkg.EvaluateConfig{
		BundlePath:    cfg.RemoteURI,
		Records:       b.Records,
		Profiles:      selection.profiles,
		AllApplicable: selection.allApplicable,
		SnapshotCheck: cfg.WithSnapshotCheck,
	}, remoteEvalOpts...)
	if err != nil {
		fmt.Fprintf(stderr, "atb verify: %v\n", err)
		return exitSystemError
	}
	verifyReport := *report
	applyExpectedEvidenceChecks(&verifyReport, b, cfg, stderr)
	verifypkg.ApplyVerdict(&verifyReport)

	// Content-addressing check: computed head hash must match the hash in the key name.
	keyHashOK := true
	keyHashWarn := ""
	if !hasHash {
		keyHashWarn = "key does not follow sha256-<hash>.atb naming; content-address check skipped"
	} else if len(b.Records) > 0 {
		computedHead := b.Records[len(b.Records)-1].Hash
		if computedHead != expectedHash {
			keyHashOK = false
			keyHashWarn = fmt.Sprintf(
				"CRITICAL: key hash %s does not match computed head hash %s — bundle may have been replaced",
				expectedHash, computedHead)
		}
	}

	// Emit output.
	verifierReport := verifypkg.ReportFromVerifyWithBundle(verifyReport, b)

	if verifyWantsStructuredJSON(cfg) || cfg.JSON {
		wrapped := remoteVerifyReport{
			RemoteURI:      cfg.RemoteURI,
			KeyHashOK:      keyHashOK,
			KeyHashWarn:    keyHashWarn,
			VerifierReport: verifierReport,
		}
		data, merr := json.MarshalIndent(wrapped, "", "  ")
		if merr != nil {
			fmt.Fprintf(stderr, "atb verify: encode json output: %v\n", merr)
			return exitSystemError
		}
		data = append(data, '\n')
		if _, werr := stdout.Write(data); werr != nil {
			fmt.Fprintf(stderr, "atb verify: write output: %v\n", werr)
			return exitSystemError
		}
	} else {
		// Text output: print normal report then the remote-specific lines.
		renderVerifyText(stdout, verifyReport)
		fmt.Fprintln(stdout)
		fmt.Fprintf(stdout, "Remote:    %s\n", cfg.RemoteURI)
		if keyHashOK && hasHash {
			fmt.Fprintf(stdout, "Key hash:  OK (%s)\n", expectedHash)
		} else if keyHashWarn != "" {
			fmt.Fprintf(stdout, "Key hash:  %s\n", keyHashWarn)
		}
	}

	if !keyHashOK {
		return exitIntegrityFailure
	}
	return verificationExitCode(verifyReport)
}

// parseRemoteVerifyURI splits a full S3 object URI into (bucket, key).
// Unlike ParseS3URI which parses a prefix, here the entire path after the
// bucket is the object key.
func parseRemoteVerifyURI(uri string) (bucket, key string, err error) {
	if !strings.HasPrefix(uri, "s3://") {
		return "", "", fmt.Errorf("--remote must be an S3 URI (s3://bucket/key), got %q", uri)
	}
	rest := strings.TrimPrefix(uri, "s3://")
	idx := strings.Index(rest, "/")
	if idx == -1 || idx == len(rest)-1 {
		return "", "", fmt.Errorf("--remote URI must include an object key: %q", uri)
	}
	return rest[:idx], rest[idx+1:], nil
}
