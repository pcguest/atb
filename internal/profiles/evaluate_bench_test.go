// SPDX-License-Identifier: MIT
package profiles

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/pcguest/atb/v2/internal/bundle"
)

func BenchmarkRequiredWhenCorrelation(b *testing.B) {
	for _, actions := range []int{16, 64, 256} {
		b.Run(fmt.Sprintf("actions=%d", actions), func(b *testing.B) {
			schema, records := requiredWhenCorrelationFixture(actions)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				result := Evaluate(schema, records)
				if !result.Pass {
					b.Fatalf("expected pass, got %+v", result.CriticalFailures)
				}
			}
		})
	}
}

// requiredWhenCorrelationFixture builds one execution and one matching earlier
// approval per distinct action_id. The bundle therefore holds 2*actions
// records, with a fixed per-action shape so sub-benchmarks differ only in the
// number of distinct correlation keys.
func requiredWhenCorrelationFixture(actions int) (ProfileSchema, []bundle.Record) {
	schema := ProfileSchema{
		ID:            "atb.profile.bench",
		Version:       1,
		WorkflowClass: "bench",
		Weights:       validWeights(),
		Optional: []EventRule{
			{
				Type:     "ai.human.approval",
				Severity: "critical",
				RequiredWhen: []requiredWhenRule{
					{WhenType: "ai.action.executed", Before: true, MatchField: "action_id"},
				},
			},
		},
	}
	base := time.Date(2026, 3, 27, 12, 0, 0, 0, time.UTC)
	records := make([]bundle.Record, 0, actions*2)
	for i := 0; i < actions; i++ {
		actionID := fmt.Sprintf("act-%04d", i)
		executedAt := base.Add(time.Duration(i) * time.Minute)
		records = append(records,
			recordWithTimestamp("ai.action.executed", map[string]any{
				"action_id":         actionID,
				"execution_outcome": "success",
			}, executedAt.Format(time.RFC3339)),
			recordWithTimestamp("ai.human.approval", map[string]any{
				"action_id":        actionID,
				"approval_outcome": "approved",
			}, executedAt.Add(-30*time.Second).Format(time.RFC3339)),
		)
	}
	return schema, records
}

