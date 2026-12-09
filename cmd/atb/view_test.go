// SPDX-License-Identifier: MIT
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/pcguest/atb/v2/internal/bundle"
	"github.com/pcguest/atb/v2/internal/locator"
	verifypkg "github.com/pcguest/atb/v2/internal/verify"
)

const (
	testViewSessionHeader = "X-ATB-Session-Token"
	testViewSessionToken  = "test-session-token"
)

func TestParseViewArgs(t *testing.T) {
	tests := []struct {
		name    string
		args    []string
		wantErr bool
		want    viewConfig
	}{
		{
			name: "default config",
			args: nil,
			want: viewConfig{Host: defaultViewHost, Port: 8080},
		},
		{
			name: "focus locator",
			args: []string{"--bundle=run.atb", "--focus", "atb://evidence/1/" + strings.Repeat("a", 64) + "?seq=1"},
			want: viewConfig{
				BundlePath:   "run.atb",
				Host:         defaultViewHost,
				Port:         8080,
				FocusLocator: "atb://evidence/1/" + strings.Repeat("a", 64) + "?seq=1",
			},
		},
		{
			name:    "invalid focus locator",
			args:    []string{"--focus", "not-a-locator"},
			wantErr: true,
		},
		{
			name:    "empty focus value",
			args:    []string{"--focus", ""},
			wantErr: true,
		},
		{
			name:    "empty focus equals form",
			args:    []string{"--focus="},
			wantErr: true,
		},
		{
			name: "path and port",
			args: []string{"trace.atb", "--port", "9090"},
			want: viewConfig{BundlePath: "trace.atb", Host: defaultViewHost, Port: 9090, PortSet: true},
		},
		{
			name: "bundle flag and no-open",
			args: []string{"--bundle", "run.atb/bundle.atb", "--no-open", "--log-reveals"},
			want: viewConfig{
				BundlePath: "run.atb/bundle.atb",
				Host:       defaultViewHost,
				Port:       8080,
				NoOpen:     true,
				LogReveals: true,
			},
		},
		{
			name: "print session url",
			args: []string{"--print-session-url"},
			want: viewConfig{
				Host:            defaultViewHost,
				Port:            8080,
				PrintSessionURL: true,
			},
		},
		{
			name: "IPv6 loopback host override",
			args: []string{"--host", "::1"},
			want: viewConfig{
				Host: "::1",
				Port: 8080,
			},
		},
		{
			name: "port first",
			args: []string{"--port=7070", "run.atb"},
			want: viewConfig{BundlePath: "run.atb", Host: defaultViewHost, Port: 7070, PortSet: true},
		},
		{
			name: "all equals options",
			args: []string{
				"--host=localhost",
				"--port=6060",
				"--bundle=bundle.atb",
				"--profile=atb.profile.rag_answer",
				"--session-token=token",
				"--oidc-issuer=https://issuer.example",
				"--oidc-audience=atb-viewer",
				"--no-open",
				"--log-reveals",
			},
			want: viewConfig{
				BundlePath:   "bundle.atb",
				Host:         "localhost",
				Port:         6060,
				PortSet:      true,
				NoOpen:       true,
				LogReveals:   true,
				ProfilePath:  "atb.profile.rag_answer",
				SessionToken: "token",
				OIDCIssuer:   "https://issuer.example",
				OIDCAudience: "atb-viewer",
			},
		},
		{
			name:    "invalid port",
			args:    []string{"--port", "abc"},
			wantErr: true,
		},
		{name: "help", args: []string{"--help"}, wantErr: true},
		{name: "missing host", args: []string{"--host"}, wantErr: true},
		{name: "empty host", args: []string{"--host="}, wantErr: true},
		{name: "unspecified IPv4 host", args: []string{"--host=0.0.0.0"}, wantErr: true},
		{name: "unspecified IPv6 host", args: []string{"--host=::"}, wantErr: true},
		{name: "non-loopback IPv4 host", args: []string{"--host=192.0.2.1"}, wantErr: true},
		{name: "non-loopback hostname", args: []string{"--host=viewer.example"}, wantErr: true},
		{name: "missing port", args: []string{"--port"}, wantErr: true},
		{name: "port too low", args: []string{"--port=0"}, wantErr: true},
		{name: "port too high", args: []string{"--port=65536"}, wantErr: true},
		{name: "missing bundle", args: []string{"--bundle"}, wantErr: true},
		{name: "duplicate bundle flags", args: []string{"--bundle=one", "--bundle=two"}, wantErr: true},
		{name: "duplicate positional bundle", args: []string{"one", "two"}, wantErr: true},
		{name: "missing profile", args: []string{"--profile"}, wantErr: true},
		{name: "missing token", args: []string{"--session-token"}, wantErr: true},
		{name: "missing sessions", args: []string{"--sessions"}, wantErr: true},
		{name: "empty sessions", args: []string{"--sessions="}, wantErr: true},
		{name: "invalid sessions glob", args: []string{"--sessions=["}, wantErr: true},
		{name: "missing OIDC issuer", args: []string{"--oidc-issuer"}, wantErr: true},
		{name: "missing OIDC audience", args: []string{"--oidc-audience"}, wantErr: true},
		{name: "OIDC issuer without audience", args: []string{"--oidc-issuer=https://issuer.example"}, wantErr: true},
		{name: "OIDC audience without issuer", args: []string{"--oidc-audience=atb-viewer"}, wantErr: true},
		{
			// The removed --ui-experimental flag must now be rejected as unknown.
			name:    "unknown flag rejected",
			args:    []string{"--ui-experimental"},
			wantErr: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseViewArgs(tc.args)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error")
				}
				return
			}
			if err != nil {
				t.Fatalf("parseViewArgs returned error: %v", err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("unexpected config: got %+v want %+v", got, tc.want)
			}
		})
	}
}

