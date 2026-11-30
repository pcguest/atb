// SPDX-License-Identifier: MIT
package verify

import "strings"

// SignatureFailure describes one recorded signature that failed to
// authenticate the prefix it signed.
type SignatureFailure struct {
	Sequence int    `json:"sequence"`
	Backend  string `json:"backend,omitempty"`
	KeyID    string `json:"key_id,omitempty"`
	PubKey   string `json:"pubkey,omitempty"`
	Detail   string `json:"detail"`
}

// Verdict is the single authoritative decision for one verification.
// The stable verify.report.v1 projection, diagnostic JSON, terminal text,
// CLI exit code and custody ingest must all derive from this value.
type Verdict struct {
	Passed                  bool
	Evaluated               bool
	IntegrityValid          bool
	SignaturesValid         bool
	SignatureFailures       []SignatureFailure
	ProfilePass             bool
	AnchorRequired          bool
	AnchorPass              bool
	ExpectedEvidenceMatched bool
	ExpectedEvidenceFailure string
	SnapshotChecked         bool
	SnapshotFailures        []SnapshotFailure
	SnapshotPass            bool
}

// Verdict derives the authoritative decision for the report.
func (r Report) Verdict() Verdict {
	v := Verdict{
		IntegrityValid:  r.Integrity.ChainValid,
		SignaturesValid: true,
		Evaluated:       len(r.Profiles) > 0,
		AnchorRequired:  r.Anchoring.AnchorRequired,
		SnapshotChecked: r.SnapshotChecked,
		SnapshotPass:    !r.SnapshotChecked || len(r.SnapshotFailures) == 0,
	}
	v.SnapshotFailures = append([]SnapshotFailure(nil), r.SnapshotFailures...)

	for _, sig := range r.Signatures {
		if sig.Valid {
			continue
		}
		v.SignaturesValid = false
		detail := strings.TrimSpace(sig.Error)
		if detail == "" {
			detail = "signature did not verify"
		}
		v.SignatureFailures = append(v.SignatureFailures, SignatureFailure{
			Sequence: sig.Sequence,
			Backend:  sig.Backend,
			KeyID:    sig.KeyID,
			PubKey:   sig.PubKey,
			Detail:   detail,
		})
	}

	// BundleSignature is the latest signature record. It is already counted
	// above when that record appears in Signatures; only add a failure for it
	// when the per-signature evidence did not represent the same record.
	bundleSignatureRepresented := len(r.Signatures) > 0 && !r.Signatures[len(r.Signatures)-1].Valid
	if r.BundleSignature != nil && !r.BundleSignature.Verified && !bundleSignatureRepresented {
		v.SignaturesValid = false
		detail := strings.TrimSpace(r.BundleSignature.Error)
		if detail == "" {
			detail = "bundle signature did not verify"
		}
		v.SignatureFailures = append(v.SignatureFailures, SignatureFailure{Detail: detail})
	}

	if v.Evaluated {
		v.ProfilePass = r.Profiles[0].Pass
	}
	v.AnchorPass = r.Anchoring.TSAVerified || r.Anchoring.Status == string(anchorStatusVerified)
	v.ExpectedEvidenceFailure = strings.TrimSpace(r.ExpectedEvidenceFailure)
	v.ExpectedEvidenceMatched = v.ExpectedEvidenceFailure == ""

	v.Passed = v.IntegrityValid &&
		v.SignaturesValid &&
		v.ProfilePass &&
		v.ExpectedEvidenceMatched &&
		v.SnapshotPass &&
		(!v.AnchorRequired || v.AnchorPass)

	return v
}

// ApplyVerdict folds verdict-critical drivers into r.ResidualRisk once. It
// never lowers an existing risk level and is idempotent for repeated calls.
func ApplyVerdict(r *Report) {
	if r == nil {
		return
	}
	applyVerdictRisk(r, r.Verdict())
}

func applyVerdictRisk(r *Report, v Verdict) {
	if r == nil {
		return
	}
	if !v.SignaturesValid {
		r.ResidualRisk.Level = "Critical"
		r.ResidualRisk.Drivers = appendUniqueStrings(r.ResidualRisk.Drivers, "signature_failure")
	}
	if !v.ExpectedEvidenceMatched {
		r.ResidualRisk.Level = "Critical"
		r.ResidualRisk.Drivers = appendUniqueStrings(r.ResidualRisk.Drivers, "expected_evidence_mismatch")
	}
	if !v.SnapshotPass {
		r.ResidualRisk.Level = "Critical"
		r.ResidualRisk.Drivers = appendUniqueStrings(r.ResidualRisk.Drivers, "snapshot_mismatch")
	}
}
