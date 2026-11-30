// SPDX-License-Identifier: MIT
// Package verify evaluates ATB bundles against obligation profiles and
// produces structured verification reports.
package verify

import (
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/pcguest/atb/v2/internal/bundle"
	"github.com/pcguest/atb/v2/internal/event"
	profiledsl "github.com/pcguest/atb/v2/internal/profiles"
	signpkg "github.com/pcguest/atb/v2/internal/sign"
)

// IntegrityResult holds the outcome of chain integrity verification.
type IntegrityResult struct {
	ChainValid       bool   `json:"chain_valid"`
	Canonicalization string `json:"canonicalization"` // always "rfc8785"
	HashAlgo         string `json:"hash_algo"`        // always "sha256"
	FirstSeq         int    `json:"first_seq"`
	LastSeq          int    `json:"last_seq"`
	Error            string `json:"error,omitempty"`
}

// AnchoringResult holds the outcome of TSA anchor checking.
type AnchoringResult struct {
	AnchorRequired         bool     `json:"anchor_required"`
	AnchorPresent          bool     `json:"anchor_present"`
	Status                 string   `json:"status"`
	Summary                string   `json:"summary"`
	MessageImprintVerified bool     `json:"message_imprint_verified"`
	SignatureVerified      bool     `json:"signature_verified"`
	TSAVerified            bool     `json:"tsa_verified"`
	CertChainVerified      bool     `json:"cert_chain_verified"`
	AnchorHash             string   `json:"anchor_hash,omitempty"`
	Reason                 string   `json:"reason,omitempty"`
	Errors                 []string `json:"errors,omitempty"`
}

// CriticalFailure describes a specific critical-obligation failure.
type CriticalFailure struct {
	ID     string `json:"id,omitempty"`
	Kind   string `json:"kind"` // "integrity_failure" | "missing_event" | "missing_field" | "relation_violation" | "temporal_violation"
	Detail string `json:"detail"`
}

type GateResult struct {
	Pass           bool  `json:"pass"`
	ChainValid     bool  `json:"chain_valid"`
	ProfilePass    bool  `json:"profile_pass"`
	AnchorRequired bool  `json:"anchor_required"`
	AnchorPass     *bool `json:"anchor_pass,omitempty"`
}

type ObligationResult struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	EventType string `json:"event_type,omitempty"`
	Severity  string `json:"severity"`
	Status    string `json:"status"` // "pass", "fail", "warning"
	Message   string `json:"message,omitempty"`
}

// ProfileResult holds the outcome of evaluating one obligation profile.
// A critical obligation failure forces Pass=false regardless of CAS; CAS is
// diagnostic only in that case and must not be treated as exculpatory.
type ProfileResult struct {
	ProfileID          string             `json:"profile_id"`
	Version            int                `json:"version"`
	WorkflowClass      string             `json:"workflow_class"`
	Pass               bool               `json:"pass"` // false if any critical obligation fails
	CriticalFailures   []CriticalFailure  `json:"critical_failures"`
	RequiredWarnings   []string           `json:"required_warnings"`
	InformationalNotes []string           `json:"informational_notes"`
	Obligations        []ObligationResult `json:"obligations,omitempty"`
}

// CASResult holds the Completeness Assurance Score and its decomposition.
// It does not override obligation outcome: a profile can FAIL while Overall is
// non-zero; treat CAS as diagnostic completeness evidence only in that case.
type CASResult struct {
	Overall            float64                        `json:"overall"`
	Grade              string                         `json:"grade"` // "High" >=0.85 | "Medium" >=0.60 | "Low" >=0.30 | "Insufficient" <0.30
	CorroborationBonus float64                        `json:"corroboration_bonus"`
	EffectiveScore     float64                        `json:"effective_score"`
	SubScores          map[string]float64             `json:"sub_scores"`
	WeightVector       map[string]float64             `json:"weight_vector"`
	CoverageScore      float64                        `json:"coverage_score,omitempty"`
	CoverageGrade      string                         `json:"coverage_grade,omitempty"`
	AssessmentCoverage float64                        `json:"assessment_coverage,omitempty"`
	Dimensions         map[string]DimensionAssessment `json:"dimension_assessments,omitempty"`
	IntegrityValid     bool                           `json:"integrity_valid"`
	AssuranceValid     bool                           `json:"assurance_valid"`
}