func TestResolveBundlePathContracts(t *testing.T) {
	if got, err := resolveBundlePath(""); err != nil || got != bundle.DefaultPath() {
		t.Fatalf("empty path = %q, %v", got, err)
	}

	dir := t.TempDir()
	if got, err := resolveBundlePath(dir); err != nil || got != filepath.Join(dir, bundle.BundleFile) {
		t.Fatalf("directory path = %q, %v", got, err)
	}
	file := filepath.Join(dir, "custom.atb")
	if err := os.WriteFile(file, []byte("bundle"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := resolveBundlePath(file); err != nil || got != file {
		t.Fatalf("file path = %q, %v", got, err)
	}
	missing := filepath.Join(dir, "missing.atb")
	if got, err := resolveBundlePath(missing); err != nil || got != missing {
		t.Fatalf("missing file path = %q, %v", got, err)
	}
	missingDir := filepath.Join(dir, "missing") + string(os.PathSeparator)
	if got, err := resolveBundlePath(missingDir); err != nil || got != filepath.Join(missingDir, bundle.BundleFile) {
		t.Fatalf("missing directory path = %q, %v", got, err)
	}
}

func TestInstallFallbackHandler(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	newInstallFallbackHandler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if got := rec.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Fatalf("content type = %q", got)
	}
	if !strings.Contains(rec.Body.String(), "go build -o atb") {
		t.Fatalf("fallback body = %q", rec.Body.String())
	}
}

func TestStartupProfileSummaryMapsVerificationReport(t *testing.T) {
	report := verifypkg.Report{
		Integrity: verifypkg.IntegrityResult{ChainValid: true},
		Anchoring: verifypkg.AnchoringResult{Status: "verified", AnchorPresent: true},
		CAS: &verifypkg.CASResult{
			Overall:            0.88,
			Grade:              "High",
			CorroborationBonus: 0.05,
			EffectiveScore:     0.93,
			SubScores:          map[string]float64{"EC": 0.9},
			CoverageScore:      0.76,
			CoverageGrade:      "Moderate coverage",
			AssessmentCoverage: 1,
			IntegrityValid:     true,
			AssuranceValid:     true,
		},
		Profiles: []verifypkg.ProfileResult{{
			ProfileID:        "atb.profile.policy_decision",
			Version:          1,
			Pass:             false,
			RequiredWarnings: []string{"anchor recommended"},
			CriticalFailures: []verifypkg.CriticalFailure{{
				Kind: "missing_event", Detail: "policy decision missing",
			}},
		}},
		Exclusions:   []string{"network side effects"},
		ResidualRisk: verifypkg.ResidualRisk{Level: "High"},
		ProvabilityGaps: []verifypkg.ProvabilityGap{{
			Gap: "event_coverage", Layer: "L2", Mitigation: "emit events", ClosedWhen: "profile passes",
		}},
	}
	summary := startupProfileSummary(report)
	if summary.ProfileID != "atb.profile.policy_decision" || summary.Pass {
		t.Fatalf("profile summary = %+v", summary)
	}
	if summary.CASGrade != "High" || summary.EffectiveScore != 0.93 || summary.AnchorStatus != "verified" || !summary.AnchorPresent {
		t.Fatalf("CAS summary = %+v", summary)
	}
	if !summary.IntegrityValid || summary.CoverageScore != 0.76 || summary.CoverageGrade != "Moderate coverage" {
		t.Fatalf("coverage summary = %+v", summary)
	}
	if len(summary.CriticalFailures) != 1 || len(summary.ProvabilityGaps) != 1 ||
		len(summary.Exclusions) != 1 || summary.ResidualRiskLevel != "High" {
		t.Fatalf("detail summary = %+v", summary)
	}

	empty := startupProfileSummary(verifypkg.Report{})
	if empty.Pass || empty.CASGrade != "" || empty.CriticalFailures == nil || empty.Warnings == nil {
		t.Fatalf("empty summary = %+v", empty)
	}

	untrusted := startupProfileSummary(verifypkg.Report{
		Integrity: verifypkg.IntegrityResult{ChainValid: true},
		CAS: &verifypkg.CASResult{
			Overall:        0.9,
			CoverageScore:  0.9,
			CoverageGrade:  "High coverage",
			IntegrityValid: false,
		},
	})
	if untrusted.IntegrityValid || untrusted.CoverageScore != 0 || untrusted.CoverageGrade != "" {
		t.Fatalf("untrusted coverage must be omitted: %+v", untrusted)
	}
}

func TestStartupProfileSummaryPreservesAnchorPresence(t *testing.T) {
	cases := []struct {
		name    string
		status  string
		present bool
	}{
		{name: "absent", status: "failed", present: false},
		{name: "present invalid", status: "failed", present: true},
		{name: "verified", status: "verified", present: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			summary := startupProfileSummary(verifypkg.Report{
				Anchoring: verifypkg.AnchoringResult{Status: tc.status, AnchorPresent: tc.present},
			})
			if summary.AnchorPresent != tc.present || summary.AnchorStatus != tc.status {
				t.Fatalf("anchor summary = present:%v status:%q, want present:%v status:%q", summary.AnchorPresent, summary.AnchorStatus, tc.present, tc.status)
			}
		})
	}
}