func TestRequiredWhenCorrelationIndexEquivalence(t *testing.T) {
	schema := ProfileSchema{
		ID:            "atb.profile.test",
		Version:       1,
		WorkflowClass: "test",
		Weights:       validWeights(),
		Optional: []EventRule{
			{
				Type:     "ai.human.approval",
				Severity: "critical",
				RequiredWhen: []requiredWhenRule{
					{WhenType: "ai.action.executed", Before: true, MatchField: "action_id"},
				},
			},
		},
	}

	execution := func(actionID, timestamp string) bundle.Record {
		return recordWithTimestamp("ai.action.executed", map[string]any{
			"action_id":         actionID,
			"execution_outcome": "success",
		}, timestamp)
	}
	approval := func(actionID, timestamp string) bundle.Record {
		return recordWithTimestamp("ai.human.approval", map[string]any{
			"action_id":        actionID,
			"approval_outcome": "approved",
		}, timestamp)
	}

	cases := []struct {
		name    string
		records []bundle.Record
	}{
		{
			name: "reused_correlated_event",
			records: []bundle.Record{
				execution("act-1", "2026-03-27T12:03:00Z"),
				execution("act-1", "2026-03-27T12:04:00Z"),
				approval("act-1", "2026-03-27T12:02:30Z"),
			},
		},
		{
			name: "distinct approvals satisfy duplicate action ids",
			records: []bundle.Record{
				execution("act-1", "2026-03-27T12:03:00Z"),
				execution("act-1", "2026-03-27T12:04:00Z"),
				approval("act-1", "2026-03-27T12:02:30Z"),
				approval("act-1", "2026-03-27T12:03:30Z"),
			},
		},
		{
			name: "out-of-order executions match distinct earlier approvals",
			records: []bundle.Record{
				execution("act-1", "2026-03-27T12:20:00Z"),
				execution("act-1", "2026-03-27T12:05:00Z"),
				approval("act-1", "2026-03-27T12:00:00Z"),
				approval("act-1", "2026-03-27T12:10:00Z"),
			},
		},
		{
			name: "approval after execution is a temporal violation",
			records: []bundle.Record{
				execution("act-1", "2026-03-27T12:03:00Z"),
				approval("act-1", "2026-03-27T12:03:30Z"),
			},
		},
		{
			name: "interleaved keys select the first eligible target",
			records: []bundle.Record{
				execution("act-2", "2026-03-27T12:05:00Z"),
				execution("act-1", "2026-03-27T12:06:00Z"),
				approval("act-1", "2026-03-27T12:00:00Z"),
				approval("act-2", "2026-03-27T12:01:00Z"),
				approval("act-1", "2026-03-27T12:02:00Z"),
			},
		},
		{
			name: "missing correlated event for one key",
			records: []bundle.Record{
				execution("act-1", "2026-03-27T12:03:00Z"),
				execution("act-2", "2026-03-27T12:04:00Z"),
				approval("act-1", "2026-03-27T12:02:30Z"),
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			want := EvaluationResult{
				CriticalFailures:   []CriticalFailure{},
				RequiredWarnings:   []string{},
				InformationalNotes: []string{},
			}
			legacyEvaluateRequiredWhen(&want, schema, indexRecordsByType(tc.records))
			finaliseEvaluationResult(&want)

			got := Evaluate(schema, tc.records)
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("indexed result differs from legacy scan\n got: %+v\nwant: %+v", got, want)
			}
		})
	}
}

// legacyEvaluateRequiredWhen reproduces the pre-indexing scan so the test can
// assert the indexed implementation returns identical findings.
func legacyEvaluateRequiredWhen(result *EvaluationResult, schema ProfileSchema, recordsByType map[string][]bundle.Record) {
	rules := make([]EventRule, 0, len(schema.Required)+len(schema.Optional))
	rules = append(rules, schema.Required...)
	rules = append(rules, schema.Optional...)
	for _, rule := range rules {
		targetRecords := recordsByType[rule.Type]
		for _, cond := range rule.RequiredWhen {
			if !cond.Before {
				continue
			}
			conditionRecords := recordsByType[cond.WhenType]
			if len(conditionRecords) == 0 || len(targetRecords) == 0 {
				continue
			}
			orderedConditions := append([]bundle.Record(nil), conditionRecords...)
			sort.SliceStable(orderedConditions, func(i, j int) bool {
				iTime, _, _ := parseEventTimestamp(orderedConditions[i])
				jTime, _, _ := parseEventTimestamp(orderedConditions[j])
				return iTime.Before(jTime)
			})
			usedTargets := make(map[int]struct{})
			usedIdentities := make(map[string]struct{})
			for _, conditionRecord := range orderedConditions {
				evaluateRequiredWhenBeforeLegacy(result, rule.Type, targetRecords, cond.WhenType, conditionRecord, cond, usedTargets, usedIdentities)
			}
		}
	}
}

