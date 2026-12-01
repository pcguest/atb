// SPDX-License-Identifier: MIT
package profiles

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/pcguest/atb/v2/internal/bundle"
)

type CriticalFailure struct {
	ID     string
	Kind   string
	Detail string
}

type EvaluationResult struct {
	Pass               bool
	CriticalFailures   []CriticalFailure
	RequiredWarnings   []string
	InformationalNotes []string
}

func Evaluate(schema ProfileSchema, records []bundle.Record) EvaluationResult {
	result := EvaluationResult{
		CriticalFailures:   []CriticalFailure{},
		RequiredWarnings:   []string{},
		InformationalNotes: []string{},
	}

	recordsByType := indexRecordsByType(records)

	for _, rule := range schema.Required {
		evaluateRequiredRule(&result, recordsByType[rule.Type], rule)
	}
	for _, rule := range schema.Optional {
		evaluateOptionalRule(&result, recordsByType[rule.Type], rule)
	}
	for _, rule := range schema.Relations {
		evaluateRelationRule(&result, recordsByType, rule)
	}
	evaluateRequiredWhenRules(&result, schema, recordsByType)

	result.InformationalNotes = append(result.InformationalNotes, schema.BlindSpots...)
	finaliseEvaluationResult(&result)
	return result
}

func evaluateRequiredRule(result *EvaluationResult, records []bundle.Record, rule EventRule) {
	if len(records) == 0 {
		appendRuleFinding(
			result,
			rule,
			requiredEventID(rule.Type),
			"missing_event",
			messageOrDefault(rule.Message, fmt.Sprintf("%s missing", rule.Type)),
		)
		return
	}
	if len(rule.Fields) == 0 {
		return
	}
	missing := missingFields(dataMap(records[0].Event.Data), rule.Fields)
	if len(missing) > 0 {
		appendRuleFinding(
			result,
			rule,
			requiredFieldID(rule.Type, missing[0]),
			"missing_field",
			messageOrDefault(rule.Message, fmt.Sprintf("%s missing required fields", rule.Type)),
		)
	}
}

func evaluateOptionalRule(result *EvaluationResult, records []bundle.Record, rule EventRule) {
	if len(records) == 0 {
		appendRuleFinding(
			result,
			rule,
			optionalEventID(rule.Type),
			"missing_event",
			messageOrDefault(rule.Message, fmt.Sprintf("%s missing", rule.Type)),
		)
		return
	}
	if len(rule.Fields) == 0 {
		return
	}
	missing := missingFields(dataMap(records[0].Event.Data), rule.Fields)
	if len(missing) > 0 {
		appendRuleFinding(
			result,
			rule,
			requiredFieldID(rule.Type, missing[0]),
			"missing_field",
			messageOrDefault(rule.Message, fmt.Sprintf("%s missing required fields", rule.Type)),
		)
	}
}

func appendRuleFinding(result *EvaluationResult, rule EventRule, id string, kind string, detail string) {
	if strings.EqualFold(rule.Severity, "warning") {
		result.RequiredWarnings = append(result.RequiredWarnings, detail)
		return
	}

	result.CriticalFailures = append(result.CriticalFailures, CriticalFailure{
		ID:     id,
		Kind:   kind,
		Detail: detail,
	})
}

func evaluateRelationRule(result *EvaluationResult, recordsByType map[string][]bundle.Record, rule RelationRule) {
	fromRecords := recordsByType[rule.From]
	toRecords := recordsByType[rule.To]
	if len(fromRecords) == 0 {
		return
	}
	if len(toRecords) == 0 {
		return
	}

	toByField := indexByField(toRecords, rule.Field)
	for _, fromRecord := range fromRecords {
		fieldValue := fieldString(fromRecord, rule.Field)
		linkedRecords := toByField[fieldValue]
		if fieldValue != "" && len(linkedRecords) > 0 && len(rule.Predicates) == 0 {
			continue
		}
		if fieldValue != "" && len(linkedRecords) > 0 {
			if failure, ok := relationPredicateFailure(rule, fromRecord, linkedRecords); ok {
				result.CriticalFailures = append(result.CriticalFailures, failure)
			}
			continue
		}
		result.CriticalFailures = append(result.CriticalFailures, CriticalFailure{
			ID:     relationID(rule),
			Kind:   "relation_violation",
			Detail: messageOrDefault(rule.Message, relationDefaultMessage(rule)),
		})
	}
}