func TestBuildStartupProfileReports(t *testing.T) {
	b, err := bundle.New()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "bundle.atb")
	if err := b.Save(path); err != nil {
		t.Fatal(err)
	}
	summary, report := buildStartupProfileReports(b, path, "atb.profile.policy_decision")
	if summary == nil || report == nil || summary.ProfileID != "atb.profile.policy_decision" {
		t.Fatalf("summary=%+v report=%+v", summary, report)
	}
	summary, report = buildStartupProfileReports(b, path, "does-not-exist")
	if summary != nil || report != nil {
		t.Fatalf("invalid profile returned summary=%+v report=%+v", summary, report)
	}
}

func TestViewSessionPathHelpers(t *testing.T) {
	root := t.TempDir()
	nested := filepath.Join(root, "nested")
	if err := os.MkdirAll(nested, 0o700); err != nil {
		t.Fatalf("mkdir nested: %v", err)
	}
	first := filepath.Join(root, "first.atb")
	second := filepath.Join(nested, "second.atb")
	ignored := filepath.Join(nested, "ignored.txt")
	for path, content := range map[string]string{first: "one", second: "two", ignored: "ignored"} {
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}

	paths, err := resolveSessionPaths(root)
	if err != nil {
		t.Fatalf("resolve directory: %v", err)
	}
	if !reflect.DeepEqual(paths, []string{first, second}) {
		t.Fatalf("directory paths = %v", paths)
	}
	globbed, err := resolveSessionPaths(filepath.Join(root, "*.atb"))
	if err != nil || !reflect.DeepEqual(globbed, []string{first}) {
		t.Fatalf("glob paths = %v, %v", globbed, err)
	}
	if _, err := resolveSessionPaths(""); err == nil {
		t.Fatal("empty session path unexpectedly resolved")
	}
	if _, err := resolveSessionPaths("["); err == nil {
		t.Fatal("invalid glob unexpectedly resolved")
	}

	indexed := sessionIndexPaths(first, []string{first, second, second})
	if !reflect.DeepEqual(indexed, []string{first, second}) {
		t.Fatalf("indexed paths = %v", indexed)
	}
	if got := describeSessionSource(nil); got != "" {
		t.Fatalf("empty source = %q", got)
	}
	if got := describeSessionSource([]string{root}); got != root {
		t.Fatalf("directory source = %q", got)
	}
	if got := describeSessionSource([]string{first}); got != filepath.Dir(first) {
		t.Fatalf("file source = %q", got)
	}
	if got := describeSessionSource([]string{first, second}); got != "2 bundle paths" {
		t.Fatalf("multi source = %q", got)
	}
}