// MarshalJSON publishes coverage metrics only when they are meaningful. A
// valid bundle can legitimately have zero coverage, so those zero values must
// remain distinct from coverage withheld after an integrity failure.
func (r CASResult) MarshalJSON() ([]byte, error) {
	type casResultJSON struct {
		Overall            float64                        `json:"overall"`
		Grade              string                         `json:"grade"`
		CorroborationBonus float64                        `json:"corroboration_bonus"`
		EffectiveScore     float64                        `json:"effective_score"`
		SubScores          map[string]float64             `json:"sub_scores"`
		WeightVector       map[string]float64             `json:"weight_vector"`
		CoverageScore      *float64                       `json:"coverage_score,omitempty"`
		CoverageGrade      *string                        `json:"coverage_grade,omitempty"`
		AssessmentCoverage *float64                       `json:"assessment_coverage,omitempty"`
		Dimensions         map[string]DimensionAssessment `json:"dimension_assessments,omitempty"`
		IntegrityValid     bool                           `json:"integrity_valid"`
		AssuranceValid     bool                           `json:"assurance_valid"`
	}

	encoded := casResultJSON{
		Overall:            r.Overall,
		Grade:              r.Grade,
		CorroborationBonus: r.CorroborationBonus,
		EffectiveScore:     r.EffectiveScore,
		SubScores:          r.SubScores,
		WeightVector:       r.WeightVector,
		IntegrityValid:     r.IntegrityValid,
		AssuranceValid:     r.AssuranceValid,
	}
	if r.IntegrityValid {
		encoded.CoverageScore = &r.CoverageScore
		encoded.CoverageGrade = &r.CoverageGrade
		encoded.AssessmentCoverage = &r.AssessmentCoverage
		encoded.Dimensions = r.Dimensions
	}

	return json.Marshal(encoded)
}

// DimensionAssessment distinguishes absent evidence from a dimension ATB
// cannot assess from the records presented. Score is nil when Assessable is
// false; this avoids representing unknown evidence as zero coverage.
type DimensionAssessment struct {
	Assessable bool     `json:"assessable"`
	Score      *float64 `json:"score,omitempty"`
	Weight     float64  `json:"weight"`
	Reason     string   `json:"reason,omitempty"`
}

// ResidualRisk summarises the main outstanding concerns.
type ResidualRisk struct {
	Level                   string   `json:"level"` // "Low" | "Medium" | "High" | "Critical"
	Drivers                 []string `json:"drivers"`
	RecommendedNextEvidence []string `json:"recommended_next_evidence"`
}

// Report is the top-level verification output for a bundle.
type Report struct {
	BundlePath      string                 `json:"bundle_path"`
	Retrospective   bool                   `json:"retrospective,omitempty"`
	Integrity       IntegrityResult        `json:"integrity"`
	Anchoring       AnchoringResult        `json:"anchoring"`
	BundleSignature *BundleSignatureResult `json:"bundle_signature,omitempty"`
	// ExpectedEvidenceFailure records an operator-supplied expected signer or
	// final head that the bundle did not satisfy. It is evidence the verifier
	// was asked to enforce, not a property ATB can establish by itself.
	ExpectedEvidenceFailure string                `json:"expected_evidence_failure,omitempty"`
	Signatures              []SignatureProvenance `json:"signatures,omitempty"`
	SnapshotChecked         bool                  `json:"snapshot_checked,omitempty"`
	SnapshotFailures        []SnapshotFailure     `json:"snapshot_failures,omitempty"`
	Profiles                []ProfileResult       `json:"profiles"`
	CAS                     *CASResult            `json:"cas,omitempty"` // nil if integrity fails or no profile matched
	InformationalNotes      []string              `json:"informational_notes,omitempty"`
	Exclusions              []string              `json:"exclusions"`
	ProvabilityGaps         []ProvabilityGap      `json:"provability_gaps,omitempty"`
	ResidualRisk            ResidualRisk          `json:"residual_risk"`
}