func relationPredicateFailure(
	rule RelationRule,
	fromRecord bundle.Record,
	linkedRecords []bundle.Record,
) (CriticalFailure, bool) {
	var firstFailure CriticalFailure
	for _, toRecord := range linkedRecords {
		failure, ok := firstRelationPredicateFailure(rule, fromRecord, toRecord)
		if !ok {
			return CriticalFailure{}, false
		}
		if firstFailure == (CriticalFailure{}) {
			firstFailure = failure
		}
	}
	return firstFailure, firstFailure != (CriticalFailure{})
}

func firstRelationPredicateFailure(
	rule RelationRule,
	fromRecord bundle.Record,
	toRecord bundle.Record,
) (CriticalFailure, bool) {
	for _, predicate := range rule.Predicates {
		target := toRecord
		if predicate.Side == "from" {
			target = fromRecord
		}

		actual := fieldString(target, predicate.Field)
		expected := predicate.Equals
		if strings.EqualFold(actual, expected) {
			continue
		}

		return CriticalFailure{
			ID:     relationPredicateID(rule, predicate),
			Kind:   "relation_violation",
			Detail: relationPredicateMessage(rule, predicate, actual),
		}, true
	}
	return CriticalFailure{}, false
}

func evaluateRequiredWhenRules(
	result *EvaluationResult,
	schema ProfileSchema,
	recordsByType map[string][]bundle.Record,
) {
	allRules := make([]EventRule, 0, len(schema.Required)+len(schema.Optional))
	allRules = append(allRules, schema.Required...)
	allRules = append(allRules, schema.Optional...)

	for _, rule := range allRules {
		if len(rule.RequiredWhen) == 0 {
			continue
		}

		targetType := rule.Type
		targetRecords := recordsByType[targetType]
		var targetIndex *requiredWhenTargetIndex

		for _, cond := range rule.RequiredWhen {
			conditionType := cond.WhenType
			conditionRecords := recordsByType[conditionType]
			if len(conditionRecords) == 0 {
				continue
			}

			if len(targetRecords) == 0 {
				detail := cond.Message
				if strings.TrimSpace(detail) == "" {
					detail = fmt.Sprintf("required_when: %s required when %s present", targetType, conditionType)
				}
				result.CriticalFailures = append(result.CriticalFailures, CriticalFailure{
					ID:     requiredWhenID(targetType, conditionType),
					Kind:   "missing_event",
					Detail: detail,
				})
				continue
			}

			if cond.Before {
				if targetIndex == nil {
					targetIndex = newRequiredWhenTargetIndex(targetRecords)
				}
				orderedConditions := orderedConditionIndices(conditionRecords)
				usedTargets := make(map[int]struct{})
				usedIdentities := make(map[string]struct{})
				for _, conditionIndex := range orderedConditions {
					evaluateRequiredWhenBefore(result, targetType, targetIndex, conditionType, conditionRecords[conditionIndex], cond, usedTargets, usedIdentities)
				}
				continue
			}

			if !cond.AtOrAfter {
				continue
			}

			condTime, condPresent, condErr := parseEventTimestamp(conditionRecords[0])
			if !condPresent || condErr != nil {
				result.RequiredWarnings = append(result.RequiredWarnings, requiredWhenConditionTimestampWarning(targetType, conditionType, condPresent, condErr))
				continue
			}

			anyValidTargetTS := false
			anyAtOrAfter := false
			for _, rec := range targetRecords {
				ts, present, err := parseEventTimestamp(rec)
				if !present || err != nil {
					continue
				}
				anyValidTargetTS = true
				if !ts.Before(condTime) {
					anyAtOrAfter = true
					break
				}
			}

			if !anyValidTargetTS {
				result.RequiredWarnings = append(result.RequiredWarnings, requiredWhenTargetTimestampWarning(targetType, conditionType))
				continue
			}

			if !anyAtOrAfter {
				result.CriticalFailures = append(result.CriticalFailures, CriticalFailure{
					ID:     requiredWhenID(targetType, conditionType),
					Kind:   "temporal_violation",
					Detail: fmt.Sprintf("required_when: %s must occur at or after %s", targetType, conditionType),
				})
			}
		}
	}
}