// TestBuildViewServerFallbackExposesNoData verifies that when the embedded dashboard
// is absent (the typical case in test builds), GET / returns a minimal guidance page
// that does not expose any bundle event data.
func TestBuildViewServerFallbackExposesNoData(t *testing.T) {
	tmp := t.TempDir()
	bundlePath := filepath.Join(tmp, "bundle.atb")

	b := newTestBundle(t)
	appendTestBundleEvent(t, b, "agent.prompt", map[string]interface{}{
		"email":  "secret@example.com",
		"prompt": "do something sensitive",
	})
	if err := b.Save(bundlePath); err != nil {
		t.Fatalf("save bundle: %v", err)
	}

	handler, _, tamperDetected, _, err := buildViewServer(bundlePath, false, "", testViewSessionToken, "", "")
	if err != nil {
		t.Fatalf("buildViewServer error: %v", err)
	}
	if tamperDetected {
		t.Fatalf("did not expect tamper mode for valid bundle")
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	// The page must not expose raw event data regardless of the response type.
	body := rr.Body.String()
	if strings.Contains(body, "secret@example.com") {
		t.Fatalf("response must not expose event data (found email in body)")
	}
	if strings.Contains(body, "do something sensitive") {
		t.Fatalf("response must not expose event data (found prompt text in body)")
	}

	// The verification API endpoint must still be served independently.
	verifyReq := httptest.NewRequest(http.MethodGet, "/api/v1/verification", nil)
	verifyReq.Header.Set(testViewSessionHeader, testViewSessionToken)
	verifyRR := httptest.NewRecorder()
	handler.ServeHTTP(verifyRR, verifyReq)
	if verifyRR.Code != http.StatusOK {
		t.Fatalf("unexpected verification status: got %d want %d", verifyRR.Code, http.StatusOK)
	}
	if !strings.Contains(verifyRR.Body.String(), `"status":"valid"`) {
		t.Fatalf("expected valid verification response, got %s", verifyRR.Body.String())
	}
}

func TestBuildViewServerLocateEndpoint(t *testing.T) {
	tmp := t.TempDir()
	bundlePath := filepath.Join(tmp, "bundle.atb")

	b := newTestBundle(t)
	appendTestBundleEvent(t, b, "agent.prompt", map[string]interface{}{"prompt": "x"})
	appendTestBundleEvent(t, b, "agent.output", map[string]interface{}{"text": "y"})
	if err := b.Save(bundlePath); err != nil {
		t.Fatalf("save bundle: %v", err)
	}

	handler, _, _, _, err := buildViewServer(bundlePath, false, "", testViewSessionToken, "", "")
	if err != nil {
		t.Fatalf("buildViewServer error: %v", err)
	}

	head := b.Records[len(b.Records)-1].Hash
	target := b.Records[1]
	loc := locator.Locator{BundleHeadHash: head, EventSequence: int64(target.Event.Sequence), RecordHash: target.Hash}

	req := httptest.NewRequest(http.MethodGet, "/api/v1/bundle/locate?locator="+url.QueryEscape(loc.String()), nil)
	req.Header.Set(testViewSessionHeader, testViewSessionToken)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("locate status = %d body=%s", rr.Code, rr.Body.String())
	}
	var out struct {
		OK      bool `json:"ok"`
		Seq     int  `json:"seq"`
		Matched bool `json:"record_hash_matched"`
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode locate response: %v", err)
	}
	if !out.OK || out.Seq != target.Event.Sequence || !out.Matched {
		t.Fatalf("locate response = %+v, want ok seq=%d matched", out, target.Event.Sequence)
	}
}

func TestBuildViewServerTamperMode(t *testing.T) {
	tmp := t.TempDir()
	bundlePath := filepath.Join(tmp, "bundle.atb")

	b := newTestBundle(t)
	appendTestBundleEvent(t, b, "agent.prompt", map[string]interface{}{"prompt": "x"})
	if len(b.Records) == 0 {
		t.Fatalf("expected at least one record")
	}
	b.Records[0].Hash = strings.Repeat("0", 64)
	if err := b.Save(bundlePath); err != nil {
		t.Fatalf("save tampered bundle: %v", err)
	}

	handler, _, tamperDetected, _, err := buildViewServer(bundlePath, false, "", testViewSessionToken, "", "")
	if err != nil {
		t.Fatalf("buildViewServer error: %v", err)
	}
	if !tamperDetected {
		t.Fatalf("expected tamper mode for invalid bundle")
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("unexpected status: got %d want %d", rr.Code, http.StatusOK)
	}
	if !strings.Contains(rr.Body.String(), "INTEGRITY CHECK FAILED") {
		t.Fatalf("expected tamper warning page")
	}

	verifyReq := httptest.NewRequest(http.MethodGet, "/api/v1/verification", nil)
	verifyReq.Header.Set(testViewSessionHeader, testViewSessionToken)
	verifyRR := httptest.NewRecorder()
	handler.ServeHTTP(verifyRR, verifyReq)
	if verifyRR.Code != http.StatusOK {
		t.Fatalf("unexpected verification status: got %d want %d", verifyRR.Code, http.StatusOK)
	}
	if !strings.Contains(verifyRR.Body.String(), `"status":"invalid"`) {
		t.Fatalf("expected invalid verification response, got %s", verifyRR.Body.String())
	}

	metaReq := httptest.NewRequest(http.MethodGet, "/api/v1/bundle/meta", nil)
	metaReq.Header.Set(testViewSessionHeader, testViewSessionToken)
	metaRR := httptest.NewRecorder()
	handler.ServeHTTP(metaRR, metaReq)
	if metaRR.Code != http.StatusForbidden {
		t.Fatalf("unexpected meta status: got %d want %d", metaRR.Code, http.StatusForbidden)
	}
}

// TestBuildViewServerTamperModeCatchesAllRoutes verifies that a tampered bundle
// serves the tamper warning for any path, not just /.
func TestBuildViewServerTamperModeCatchesAllRoutes(t *testing.T) {
	tmp := t.TempDir()
	bundlePath := filepath.Join(tmp, "bundle.atb")

	b := newTestBundle(t)
	appendTestBundleEvent(t, b, "agent.prompt", map[string]interface{}{"prompt": "x"})
	if len(b.Records) == 0 {
		t.Fatalf("expected at least one record")
	}
	b.Records[0].Hash = strings.Repeat("0", 64)
	if err := b.Save(bundlePath); err != nil {
		t.Fatalf("save tampered bundle: %v", err)
	}

	handler, _, tamperDetected, openPath, err := buildViewServer(bundlePath, false, "", testViewSessionToken, "", "")
	if err != nil {
		t.Fatalf("buildViewServer error: %v", err)
	}
	if !tamperDetected {
		t.Fatalf("expected tamper mode for invalid bundle")
	}
	if openPath != "/" {
		t.Fatalf("expected tampered bundle to open at /, got %q", openPath)
	}

	for _, path := range []string{"/", "/view/"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		if !strings.Contains(rr.Body.String(), "INTEGRITY CHECK FAILED") {
			t.Fatalf("expected tamper warning page at %s, got %s", path, rr.Body.String())
		}
	}
}

