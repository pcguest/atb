// SPDX-License-Identifier: MIT
package verify

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/pcguest/atb/v2/internal/bundle"
	"github.com/pcguest/atb/v2/internal/identityevidence"
)

const VerifyReportVersion = "verify.report.v1"

type VerifierReport struct {
	ReportVersion        string                         `json:"report_version"`
	BundlePath           string                         `json:"bundle_path"`
	Retrospective        bool                           `json:"retrospective,omitempty"`
	ProfileID            string                         `json:"profile_id"`
	ProfileVersion       int                            `json:"profile_version,omitempty"`
	Pass                 bool                           `json:"pass"`
	GateResult           GateResult                     `json:"gate_result"`
	CASScore             float64                        `json:"cas_score"`
	CASGrade             string                         `json:"cas_grade,omitempty"`
	CorroborationBonus   float64                        `json:"corroboration_bonus,omitempty"`
	EffectiveScore       float64                        `json:"effective_score,omitempty"`
	SubScores            map[string]float64             `json:"sub_scores,omitempty"`
	CoverageScore        float64                        `json:"coverage_score,omitempty"`
	CoverageGrade        string                         `json:"coverage_grade,omitempty"`
	AssessmentCoverage   float64                        `json:"assessment_coverage,omitempty"`
	DimensionAssessments map[string]DimensionAssessment `json:"dimension_assessments,omitempty"`
	IntegrityValid       bool                           `json:"integrity_valid"`
	AssuranceValid       bool                           `json:"assurance_valid"`
	Failures             []ReportFailure                `json:"critical_failures"`
	Obligations          []ObligationResult             `json:"obligations,omitempty"`
	Warnings             []string                       `json:"required_warnings"`
	Notes                []string                       `json:"informational_notes"`
	Exclusions           []string                       `json:"exclusions,omitempty"`
	Signatures           []SignatureProvenance          `json:"signatures,omitempty"`
	LatestSignatureValid bool                           `json:"latest_signature_valid"`
	AllSignaturesValid   bool                           `json:"all_signatures_valid"`
	SnapshotChecked      bool                           `json:"snapshot_checked,omitempty"`
	SnapshotFailures     []SnapshotFailure              `json:"snapshot_failures,omitempty"`
	ProvabilityGaps      []ProvabilityGap               `json:"provability_gaps,omitempty"`
	ReviewerIdentities   []identityevidence.Evidence    `json:"reviewer_identities,omitempty"`
	ResidualRisk         ResidualRiskReport             `json:"residual_risk"`
	Error                *ReportError                   `json:"error,omitempty"`
}

// ReportError is the stable machine-readable error emitted when a bundle
// cannot be loaded or validated in JSON mode.
type ReportError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

type ReportFailure struct {
	ID     string `json:"id,omitempty"`
	Kind   string `json:"kind"`
	Detail string `json:"detail"`
}

type ResidualRiskReport struct {
	Level                   string   `json:"level"`
	Drivers                 []string `json:"drivers,omitempty"`
	RecommendedNextEvidence []string `json:"recommended_next_evidence,omitempty"`
}

