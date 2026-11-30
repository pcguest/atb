// SPDX-License-Identifier: MIT
package verify

import "testing"

func TestReportVerdict(t *testing.T) {
	t.Parallel()

	t.Run("invalid chain", func(t *testing.T) {
		v := Report{
			Integrity: IntegrityResult{ChainValid: false},
			Profiles:  []ProfileResult{{Pass: true}},
		}.Verdict()
		if v.IntegrityValid {
			t.Fatal("IntegrityValid = true, want false")
		}
		if v.Passed {
			t.Fatal("invalid chain must not pass")
		}
	})

	t.Run("no profiles is not evaluated and not passed", func(t *testing.T) {
		v := Report{Integrity: IntegrityResult{ChainValid: true}}.Verdict()
		if v.Evaluated {
			t.Fatal("Evaluated = true, want false")
		}
		if v.Passed {
			t.Fatal("report with no profiles must not pass")
		}
	})

	t.Run("expected evidence mismatch", func(t *testing.T) {
		v := Report{
			Integrity:               IntegrityResult{ChainValid: true},
			Profiles:                []ProfileResult{{Pass: true}},
			ExpectedEvidenceFailure: "  expected head mismatch  ",
		}.Verdict()
		if v.ExpectedEvidenceMatched {
			t.Fatal("ExpectedEvidenceMatched = true, want false")
		}
		if v.ExpectedEvidenceFailure != "expected head mismatch" {
			t.Fatalf("ExpectedEvidenceFailure = %q, want trimmed value", v.ExpectedEvidenceFailure)
		}
		if v.Passed {
			t.Fatal("expected-evidence mismatch must not pass")
		}
	})

	t.Run("anchor required but unverified", func(t *testing.T) {
		v := Report{
			Integrity: IntegrityResult{ChainValid: true},
			Profiles:  []ProfileResult{{Pass: true}},
			Anchoring: AnchoringResult{AnchorRequired: true, Status: "failed"},
		}.Verdict()
		if !v.AnchorRequired {
			t.Fatal("AnchorRequired = false, want true")
		}
		if v.AnchorPass {
			t.Fatal("AnchorPass = true, want false")
		}
		if v.Passed {
			t.Fatal("required unverified anchor must not pass")
		}
	})
}