func TestRegisterDashboardRoutes(t *testing.T) {
	dashboard := http.FS(fstest.MapFS{
		"view/index.html":      {Data: []byte("view")},
		"workspace/index.html": {Data: []byte("workspace")},
		"sessions/index.html":  {Data: []byte("sessions")},
	})
	mux := http.NewServeMux()
	registerDashboardRoutes(mux, dashboard)
	for _, tc := range []struct {
		path     string
		status   int
		location string
		body     string
	}{
		{path: "/view/", status: http.StatusOK, body: "view"},
		{path: "/workspace/", status: http.StatusOK, body: "workspace"},
		{path: "/sessions/", status: http.StatusOK, body: "sessions"},
		{path: "/view", status: http.StatusTemporaryRedirect, location: "/view/"},
		{path: "/workspace", status: http.StatusTemporaryRedirect, location: "/workspace/"},
		{path: "/sessions", status: http.StatusTemporaryRedirect, location: "/sessions/"},
		{path: "/", status: http.StatusTemporaryRedirect, location: "/view/"},
		{path: "/view?surface=timeline", status: http.StatusTemporaryRedirect, location: "/view/?surface=timeline"},
		{path: "/workspace?bundle_path=%2Ftmp%2Fa.atb", status: http.StatusTemporaryRedirect, location: "/workspace/?bundle_path=%2Ftmp%2Fa.atb"},
		{path: "/sessions?session_id=s1", status: http.StatusTemporaryRedirect, location: "/sessions/?session_id=s1"},
		{path: "/view?next=https%3A%2F%2Fevil.example", status: http.StatusTemporaryRedirect, location: "/view/?next=https%3A%2F%2Fevil.example"},
		{path: "/workspace?bundle_path=%2Ftmp%2Fa.atb&next=%2F%2Fevil.example", status: http.StatusTemporaryRedirect, location: "/workspace/?bundle_path=%2Ftmp%2Fa.atb&next=%2F%2Fevil.example"},
		{path: "/?surface=timeline&seq=2", status: http.StatusTemporaryRedirect, location: "/view/?surface=timeline&seq=2"},
		{path: "/?next=%2F%2Fevil.example", status: http.StatusTemporaryRedirect, location: "/view/?next=%2F%2Fevil.example"},
		{path: "/v1/workspace/bundles", status: http.StatusNotFound},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		if rr.Code != tc.status {
			t.Fatalf("%s status=%d want=%d", tc.path, rr.Code, tc.status)
		}
		if tc.location != "" && rr.Header().Get("Location") != tc.location {
			t.Fatalf("%s location=%q want=%q", tc.path, rr.Header().Get("Location"), tc.location)
		}
		if tc.status == http.StatusTemporaryRedirect {
			location, err := url.Parse(rr.Header().Get("Location"))
			if err != nil {
				t.Fatalf("%s location parse: %v", tc.path, err)
			}
			if location.IsAbs() || location.Host != "" {
				t.Fatalf("%s redirect must stay same-origin, got %q", tc.path, location.String())
			}
		}
		if tc.body != "" && !strings.Contains(rr.Body.String(), tc.body) {
			t.Fatalf("%s body=%q want contains %q", tc.path, rr.Body.String(), tc.body)
		}
	}
}

func TestCandidateViewPorts(t *testing.T) {
	t.Run("explicit", func(t *testing.T) {
		got := candidateViewPorts(8080, true)
		want := []int{8080}
		if len(got) != len(want) || got[0] != want[0] {
			t.Fatalf("unexpected ports: got=%v want=%v", got, want)
		}
	})

	t.Run("fallback range", func(t *testing.T) {
		got := candidateViewPorts(8080, false)
		want := []int{8080, 8081, 8082}
		if len(got) != len(want) {
			t.Fatalf("unexpected ports length: got=%v want=%v", got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("unexpected ports: got=%v want=%v", got, want)
			}
		}
	})
}

func TestListenViewPortBindsLoopbackByDefault(t *testing.T) {
	ln, _, err := listenViewPort(defaultViewHost, 0, true)
	if err != nil {
		t.Fatalf("listenViewPort returned error: %v", err)
	}
	defer ln.Close()

	addr, ok := ln.Addr().(*net.TCPAddr)
	if !ok {
		t.Fatalf("unexpected listener addr type: %T", ln.Addr())
	}
	if addr.IP == nil || !addr.IP.IsLoopback() {
		t.Fatalf("expected loopback bind address, got %v", addr.IP)
	}
	if addr.IP.String() != defaultViewHost {
		t.Fatalf("expected bind address %s, got %s", defaultViewHost, addr.IP.String())
	}
}