var recommendationBySubScore = map[string]string{
	"AC": "Add RFC 3161 TSA anchoring for exports and privileged actions.",
	"EC": "Ensure all critical event types are emitted at workflow call sites.",
	"FC": "Add missing required fields to event data payloads.",
	"GC": "Ensure precommit->execute->commit event chain is present for ACP gating.",
	"RC": "Verify that cross-event relation IDs are consistent (e.g. action_id).",
	"SC": "Add source signatures from policy engine or action gate.",
	"TC": "Check event timestamps conform to RFC 3339 and are in causal order.",
	"XC": "Configure external corroboration: gateway log, DB receipt, or queue dequeue.",
}

// Verify evaluates the bundle against the matching registered profiles and
// returns a structured verification report. The optional anchorRoots parameter
// sets the trusted CA pool for RFC 3161 TSA certificate chain verification; pass
// nil (or omit) to use the system roots.
func Verify(b *bundle.Bundle, bundlePath string, profileID string, anchorRoots ...*x509.CertPool) Report {
	var roots *x509.CertPool
	if len(anchorRoots) > 0 {
		roots = anchorRoots[0]
	}
	if b == nil {
		return evaluateLoadedBundle(nil, bundlePath, nil, profileID == "", roots, false, false)
	}
	if strings.TrimSpace(profileID) == "" {
		return evaluateLoadedBundle(b, bundlePath, nil, true, roots, false, false)
	}

	profile := ProfileByID(profileID)
	if profile == nil && !strings.HasPrefix(profileID, "atb.profile.") {
		profile = ProfileByID("atb.profile." + profileID)
	}
	if profile == nil {
		return evaluateLoadedBundle(b, bundlePath, nil, false, roots, false, false)
	}
	return evaluateLoadedBundle(b, bundlePath, []Profile{profile}, false, roots, false, false)
}

// VerifyWithProfile evaluates a bundle against a specific explicit profile. The
// optional anchorRoots parameter sets the trusted CA pool for RFC 3161 TSA
// certificate chain verification; pass nil (or omit) to use the system roots.
func VerifyWithProfile(b *bundle.Bundle, bundlePath string, profile Profile, anchorRoots ...*x509.CertPool) Report {
	var roots *x509.CertPool
	if len(anchorRoots) > 0 {
		roots = anchorRoots[0]
	}
	if profile == nil {
		return evaluateLoadedBundle(b, bundlePath, nil, false, roots, false, false)
	}
	return evaluateLoadedBundle(b, bundlePath, []Profile{profile}, false, roots, false, false)
}

func inspectPolicyDecisionSignatures(records []bundle.Record) ([]string, []string, []CriticalFailure) {
	warnings := []string{}
	notes := []string{}
	failures := []CriticalFailure{}

	for _, record := range records {
		if record.Event.Type != event.TypeAIPolicyDecision {
			continue
		}

		fields, ok := record.Event.Data.(map[string]any)
		if !ok {
			failures = append(failures, CriticalFailure{
				Kind:   "signature_verification",
				Detail: "ai.policy.decision: signature verification failed: policy decision data is not an object",
			})
			continue
		}

		err := signpkg.VerifyPolicyDecision(fields)
		switch {
		case err == nil:
			notes = append(notes, "ai.policy.decision: signature verified")
		case errors.Is(err, signpkg.ErrSignatureAbsent):
			warnings = append(warnings, "ai.policy.decision: policy_signature absent")
		default:
			failures = append(failures, CriticalFailure{
				Kind:   "signature_verification",
				Detail: "ai.policy.decision: signature verification failed: " + err.Error(),
			})
		}

		if docHash, ok := fields[event.FieldPolicyDocHash].(string); ok && strings.TrimSpace(docHash) != "" {
			if docErr := signpkg.VerifyPolicyDocSignature(fields); docErr != nil {
				if errors.Is(docErr, signpkg.ErrSignatureAbsent) {
					warnings = append(warnings, "ai.policy.decision: policy_doc_signature absent")
				} else {
					failures = append(failures, CriticalFailure{
						Kind:   "policy_doc_signature_verification",
						Detail: "ai.policy.decision: policy_doc_signature verification failed: " + docErr.Error(),
					})
				}
			} else {
				notes = append(notes, "ai.policy.decision: policy_doc_signature verified")
			}
		}
	}

	return warnings, notes, failures
}

