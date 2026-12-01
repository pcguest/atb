// SPDX-License-Identifier: MIT
package apiv1

import (
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"sort"
	"strings"

	"github.com/pcguest/atb/v2/internal/capabilities"
	"github.com/pcguest/atb/v2/internal/contextlineage"
	"github.com/pcguest/atb/v2/internal/event"
	"github.com/pcguest/atb/v2/internal/incident"
	"github.com/pcguest/atb/v2/internal/sessionindex"
	atbauth "github.com/pcguest/atb/v2/pkg/auth"
)

var trustLimitations = []string{
	"ATB does not prove complete capture.",
	"ATB does not prove pre-capture truthfulness.",
	"ATB does not prove model correctness.",
	"ATB does not prove real-world identity solely from caller data.",
	"ATB does not prove universal absence.",
	"ATB does not certify legal or regulatory compliance.",
	"ATB does not prove external immutable custody without external custody evidence.",
}

func (s *APIServer) handleInvestigationOverview(w http.ResponseWriter, r *http.Request) {
	if !s.allowInvestigationRead(w, r, false) {
		return
	}
	integrityValid := s.verifyErr == nil
	var findings []incident.Finding
	if integrityValid {
		var ok bool
		findings, ok = s.investigationFindings(w, r)
		if !ok {
			return
		}
	}
	critical := 0
	for _, finding := range findings {
		if finding.Severity == "critical" {
			critical++
		}
	}
	status := "FAILED"
	summary := "The presented bundle failed integrity verification. Coverage does not repair invalid integrity."
	if integrityValid {
		status = "VERIFIED"
		summary = investigationSummary(findings, s.profileReport)
	}
	writeJSON(w, http.StatusOK, InvestigationOverviewResponse{
		BundlePath:       s.bundlePath,
		HeadHash:         headHash(s),
		EventCount:       recordCount(s),
		IntegrityValid:   integrityValid,
		IntegrityStatus:  status,
		Profile:          cloneProfileSummary(s.profileReport, integrityValid),
		FindingCount:     len(findings),
		CriticalFindings: critical,
		CustodyState:     custodyState(s),
		Summary:          summary,
	})
}

func (s *APIServer) handleInvestigationFindings(w http.ResponseWriter, r *http.Request) {
	if !s.allowInvestigationRead(w, r, true) {
		return
	}
	findings, ok := s.investigationFindings(w, r)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, InvestigationFindingsResponse{
		Findings:            findings,
		AcquisitionFindings: acquisitionFindings(s),
	})
}

// acquisitionDTO exposes bounded acquisition provenance for one record.
func acquisitionDTO(acq *event.AcquisitionInfo) *AcquisitionDTO {
	if acq == nil {
		return nil
	}
	dto := &AcquisitionDTO{
		Mode:               acq.Mode,
		SourceSystem:       acq.SourceSystem,
		SourceRecordID:     acq.SourceRecordID,
		SourceTimestamp:    acq.SourceTimestamp,
		AcquiredAt:         acq.AcquiredAt,
		Adapter:            acq.Adapter,
		AdapterVersion:     acq.AdapterVersion,
		SourceDigest:       acq.SourceDigest,
		RawSourceAvailable: false, // ATB records the digest, not the raw source representation.
	}
	if acq.Checkpoint != nil {
		dto.CheckpointPosition = acq.Checkpoint.Position
		dto.CheckpointStatus = "recorded"
	} else {
		dto.CheckpointStatus = "absent"
	}
	return dto
}

// acquisitionFindings surfaces persisted acquisition-continuity findings as
// bounded observations. They are not incident actions and do not imply tampering.
func acquisitionFindings(s *APIServer) []AcquisitionFindingDTO {
	if s.b == nil {
		return nil
	}
	out := []AcquisitionFindingDTO{}
	for _, record := range s.b.Records {
		if record.Event.Type != event.TypeAcquisitionFinding {
			continue
		}
		data, _ := record.Event.Data.(map[string]any)
		str := func(key string) string {
			v, _ := data[key].(string)
			return v
		}
		flag := str("finding_type")
		if flag == "" {
			flag = "source_record_changed"
		}
		sourceSystem := str("source_system")
		sourceRecordID := str("source_record_id")
		out = append(out, AcquisitionFindingDTO{
			Flag:               flag,
			Severity:           "high",
			Title:              "Source record representation changed",
			Detail:             fmt.Sprintf("Source record %s:%s was previously acquired with a different representation digest.", sourceSystem, sourceRecordID),
			SourceSystem:       sourceSystem,
			SourceRecordID:     sourceRecordID,
			PreviousDigest:     str("previous_digest"),
			CurrentDigest:      str("current_digest"),
			PreviousAcquiredAt: str("previous_acquired_at"),
			CurrentAcquiredAt:  str("current_acquired_at"),
			Adapter:            str("adapter"),
			AdapterVersion:     str("adapter_version"),
			EventSeq:           record.Event.Sequence,
			Boundedness:        "bounded",
			WhatCanConclude:    "The source representation for this record differs between two acquisitions of the same source identity.",
			WhatCannotConclude: "ATB does not establish why the representation changed, who changed it, or that the change was malicious.",
		})
	}
	return out
}