func TestListenViewPortFallsBackWhenBusy(t *testing.T) {
	baseListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("cannot bind local test listener in this environment: %v", err)
	}
	defer baseListener.Close()

	basePort := baseListener.Addr().(*net.TCPAddr).Port
	if basePort > 65533 {
		t.Skipf("ephemeral port %d leaves no complete two-port fallback range", basePort)
	}

	ln, gotPort, err := listenViewPort(defaultViewHost, basePort, false)
	if err != nil {
		t.Fatalf("listenViewPort returned error: %v", err)
	}
	defer ln.Close()

	if gotPort == basePort {
		t.Fatalf("expected fallback from busy port %d", basePort)
	}
	if gotPort != basePort+1 && gotPort != basePort+2 {
		t.Fatalf("unexpected fallback port: got %d want %d or %d", gotPort, basePort+1, basePort+2)
	}
}

func TestListenViewPortExplicitPortBusy(t *testing.T) {
	baseListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("cannot bind local test listener in this environment: %v", err)
	}
	defer baseListener.Close()

	basePort := baseListener.Addr().(*net.TCPAddr).Port

	_, _, err = listenViewPort(defaultViewHost, basePort, true)
	if err == nil {
		t.Fatalf("expected error for busy explicit port")
	}
	if !strings.Contains(err.Error(), fmt.Sprintf("%d", basePort)) {
		t.Fatalf("expected error to include port %d, got %v", basePort, err)
	}
}

func TestIsAddrInUseError(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{
			name: "unix style",
			err:  errors.New("listen tcp 127.0.0.1:8080: bind: address already in use"),
			want: true,
		},
		{
			name: "windows style",
			err:  errors.New("listen tcp 127.0.0.1:8080: bind: Only one usage of each socket address (protocol/network address/port) is normally permitted."),
			want: true,
		},
		{
			name: "different error",
			err:  errors.New("listen tcp 127.0.0.1:8080: bind: permission denied"),
			want: false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := isAddrInUseError(tc.err); got != tc.want {
				t.Fatalf("isAddrInUseError()=%v want %v for err=%v", got, tc.want, tc.err)
			}
		})
	}
}