// orderedConditionIndices returns the condition record indices ordered by
// parsed event timestamp, preserving the original order for equal timestamps.
// Timestamps are parsed once rather than inside the sort comparator.
func orderedConditionIndices(records []bundle.Record) []int {
	order := make([]int, len(records))
	times := make([]time.Time, len(records))
	for index, record := range records {
		order[index] = index
		times[index], _, _ = parseEventTimestamp(record)
	}
	sort.SliceStable(order, func(i, j int) bool {
		return times[order[i]].Before(times[order[j]])
	})
	return order
}

// requiredWhenTargetIndex caches the per-target-record data that
// required_when :before correlation needs: identity, parsed timestamp validity,
// and (lazily, per match field) correlation keys. It is built once per rule so
// condition records no longer rescan and reparse every target record.
type requiredWhenTargetIndex struct {
	records    []bundle.Record
	identities []string
	times      []time.Time
	valid      []bool
	byField    map[string]map[string][]int
}

func newRequiredWhenTargetIndex(records []bundle.Record) *requiredWhenTargetIndex {
	index := &requiredWhenTargetIndex{
		records:    records,
		identities: make([]string, len(records)),
		times:      make([]time.Time, len(records)),
		valid:      make([]bool, len(records)),
		byField:    make(map[string]map[string][]int),
	}
	for position, record := range records {
		index.identities[position] = targetRecordIdentity(record)
		parsed, present, err := parseEventTimestamp(record)
		index.times[position] = parsed
		index.valid[position] = present && err == nil
	}
	return index
}

// fieldIndex returns target record positions keyed by matchField, in ascending
// record order. Records with an empty correlation key can never match a
// condition record (whose key is non-empty when this is called), so they are
// omitted.
func (index *requiredWhenTargetIndex) fieldIndex(matchField string) map[string][]int {
	matchField = strings.TrimSpace(matchField)
	if byKey, ok := index.byField[matchField]; ok {
		return byKey
	}
	byKey := make(map[string][]int)
	for position, record := range index.records {
		key := fieldString(record, matchField)
		if key == "" {
			continue
		}
		byKey[key] = append(byKey[key], position)
	}
	index.byField[matchField] = byKey
	return byKey
}