func (s *APIServer) investigationFindings(w http.ResponseWriter, r *http.Request) ([]incident.Finding, bool) {
	sessions, err := s.sessionsForRequest(r)
	if err != nil {
		writeSessionIndexError(w, err)
		return nil, false
	}
	loadedPath, err := filepath.Abs(s.bundlePath)
	if err != nil {
		writeSessionIndexError(w, err)
		return nil, false
	}
	scoped := make([]sessionindex.SessionEntry, 0, len(sessions))
	for _, session := range sessions {
		path, err := filepath.Abs(session.BundlePath)
		if err == nil && path == loadedPath {
			scoped = append(scoped, session)
		}
	}
	return incident.BuildBundleFindings(s.b, s.bundlePath, scoped), true
}

func (s *APIServer) handleInvestigationTimeline(w http.ResponseWriter, r *http.Request) {
	if !s.allowInvestigationRead(w, r, true) {
		return
	}
	events := make([]TimelineEventDTO, 0, len(s.b.Records))
	for _, record := range s.b.Records {
		events = append(events, TimelineEventDTO{
			Sequence:   record.Event.Sequence,
			Type:       record.Event.Type,
			Label:      humanEventLabel(record.Event.Type),
			Timestamp:  record.Event.Timestamp,
			Hash:       record.Hash,
			Family:     eventFamily(record.Event.Type),
			CausalEdge: false,
		})
	}
	writeJSON(w, http.StatusOK, InvestigationTimelineResponse{Events: events})
}

func (s *APIServer) handleInvestigationContext(w http.ResponseWriter, r *http.Request) {
	if !s.allowInvestigationRead(w, r, true) {
		return
	}
	writeJSON(w, http.StatusOK, InvestigationContextResponse{
		Lineage:      contextlineage.Build(s.b.Records),
		Capabilities: capabilities.Derive(s.b.Records),
	})
}

func (s *APIServer) handleInvestigationRelationships(w http.ResponseWriter, r *http.Request) {
	if !s.allowInvestigationRead(w, r, true) {
		return
	}
	writeJSON(w, http.StatusOK, InvestigationRelationshipsResponse{
		Relationships: supportedRelationships(s),
	})
}