func TestPrivacyRevealRecordsToSidecarNotBundle(t *testing.T) {
	tmp := t.TempDir()
	bundlePath := filepath.Join(tmp, "bundle.atb")

	b := newTestBundle(t)
	appendTestBundleEvent(t, b, "agent.prompt", map[string]interface{}{
		"email":  "auditor@example.com",
		"prompt": "hello",
	})
	if err := b.Save(bundlePath); err != nil {
		t.Fatalf("save bundle: %v", err)
	}
	bundleBefore, err := os.ReadFile(bundlePath)
	if err != nil {
		t.Fatalf("read bundle before reveal: %v", err)
	}

	handler, _, _, _, err := buildViewServer(bundlePath, true, "", testViewSessionToken, "", "")
	if err != nil {
		t.Fatalf("buildViewServer error: %v", err)
	}

	// Trigger a response on / to receive the reveal auth cookie from withSecurityHeaders.
	seedReq := httptest.NewRequest(http.MethodGet, "/", nil)
	seedRR := httptest.NewRecorder()
	handler.ServeHTTP(seedRR, seedReq)

	var revealCookie *http.Cookie
	for _, cookie := range seedRR.Result().Cookies() {
		if cookie.Name == "atb_reveal_token" {
			revealCookie = cookie
			break
		}
	}
	if revealCookie == nil || strings.TrimSpace(revealCookie.Value) == "" {
		t.Fatalf("expected reveal auth cookie to be set")
	}

	payload := []byte(`{"seq":1,"field_path":"email","reason":"qa_test"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/privacy/reveal", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(testViewSessionHeader, testViewSessionToken)
	req.AddCookie(revealCookie)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("unexpected reveal status: got %d want %d body=%s", rr.Code, http.StatusOK, rr.Body.String())
	}
	if !strings.Contains(rr.Body.String(), "auditor@example.com") {
		t.Fatalf("expected revealed value in response, got %s", rr.Body.String())
	}

	// The authoritative bundle must be byte-for-byte unchanged by the reveal.
	bundleAfter, err := os.ReadFile(bundlePath)
	if err != nil {
		t.Fatalf("read bundle after reveal: %v", err)
	}
	if !bytes.Equal(bundleBefore, bundleAfter) {
		t.Fatalf("authoritative bundle was mutated by reveal")
	}

	// The reveal must be recorded in the sidecar, which verifies independently.
	sidecar, err := bundle.LoadVerified(bundlePath + ".reveals")
	if err != nil {
		t.Fatalf("load reveal sidecar: %v", err)
	}
	if len(sidecar.Records) != 2 {
		t.Fatalf("expected sidecar manifest + 1 reveal, got %d records", len(sidecar.Records))
	}
	auditRecord := sidecar.Records[1]
	if auditRecord.Event.Type != "privacy.reveal" {
		t.Fatalf("expected privacy.reveal event type, got %q", auditRecord.Event.Type)
	}
	auditData, ok := auditRecord.Event.Data.(map[string]interface{})
	if !ok {
		t.Fatalf("expected audit event data map, got %T", auditRecord.Event.Data)
	}
	if auditData["field_path"] != "email" {
		t.Fatalf("expected field path in audit event, got %v", auditData["field_path"])
	}
}

func TestValidateBrowserURLRestrictsLaunchesToLocalHTTP(t *testing.T) {
	for _, rawURL := range []string{
		"http://127.0.0.1:8080/view/",
		"http://localhost:8080/view/",
		"https://[::1]:8080/view/",
	} {
		if err := validateBrowserURL(rawURL); err != nil {
			t.Errorf("validateBrowserURL(%q): %v", rawURL, err)
		}
	}
	for _, rawURL := range []string{
		"https://example.com/",
		"file:///tmp/bundle",
		"https://user:password@localhost/view/",
		"://bad",
	} {
		if err := validateBrowserURL(rawURL); err == nil {
			t.Errorf("validateBrowserURL(%q) unexpectedly succeeded", rawURL)
		}
	}
}

func TestBuildViewURLsKeepsTokenOutOfDisplayURL(t *testing.T) {
	const token = "synthetic-session-token-for-test"

	cases := []struct {
		name        string
		addr        string
		openPath    string
		focusQuery  string
		session     string
		wantDisplay string
		wantLaunch  string
	}{
		{
			name:        "no token no focus",
			addr:        "127.0.0.1:8080",
			openPath:    "/view/",
			wantDisplay: "http://127.0.0.1:8080/view/",
			wantLaunch:  "http://127.0.0.1:8080/view/",
		},
		{
			name:        "token no focus",
			addr:        "127.0.0.1:8080",
			openPath:    "/view/",
			session:     token,
			wantDisplay: "http://127.0.0.1:8080/view/",
			wantLaunch:  "http://127.0.0.1:8080/view/#session=" + token,
		},
		{
			name:        "token and focus",
			addr:        "127.0.0.1:8080",
			openPath:    "/view/",
			focusQuery:  "focus=atb%3A%2F%2Fevidence",
			session:     token,
			wantDisplay: "http://127.0.0.1:8080/view/?focus=atb%3A%2F%2Fevidence",
			wantLaunch:  "http://127.0.0.1:8080/view/?focus=atb%3A%2F%2Fevidence#session=" + token,
		},
		{
			name:        "token with reserved characters is escaped",
			addr:        "127.0.0.1:8080",
			openPath:    "/view/",
			session:     "abc&def=ghi%zz",
			wantDisplay: "http://127.0.0.1:8080/view/",
			wantLaunch:  "http://127.0.0.1:8080/view/#session=abc%26def%3Dghi%25zz",
		},
		{
			name:        "no token with focus",
			addr:        "127.0.0.1:8080",
			openPath:    "/",
			focusQuery:  "focus=x",
			wantDisplay: "http://127.0.0.1:8080/?focus=x",
			wantLaunch:  "http://127.0.0.1:8080/?focus=x",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			display, launch := buildViewURLs(tc.addr, tc.openPath, tc.focusQuery, tc.session)
			if display != tc.wantDisplay {
				t.Fatalf("display URL = %q, want %q", display, tc.wantDisplay)
			}
			if launch != tc.wantLaunch {
				t.Fatalf("launch URL = %q, want %q", launch, tc.wantLaunch)
			}
			// The display URL must never carry the credential.
			if strings.Contains(display, "#session=") {
				t.Fatalf("display URL leaked session fragment: %q", display)
			}
			if tc.session != "" && strings.Contains(display, tc.session) {
				t.Fatalf("display URL leaked session token: %q", display)
			}
			// The token must live only in the fragment, never in the query.
			if strings.Contains(launch, "?session=") || strings.Contains(launch, "&session=") {
				t.Fatalf("launch URL moved token into query: %q", launch)
			}
		})
	}
}

func TestDisplayedViewURLRequiresOptIn(t *testing.T) {
	const display = "http://127.0.0.1:8080/view/"
	const launch = "http://127.0.0.1:8080/view/#session=secret"
	if got := displayedViewURL(display, launch, false); got != display {
		t.Fatalf("default output = %q, want display URL %q", got, display)
	}
	if got := displayedViewURL(display, launch, true); got != launch {
		t.Fatalf("opt-in output = %q, want launch URL %q", got, launch)
	}
}

func TestSecurityHeadersCookieUsesTransportSecurity(t *testing.T) {
	handler := withSecurityHeaders(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}), "token")
	for _, tc := range []struct {
		name   string
		target string
		secure bool
	}{
		{name: "http", target: "http://localhost/", secure: false},
		{name: "https", target: "https://localhost/", secure: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.target, nil)
			rr := httptest.NewRecorder()
			handler.ServeHTTP(rr, req)
			cookies := rr.Result().Cookies()
			if len(cookies) != 1 {
				t.Fatalf("cookies=%d, want 1", len(cookies))
			}
			cookie := cookies[0]
			if cookie.Secure != tc.secure {
				t.Fatalf("Secure=%v, want %v", cookie.Secure, tc.secure)
			}
			if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
				t.Fatalf("cookie security attributes: %#v", cookie)
			}
		})
	}
}

func TestPrivacyRevealRequiresAuth(t *testing.T) {
	tmp := t.TempDir()
	bundlePath := filepath.Join(tmp, "bundle.atb")

	b := newTestBundle(t)
	appendTestBundleEvent(t, b, "agent.prompt", map[string]interface{}{
		"email": "auditor@example.com",
	})
	if err := b.Save(bundlePath); err != nil {
		t.Fatalf("save bundle: %v", err)
	}

	handler, _, _, _, err := buildViewServer(bundlePath, true, "", testViewSessionToken, "", "")
	if err != nil {
		t.Fatalf("buildViewServer error: %v", err)
	}

	payload := []byte(`{"seq":1,"field_path":"email","reason":"qa_test"}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/privacy/reveal", bytes.NewReader(payload))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(testViewSessionHeader, testViewSessionToken)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)
	if rr.Code != http.StatusUnauthorized {
		t.Fatalf("unexpected reveal status without auth: got %d want %d", rr.Code, http.StatusUnauthorized)
	}
}

func TestBuildViewServerSetsSecurityHeaders(t *testing.T) {
	tmp := t.TempDir()
	bundlePath := filepath.Join(tmp, "bundle.atb")

	b := newTestBundle(t)
	appendTestBundleEvent(t, b, "agent.prompt", map[string]interface{}{"prompt": "hello"})
	if err := b.Save(bundlePath); err != nil {
		t.Fatalf("save bundle: %v", err)
	}

	handler, _, _, _, err := buildViewServer(bundlePath, false, "", testViewSessionToken, "", "")
	if err != nil {
		t.Fatalf("buildViewServer error: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if rr.Header().Get("Content-Security-Policy") == "" {
		t.Fatalf("expected Content-Security-Policy header")
	}
	if rr.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Fatalf("expected X-Content-Type-Options nosniff")
	}
	if rr.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatalf("expected X-Frame-Options DENY")
	}
}