func ReportFromVerify(r Report) VerifierReport {
	v := r.Verdict()

	// Fold verdict-critical drivers into a local copy so the stable projection
	// matches the diagnostic report without mutating the caller's Report.
	riskSource := r
	riskSource.ResidualRisk.Drivers = append([]string(nil), r.ResidualRisk.Drivers...)
	riskSource.ResidualRisk.RecommendedNextEvidence = append([]string(nil), r.ResidualRisk.RecommendedNextEvidence...)
	applyVerdictRisk(&riskSource, v)

	report := VerifierReport{
		ReportVersion:  VerifyReportVersion,
		BundlePath:     r.BundlePath,
		Retrospective:  r.Retrospective,
		Pass:           v.Passed,
		IntegrityValid: v.IntegrityValid,
		GateResult:     gateResultFromVerdict(v),
		Failures:       []ReportFailure{},
		Warnings:       []string{},
		Notes:          []string{},
		ResidualRisk: ResidualRiskReport{
			Level:                   riskSource.ResidualRisk.Level,
			Drivers:                 append([]string(nil), riskSource.ResidualRisk.Drivers...),
			RecommendedNextEvidence: append([]string(nil), riskSource.ResidualRisk.RecommendedNextEvidence...),
		},
	}

	report.SnapshotChecked = r.SnapshotChecked
	if len(r.SnapshotFailures) > 0 {
		report.SnapshotFailures = append([]SnapshotFailure(nil), r.SnapshotFailures...)
	}

	if len(r.Exclusions) > 0 {
		report.Exclusions = append([]string(nil), r.Exclusions...)
	}

	if len(r.Signatures) > 0 {
		report.Signatures = append([]SignatureProvenance(nil), r.Signatures...)
	}
	report.LatestSignatureValid, report.AllSignaturesValid = signatureAggregate(r)

	if !v.IntegrityValid {
		detail := strings.TrimSpace(r.Integrity.Error)
		if detail == "" {
			detail = "bundle hash chain is invalid"
		}
		report.Failures = append(report.Failures, ReportFailure{
			ID:     "integrity:chain",
			Kind:   "integrity_failure",
			Detail: detail,
		})
	}

	for _, failure := range v.SignatureFailures {
		report.Failures = append(report.Failures, ReportFailure{
			ID:     fmt.Sprintf("signature:%d", failure.Sequence),
			Kind:   "signature_failure",
			Detail: failure.Detail,
		})
	}

	for _, failure := range v.SnapshotFailures {
		report.Failures = append(report.Failures, ReportFailure{
			ID:     fmt.Sprintf("snapshot:%d", failure.Sequence),
			Kind:   "snapshot_failure",
			Detail: failure.Detail,
		})
	}

	// Expected evidence is an operator-supplied commitment (expected signer or
	// final head). A mismatch is a critical failure even when the recorded
	// obligations pass, so it must not be projected as pass:true.
	if !v.ExpectedEvidenceMatched {
		report.Failures = append(report.Failures, ReportFailure{
			ID:     "expected_evidence",
			Kind:   "expected_evidence_mismatch",
			Detail: v.ExpectedEvidenceFailure,
		})
	}

	if r.CAS != nil {
		report.CASScore = r.CAS.Overall
		report.CASGrade = r.CAS.Grade
		// Hash-chain integrity is authoritative even when a fallback CAS is
		// unassessable (and consequently has IntegrityValid unset).
		report.IntegrityValid = r.Integrity.ChainValid
		report.AssuranceValid = r.CAS.AssuranceValid
		if r.CAS.IntegrityValid {
			report.CoverageScore = r.CAS.CoverageScore
			report.CoverageGrade = r.CAS.CoverageGrade
			report.AssessmentCoverage = r.CAS.AssessmentCoverage
			if len(r.CAS.Dimensions) > 0 {
				report.DimensionAssessments = make(map[string]DimensionAssessment, len(r.CAS.Dimensions))
				for key, value := range r.CAS.Dimensions {
					report.DimensionAssessments[key] = value
				}
			}
		}
		if r.CAS.CorroborationBonus != 0 {
			report.CorroborationBonus = r.CAS.CorroborationBonus
			report.EffectiveScore = r.CAS.EffectiveScore
		}
		if len(r.CAS.SubScores) > 0 {
			report.SubScores = make(map[string]float64, len(r.CAS.SubScores))
			for key, value := range r.CAS.SubScores {
				report.SubScores[key] = value
			}
		}
	}

	if len(r.Profiles) == 0 {
		return report
	}

	profile := r.Profiles[0]
	report.ProfileID = profile.ProfileID
	report.ProfileVersion = profile.Version
	for _, failure := range profile.CriticalFailures {
		report.Failures = append(report.Failures, ReportFailure(failure))
	}
	report.Obligations = reportObligations(profile)
	report.Warnings = append([]string(nil), profile.RequiredWarnings...)
	report.Notes = append([]string(nil), profile.InformationalNotes...)
	report.ProvabilityGaps = append([]ProvabilityGap(nil), r.ProvabilityGaps...)
	if r.CAS != nil && !r.CAS.IntegrityValid {
		report.Notes = append(report.Notes, "coverage_score omitted because integrity_valid is false")
	}

	return report
}