func applyPolicyDecisionSignatureChecks(result *ProfileResult, warnings []string, notes []string, failures []CriticalFailure, strict bool) {
	if result == nil {
		return
	}
	if strict {
		filteredWarnings := make([]string, 0, len(warnings))
		for _, warning := range warnings {
			if strings.Contains(warning, "policy_signature absent") || strings.Contains(warning, "policy_doc_signature absent") {
				failures = append(failures, CriticalFailure{
					Kind:   "signature_verification",
					Detail: warning,
				})
				continue
			}
			filteredWarnings = append(filteredWarnings, warning)
		}
		warnings = filteredWarnings
	}
	result.RequiredWarnings = append(result.RequiredWarnings, warnings...)
	result.InformationalNotes = append(result.InformationalNotes, notes...)
	result.CriticalFailures = append(result.CriticalFailures, failures...)
	finaliseProfileResult(result)
}

// computeSC computes the source-commitment (SC) sub-score for a bundle.
// SC measures the completeness of the originating-request, signing, and anchor chain.
// Result is clamped to [0.0, 1.0].
func computeSC(b *bundle.Bundle, profileID string) float64 {
	if b == nil {
		return 0.0
	}
	schema, ok := loadSchemaIfAvailable(profileID)
	if !ok {
		return 0.0
	}
	if !schema.SupportsCAS {
		return 0.0
	}

	hasAnchor := false
	hasManifestAtSequenceZero := false
	hasRequestReceived := false
	hasPolicyDecision := false
	hasRetrievalExecuted := false
	hasSignature := false

	for _, record := range b.Records {
		switch record.Event.Type {
		case event.TypeBundleAnchor:
			hasAnchor = true
		case event.TypeBundleSignature:
			hasSignature = true
		case event.TypeBundleManifest:
			if record.Event.Sequence == 0 {
				hasManifestAtSequenceZero = true
			}
		case event.TypeAIRequestReceived:
			hasRequestReceived = true
		case event.TypeAIPolicyDecision:
			hasPolicyDecision = true
		case event.TypeAIRetrievalExecuted:
			hasRetrievalExecuted = true
		}
	}

	total := 0.0
	if hasAnchor {
		total += 0.40
	}
	if hasManifestAtSequenceZero {
		total += 0.25
	}
	if hasRequestReceived {
		total += 0.20
	}
	if hasSignature {
		total += 0.10
	}

	switch schema.SCMode {
	case "policy_decision":
		if hasPolicyDecision {
			total += 0.15
		}
	case "retrieval_executed":
		if hasRetrievalExecuted {
			total += 0.15
		}
	}

	return math.Min(total, 1.0)
}

func scanAnchoring(records []bundle.Record) AnchoringResult {
	result := AnchoringResult{
		AnchorRequired:    false,
		AnchorPresent:     false,
		Status:            string(anchorStatusFailed),
		Summary:           anchorFailedSummary("anchor record not present"),
		TSAVerified:       false,
		CertChainVerified: false,
	}
	for i := len(records) - 1; i >= 0; i-- {
		if records[i].Event.Type != bundle.AnchorEventType {
			continue
		}
		result.AnchorPresent = true

		raw, ok := records[i].Event.Data.(string)
		if !ok {
			result.Errors = append(result.Errors, fmt.Sprintf("anchor record at index %d: data is %T, want string", i, records[i].Event.Data))
			continue
		}

		var payload map[string]any
		if err := json.Unmarshal([]byte(raw), &payload); err != nil {
			result.Errors = append(result.Errors, fmt.Sprintf("anchor record at index %d: invalid JSON payload: %v", i, err))
			continue
		}
		if anchorHash, ok := payload["bundle_hash"].(string); ok && anchorHash != "" && result.AnchorHash == "" {
			result.AnchorHash = anchorHash
			continue
		}
		if anchorHash, ok := payload["tsr_hash"].(string); ok && anchorHash != "" && result.AnchorHash == "" {
			result.AnchorHash = anchorHash
		}
	}
	return result
}