// TestBuildViewServerServesViewRoute verifies the routing behaviour based on whether
// the embedded dashboard is present.
func TestBuildViewServerServesViewRoute(t *testing.T) {
	tmp := t.TempDir()
	bundlePath := filepath.Join(tmp, "bundle.atb")

	b := newTestBundle(t)
	appendTestBundleEvent(t, b, "agent.prompt", map[string]interface{}{"prompt": "hello"})
	if err := b.Save(bundlePath); err != nil {
		t.Fatalf("save bundle: %v", err)
	}

	handler, _, tamperDetected, openPath, err := buildViewServer(bundlePath, false, "", testViewSessionToken, "", "")
	if err != nil {
		t.Fatalf("buildViewServer error: %v", err)
	}
	if tamperDetected {
		t.Fatalf("did not expect tamper mode for valid bundle")
	}

	if _, available := embeddedDashboardFS(); available {
		// With the embedded dashboard the server opens at /view/.
		if openPath != "/view/" {
			t.Fatalf("expected open path /view/ with embedded dashboard, got %q", openPath)
		}
		req := httptest.NewRequest(http.MethodGet, "/view/", nil)
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("unexpected /view/ status: got %d want %d", rr.Code, http.StatusOK)
		}
		req = httptest.NewRequest(http.MethodGet, "/?surface=timeline&seq=2", nil)
		rr = httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusTemporaryRedirect || rr.Header().Get("Location") != "/view/?surface=timeline&seq=2" {
			t.Fatalf("unexpected root redirect: status=%d location=%q", rr.Code, rr.Header().Get("Location"))
		}
		req = httptest.NewRequest(http.MethodGet, "/v1/workspace/bundles", nil)
		rr = httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusNotFound {
			t.Fatalf("unexpected agent workspace API status in single-bundle mode: got %d want 404", rr.Code)
		}
		for _, route := range []string{"/workspace/", "/sessions/"} {
			req = httptest.NewRequest(http.MethodGet, route, nil)
			rr = httptest.NewRecorder()
			handler.ServeHTTP(rr, req)
			if rr.Code != http.StatusOK {
				t.Fatalf("unexpected %s status: got %d want %d", route, rr.Code, http.StatusOK)
			}
			if !strings.Contains(rr.Header().Get("Content-Type"), "text/html") {
				t.Fatalf("unexpected %s content type: %q", route, rr.Header().Get("Content-Type"))
			}
		}
		for _, route := range []string{"/workspace", "/sessions"} {
			req = httptest.NewRequest(http.MethodGet, route+"?bundle_path=%2Ftmp%2Fa.atb", nil)
			rr = httptest.NewRecorder()
			handler.ServeHTTP(rr, req)
			want := route + "/?bundle_path=%2Ftmp%2Fa.atb"
			if rr.Code != http.StatusTemporaryRedirect || rr.Header().Get("Location") != want {
				t.Fatalf("unexpected %s redirect: status=%d location=%q want=%q", route, rr.Code, rr.Header().Get("Location"), want)
			}
		}
	} else {
		// Without the embedded dashboard the server opens at / with install guidance.
		if openPath != "/" {
			t.Fatalf("expected open path / without embedded dashboard, got %q", openPath)
		}
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		rr := httptest.NewRecorder()
		handler.ServeHTTP(rr, req)
		if rr.Code != http.StatusOK {
			t.Fatalf("unexpected / status without embedded dashboard: got %d", rr.Code)
		}
	}
}