func (s *APIServer) handleInvestigationTrust(w http.ResponseWriter, r *http.Request) {
	if !s.allowInvestigationRead(w, r, false) {
		return
	}
	integrityValid := s.verifyErr == nil
	proofStatement := "ATB proves the integrity and order of records presented in a bundle."
	if !integrityValid {
		proofStatement = "ATB cannot establish the integrity or order of records in the presented bundle because verification failed."
	}
	anchorStatus, anchorPresent := anchorSummary(s)
	allSignaturesValid, latestSignatureValid, signaturesTotal, signaturesValid := signatureAggregate(s)
	response := InvestigationTrustResponse{
		ProofStatement:       proofStatement,
		IntegrityValid:       integrityValid,
		Canonicalisation:     "rfc8785",
		SignatureStatus:      signatureStatus(s),
		SignaturesTotal:      signaturesTotal,
		SignaturesValid:      signaturesValid,
		AllSignaturesValid:   allSignaturesValid,
		LatestSignatureValid: latestSignatureValid,
		AnchorStatus:         anchorStatus,
		AnchorPresent:        anchorPresent,
		CustodyState:         custodyState(s),
		Limitations:          append([]string{}, trustLimitations...),
	}
	if s.profileReport != nil {
		response.ProfileID = s.profileReport.ProfileID
		response.ProfilePass = s.profileReport.Pass
		response.AssuranceValid = s.profileReport.AssuranceValid
		response.AnchorStatus = anchorStatus
		response.AnchorPresent = anchorPresent
		if response.IntegrityValid && s.profileReport.IntegrityValid {
			response.CoverageScore = s.profileReport.CoverageScore
			response.CoverageGrade = s.profileReport.CoverageGrade
			response.AssessmentCoverage = s.profileReport.AssessmentCoverage
		}
	}
	if response.IntegrityValid && s.b != nil {
		for _, record := range s.b.Records {
			if record.Event.Type == event.TypeCorroborationExternal {
				response.ExternalCorroboration = true
			}
			if record.Event.Acquisition != nil {
				response.AcquisitionRecords++
			}
			if record.Event.Type == event.TypeAcquisitionFinding {
				response.SourceChangeFindings++
			}
		}
	}
	if response.AcquisitionRecords > 0 {
		response.AcquisitionNote = "Some records were acquired retrospectively and carry source provenance. Acquisition mode and source digests describe how evidence was obtained; they do not establish truth, and a checkpoint is operational state, not evidence truth."
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *APIServer) handleInvestigationReport(w http.ResponseWriter, r *http.Request) {
	if !s.allowInvestigationRead(w, r, true) {
		return
	}
	sessionID := strings.TrimSpace(r.URL.Query().Get("session_id"))
	if sessionID == "" {
		writeJSON(w, http.StatusBadRequest, APIError{Error: "session_id is required"})
		return
	}
	format := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("format")))
	if format == "" {
		format = "markdown"
	}
	if format != "markdown" && format != "json" {
		writeJSON(w, http.StatusBadRequest, APIError{Error: "format must be markdown or json"})
		return
	}
	report, err := incident.Build(r.Context(), s.bundlePath, sessionID)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, APIError{Error: "incident report could not be built"})
		return
	}
	if !report.IntegrityValid {
		writeJSON(w, http.StatusForbidden, APIError{Error: "incident evidence failed integrity verification"})
		return
	}
	if !report.Found {
		writeJSON(w, http.StatusNotFound, APIError{Error: "session not found in captured evidence"})
		return
	}
	if format == "json" {
		payload, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, APIError{Error: "incident report could not be rendered"})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", `attachment; filename="atb-incident-report.json"`)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
		return
	}
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="atb-incident-report.md"`)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	// #nosec G705 -- Markdown is structurally escaped at its bundle-derived
	// field boundaries and this endpoint forces it to download as an attachment.
	_, _ = w.Write([]byte(report.Markdown()))
}

func (s *APIServer) allowInvestigationRead(w http.ResponseWriter, r *http.Request, requireIntegrity bool) bool {
	if r.Method != http.MethodGet {
		writeJSON(w, http.StatusMethodNotAllowed, APIError{Error: "method not allowed"})
		return false
	}
	if !s.requireRole(w, r, atbauth.RoleViewer) {
		return false
	}
	if requireIntegrity && !s.requireVerified(w) {
		return false
	}
	return true
}

func investigationSummary(findings []incident.Finding, profile *ProfileReportSummary) string {
	if len(findings) > 0 {
		return fmt.Sprintf("The captured evidence contains %d investigation finding(s). Open Findings for their bounded basis.", len(findings))
	}
	if profile != nil && !profile.Pass {
		return "The applicable profile has unsatisfied critical evidence obligations."
	}
	return "No investigation findings were identified in the captured evidence."
}

func supportedRelationships(s *APIServer) []RelationshipDTO {
	if s.b == nil {
		return []RelationshipDTO{}
	}
	keys := []string{"action_id", "request_id", "approval_id", "policy_id", "retrieval_id", "invocation_id"}
	lastByBinding := map[string]int{}
	relationships := []RelationshipDTO{}
	for _, record := range s.b.Records {
		data, _ := record.Event.Data.(map[string]any)
		for _, key := range keys {
			value, _ := data[key].(string)
			value = strings.TrimSpace(value)
			if value == "" {
				continue
			}
			binding := key + "\x00" + value
			if previous, exists := lastByBinding[binding]; exists {
				relationships = append(relationships, RelationshipDTO{
					ID:             fmt.Sprintf("%s:%d:%d", key, previous, record.Event.Sequence),
					SourceSequence: previous,
					TargetSequence: record.Event.Sequence,
					Kind:           key,
					EvidenceValue:  value,
					Strength:       "semantic",
				})
			}
			lastByBinding[binding] = record.Event.Sequence
		}
		if record.Event.TraceID != "" {
			binding := "trace_id\x00" + record.Event.TraceID
			if previous, exists := lastByBinding[binding]; exists {
				relationships = append(relationships, RelationshipDTO{
					ID:             fmt.Sprintf("trace_id:%d:%d", previous, record.Event.Sequence),
					SourceSequence: previous,
					TargetSequence: record.Event.Sequence,
					Kind:           "trace_context",
					EvidenceValue:  record.Event.TraceID,
					Strength:       "semantic",
				})
			}
			lastByBinding[binding] = record.Event.Sequence
		}
	}
	sort.SliceStable(relationships, func(i, j int) bool {
		return relationships[i].ID < relationships[j].ID
	})
	return relationships
}

func humanEventLabel(eventType string) string {
	labels := map[string]string{
		event.TypeAIRequestReceived:   "Request received",
		event.TypeAIRetrievalExecuted: "Context retrieved",
		event.TypeRAGRetrieval:        "PageIndex context retrieved",
		event.TypeAIContextUnit:       "Context unit recorded",
		event.TypeAIContextOperation:  "Context transformed or assembled",
		event.TypeMcpOperation:        "MCP operation recorded",
		event.TypeAIModelInvoked:      "Model invoked",
		event.TypeAIModelOutput:       "Model output recorded",
		event.TypeAIPolicyDecision:    "Policy decision recorded",
		event.TypeAIHumanApproval:     "Human approval recorded",
		event.TypeAIActionExecuted:    "Action executed",
		event.TypeAIResponseSent:      "Response sent",
		event.TypeAcquisitionFinding:  "Source record changed",
	}
	if label := labels[eventType]; label != "" {
		return label
	}
	return strings.ReplaceAll(eventType, ".", " ")
}

// eventFamily is a display overlay only. Dual wire families stay distinct types.
func eventFamily(eventType string) string {
	switch {
	case strings.HasPrefix(eventType, "ai.llm"), strings.HasPrefix(eventType, "atb.llm"), strings.HasPrefix(eventType, "ai.model"):
		return "llm"
	case strings.HasPrefix(eventType, "ai.tool"), eventType == event.TypeToolCall:
		return "tool"
	case strings.HasPrefix(eventType, "ai.chain"):
		return "chain"
	case strings.HasPrefix(eventType, "ai.policy"):
		return "policy"
	case strings.HasPrefix(eventType, "ai.action"), strings.HasPrefix(eventType, "atb.mcp"):
		return "action"
	case strings.HasPrefix(eventType, "ai.human"), strings.HasPrefix(eventType, "atb.human"):
		return "human"
	case strings.HasPrefix(eventType, "ai.job"):
		return "job"
	case strings.HasPrefix(eventType, "atb.corroboration"):
		return "corroboration"
	case strings.HasPrefix(eventType, "atb.acquisition"):
		return "acquisition"
	case strings.HasPrefix(eventType, "ai.export"), strings.HasPrefix(eventType, "data.export"), strings.HasPrefix(eventType, "atb.data.export"):
		return "export"
	case strings.HasPrefix(eventType, "data.retention"):
		return "retention"
	case strings.Contains(eventType, "context"), strings.Contains(eventType, "retrieval"), strings.Contains(eventType, "rag_"):
		return "context"
	default:
		return "other"
	}
}

func recordCount(s *APIServer) int {
	if s.b == nil {
		return 0
	}
	return len(s.b.Records)
}

// headHash returns the stable evidential identity of the presented bundle (the
// record hash of the last loaded record). It is identity, not integrity: it is
// reported even when verification failed so the presented object is named.
func headHash(s *APIServer) string {
	if s.b == nil || len(s.b.Records) == 0 {
		return ""
	}
	return s.b.Records[len(s.b.Records)-1].Hash
}

func anchorSummary(s *APIServer) (string, bool) {
	if s.profileReport != nil {
		return s.profileReport.AnchorStatus, s.profileReport.AnchorPresent
	}
	if s.b != nil {
		for _, record := range s.b.Records {
			if record.Event.Type == event.TypeBundleAnchor {
				return "not_evaluated", true
			}
		}
	}
	return "absent", false
}

func signatureStatus(s *APIServer) string {
	allValid, latestValid, _, _ := signatureAggregate(s)
	if s.verifierReport == nil || len(s.verifierReport.Signatures) == 0 {
		return "absent"
	}
	switch {
	case allValid:
		return "verified"
	case latestValid:
		return "partial"
	default:
		return "failed"
	}
}

func signatureAggregate(s *APIServer) (allValid bool, latestValid bool, total int, valid int) {
	if s.verifierReport == nil || len(s.verifierReport.Signatures) == 0 {
		return false, false, 0, 0
	}
	total = len(s.verifierReport.Signatures)
	allValid = true
	for _, signature := range s.verifierReport.Signatures {
		if signature.Valid {
			valid++
			continue
		}
		allValid = false
	}
	latestValid = s.verifierReport.Signatures[total-1].Valid
	return allValid, latestValid, total, valid
}

func custodyState(_ *APIServer) string {
	return "Local only"
}

func cloneProfileSummary(profile *ProfileReportSummary, integrityValid bool) *ProfileReportSummary {
	if profile == nil {
		return nil
	}
	copy := *profile
	if !integrityValid || !copy.IntegrityValid {
		copy.CoverageScore = 0
		copy.CoverageGrade = ""
		copy.AssessmentCoverage = 0
		copy.DimensionAssessments = nil
	}
	return &copy
}