func evaluateRequiredWhenBefore(
	result *EvaluationResult,
	targetType string,
	targets *requiredWhenTargetIndex,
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

	correlated := targets.fieldIndex(matchField)[key]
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
		identity := targets.identities[index]
		_, indexUsed := usedTargets[index]
		identityUsed := false
		if identity != "" {
			_, identityUsed = usedIdentities[identity]
		}
		used := indexUsed || identityUsed
		if !used {
			anyUnusedTarget = true
		}
		if !targets.valid[index] {
			continue
		}
		anyValidTargetTS = true
		if used {
			continue
		}
		anyUnusedValidTargetTS = true
		if targets.times[index].Before(conditionTime) {
			anyUnusedBefore = true
			if chosen == -1 {
				chosen = index
			}
		}
	}

	if chosen != -1 {
		usedTargets[chosen] = struct{}{}
		if identity := targets.identities[chosen]; identity != "" {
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

// targetRecordIdentity returns a deterministic identity for a target record so
// that byte-identical records cannot satisfy more than one condition record.
// Timestamp is included alongside the event type and Data because records that
// differ only in timestamp are distinct events. An empty identity means the
// record cannot be identified deterministically and is never treated as reused.
func targetRecordIdentity(record bundle.Record) string {
	encoded, err := json.Marshal(record.Event.Data)
	if err != nil {
		return ""
	}
	return record.Event.Type + "\x00" + record.Event.Timestamp + "\x00" + string(encoded)
}

func requiredWhenConditionTimestampWarning(targetType string, conditionType string, present bool, err error) string {
	switch {
	case err != nil:
		return fmt.Sprintf("required_when: unable to enforce ordering between %s and %s because %s timestamp is invalid", targetType, conditionType, conditionType)
	case !present:
		return fmt.Sprintf("required_when: unable to enforce ordering between %s and %s because %s timestamp is missing", targetType, conditionType, conditionType)
	default:
		return fmt.Sprintf("required_when: unable to enforce ordering between %s and %s because %s timestamp is unavailable", targetType, conditionType, conditionType)
	}
}

func requiredWhenTargetTimestampWarning(targetType string, conditionType string) string {
	return fmt.Sprintf("required_when: unable to enforce ordering between %s and %s because %s timestamps are missing or invalid", targetType, conditionType, targetType)
}

func messageOrDefault(message string, fallback string) string {
	if strings.TrimSpace(message) != "" {
		return message
	}
	return fallback
}

func relationDefaultMessage(rule RelationRule) string {
	if strings.TrimSpace(rule.Name) != "" {
		return rule.Name
	}
	return fmt.Sprintf("%s %s must match on %s", rule.From, rule.To, rule.Field)
}

func requiredEventID(eventType string) string {
	return "required:" + eventType
}

func optionalEventID(eventType string) string {
	return "optional:" + eventType
}

func requiredFieldID(eventType string, field string) string {
	return "required:" + eventType + ":field:" + field
}

func relationID(rule RelationRule) string {
	if name := strings.TrimSpace(rule.Name); name != "" {
		return "relation:" + name
	}
	return "relation:" + rule.From + ":" + rule.To + ":" + rule.Field
}

func relationPredicateID(rule RelationRule, predicate RelationPredicate) string {
	return relationID(rule) + ":predicate:" + predicate.Field + ":" + predicate.Equals
}

func relationPredicateMessage(rule RelationRule, predicate RelationPredicate, actual string) string {
	return fmt.Sprintf(
		"%s: predicate %s.%s got %q, want %q",
		relationDefaultMessage(rule),
		predicate.Side,
		predicate.Field,
		actual,
		predicate.Equals,
	)
}

func requiredWhenID(targetType string, conditionType string) string {
	return "required_when:" + targetType + ":when:" + conditionType
}

func requiredWhenCorrelationID(targetType string, conditionType string) string {
	return requiredWhenID(targetType, conditionType) + ":correlation"
}

func dataMap(data any) map[string]any {
	if data == nil {
		return nil
	}
	m, ok := data.(map[string]any)
	if !ok {
		return nil
	}
	return m
}

func missingFields(data map[string]any, fields []string) []string {
	missing := make([]string, 0, len(fields))
	for _, field := range fields {
		if !hasField(data, field) {
			missing = append(missing, field)
		}
	}
	return missing
}

func hasField(data map[string]any, key string) bool {
	if data == nil {
		return false
	}
	value, ok := data[key]
	if !ok {
		return false
	}
	if stringValue, ok := value.(string); ok {
		return stringValue != ""
	}
	return value != nil
}

func indexRecordsByType(records []bundle.Record) map[string][]bundle.Record {
	index := make(map[string][]bundle.Record, len(records))
	for _, record := range records {
		index[record.Event.Type] = append(index[record.Event.Type], record)
	}
	return index
}

func indexByField(records []bundle.Record, field string) map[string][]bundle.Record {
	index := make(map[string][]bundle.Record, len(records))
	for _, record := range records {
		value := fieldString(record, field)
		if value == "" {
			continue
		}
		index[value] = append(index[value], record)
	}
	return index
}

func fieldString(record bundle.Record, field string) string {
	data := dataMap(record.Event.Data)
	if data == nil {
		return ""
	}
	value, ok := data[field].(string)
	if !ok {
		return ""
	}
	return value
}

func parseEventTimestamp(record bundle.Record) (time.Time, bool, error) {
	raw := strings.TrimSpace(record.Event.Timestamp)
	if raw == "" {
		return time.Time{}, false, nil
	}
	parsed, err := time.Parse(time.RFC3339, raw)
	if err != nil {
		return time.Time{}, true, err
	}
	return parsed, true, nil
}

func finaliseEvaluationResult(result *EvaluationResult) {
	result.RequiredWarnings = appendUniqueStrings(nil, result.RequiredWarnings...)
	result.InformationalNotes = appendUniqueStrings(nil, result.InformationalNotes...)
	sort.Strings(result.RequiredWarnings)
	sort.Strings(result.InformationalNotes)
	sort.Slice(result.CriticalFailures, func(i, j int) bool {
		if result.CriticalFailures[i].Kind == result.CriticalFailures[j].Kind {
			return result.CriticalFailures[i].Detail < result.CriticalFailures[j].Detail
		}
		return result.CriticalFailures[i].Kind < result.CriticalFailures[j].Kind
	})
	result.Pass = len(result.CriticalFailures) == 0
}

func appendUniqueStrings(dst []string, values ...string) []string {
	seen := make(map[string]struct{}, len(dst)+len(values))
	for _, value := range dst {
		seen[value] = struct{}{}
	}
	for _, value := range values {
		if _, ok := seen[value]; ok {
			continue
		}
		seen[value] = struct{}{}
		dst = append(dst, value)
	}
	return dst
}