func prepareVerificationReport(b *bundle.Bundle, bundlePath string, roots *x509.CertPool) (Report, bool) {
	report := Report{
		BundlePath: bundlePath,
		Integrity: IntegrityResult{
			Canonicalization: "rfc8785",
			HashAlgo:         "sha256",
		},
		Anchoring:          scanAnchoring(nil),
		Profiles:           []ProfileResult{},
		InformationalNotes: []string{},
		Exclusions:         []string{},
		ResidualRisk:       ResidualRisk{Level: "Critical"},
	}
	if b == nil {
		report.Integrity.Error = "bundle is nil"
		report.ResidualRisk = integrityFailureResidualRisk()
		return report, false
	}

	report.Anchoring = scanAnchoring(b.Records)
	anchorInspection := inspectAnchor(b, bundlePath, roots)
	report.Anchoring.AnchorPresent = anchorInspection.AnchorPresent
	report.Anchoring.Status = string(anchorInspection.Status)
	report.Anchoring.Summary = anchorInspection.Summary
	report.Anchoring.MessageImprintVerified = anchorInspection.MessageImprintVerified
	report.Anchoring.SignatureVerified = anchorInspection.SignatureVerified
	report.Anchoring.TSAVerified = anchorInspection.Result == AnchorVerified
	report.Anchoring.CertChainVerified = anchorInspection.CertChainVerified
	report.Anchoring.Reason = anchorInspection.Reason
	if report.Anchoring.AnchorHash == "" {
		report.Anchoring.AnchorHash = anchorInspection.AnchorHash
	}
	report.InformationalNotes = appendUniqueStrings(report.InformationalNotes, ValidateTimestamps(b.Records)...)
	setIntegritySequenceBounds(&report.Integrity, b.Records)

	if err := b.Verify(); err != nil {
		report.Integrity.Error = err.Error()
		report.ResidualRisk = integrityFailureResidualRisk()
		return report, true
	}
	report.Integrity.ChainValid = true
	return report, true
}

func setIntegritySequenceBounds(result *IntegrityResult, records []bundle.Record) {
	if len(records) == 0 {
		return
	}
	result.FirstSeq = records[0].Event.Sequence
	result.LastSeq = records[len(records)-1].Event.Sequence
}

func residualRiskNoMatchingProfile() ResidualRisk {
	return ResidualRisk{
		Level:   "High",
		Drivers: []string{"No matching obligation profile evaluated."},
		RecommendedNextEvidence: []string{
			"Select an obligation profile explicitly or emit profile-identifying events.",
		},
	}
}

func integrityFailureResidualRisk() ResidualRisk {
	return ResidualRisk{
		Level:   "Critical",
		Drivers: []string{"Chain integrity invalid; completeness scoring is diagnostic only."},
	}
}

func matchingProfiles(records []bundle.Record, profileID string) []Profile {
	if profileID != "" {
		profile := ProfileByID(profileID)
		if profile == nil && !strings.HasPrefix(profileID, "atb.profile.") {
			profile = ProfileByID("atb.profile." + profileID)
		}
		if profile == nil {
			return nil
		}
		return []Profile{profile}
	}

	if profile := profileFromPurposeTag(records); profile != nil {
		return []Profile{profile}
	}

	hasJobScheduled := false
	hasJobStarted := false
	hasDataExport := false
	hasPrecommit := false
	hasModelInvoked := false
	for _, record := range records {
		switch record.Event.Type {
		case event.TypeAIJobScheduled:
			hasJobScheduled = true
		case event.TypeAIJobStarted:
			hasJobStarted = true
		case event.TypeDataExportPrecommit, event.TypeDataExportExecuted:
			hasDataExport = true
		case event.TypeAIActionPrecommit:
			hasPrecommit = true
		case event.TypeAIModelInvoked:
			hasModelInvoked = true
		}
	}

	switch {
	case hasJobScheduled || hasJobStarted:
		if profile := ProfileByID(profileIDBackgroundAutomation); profile != nil {
			return []Profile{profile}
		}
	case hasDataExport:
		if profile := ProfileByID(profileIDDataExport); profile != nil {
			return []Profile{profile}
		}
	case hasPrecommit:
		if profile := ProfileByID(profileIDPrivilegedToolAction); profile != nil {
			return []Profile{profile}
		}
	case hasModelInvoked:
		if profile := ProfileByID(profileIDRAGAnswer); profile != nil {
			return []Profile{profile}
		}
	}

	return nil
}