// ReportFromVerifyWithBundle adds optional evidence that requires access to
// event payloads while preserving ReportFromVerify for existing callers.
func ReportFromVerifyWithBundle(r Report, b *bundle.Bundle) VerifierReport {
	report := ReportFromVerify(r)
	report.ReviewerIdentities = identityevidence.Extract(b)
	return report
}

func signatureAggregate(r Report) (latestValid bool, allValid bool) {
	if len(r.Signatures) > 0 {
		allValid = true
		for _, sig := range r.Signatures {
			if !sig.Valid {
				allValid = false
			}
		}
		return r.Signatures[len(r.Signatures)-1].Valid, allValid
	}
	if r.BundleSignature != nil && r.BundleSignature.Present {
		return r.BundleSignature.Verified, r.BundleSignature.Verified
	}
	return false, false
}

func gateResultFromVerdict(v Verdict) GateResult {
	result := GateResult{
		Pass:           v.Passed,
		ChainValid:     v.IntegrityValid,
		ProfilePass:    v.ProfilePass,
		AnchorRequired: v.AnchorRequired,
	}
	if v.AnchorRequired {
		anchorPass := v.AnchorPass
		result.AnchorPass = &anchorPass
	}
	return result
}

func reportObligations(profile ProfileResult) []ObligationResult {
	obligations := make([]ObligationResult, 0,
		len(profile.Obligations)+len(profile.CriticalFailures)+len(profile.RequiredWarnings))
	obligations = append(obligations, profile.Obligations...)

	for i, failure := range profile.CriticalFailures {
		obligation := ObligationResult{
			ID:        failureObligationID(failure, i),
			Kind:      failure.Kind,
			EventType: failureEventType(failure.ID),
			Severity:  "critical",
			Status:    "fail",
			Message:   failure.Detail,
		}
		obligations = upsertObligation(obligations, obligation)
	}

	for i, warning := range profile.RequiredWarnings {
		obligation := ObligationResult{
			ID:       warningObligationID(i),
			Kind:     "required_warning",
			Severity: "warning",
			Status:   "warning",
			Message:  warning,
		}
		obligations = upsertObligation(obligations, obligation)
	}

	return obligations
}

func upsertObligation(obligations []ObligationResult, obligation ObligationResult) []ObligationResult {
	for i := range obligations {
		if obligations[i].ID != obligation.ID {
			continue
		}
		obligations[i] = mergeObligation(obligations[i], obligation)
		return obligations
	}
	return append(obligations, obligation)
}

func mergeObligation(current ObligationResult, next ObligationResult) ObligationResult {
	if next.Kind != "" {
		current.Kind = next.Kind
	}
	if next.EventType != "" {
		current.EventType = next.EventType
	}
	if next.Severity != "" {
		current.Severity = next.Severity
	}
	if next.Status != "" {
		current.Status = next.Status
	}
	if next.Message != "" {
		current.Message = next.Message
	}
	return current
}

func failureObligationID(failure CriticalFailure, index int) string {
	if strings.TrimSpace(failure.ID) != "" {
		return failure.ID
	}
	return "failure:" + failure.Kind + ":" + strconv.Itoa(index+1)
}

func failureEventType(id string) string {
	switch {
	case strings.HasPrefix(id, "required:"):
		value := strings.TrimPrefix(id, "required:")
		if eventType, _, ok := strings.Cut(value, ":field:"); ok {
			return eventType
		}
		return value
	case strings.HasPrefix(id, "optional:"):
		return strings.TrimPrefix(id, "optional:")
	case strings.HasPrefix(id, "required_when:"):
		value := strings.TrimPrefix(id, "required_when:")
		if eventType, _, ok := strings.Cut(value, ":when:"); ok {
			return eventType
		}
	}
	return ""
}