func evaluateRequiredWhenBeforeLegacy(
	result *EvaluationResult,
	targetType string,
	targetRecords []bundle.Record,
	conditionType string,
	conditionRecord bundle.Record,
	cond requiredWhenRule,
	usedTargets map[int]struct{},
	usedIdentities map[string]struct{},
) {
	matchField := strings.TrimSpace(cond.MatchField)
	key := fieldString(conditionRecord, matchField)
	if key == "" {
		result.CriticalFailures = append(result.CriticalFailures, CriticalFailure{
			ID:     requiredWhenCorrelationID(targetType, conditionType),
			Kind:   "missing_correlation_field",
			Detail: fmt.Sprintf("required_when: %s cannot be correlated to %s because %s is missing field %s", targetType, conditionType, conditionType, matchField),
		})
		return
	}

	correlated := make([]int, 0, len(targetRecords))
	for index, rec := range targetRecords {
		if fieldString(rec, matchField) == key {
			correlated = append(correlated, index)
		}
	}
	if len(correlated) == 0 {
		result.CriticalFailures = append(result.CriticalFailures, CriticalFailure{
			ID:     requiredWhenID(targetType, conditionType),
			Kind:   "missing_correlated_event",
			Detail: fmt.Sprintf("required_when: no %s with %s=%s for %s", targetType, matchField, key, conditionType),
		})
		return
	}

	conditionTime, conditionPresent, conditionErr := parseEventTimestamp(conditionRecord)
	if !conditionPresent || conditionErr != nil {
		reason := "missing"
		if conditionErr != nil {
			reason = "invalid"
		}
		result.CriticalFailures = append(result.CriticalFailures, CriticalFailure{
			ID:     requiredWhenID(targetType, conditionType),
			Kind:   "temporal_unknown",
			Detail: fmt.Sprintf("required_when: cannot establish %s before %s because %s timestamp is %s", targetType, conditionType, conditionType, reason),
		})
		return
	}

	anyValidTargetTS := false
	anyUnusedTarget := false
	anyUnusedValidTargetTS := false
	anyUnusedBefore := false
	chosen := -1
	for _, index := range correlated {
		identity := targetRecordIdentity(targetRecords[index])
		_, indexUsed := usedTargets[index]
		identityUsed := false
		if identity != "" {
			_, identityUsed = usedIdentities[identity]
		}
		used := indexUsed || identityUsed
		if !used {
			anyUnusedTarget = true
		}
		targetTime, present, err := parseEventTimestamp(targetRecords[index])
		if !present || err != nil {
			continue
		}
		anyValidTargetTS = true
		if used {
			continue
		}
		anyUnusedValidTargetTS = true
		if targetTime.Before(conditionTime) {
			anyUnusedBefore = true
			if chosen == -1 {
				chosen = index
			}
		}
	}

	if chosen != -1 {
		usedTargets[chosen] = struct{}{}
		if identity := targetRecordIdentity(targetRecords[chosen]); identity != "" {
			usedIdentities[identity] = struct{}{}
		}
		return
	}
	if !anyValidTargetTS {
		result.CriticalFailures = append(result.CriticalFailures, CriticalFailure{
			ID:     requiredWhenID(targetType, conditionType),
			Kind:   "temporal_unknown",
			Detail: fmt.Sprintf("required_when: cannot establish %s before %s because %s timestamps are missing or invalid", targetType, conditionType, targetType),
		})
		return
	}
	if anyUnusedTarget && !anyUnusedValidTargetTS {
		result.CriticalFailures = append(result.CriticalFailures, CriticalFailure{
			ID:     requiredWhenID(targetType, conditionType),
			Kind:   "temporal_unknown",
			Detail: fmt.Sprintf("required_when: cannot establish %s before %s because %s timestamps are missing or invalid", targetType, conditionType, targetType),
		})
		return
	}
	if anyUnusedValidTargetTS && !anyUnusedBefore {
		result.CriticalFailures = append(result.CriticalFailures, CriticalFailure{
			ID:     requiredWhenID(targetType, conditionType),
			Kind:   "temporal_violation",
			Detail: fmt.Sprintf("required_when: %s must occur before %s for %s=%s", targetType, conditionType, matchField, key),
		})
		return
	}
	result.CriticalFailures = append(result.CriticalFailures, CriticalFailure{
		ID:     requiredWhenID(targetType, conditionType),
		Kind:   "reused_correlated_event",
		Detail: fmt.Sprintf("required_when: %s for %s=%s has already been used for another %s", targetType, matchField, key, conditionType),
	})
}