func profileFromPurposeTag(records []bundle.Record) Profile {
	for _, record := range records {
		if record.Event.Type != event.TypeAIRequestReceived {
			continue
		}

		fields, ok := record.Event.Data.(map[string]any)
		if !ok {
			continue
		}

		purposeTag, _ := fields["purpose_tag"].(string)
		purposeTag = strings.TrimSpace(purposeTag)
		if purposeTag == "" {
			continue
		}

		for _, candidateID := range []string{
			profileIDPrivilegedToolAction,
			profileIDDataExport,
			profileIDPolicyDecision,
			profileIDHumanOverride,
			profileIDRAGAnswer,
		} {
			profile := ProfileByID(candidateID)
			if profile == nil {
				continue
			}

			schema, ok := loadSchemaIfAvailable(candidateID)
			if !ok {
				continue
			}
			if purposeTag == schema.WorkflowClass || purposeTag == candidateID {
				return profile
			}
		}
	}

	return nil
}

func deriveResidualRisk(cas CASResult, profile ProfileResult) ResidualRisk {
	level := "Low"
	switch {
	case !profile.Pass || cas.Overall < 0.60:
		level = "High"
	case cas.Overall < 0.85 || len(profile.RequiredWarnings) > 0:
		level = "Medium"
	}

	drivers := []string{}
	for key, score := range cas.SubScores {
		if score < 0.70 {
			drivers = append(drivers, key)
		}
	}
	sort.Strings(drivers)
	if level != "Low" && len(drivers) == 0 {
		if !profile.Pass {
			drivers = append(drivers, "profile_failure")
		} else {
			drivers = append(drivers, "low_cas_coverage")
		}
	}

	recommended := []string{}
	for _, driver := range drivers {
		if next := recommendationBySubScore[driver]; next != "" {
			recommended = appendUniqueStrings(recommended, next)
		}
	}

	return ResidualRisk{
		Level:                   level,
		Drivers:                 drivers,
		RecommendedNextEvidence: recommended,
	}
}

func deriveResidualRiskWithoutCAS(profile ProfileResult) ResidualRisk {
	level := "Low"
	switch {
	case !profile.Pass:
		level = "High"
	case len(profile.RequiredWarnings) > 0:
		level = "Medium"
	}

	recommended := make([]string, 0, len(profile.CriticalFailures)+len(profile.RequiredWarnings))
	for _, failure := range profile.CriticalFailures {
		recommended = append(recommended, failure.Detail)
	}
	recommended = append(recommended, profile.RequiredWarnings...)
	recommended = appendUniqueStrings(nil, recommended...)
	sort.Strings(recommended)

	drivers := []string{}
	if level != "Low" {
		switch {
		case !profile.Pass:
			drivers = append(drivers, "profile_failure")
		case len(profile.RequiredWarnings) > 0:
			drivers = append(drivers, "required_warnings")
		}
	}

	return ResidualRisk{
		Level:                   level,
		Drivers:                 drivers,
		RecommendedNextEvidence: recommended,
	}
}

func profileSupportsCAS(profile Profile) bool {
	if profile == nil {
		return false
	}
	// For user-defined profiles loaded from file, check the schema directly.
	// Built-in profiles do not implement profileWithSchema; they fall through
	// to the ID-based lookup below.
	if sp, ok := profile.(profileWithSchema); ok {
		return sp.profileSchema().SupportsCAS
	}
	return SupportsCAS(profile.ID())
}

// SupportsCAS reports whether a registered profile opts into CAS scoring.
func SupportsCAS(profileID string) bool {
	schema, ok := loadSchemaIfAvailable(profileID)
	return ok && schema.SupportsCAS
}

func loadSchemaIfAvailable(id string) (profiledsl.ProfileSchema, bool) {
	schema, err := profiledsl.LoadSchema(id)
	if err != nil {
		return profiledsl.ProfileSchema{}, false
	}
	return schema, true
}

func appendUniqueStrings(dst []string, values ...string) []string {
	seen := make(map[string]struct{}, len(dst))
	for _, value := range dst {
		seen[value] = struct{}{}
	}
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, ok := seen[value]; ok {
			continue
		}
		dst = append(dst, value)
		seen[value] = struct{}{}
	}
	return dst
}
