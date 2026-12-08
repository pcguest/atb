// SPDX-License-Identifier: MIT
package release_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	atbrelease "github.com/pcguest/atb/v2/internal/release"
)

func repositoryRoot(t *testing.T) string {
	t.Helper()
	_, filename, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test file path")
	}
	return filepath.Clean(filepath.Join(filepath.Dir(filename), "..", ".."))
}

func readRepositoryFile(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repositoryRoot(t), filepath.FromSlash(name)))
	if err != nil {
		t.Fatalf("read %s: %v", name, err)
	}
	// Windows checkouts may have CRLF endings; contract checks match on "\n".
	return strings.ReplaceAll(string(data), "\r\n", "\n")
}

func makeTarget(t *testing.T, makefile, target, nextTarget string) string {
	t.Helper()
	startMarker := "\n" + target + ":"
	start := strings.Index(makefile, startMarker)
	if start < 0 {
		t.Fatalf("Makefile target %s not found", target)
	}
	end := strings.Index(makefile[start+len(startMarker):], "\n"+nextTarget+":")
	if end < 0 {
		t.Fatalf("Makefile target %s after %s not found", nextTarget, target)
	}
	return makefile[start : start+len(startMarker)+end]
}

// workflowJobSection returns the YAML block for one job in a workflow. The job
// ends at the first of nextJobs that follows it, or at end of file.
func workflowJobSection(t *testing.T, workflow, jobName string, nextJobs ...string) string {
	t.Helper()
	startMarker := "\n  " + jobName + ":"
	start := strings.Index(workflow, startMarker)
	if start < 0 {
		t.Fatalf("workflow job %s not found", jobName)
	}
	end := len(workflow)
	for _, next := range nextJobs {
		if offset := strings.Index(workflow[start+len(startMarker):], "\n  "+next+":"); offset >= 0 {
			if candidate := start + len(startMarker) + offset; candidate < end {
				end = candidate
			}
		}
	}
	return workflow[start:end]
}

func TestEventV1SchemaMatchesFrozenDigest(t *testing.T) {
	root := repositoryRoot(t)
	schema, err := os.ReadFile(filepath.Join(root, "schemas", "event.v1.json"))
	if err != nil {
		t.Fatalf("read frozen event schema: %v", err)
	}
	manifest := strings.TrimSpace(readRepositoryFile(t, "schemas/event.v1.sha256"))
	got := fmt.Sprintf("%x  event.v1.json", sha256.Sum256(schema))
	if manifest != got {
		t.Fatalf("event.v1 schema digest mismatch\nmanifest: %s\nactual:   %s", manifest, got)
	}
}

func TestGoldReleaseGateHasNoSoftFailurePaths(t *testing.T) {
	makefile := "\n" + readRepositoryFile(t, "Makefile")
	goldGate := makeTarget(t, makefile, "gate-gold-release", "deps-update")

	for _, forbidden := range []string{
		"@-make security-scan",
		"Security scan warning (non-blocking)",
		"CYPRESS_MOCK_API",
		"Lighthouse skipped",
	} {
		if strings.Contains(goldGate, forbidden) {
			t.Errorf("gold release gate contains soft-failure path %q", forbidden)
		}
	}
	for _, required := range []string{
		"$(MAKE) build",
		"$(MAKE) test-all",
		"$(MAKE) security-scan",
		"$(MAKE) test-e2e",
		"npm run test:a11y",
	} {
		if !strings.Contains(goldGate, required) {
			t.Errorf("gold release gate does not require %q", required)
		}
	}

	e2e := makeTarget(t, makefile, "test-e2e", "test-performance")
	if strings.Contains(e2e, "npm install") {
		t.Error("test-e2e uses npm install instead of reproducible npm ci")
	}
	if !strings.Contains(e2e, "npm ci") {
		t.Error("test-e2e does not install dependencies with npm ci")
	}

	coverage := makeTarget(t, makefile, "coverage-check", "test-embed")
	if !strings.Contains(coverage, "set -eu;") {
		t.Error("coverage-check does not fail fast when the threshold command fails")
	}
}

func TestSecretScanFetchesPullRequestCommitsWithoutWriteCredentials(t *testing.T) {
	workflow := readRepositoryFile(t, ".github/workflows/security.yml")
	secretScanStart := strings.Index(workflow, "\n  secret-scan:")
	goSecurityStart := strings.Index(workflow, "\n  go-security:")
	if secretScanStart < 0 || goSecurityStart <= secretScanStart {
		t.Fatal("security workflow secret-scan job boundaries not found")
	}
	secretScan := workflow[secretScanStart:goSecurityStart]
	for _, required := range []string{
		"contents: read",
		"+refs/pull/*/head:refs/remotes/origin/pr/*",
		"persist-credentials: false",
		"bash scripts/check-fetched-public-refs.sh origin",
		"bash scripts/audit-public-history.sh",
	} {
		if !strings.Contains(secretScan, required) {
			t.Errorf("secret scan does not require %q", required)
		}
	}
	for _, forbidden := range []string{"pull-requests: write", "GITLEAKS_ENABLE_COMMENTS", "GITLEAKS_ENABLE_UPLOAD_ARTIFACT"} {
		if strings.Contains(secretScan, forbidden) {
			t.Errorf("secret scan unexpectedly enables %q", forbidden)
		}
	}
}

func TestSecurityGateValidatesReleaseImagePlatformsWithoutPublishing(t *testing.T) {
	workflow := readRepositoryFile(t, ".github/workflows/security.yml")
	imageScanStart := strings.Index(workflow, "\n  trivy-image:")
	if imageScanStart < 0 {
		t.Fatal("security workflow image scan job not found")
	}
	imageScan := workflow[imageScanStart:]
	for _, required := range []string{
		"platform: linux/amd64",
		"platform: linux/arm64",
		"runner: ubuntu-latest",
		"runner: ubuntu-24.04-arm",
		`--platform "${PLATFORM}"`,
		"--load",
		`bash scripts/verify-container-architecture.sh "${IMAGE_REF}" "${PLATFORM}"`,
		`docker run --rm --platform "${PLATFORM}"`,
		"/licenses/atb/LICENSE",
		"/licenses/atb/THIRD_PARTY_NOTICES",
		"/app/web/out/view/index.html",
		"severity: HIGH,CRITICAL",
		"exit-code: '1'",
	} {
		if !strings.Contains(imageScan, required) {
			t.Errorf("security image scan does not enforce %q", required)
		}
	}
	for _, forbidden := range []string{"docker/setup-qemu-action@", "docker push", "push: true", "push-by-digest=true"} {
		if strings.Contains(imageScan, forbidden) {
			t.Errorf("PR-safe security image scan contains publishing path %q", forbidden)
		}
	}
}

func TestDockerBuildPropagatesAndVerifiesTargetArchitecture(t *testing.T) {
	dockerfile := readRepositoryFile(t, "Dockerfile")
	for _, required := range []string{
		"FROM --platform=$BUILDPLATFORM node:",
		"FROM --platform=$BUILDPLATFORM golang:",
		"ARG TARGETOS\n",
		"ARG TARGETARCH\n",
		"GOOS=${TARGETOS} GOARCH=${TARGETARCH}",
	} {
		if !strings.Contains(dockerfile, required) {
			t.Errorf("Dockerfile does not enforce target architecture contract %q", required)
		}
	}
	for _, forbidden := range []string{"ARG TARGETOS=", "ARG TARGETARCH=", "GOOS=linux", "GOARCH=amd64"} {
		if strings.Contains(dockerfile, forbidden) {
			t.Errorf("Dockerfile hardcodes target build input %q", forbidden)
		}
	}

	verifier := readRepositoryFile(t, "scripts/verify-container-architecture.sh")
	for _, required := range []string{
		"{{.Os}}/{{.Architecture}}",
		`docker cp "$CONTAINER_ID:/app/atb"`,
		"header[:4] != b\"\\x7fELF\"",
		"62: \"amd64/x86-64\"",
		"183: \"arm64/AArch64\"",
		"Runtime success alone is insufficient",
	} {
		if !strings.Contains(verifier, required) {
			t.Errorf("container architecture verifier does not enforce %q", required)
		}
	}

	dockerPublish := readRepositoryFile(t, ".github/workflows/docker-publish.yml")
	buildJob := workflowJobSection(t, dockerPublish, "build", "publish")
	for _, required := range []string{"docker buildx build", "--load"} {
		if !strings.Contains(buildJob, required) {
			t.Errorf("unprivileged Docker build job does not enforce %q", required)
		}
	}
	if !strings.Contains(buildJob, `LOCAL_TAG="atb-build:`) {
		t.Error("Docker build job does not tag its local image with atb-build:")
	}
	if !strings.Contains(buildJob, `bash scripts/verify-container-architecture.sh "${LOCAL_TAG}" "${PLATFORM}"`) {
		t.Error("Docker build job does not verify the embedded executable architecture of the local atb-build image")
	}
	// The build job validates an image locally. It must not hold registry
	// credentials or take any publishing path.
	for _, forbidden := range []string{
		"docker/login-action",
		"secrets.DOCKERHUB",
		"--push",
		"push-by-digest=true",
	} {
		if strings.Contains(buildJob, forbidden) {
			t.Errorf("unprivileged Docker build job contains publishing path %q", forbidden)
		}
	}

	publishJob := workflowJobSection(t, dockerPublish, "publish")
	for _, required := range []string{"docker buildx build", "--push", "imagetools inspect"} {
		if !strings.Contains(publishJob, required) {
			t.Errorf("protected Docker publication job does not enforce %q", required)
		}
	}
	revalidated := strings.Index(publishJob, "Revalidate tag and SHA before publication")
	loggedIn := strings.Index(publishJob, "Log in to Docker Hub")
	pushed := strings.Index(publishJob, "--push")
	if revalidated < 0 || loggedIn < 0 || pushed < 0 {
		t.Fatal("Docker publication job must revalidate, log in, and push")
	}
	if revalidated > loggedIn {
		t.Error("Docker publication job logs in before revalidating the tag and SHA")
	}
	if revalidated > pushed {
		t.Error("Docker publication job pushes before revalidating the tag and SHA")
	}

	releaseCheck := readRepositoryFile(t, "scripts/release-check.sh")
	for _, required := range []string{"docker buildx version", "for platform in linux/arm64 linux/amd64", "verify-container-architecture.sh"} {
		if !strings.Contains(releaseCheck, required) {
			t.Errorf("local release preflight does not enforce %q", required)
		}
	}

	releaseRunbook := readRepositoryFile(t, "docs/maintainers/release.md")
	for _, required := range []string{"Docker Buildx", "binfmt/emulation", "emulated runtime pass does not"} {
		if !strings.Contains(releaseRunbook, required) {
			t.Errorf("release runbook does not document Docker architecture prerequisite %q", required)
		}
	}
}

func TestFounderAcceptanceRunbookTracksFlagshipIncident(t *testing.T) {
	runbook := readRepositoryFile(t, "docs/maintainers/local-acceptance.md")
	quickstart := readRepositoryFile(t, "docs/getting-started/quickstart.md")
	for _, required := range []string{
		"command -v python3.9",
		"sys.version_info[:2] != (3, 9)",
		`"$PYTHON39" -m venv .venv`,
		"make gate-gold-release",
		"make demo-incident",
		"run.atb/incident-demo/incident.atb",
		"incident-content-tampered.atb",
		"incident-order-tampered.atb",
		"incident-record-removed.atb",
		"npm pack",
		"go install -tags noembed ./cmd/atb",
	} {
		if !strings.Contains(runbook, required) {
			t.Errorf("local acceptance runbook does not require %q", required)
		}
	}
	if strings.Contains(quickstart, "run.atb/agent-incident-demo.atb") {
		t.Error("quickstart still references the obsolete incident bundle path")
	}
	if !strings.Contains(quickstart, "run.atb/incident-demo/incident.atb") {
		t.Error("quickstart does not reference the flagship incident bundle path")
	}
}

func TestReleaseCheckPreparesPythonBeforeCrossLanguageGoTests(t *testing.T) {
	script := readRepositoryFile(t, "scripts/release-check.sh")
	goTests := strings.Index(script, `echo "[1/7] Go tests"`)
	pythonInstall := strings.Index(script, `"$ATB_PYTHON_BIN" -m pip install -r sdk/python/requirements-dev.txt`)
	if goTests < 0 || pythonInstall < 0 {
		t.Fatal("release check must install the pinned Python test environment before Go tests")
	}
	if pythonInstall > goTests {
		t.Fatal("release check runs cross-language Go tests before installing Python dependencies")
	}
	for _, required := range []string{
		`PYTHON_BIN="${ATB_RELEASE_PYTHON:-python3.11}"`,
		`sys.version_info < (3, 11)`,
		`ATB_PYTHON_BIN="$VENV_DIR/bin/python"`,
		`ATB_PYTHON="$ATB_PYTHON_BIN"`,
		`trap cleanup EXIT`,
	} {
		if !strings.Contains(script, required) {
			t.Errorf("release check does not configure %q", required)
		}
	}
}

func TestGoldReleaseWorkflowInstallsPythonSDKDependencies(t *testing.T) {
	release := readRepositoryFile(t, ".github/workflows/release.yml")
	gateStart := strings.Index(release, "\n  gate-gold:")
	publishStart := strings.Index(release, "\n  publish:")
	if gateStart < 0 || publishStart <= gateStart {
		t.Fatal("release workflow gold gate job boundaries not found")
	}
	releaseGate := release[gateStart:publishStart]

	if !strings.Contains(releaseGate, "actions/setup-python@") {
		t.Error("release gold gate does not set up Python for cross-language tests")
	}
	if !strings.Contains(releaseGate, "python -m pip install -r ./sdk/python/requirements-dev.txt") {
		t.Error("release gold gate does not install pinned Python SDK dependencies")
	}
	if !strings.Contains(releaseGate, "go install golang.org/x/vuln/cmd/govulncheck@v1.5.0") {
		t.Error("release gold gate does not install pinned govulncheck")
	}
}

func TestWebReleaseBuildUsesHermeticBundler(t *testing.T) {
	packageJSON := readRepositoryFile(t, "web/package.json")
	if !strings.Contains(packageJSON, `"build": "next build --webpack"`) {
		t.Fatal("web production build must pin webpack instead of allowing Next.js to select a port-binding Turbopack worker")
	}
}

func TestReleaseWorkflowPublishesCompleteCanonicalAssets(t *testing.T) {
	workflow := readRepositoryFile(t, ".github/workflows/release.yml")
	required := []string{
		"artifacts/cli/atb-linux-amd64",
		"artifacts/cli/atb-windows-amd64.exe",
		"artifacts/cli/LICENSE",
		"artifacts/cli/THIRD_PARTY_NOTICES",
		"artifacts/python/*",
		"artifacts/npm/*",
		"artifacts/web/*",
		"artifacts/sbom/*",
		"artifacts/provenance/*",
		"draft: true",
		"gh release edit \"${GITHUB_REF_NAME}\" --draft=true",
		"GitHub Release ${GITHUB_REF_NAME} remains a draft",
	}
	for _, value := range required {
		if !strings.Contains(workflow, value) {
			t.Errorf("release workflow does not publish required canonical asset or transition %q", value)
		}
	}
	// The npm package is staged, not public, when this workflow runs. Publishing
	// the GitHub Release before npm is public would advertise an unavailable
	// install path.
	if strings.Contains(workflow, "--draft=false") {
		t.Error("release workflow makes the GitHub Release public before npm is public")
	}
}

func TestReleaseArtifactsCarryApplicableLegalFiles(t *testing.T) {
	workflow := readRepositoryFile(t, ".github/workflows/release.yml")
	for _, required := range []string{
		"make check-notices",
		"cp LICENSE THIRD_PARTY_NOTICES dist/release/",
		"cp LICENSE THIRD_PARTY_NOTICES web/out/",
		"package/LICENSE",
		"package/THIRD_PARTY_NOTICES",
		"artifacts/cli/LICENSE",
		"artifacts/cli/THIRD_PARTY_NOTICES",
	} {
		if !strings.Contains(workflow, required) {
			t.Errorf("release workflow does not enforce legal artifact contract %q", required)
		}
	}

	dockerfile := readRepositoryFile(t, "Dockerfile")
	if !strings.Contains(dockerfile, "COPY LICENSE THIRD_PARTY_NOTICES /licenses/atb/") {
		t.Error("runtime container does not carry ATB licence and third-party notices")
	}

	pythonProject := readRepositoryFile(t, "sdk/python/pyproject.toml")
	if !strings.Contains(pythonProject, `license-files = ["LICENSE", "THIRD_PARTY_NOTICES"]`) {
		t.Error("Python package does not include both legal files")
	}
	typescriptPackage := readRepositoryFile(t, "sdk/typescript/package.json")
	for _, name := range []string{`"LICENSE"`, `"THIRD_PARTY_NOTICES"`} {
		if !strings.Contains(typescriptPackage, name) {
			t.Errorf("TypeScript package does not include %s", name)
		}
	}
}

func TestReleaseSecurityToolsAreVersionPinned(t *testing.T) {
	for _, name := range []string{
		"Makefile",
		".github/workflows/ci.yml",
		".github/workflows/security.yml",
	} {
		if strings.Contains(readRepositoryFile(t, name), "@latest") {
			t.Errorf("%s installs an unpinned security tool with @latest", name)
		}
	}
}

func TestCIWorkflowLintAndDockerPublicationInputsArePinnedAndProtected(t *testing.T) {
	ci := readRepositoryFile(t, ".github/workflows/ci.yml")
	if !strings.Contains(ci, "go run github.com/rhysd/actionlint/cmd/actionlint@v1.7.12") {
		t.Fatal("CI does not run the pinned workflow linter")
	}

	dockerPublish := readRepositoryFile(t, ".github/workflows/docker-publish.yml")
	for _, required := range []string{
		"environment: docker-release",
		"--push",
		"imagetools inspect",
	} {
		if !strings.Contains(dockerPublish, required) {
			t.Errorf("Docker publication does not enforce %q", required)
		}
	}
	if strings.Contains(dockerPublish, "push-by-digest=true") {
		t.Error("Docker publication still depends on the removed digest-artifact flow")
	}

	publishJob := workflowJobSection(t, dockerPublish, "publish")
	if !strings.Contains(publishJob, "EXPECTED_SHA") && !strings.Contains(publishJob, "inputs.expected_sha") {
		t.Error("Docker publication job does not revalidate expected_sha before pushing")
	}
}

func TestDockerPublicationIsManualAndVerifiesThePushedDigest(t *testing.T) {
	dockerPublish := readRepositoryFile(t, ".github/workflows/docker-publish.yml")

	// The trigger block must not create an automatic path from a tag to a
	// registry write.
	onStart := strings.Index(dockerPublish, "\non:\n")
	permissionsStart := strings.Index(dockerPublish, "\npermissions:\n")
	if onStart < 0 || permissionsStart <= onStart {
		t.Fatal("docker workflow trigger block boundaries not found")
	}
	triggerBlock := dockerPublish[onStart:permissionsStart]
	if !strings.Contains(triggerBlock, "workflow_dispatch:") {
		t.Error("docker workflow does not declare manual dispatch")
	}
	for _, forbidden := range []string{"\n  push:", "tags:"} {
		if strings.Contains(triggerBlock, forbidden) {
			t.Errorf("docker workflow is still reachable from a tag push (%q)", forbidden)
		}
	}

	publishJob := workflowJobSection(t, dockerPublish, "publish")
	pushed := strings.Index(publishJob, "--push")
	digestStart := strings.Index(publishJob, "Verify pushed digest per platform")
	if digestStart < 0 {
		t.Fatal("docker publication job does not re-verify the pushed digest")
	}
	if pushed < 0 || digestStart < pushed {
		t.Error("docker publication job verifies the digest before pushing")
	}
	for _, required := range []string{
		"docker buildx imagetools inspect",
		`--format '{{json .Manifest}}'`,
		`jq -r '.digest'`,
		`docker pull --platform "${PLATFORM}" "${IMAGE}@${DIGEST}"`,
		`bash scripts/verify-container-architecture.sh "${IMAGE}@${DIGEST}" "${PLATFORM}"`,
		"org.opencontainers.image.version",
		`PUBLISH_RUNNER_ARCH: ${{ runner.arch }}`,
		`X64) RUNNER_PLATFORM=linux/amd64`,
		`ARM64) RUNNER_PLATFORM=linux/arm64`,
		`if [ "${PLATFORM}" != "${RUNNER_PLATFORM}" ]; then`,
		"Skipped atb version execution",
	} {
		if !strings.Contains(publishJob, required) {
			t.Errorf("pushed-digest verification does not enforce %q", required)
		}
	}

	// The publish job runs on ubuntu-latest without QEMU/binfmt, so the pushed
	// binary may only be executed for the runner's native platform. The arm64
	// image is still verified by pull, OCI label, and embedded ELF architecture,
	// none of which execute the binary.
	guard := strings.Index(publishJob, `if [ "${PLATFORM}" != "${RUNNER_PLATFORM}" ]; then`)
	binaryRun := strings.Index(publishJob, `"${IMAGE}@${DIGEST}" version`)
	if guard < 0 || binaryRun < 0 {
		t.Fatal("pushed-digest verification does not guard the binary version check by runner platform")
	}
	if guard > binaryRun {
		t.Fatalf("pushed-digest verification executes the pushed binary before the native-platform guard")
	}
	if !strings.Contains(publishJob[guard:binaryRun], "continue") {
		t.Error("pushed-digest verification does not skip binary execution for non-native platforms")
	}

	release := readRepositoryFile(t, ".github/workflows/release.yml")
	releasePublish := workflowJobSection(t, release, "publish")
	if !strings.Contains(releasePublish, "\n    environment: release\n") {
		t.Error("release publish job does not use the release environment")
	}
	revalidated := strings.Index(releasePublish, "Revalidate checked-out commit and tag before publication")
	if revalidated < 0 {
		t.Fatal("release publish job has no HEAD/tag SHA revalidation step")
	}
	for _, required := range []string{
		"git rev-parse HEAD",
		`refs/tags/${TAG_NAME}^{commit}`,
	} {
		if !strings.Contains(releasePublish, required) {
			t.Errorf("release publish revalidation does not check %q", required)
		}
	}
	if firstCredential := strings.Index(releasePublish, "secrets."); firstCredential >= 0 && revalidated > firstCredential {
		t.Error("release publish job uses a credential before revalidating HEAD and tag")
	}
}

// assertOrderedSteps fails unless every named step marker appears in the job
// section in the given order. It is used to keep source validation ahead of any
// execution of checkout-derived code and ahead of publication.
func assertOrderedSteps(t *testing.T, workflow, jobSection string, steps ...string) {
	t.Helper()
	previousOffset := -1
	previousStep := ""
	for _, step := range steps {
		offset := strings.Index(jobSection, step)
		if offset < 0 {
			t.Fatalf("%s publish job does not contain step %q", workflow, step)
		}
		if offset < previousOffset {
			t.Errorf("%s publish job runs %q before %q", workflow, step, previousStep)
		}
		previousOffset = offset
		previousStep = step
	}
}

func TestReleaseWorkflowsValidateSourceBeforeEnvironmentProtection(t *testing.T) {
	// Unverified checkout code must not execute before the checked-out commit
	// and tag are proven to match the expected SHA. The environment API check is
	// repository code from that checkout, so the SHA revalidation step must come
	// first; publication follows the protection check.
	dockerPublish := readRepositoryFile(t, ".github/workflows/docker-publish.yml")
	dockerPublishJob := workflowJobSection(t, dockerPublish, "publish")
	assertOrderedSteps(t, "docker-publish.yml", dockerPublishJob,
		"Checkout release tag",
		"Revalidate tag and SHA before publication",
		"Verify release environment protection",
		"Log in to Docker Hub",
	)

	release := readRepositoryFile(t, ".github/workflows/release.yml")
	releasePublishJob := workflowJobSection(t, release, "publish")
	assertOrderedSteps(t, "release.yml", releasePublishJob,
		"actions/checkout@",
		"Revalidate checked-out commit and tag before publication",
		"Verify release environment protection",
		"Create draft GitHub Release",
	)
}

func TestReleaseContractsRequireCentralGateAndEnvironmentProtection(t *testing.T) {
	release := readRepositoryFile(t, ".github/workflows/release.yml")
	releasePublish := workflowJobSection(t, release, "publish")
	for _, required := range []string{
		"needs: [verify, gate-gold, release_gate]",
		"bash scripts/verify-release-environment.sh release",
	} {
		if !strings.Contains(releasePublish, required) {
			t.Errorf("release publish job does not enforce %q", required)
		}
	}

	// The central gate must fail closed when the repository variable is unset.
	releaseGate := workflowJobSection(t, release, "release_gate", "build")
	if !strings.Contains(releaseGate, `if [ "${RELEASE_GATE_ENABLED}" != "true" ]; then`) {
		t.Error("release gate does not fail closed when RELEASE_GATE_ENABLED is not true")
	}

	dockerPublish := readRepositoryFile(t, ".github/workflows/docker-publish.yml")
	dockerPublishJob := workflowJobSection(t, dockerPublish, "publish")
	if !strings.Contains(dockerPublishJob, "bash scripts/verify-release-environment.sh docker-release") {
		t.Error("docker publish job does not verify the docker-release environment")
	}
}

func TestCIVerifiesReleaseEnvironmentsOnSameRepositoryPullRequests(t *testing.T) {
	ci := readRepositoryFile(t, ".github/workflows/ci.yml")
	job := workflowJobSection(t, ci, "verify-release-environments")

	// The job is narrowly scoped: same-repository pull requests targeting
	// main only, read-only token permissions, the pinned checkout without
	// credential persistence, and both protected environments verified.
	for _, required := range []string{
		"if: github.event_name == 'pull_request'",
		"github.event.pull_request.head.repo.full_name == github.repository",
		"actions/checkout@df4cb1c069e1874edd31b4311f1884172cec0e10 # v6.0.3",
		"persist-credentials: false",
		"permissions:",
		"contents: read",
		"GH_TOKEN: ${{ github.token }}",
		"bash scripts/verify-release-environment.sh release",
		"bash scripts/verify-release-environment.sh docker-release",
	} {
		if !strings.Contains(job, required) {
			t.Errorf("pull-request release-environment verification does not enforce %q", required)
		}
	}

	// Drift detection only: the job must not enter a deployment environment,
	// publish, call a registry, or hold any release credential.
	for _, forbidden := range []string{
		"\n    environment:",
		"secrets.",
		"id-token: write",
		"contents: write",
		"docker buildx",
		"npm publish",
		"gh release",
	} {
		if strings.Contains(job, forbidden) {
			t.Errorf("pull-request release-environment verification contains forbidden path or credential %q", forbidden)
		}
	}
}

func TestSecurityScanExcludesRepositoryBuildCaches(t *testing.T) {
	makefile := readRepositoryFile(t, "Makefile")
	start := strings.Index(makefile, "\nsecurity-scan:")
	if start < 0 {
		t.Fatal("Makefile security-scan target not found")
	}
	securityTarget := makefile[start:]
	for _, dir := range []string{".gocache", ".tmp", ".tmp-cleanroom"} {
		flag := "--skip-dirs " + dir
		if count := strings.Count(securityTarget, flag+" "); count != 2 {
			t.Errorf("security-scan must apply %q to native and Docker Trivy commands; found %d", flag, count)
		}
	}
	if strings.Contains(securityTarget, "gosec ./...") {
		t.Error("security-scan recursively scans build caches with gosec ./...")
	}
	if !strings.Contains(makefile, "GOSEC_DIRS =") ||
		!strings.Contains(makefile, `go list -f '{{.Dir}}' ./...`) {
		t.Error("Makefile does not derive filesystem directories for gosec")
	}
	if !strings.Contains(makefile, `grep -v '/node_modules/'`) {
		t.Error("Makefile does not exclude dependency directories from gosec")
	}
	if !strings.Contains(securityTarget, `"$$GOSEC_BIN" $(GOSEC_DIRS)`) {
		t.Error("native gosec scan does not use the module package directories")
	}
	if !strings.Contains(securityTarget, `/go/bin/gosec $$(go list -f "{{.Dir}}" ./...`) {
		t.Error("Docker gosec scan does not derive the module package directories")
	}
}

func TestSecurityScanRejectsMismatchedLocalScannerVersions(t *testing.T) {
	makefile := readRepositoryFile(t, "Makefile")
	for _, required := range []string{
		"TRIVY_VERSION ?= 0.73.0",
		`[ "$$TRIVY_FOUND_VERSION" = "$(TRIVY_VERSION)" ]`,
		"GOSEC_VERSION ?= v2.27.1",
		`go version -m "$$GOSEC_BIN"`,
		`[ "$$GOSEC_FOUND_VERSION" = "$(GOSEC_VERSION)" ]`,
		"STATICCHECK_VERSION ?= v0.7.0",
		"GOVULNCHECK_VERSION ?= v1.5.0",
		`go version -m "$$GOVULN_BIN"`,
		`[ "$$GOVULN_FOUND_VERSION" != "$(GOVULNCHECK_VERSION)" ]`,
		`GOVULNCHECK_BIN="$$GOVULN_BIN"`,
	} {
		if !strings.Contains(makefile, required) {
			t.Errorf("security-scan does not enforce pinned scanner input %q", required)
		}
	}
}

func TestScannerBootstrapPinsGoAnalyzersAndIsolatesCaches(t *testing.T) {
	script := readRepositoryFile(t, "scripts/bootstrap-scanners.sh")
	for _, required := range []string{
		`readonly STATICCHECK_VERSION="v0.7.0"`,
		`readonly GOVULNCHECK_VERSION="v1.5.0"`,
		`readonly GO_VERSION="go1.26.11"`,
		`GOMODCACHE="$DEST_DIR/../go-mod-cache"`,
		`GOSUMDB="sum.golang.org"`,
		`honnef.co/go/tools/cmd/staticcheck@${STATICCHECK_VERSION}`,
		`golang.org/x/vuln/cmd/govulncheck@${GOVULNCHECK_VERSION}`,
	} {
		if !strings.Contains(script, required) {
			t.Errorf("scanner bootstrap does not enforce %q", required)
		}
	}
}

func TestLocalGoAnalysisDoesNotUseUserCaches(t *testing.T) {
	makefile := readRepositoryFile(t, "Makefile")
	for _, required := range []string{
		"GOMODCACHE ?= $(CURDIR)/.gomodcache",
		"STATICCHECK_CACHE ?= $(CURDIR)/.tmp/staticcheck-cache/",
		"GOENV = GOCACHE=$(GOCACHE) GOMODCACHE=$(GOMODCACHE) STATICCHECK_CACHE=$(STATICCHECK_CACHE)",
	} {
		if !strings.Contains(makefile, required) {
			t.Errorf("local analysis environment does not enforce %q", required)
		}
	}
}

func TestPreCommitUsesCanonicalGovulnTarget(t *testing.T) {
	hook := readRepositoryFile(t, ".githooks/pre-commit")
	if !strings.Contains(hook, "make govuln-scan") {
		t.Fatal("pre-commit hook does not invoke the canonical govuln target")
	}
	for _, forbidden := range []string{
		"command -v govulncheck",
		"scripts/govulncheck.sh",
		"govulncheck not installed",
	} {
		if strings.Contains(hook, forbidden) {
			t.Errorf("pre-commit hook independently discovers or invokes govulncheck via %q", forbidden)
		}
	}
}

func TestGoldGateChecksPreparedVersionMarkers(t *testing.T) {
	makefile := readRepositoryFile(t, "Makefile")
	if !strings.Contains(makefile, "check-versions:\n") {
		t.Fatal("Makefile has no local version-consistency target")
	}
	if !strings.Contains(makefile, "hygiene-quick: check-generated check-versions") {
		t.Fatal("hygiene-quick does not enforce version consistency")
	}

	script := readRepositoryFile(t, "scripts/check-versions.sh")
	for _, marker := range []string{
		"sdk/typescript/src/index.ts",
		"README.md",
		"SECURITY.md",
		"CHANGELOG.md",
	} {
		if !strings.Contains(script, marker) {
			t.Errorf("version check does not cover %s", marker)
		}
	}
}

func TestGoModulePathMatchesMajorRelease(t *testing.T) {
	goMod := readRepositoryFile(t, "go.mod")
	if !strings.HasPrefix(goMod, "module github.com/pcguest/atb/v2\n") {
		t.Fatal("go.mod module path must carry the /v2 major-version suffix")
	}

	toolsMod := readRepositoryFile(t, "tools/go.mod")
	if !strings.HasPrefix(toolsMod, "module github.com/pcguest/atb/tools\n") {
		t.Fatal("tools module path must remain independent of the root major-version suffix")
	}

	readme := readRepositoryFile(t, "README.md")
	if !strings.Contains(readme, "go install github.com/pcguest/atb/v2/cmd/atb@latest") {
		t.Error("README does not document the v2 CLI install path")
	}
	if strings.Contains(readme, "go install github.com/pcguest/atb/cmd/atb@latest") {
		t.Error("README still documents the v1 CLI install path")
	}

	installer := readRepositoryFile(t, "scripts/verify-published-release.sh")
	if !strings.Contains(installer, `MODULE="github.com/pcguest/atb/v2/cmd/atb"`) {
		t.Error("published-release verification still targets the v1 module path")
	}
}

func TestInstallGuidanceUsesVersionedModulePath(t *testing.T) {
	root := repositoryRoot(t)
	oldPath := "github.com/pcguest/atb/cmd/atb"
	skipDirs := map[string]bool{
		".git": true, ".gocache": true, ".venv": true, "build": true,
		"dist": true, "node_modules": true, ".next": true, "out": true,
		"testdata": true, "vendor": true,
	}
	textExtensions := map[string]bool{
		".go": true, ".js": true, ".json": true, ".md": true, ".mjs": true,
		".py": true, ".sh": true, ".toml": true, ".ts": true, ".tsx": true,
		".txt": true, ".yaml": true, ".yml": true,
	}
	checked := 0
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if entry.IsDir() {
			if skipDirs[entry.Name()] || rel == "docs/releases" {
				return filepath.SkipDir
			}
			return nil
		}
		if rel == "CHANGELOG.md" || rel == "test/release/release_contract_test.go" {
			return nil
		}
		if !textExtensions[filepath.Ext(path)] && rel != "sdk/typescript/bin/atb" {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if info.Size() > 1<<20 {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		checked++
		if strings.Contains(string(data), oldPath) {
			t.Errorf("%s still advertises the v1 CLI module path", rel)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("walk repository: %v", err)
	}
	if checked == 0 {
		t.Fatal("no install guidance files were checked")
	}
}

func TestReleaseNpmPublishingUsesOIDCWithoutToken(t *testing.T) {
	release := readRepositoryFile(t, ".github/workflows/release.yml")
	publishJob := workflowJobSection(t, release, "publish")

	for _, required := range []string{
		"id-token: write",
		"npm install -g npm@11.15.0",
		"NPM_CONFIG_PROVENANCE",
		"npm stage publish",
		"--access public",
		"--provenance",
		"Stage npm package (OIDC)",
	} {
		if !strings.Contains(publishJob, required) {
			t.Errorf("npm publication does not enable OIDC staged trusted-publishing requirement %q", required)
		}
	}

	// The workflow must stage a version for maintainer approval, not publish it
	// directly. A direct `npm publish` would bypass the stage-only trusted
	// publisher contract.
	if strings.Contains(publishJob, `npm publish "$package_tarball"`) {
		t.Error("npm publication still contains a direct npm publish invocation instead of staged publishing")
	}

	// The runbook must state the official staged trusted-publishing minimums and
	// the pinned npm CLI version, so documentation cannot drift from the workflow.
	releaseRunbook := readRepositoryFile(t, "docs/maintainers/release.md")
	for _, required := range []string{
		"11.15.0",
		"22.14.0",
		"npm stage publish",
		"--allow-stage-publish",
	} {
		if !strings.Contains(releaseRunbook, required) {
			t.Errorf("release runbook does not document npm staged trusted-publishing requirement %q", required)
		}
	}

	// The publish job must not resurrect the long-lived token path: no token
	// environment mapping, no npm token secret, and no registry-url/scope setup
	// that writes a token-auth .npmrc.
	for _, forbidden := range []string{
		"NODE_AUTH_TOKEN",
		"secrets.NPM_TOKEN",
		"NPM_TOKEN",
		`registry-url: "https://registry.npmjs.org"`,
	} {
		if strings.Contains(publishJob, forbidden) {
			t.Errorf("npm publication still depends on token-based setup %q", forbidden)
		}
	}

	for _, name := range []string{
		".github/WORKFLOWS.md",
		"docs/maintainers/release.md",
		"docs/getting-started/configuration.md",
	} {
		if strings.Contains(readRepositoryFile(t, name), "NPM_TOKEN") {
			t.Errorf("%s still documents an NPM token secret", name)
		}
	}
}

func workflowInputSection(t *testing.T, workflow, input string) string {
	t.Helper()
	startMarker := "\n      " + input + ":"
	start := strings.Index(workflow, startMarker)
	if start < 0 {
		t.Fatalf("workflow input %s not found", input)
	}
	rest := workflow[start+len(startMarker):]
	end := nextSixSpaceKey(rest)
	if end < 0 {
		end = len(rest)
	}
	return rest[:end]
}

// nextSixSpaceKey returns the offset of the next line that starts with exactly
// six spaces and a key, skipping deeper-indented fields.
func nextSixSpaceKey(rest string) int {
	offset := 0
	for {
		idx := strings.Index(rest[offset:], "\n      ")
		if idx < 0 {
			return -1
		}
		idx += offset
		after := idx + len("\n      ")
		if after >= len(rest) || rest[after] != ' ' {
			return idx
		}
		offset = after
	}
}

func workflowStepSection(t *testing.T, workflow, jobSection, stepName string) string {
	t.Helper()
	marker := "name: " + stepName
	// Split on the step separator so keys written before `name:` (such as `if:`
	// or `continue-on-error:`) stay with the step they belong to.
	for _, section := range strings.Split(jobSection, "\n      - ") {
		if strings.Contains(section, marker) {
			return section
		}
	}
	t.Fatalf("%s step %q not found", workflow, stepName)
	return ""
}

func TestReleasePublishRequiresSignedManifestBeforeFirstExternalWrite(t *testing.T) {
	release := readRepositoryFile(t, ".github/workflows/release.yml")
	publishJob := workflowJobSection(t, release, "publish")

	verifyStep := workflowStepSection(t, "release.yml", publishJob, "Verify signed release manifest before publication")
	for _, required := range []string{
		"atb-release verify",
		"--require-all-artefacts",
		"--version",
		"--commit",
		"--signature",
	} {
		if !strings.Contains(verifyStep, required) {
			t.Errorf("signed manifest verification does not require %q", required)
		}
	}
	if strings.Contains(verifyStep, "if:") {
		t.Error("signed manifest verification is conditional")
	}
	if strings.Contains(verifyStep, "continue-on-error") {
		t.Error("signed manifest verification can continue on error")
	}
	if !strings.Contains(verifyStep, "artifacts/npm/*") {
		t.Error("signed manifest verification does not cover the full npm artifact directory")
	}
	if strings.Contains(verifyStep, "artifacts/npm/*.tgz") {
		t.Error("signed manifest verification only checks npm tarballs")
	}
	if strings.Contains(publishJob, "continue-on-error") {
		t.Error("release publish job contains a continue-on-error path")
	}
	if !strings.Contains(publishJob, "persist-credentials: false") {
		t.Error("release publish job persists checkout credentials")
	}

	verified := strings.Index(publishJob, "Verify signed release manifest before publication")
	firstWrite := strings.Index(publishJob, "Create draft GitHub Release")
	if verified < 0 || firstWrite < 0 || verified > firstWrite {
		t.Error("signed manifest verification does not run before the first external write")
	}
	for _, asset := range []string{
		"artifacts/manifest/release-manifest.json",
		"artifacts/manifest/release-manifest.sig",
	} {
		if !strings.Contains(publishJob, asset) {
			t.Errorf("draft GitHub Release does not attach %q", asset)
		}
	}

	for _, marker := range []string{
		"/jobs",
		`ok("Validate Release Inputs (Layers A/B/D)")`,
		`ok("Build Release Artifacts (Layers A/B/D)")`,
		`ok("Verify Release Artifacts (Layers A/B/D)")`,
		`ok("Gold Release Gate (Layer C)")`,
		"atb-release-bundle-build-${SOURCE_RUN}",
		"steps.manifest-source.outputs.source_run",
	} {
		if !strings.Contains(publishJob, marker) {
			t.Errorf("release publish job does not enforce %q", marker)
		}
	}
	if !strings.Contains(publishJob, "SOURCE_BRANCH") {
		t.Error("release publish job does not check the source run branch")
	}
	if !strings.Contains(publishJob, `"${SOURCE_BRANCH}" != "${GITHUB_REF_NAME}"`) {
		t.Error("release publish job does not compare the source run branch to the release tag")
	}
	if strings.Contains(publishJob, `jq -r '.ref'`) {
		t.Error("release publish job asserts an unreliable workflow-run ref field")
	}
	if strings.Contains(release, "release/"+"signatures/") {
		t.Error("release workflow still supports a committed signature fallback")
	}
	sourceStep := workflowStepSection(t, "release.yml", publishJob, "Resolve signed manifest source run")
	for _, required := range []string{
		"GITHUB_EVENT_NAME",
		"workflow_dispatch",
		`[ -z "${RELEASE_RUN_ID}" ]`,
	} {
		if !strings.Contains(sourceStep, required) {
			t.Errorf("release manifest source resolution does not enforce %q", required)
		}
	}
	if strings.Contains(publishJob, `CONCLUSION" != "success"`) {
		t.Error("release publish job still requires the source run's overall conclusion to be success")
	}
	buildJob := workflowJobSection(t, release, "build", "verify")
	manifestStep := workflowStepSection(t, "release.yml", buildJob, "Generate unsigned release manifest")
	if !strings.Contains(manifestStep, `"${glob_count}" -eq 0`) {
		t.Error("manifest generation does not guard on the artefact count")
	}
	if strings.Contains(manifestStep, `"${#glob_count}" -eq 0`) {
		t.Error("manifest generation guards on the string length of the artefact count")
	}
}

func TestDockerPublishRequiresSignedManifestBeforeRegistryWrite(t *testing.T) {
	docker := readRepositoryFile(t, ".github/workflows/docker-publish.yml")
	publishJob := workflowJobSection(t, docker, "publish")

	verifyStep := workflowStepSection(t, "docker-publish.yml", publishJob, "Download and verify the signed release manifest")
	for _, required := range []string{"atb-release verify", "--require-all-artefacts"} {
		if !strings.Contains(verifyStep, required) {
			t.Errorf("Docker signed manifest verification does not require %q", required)
		}
	}
	if !strings.Contains(verifyStep, "artifacts/npm/*") {
		t.Error("Docker signed manifest verification does not cover the full npm artifact directory")
	}
	if strings.Contains(verifyStep, "artifacts/npm/*.tgz") {
		t.Error("Docker signed manifest verification only checks npm tarballs")
	}
	assertOrderedSteps(t, "docker-publish.yml", publishJob,
		"Verify release environment protection",
		"Download and verify the signed release manifest",
		"Log in to Docker Hub",
		"Build and push unique staging image",
	)
	if !strings.Contains(publishJob, "actions: read") {
		t.Error("Docker publish job does not request actions: read for cross-run downloads")
	}
	if !strings.Contains(publishJob, "persist-credentials: false") {
		t.Error("Docker publish job persists checkout credentials")
	}
	for _, input := range []string{"release_run_id", "manifest_signature"} {
		block := workflowInputSection(t, docker, input)
		if !strings.Contains(block, "required: true") {
			t.Errorf("workflow input %s is not required", input)
		}
		if !strings.Contains(block, "type: string") {
			t.Errorf("workflow input %s is not a string", input)
		}
	}

	for _, marker := range []string{
		"/jobs",
		`ok("Validate Release Inputs (Layers A/B/D)")`,
		`ok("Build Release Artifacts (Layers A/B/D)")`,
		`ok("Verify Release Artifacts (Layers A/B/D)")`,
		`ok("Gold Release Gate (Layer C)")`,
	} {
		if !strings.Contains(publishJob, marker) {
			t.Errorf("Docker publish job does not enforce %q", marker)
		}
	}
	if !strings.Contains(publishJob, "SOURCE_BRANCH") {
		t.Error("Docker publish job does not check the source run branch")
	}
	if !strings.Contains(publishJob, `"${SOURCE_BRANCH}" != "${TAG}"`) {
		t.Error("Docker publish job does not compare the source run branch to the release tag")
	}
	if strings.Contains(publishJob, `jq -r '.ref'`) {
		t.Error("Docker publish job asserts an unreliable workflow-run ref field")
	}
	if strings.Contains(docker, "release/"+"signatures/") {
		t.Error("docker workflow still supports a committed signature fallback")
	}
	if strings.Contains(publishJob, `CONCLUSION" != "success"`) {
		t.Error("Docker publish job still requires the source run's overall conclusion to be success")
	}
}

// The Docker publisher must fail closed when the source run has no head_branch
// or a head_branch that is not exactly the release tag. PR #112 made this check
// exact in release.yml; Docker previously skipped it when the branch metadata
// was absent, null, or empty. The gate must run before the source run's job
// metadata is fetched and before any artefacts are downloaded.
func TestDockerPublishRequiresExactSourceTagBeforeDownloads(t *testing.T) {
	docker := readRepositoryFile(t, ".github/workflows/docker-publish.yml")
	publishJob := workflowJobSection(t, docker, "publish")

	validateStep := workflowStepSection(t, "docker-publish.yml", publishJob, "Validate source run metadata")
	for _, required := range []string{
		`SOURCE_BRANCH="$(jq -r '.head_branch // ""' <<< "${RUN_JSON}")"`,
		`if [ -z "${SOURCE_BRANCH}" ]; then`,
		`if [ "${SOURCE_BRANCH}" != "${TAG}" ]; then`,
		`"${HEAD_SHA}" != "${EXPECTED_SHA}"`,
		`"${STATUS}" != "completed"`,
		`"${EVENT}" != "push"`,
		".github/workflows/release.yml",
		"/jobs",
		`ok("Gold Release Gate (Layer C)")`,
	} {
		if !strings.Contains(validateStep, required) {
			t.Errorf("source validation does not enforce %q", required)
		}
	}
	if strings.Contains(validateStep, `[ -n "${SOURCE_BRANCH}" ]`) {
		t.Error("source validation still skips the exact-tag check when head_branch is empty")
	}
	if strings.Contains(validateStep, "gh run download") {
		t.Error("source validation downloads artefacts before completing the exact-tag check")
	}

	// The exact-tag rejection must precede the first job-metadata fetch, and no
	// download may appear in the same step.
	branchCheck := strings.Index(validateStep, `if [ -z "${SOURCE_BRANCH}" ]; then`)
	jobsFetch := strings.Index(validateStep, "/jobs")
	if branchCheck < 0 || jobsFetch < 0 || branchCheck > jobsFetch {
		t.Error("exact-tag validation does not run before source job metadata is fetched")
	}

	downloadStep := workflowStepSection(t, "docker-publish.yml", publishJob, "Download and verify the signed release manifest")
	if !strings.Contains(downloadStep, "gh run download") {
		t.Error("manifest step does not download the source run artefacts")
	}
	if strings.Contains(downloadStep, "SOURCE_BRANCH") || strings.Contains(downloadStep, "/jobs") {
		t.Error("manifest download step still re-checks source eligibility instead of relying on the exact-tag gate")
	}
	assertOrderedSteps(t, "docker-publish.yml", publishJob,
		"Validate source run metadata",
		"Download and verify the signed release manifest",
	)
}

func TestReleaseSignersPinFounderKeyFingerprint(t *testing.T) {
	signers, err := atbrelease.ParseSigners([]byte(readRepositoryFile(t, "release/signers.json")))
	if err != nil {
		t.Fatalf("parse release signers: %v", err)
	}
	if len(signers.Signers) != 1 {
		t.Fatalf("release signers has %d entries, want 1", len(signers.Signers))
	}
	entry := signers.Signers[0]
	if entry.KeyID != "atb-release-2026" {
		t.Errorf("signer key_id = %q, want atb-release-2026", entry.KeyID)
	}
	const fingerprint = "46f098a593e93b887f03551e39f5c5e1fafd058b1924d75afb1ebd05a5ab2b9f"
	if entry.DERSHA256 != fingerprint {
		t.Errorf("signer fingerprint = %q, want %q", entry.DERSHA256, fingerprint)
	}
	if _, err := entry.PublicKey(); err != nil {
		t.Errorf("signer public key does not validate: %v", err)
	}
}

func TestPublishingRemainsDisabledByTheReleaseGate(t *testing.T) {
	release := readRepositoryFile(t, ".github/workflows/release.yml")
	releaseGate := workflowJobSection(t, release, "release_gate", "build")
	if !strings.Contains(releaseGate, `if [ "${RELEASE_GATE_ENABLED}" != "true" ]; then`) {
		t.Error("release gate does not fail closed when RELEASE_GATE_ENABLED is not true")
	}

	publishJob := workflowJobSection(t, release, "publish")
	if !strings.Contains(publishJob, "needs: [verify, gate-gold, release_gate]") {
		t.Error("release publish job does not depend on the release gate")
	}
	if !strings.Contains(publishJob, "\n    environment: release\n") {
		t.Error("release publish job does not use the release environment")
	}
	// A tag push must not enter the publish job at all: publication runs only
	// on a manual dispatch against the tag, so the condition requires the
	// dispatch event while keeping the tag and gate requirements.
	if !strings.Contains(publishJob, "if: github.event_name == 'workflow_dispatch' && startsWith(github.ref, 'refs/tags/') && needs.release_gate.result == 'success'") {
		t.Error("release publish job condition does not require a workflow_dispatch on a stable tag")
	}

	docker := readRepositoryFile(t, ".github/workflows/docker-publish.yml")
	onStart := strings.Index(docker, "\non:\n")
	permissionsStart := strings.Index(docker, "\npermissions:\n")
	if onStart < 0 || permissionsStart <= onStart {
		t.Fatal("docker workflow trigger block boundaries not found")
	}
	triggerBlock := docker[onStart:permissionsStart]
	for _, forbidden := range []string{"\n  push:", "tags:"} {
		if strings.Contains(triggerBlock, forbidden) {
			t.Errorf("docker workflow is reachable from a tag push (%q)", forbidden)
		}
	}

	for name, content := range map[string]string{
		"release.yml":        release,
		"docker-publish.yml": docker,
	} {
		for _, assigned := range []string{
			`RELEASE_GATE_ENABLED: "true"`,
			"RELEASE_GATE_ENABLED: true",
		} {
			if strings.Contains(content, assigned) {
				t.Errorf("%s assigns %s", name, assigned)
			}
		}
	}
}

// The rehearsal workflow exists to exercise the production manifest build,
// cross-run retrieval, and verification path without publishing anything.
// Its contract keeps it manual-only and non-publishing, and pins the guard
// substitutions it makes instead of the production tag-push metadata.
func TestReleaseRehearsalIsManualAndNonPublishing(t *testing.T) {
	workflow := readRepositoryFile(t, ".github/workflows/release-rehearsal.yml")

	onStart := strings.Index(workflow, "\non:\n")
	permissionsStart := strings.Index(workflow, "\npermissions:\n")
	if onStart < 0 || permissionsStart <= onStart {
		t.Fatal("rehearsal workflow trigger block boundaries not found")
	}
	triggerBlock := workflow[onStart:permissionsStart]
	if !strings.Contains(triggerBlock, "workflow_dispatch:") {
		t.Error("rehearsal workflow does not declare manual dispatch")
	}
	for _, forbidden := range []string{
		"\n  push:", "tags:", "schedule:", "workflow_run:", "workflow_call:",
	} {
		if strings.Contains(triggerBlock, forbidden) {
			t.Errorf("rehearsal workflow is automatically reachable (%q)", forbidden)
		}
	}

	// The rehearsal must not hold release authority or credentials of any kind.
	for _, forbidden := range []string{
		"\n    environment:",
		"id-token",
		"contents: write",
		"write-all",
		"actions: write",
		"packages: write",
		"deployments: write",
		"pull-requests: write",
		"secrets.",
		"RELEASE_GATE_ENABLED",
		"gh release",
		"npm publish",
		"docker push",
		"pypa/gh-action-pypi-publish",
		"@latest",
	} {
		if strings.Contains(workflow, forbidden) {
			t.Errorf("rehearsal workflow contains forbidden publishing path or credential %q", forbidden)
		}
	}

	for _, required := range []string{
		"permissions:\n  contents: read",
		// Both checkouts must drop the credential helper.
		"persist-credentials: false",
		// Dispatch selects the source or consumer path; there is no other trigger.
		"if: inputs.source_run_id == ''",
		"if: inputs.source_run_id != ''",
		// Cross-run retrieval needs the read-only actions permission.
		"actions: read",
		// The signing key is disposable and generated in-run; no retained or
		// secret key may back the rehearsal.
		"openssl genpkey -algorithm ED25519",
		// Production retrieval with the job token, not a PAT or secret.
		"GH_TOKEN: ${{ github.token }}",
		`gh run download "${SOURCE_RUN}"`,
		// Production detached-signature intake, reused verbatim.
		"base64 -d > artifacts/manifest/release-manifest.sig",
		`[ "${signature_bytes}" != "64" ]`,
		// Production verification call, reused.
		"atb-release verify",
		"--require-all-artefacts",
		`--commit "${GITHUB_SHA}"`,
		// The exact permissions each job may hold, nothing broader.
		"permissions:\n      contents: read\n    steps:",
		"actions: read\n    steps:",
		// An empty artefact set must fail the build, not warn.
		"if-no-files-found: error",
		// Rejection controls: an ineligible source run and a modified artefact
		// must both be rejected for the right reason, or the rehearsal has
		// proved nothing.
		`if resolve_source_run "${GITHUB_RUN_ID}"`,
		"must be a completed build run; got status=in_progress",
		`if [ "${status}" -ne 2 ]; then`,
		`grep -F "size mismatch" "${RUNNER_TEMP}/tampered.err"`,
	} {
		if !strings.Contains(workflow, required) {
			t.Errorf("rehearsal workflow does not enforce %q", required)
		}
	}
}

func TestReleaseRehearsalResolvesSourceRunWithProductionGuards(t *testing.T) {
	workflow := readRepositoryFile(t, ".github/workflows/release-rehearsal.yml")
	consumeJob := workflowJobSection(t, workflow, "consume")
	sourceStep := workflowStepSection(t, "release-rehearsal.yml", consumeJob, "Resolve rehearsal source run and reject an ineligible run")
	for _, required := range []string{
		`gh api "repos/${GITHUB_REPOSITORY}/actions/runs/${candidate_run}"`,
		"/jobs",
		".head_branch",
		`[ "${source_branch}" != "${GITHUB_REF_NAME}" ]`,
		`[ "${head_sha}" != "${GITHUB_SHA}" ]`,
		`[ "${status}" != "completed" ]`,
		`ok("Rehearse Release Manifest Build")`,
	} {
		if !strings.Contains(sourceStep, required) {
			t.Errorf("rehearsal source-run resolution does not enforce %q", required)
		}
	}
	// The rehearsal substitutes dispatch metadata for the production tag-push
	// metadata; the substitution must stay explicit and must not claim to
	// check the production event.
	if !strings.Contains(sourceStep, `[ "${event}" != "workflow_dispatch" ]`) {
		t.Error("rehearsal source-run resolution does not substitute the dispatch event for the production tag-push check")
	}
	if strings.Contains(sourceStep, `[ "${event}" != "push" ]`) {
		t.Error("rehearsal source-run resolution claims to check the production tag-push event")
	}

	buildJob := workflowJobSection(t, workflow, "build", "consume")
	manifestStep := workflowStepSection(t, "release-rehearsal.yml", buildJob, "Generate unsigned release manifest")
	if !strings.Contains(manifestStep, `"${glob_count}" -eq 0`) {
		t.Error("rehearsal manifest generation does not guard on the artefact count")
	}
	if strings.Contains(manifestStep, `"${#glob_count}" -eq 0`) {
		t.Error("rehearsal manifest generation guards on the string length of the artefact count")
	}

	// The source-run jobs predicate must reference the build job's actual
	// name; a rename otherwise breaks the resolution guard only at runtime.
	nameMarker := "\n    name: "
	nameStart := strings.Index(buildJob, nameMarker)
	if nameStart < 0 {
		t.Fatal("rehearsal build job has no name")
	}
	jobName := strings.TrimSpace(strings.SplitN(buildJob[nameStart+len(nameMarker):], "\n", 2)[0])
	if jobName == "" {
		t.Fatal("rehearsal build job name is empty")
	}
	if !strings.Contains(consumeJob, fmt.Sprintf("ok(%q)", jobName)) {
		t.Errorf("rehearsal jobs predicate does not reference the build job name %q", jobName)
	}
	if !strings.Contains(workflow, "name: "+jobName) {
		t.Errorf("rehearsal workflow does not declare the build job name %q", jobName)
	}
}

// The consumer must establish the expected version from the trusted checkout
// before it touches the retrieved artefacts. It derives the version by
// building cmd/atb from the same commit and reading that build, then treats
// every downloaded file as data: signature and artefact hashes are checked
// without ever executing the retrieved binary. A previous revision ran
// ./artifacts/cli/atb-linux-amd64 version to discover the version, which
// executed unverified downloaded content before the signature check.
func TestReleaseRehearsalConsumerNeverExecutesDownloadedArtefacts(t *testing.T) {
	workflow := readRepositoryFile(t, ".github/workflows/release-rehearsal.yml")
	consumeJob := workflowJobSection(t, workflow, "consume")

	deriveStep := workflowStepSection(t, "release-rehearsal.yml", consumeJob, "Derive expected version from the checked-out source")
	for _, required := range []string{
		`go build -tags noembed -o "${RUNNER_TEMP}/atb-source" ./cmd/atb`,
		`REHEARSAL_VERSION="$("${RUNNER_TEMP}/atb-source" version`,
		`echo "REHEARSAL_VERSION=${REHEARSAL_VERSION}" >> "${GITHUB_ENV}"`,
	} {
		if !strings.Contains(deriveStep, required) {
			t.Errorf("rehearsal consumer does not derive the expected version from the checked-out source (%q)", required)
		}
	}

	// No downloaded artefact may be executed, chmod-ed for execution, or used
	// to discover the expected version. The retrieved files may appear only as
	// data passed to --artefact or copied for the tamper control.
	for _, forbidden := range []string{
		"./artifacts/cli/atb-linux-amd64",
		"chmod +x artifacts/cli",
		"atb-linux-amd64 version",
		"atb-linux-amd64 --version",
		"$(artifacts/cli/",
		"$(./artifacts/cli/",
		"`artifacts/cli/",
		"`./artifacts/cli/",
	} {
		if strings.Contains(consumeJob, forbidden) {
			t.Errorf("rehearsal consumer executes a downloaded artefact (%q)", forbidden)
		}
	}
	if got := strings.Count(consumeJob, `REHEARSAL_VERSION="`); got != 1 {
		t.Errorf("rehearsal consumer assigns REHEARSAL_VERSION %d times; want exactly one source-derived value", got)
	}

	verifyStep := workflowStepSection(t, "release-rehearsal.yml", consumeJob, "Verify retrieved artefacts against the signed manifest")
	if !strings.Contains(verifyStep, `--version "${REHEARSAL_VERSION}"`) {
		t.Error("rehearsal verification does not use the version derived from the checked-out source")
	}

	tamperedStep := workflowStepSection(t, "release-rehearsal.yml", consumeJob, "Reject a modified artefact")
	if !strings.Contains(tamperedStep, `--version "${REHEARSAL_VERSION}"`) {
		t.Error("modified-artefact control does not use the version derived from the checked-out source")
	}

	deriveAt := strings.Index(consumeJob, "Derive expected version from the checked-out source")
	downloadAt := strings.Index(consumeJob, "Download release artefacts from the source run")
	verifyAt := strings.Index(consumeJob, "Verify retrieved artefacts against the signed manifest")
	if deriveAt < 0 || downloadAt < 0 || verifyAt < 0 || deriveAt > downloadAt || deriveAt > verifyAt {
		t.Error("the expected version is not derived from the checked-out source before the retrieved artefacts are downloaded or verified")
	}
}

// The publish job must never treat its own workflow run as the source of
// release artefacts. Before this guard, a dispatch whose release_run_id was
// the publisher's own run ID skipped every eligibility check and would have
// published artefacts from the dispatching run. The source must always be a
// distinct, completed tag build run.
func TestReleasePublishRejectsItsOwnRunAsSource(t *testing.T) {
	release := readRepositoryFile(t, ".github/workflows/release.yml")
	publishJob := workflowJobSection(t, release, "publish")
	sourceStep := workflowStepSection(t, "release.yml", publishJob, "Resolve signed manifest source run")

	// Accept the guard in any equivalent bracket/operator spelling so an
	// honest rewrite does not break the contract.
	guards := []string{
		`if [ "${SOURCE_RUN}" = "${GITHUB_RUN_ID}" ]`,
		`if [[ "${SOURCE_RUN}" = "${GITHUB_RUN_ID}" ]]`,
		`if [ "${SOURCE_RUN}" == "${GITHUB_RUN_ID}" ]`,
		`if [[ "${SOURCE_RUN}" == "${GITHUB_RUN_ID}" ]]`,
		`if [ "${SOURCE_RUN}" -eq "${GITHUB_RUN_ID}" ]`,
		`if [[ "${SOURCE_RUN}" -eq "${GITHUB_RUN_ID}" ]]`,
	}
	selfRejection := -1
	for _, guard := range guards {
		if index := strings.Index(sourceStep, guard); index >= 0 {
			selfRejection = index
			break
		}
	}
	if selfRejection < 0 {
		t.Error("source resolution does not reject a source run equal to the publishing run")
	} else {
		// A comment quoting the guard must not satisfy the contract.
		lineStart := strings.LastIndex(sourceStep[:selfRejection], "\n") + 1
		if !strings.HasPrefix(strings.TrimLeft(sourceStep[lineStart:], " "), "if ") {
			t.Error("self-source rejection is quoted rather than executed")
		}
	}
	if !strings.Contains(sourceStep, "not this publish run") {
		t.Error("self-source rejection does not explain that release_run_id must not be the publish run")
	}
	// Any negation of the source run against the publishing run means the
	// eligibility checks can still be skipped, whatever the spelling.
	for _, conditional := range []string{
		`!= "${GITHUB_RUN_ID}"`,
		`-ne "${GITHUB_RUN_ID}"`,
	} {
		if strings.Contains(sourceStep, conditional) {
			t.Errorf("source eligibility checks are still conditional on the source run differing from the publish run (%q)", conditional)
		}
	}
	if strings.Contains(sourceStep, "${RELEASE_RUN_ID:-") {
		t.Error("source run still defaults to the publishing run when release_run_id is empty")
	}
	firstAPI := strings.Index(sourceStep, "gh api")
	if selfRejection < 0 || firstAPI < 0 || selfRejection > firstAPI {
		t.Error("self-source rejection does not run before the first source-run API call")
	}
	// `echo "::error::"` only annotates; the step must also exit non-zero
	// between the rejection and the first source-run API call.
	if selfRejection >= 0 && firstAPI > selfRejection && !strings.Contains(sourceStep[selfRejection:firstAPI], "exit 1") {
		t.Error("self-source rejection does not fail the step before the first source-run API call")
	}

	if strings.Contains(publishJob, "source_run == github.run_id") {
		t.Error("publish job still downloads artefacts from its own run")
	}
	for _, required := range []string{
		`"${SOURCE_BRANCH}" != "${GITHUB_REF_NAME}"`,
		`"${HEAD_SHA}" != "${GITHUB_SHA}"`,
		`"${STATUS}" != "completed"`,
		`"${EVENT}" != "push"`,
		".github/workflows/release.yml",
		"/jobs",
		`ok("Validate Release Inputs (Layers A/B/D)")`,
		`ok("Build Release Artifacts (Layers A/B/D)")`,
		`ok("Verify Release Artifacts (Layers A/B/D)")`,
		`ok("Gold Release Gate (Layer C)")`,
	} {
		if !strings.Contains(publishJob, required) {
			t.Errorf("publish job no longer verifies source eligibility marker %q", required)
		}
	}
	if strings.Contains(publishJob, `"${RELEASE_RUN_ID:-`) {
		t.Error("publish job still defaults release_run_id to the publishing run")
	}

	assertOrderedSteps(t, "release.yml", publishJob,
		"Revalidate checked-out commit and tag before publication",
		"Resolve signed manifest source run",
		"Download release artefacts from the source run",
		"Verify signed release manifest before publication",
	)
}

// workflowRunScript returns the dedented `run: |` block for a named workflow
// step. Tests execute the same shell the workflow executes instead of only
// matching its source text.
func workflowRunScript(t *testing.T, workflow, jobSection, stepName string) string {
	t.Helper()
	step := workflowStepSection(t, workflow, jobSection, stepName)
	lines := strings.Split(step, "\n")
	start := -1
	baseIndent := 0
	for i, line := range lines {
		trimmed := strings.TrimLeft(line, " ")
		if trimmed == "run: |" {
			start = i + 1
			baseIndent = (len(line) - len(trimmed)) + 2
			break
		}
	}
	if start < 0 {
		t.Fatalf("%s step %q has no run block", workflow, stepName)
	}
	var script []string
	for _, line := range lines[start:] {
		if strings.TrimSpace(line) == "" {
			script = append(script, "")
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " "))
		if indent < baseIndent {
			break
		}
		script = append(script, line[baseIndent:])
	}
	return strings.Join(script, "\n") + "\n"
}

// TestReleasePublishSourceResolutionExecutesMockedMetadata runs the production
// "Resolve signed manifest source run" shell against a fake `gh`. The checks in
// TestReleasePublishRejectsItsOwnRunAsSource are structural; this test proves
// the same guard accepts one distinct, completed tag-push build with a matching
// head_branch and rejects every ineligible source — including absent, null,
// empty, or mismatched head_branch metadata — for the intended reason, before
// any download.
func TestReleasePublishSourceResolutionExecutesMockedMetadata(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the production source-resolution step is POSIX shell")
	}
	for _, tool := range []string{"bash", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is required to execute the production source-resolution step: %v", tool, err)
		}
	}

	release := readRepositoryFile(t, ".github/workflows/release.yml")
	publishJob := workflowJobSection(t, release, "publish")
	script := workflowRunScript(t, "release.yml", publishJob, "Resolve signed manifest source run")
	for _, marker := range []string{
		`SOURCE_RUN="${RELEASE_RUN_ID}"`,
		`if [ "${SOURCE_RUN}" = "${GITHUB_RUN_ID}" ]`,
		`/jobs`,
		`ok("Gold Release Gate (Layer C)")`,
	} {
		if !strings.Contains(script, marker) {
			t.Fatalf("extracted source-resolution script is missing %q; refusing to execute an unrelated block", marker)
		}
	}

	const (
		publishRunID = "1000"
		sourceRunID  = "4242"
		commit       = "0123456789abcdef0123456789abcdef01234567"
		wrongCommit  = "fedcba9876543210fedcba9876543210fedcba98"
		tag          = "v9.9.9"
	)
	jobNames := []string{
		"Validate Release Inputs (Layers A/B/D)",
		"Build Release Artifacts (Layers A/B/D)",
		"Verify Release Artifacts (Layers A/B/D)",
		"Gold Release Gate (Layer C)",
	}
	makeRun := func(overrides map[string]any) map[string]any {
		run := map[string]any{
			"head_sha":    commit,
			"status":      "completed",
			"event":       "push",
			"path":        ".github/workflows/release.yml",
			"head_branch": tag,
		}
		for key, value := range overrides {
			run[key] = value
		}
		return run
	}
	runWithoutHeadBranch := func() map[string]any {
		run := makeRun(nil)
		delete(run, "head_branch")
		return run
	}
	makeJobs := func(failed string, drop string) []map[string]any {
		jobs := make([]map[string]any, 0, len(jobNames))
		for _, name := range jobNames {
			if name == drop {
				continue
			}
			conclusion := "success"
			if name == failed {
				conclusion = "failure"
			}
			jobs = append(jobs, map[string]any{"name": name, "conclusion": conclusion})
		}
		return jobs
	}

	binDir := t.TempDir()
	ghPath := filepath.Join(binDir, "gh")
	fakeGH := `#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$*" >> "${FAKE_GH_LOG:?}"
if [ "${1:-}" != "api" ]; then
  echo "fake gh: unexpected invocation: $*" >&2
  exit 1
fi
endpoint="${2:-}"
case "${endpoint}" in
  */actions/runs/*/jobs) printf '%s' "${FAKE_JOBS_JSON:?}" ;;
  */actions/runs/*) printf '%s' "${FAKE_RUN_JSON:?}" ;;
  *) echo "fake gh: unexpected endpoint: ${endpoint}" >&2; exit 1 ;;
esac
`
	if err := os.WriteFile(ghPath, []byte(fakeGH), 0o755); err != nil {
		t.Fatalf("write fake gh: %v", err)
	}
	scriptPath := filepath.Join(binDir, "resolve-source-run.sh")
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write extracted source-resolution script: %v", err)
	}

	type sourceCase struct {
		name         string
		releaseRunID string
		run          map[string]any
		jobs         []map[string]any
		wantError    string
		wantAPICalls int
	}
	cases := []sourceCase{
		{
			name:         "valid distinct completed tag push",
			releaseRunID: sourceRunID,
			run:          makeRun(nil),
			jobs:         makeJobs("", ""),
			wantAPICalls: 2,
		},
		{
			name:         "source run has no head_branch field",
			releaseRunID: sourceRunID,
			run:          runWithoutHeadBranch(),
			jobs:         makeJobs("", ""),
			wantError:    "has no head_branch",
			wantAPICalls: 1,
		},
		{
			name:         "source run head_branch is null",
			releaseRunID: sourceRunID,
			run:          makeRun(map[string]any{"head_branch": nil}),
			jobs:         makeJobs("", ""),
			wantError:    "has no head_branch",
			wantAPICalls: 1,
		},
		{
			name:         "source run head_branch is empty",
			releaseRunID: sourceRunID,
			run:          makeRun(map[string]any{"head_branch": ""}),
			jobs:         makeJobs("", ""),
			wantError:    "has no head_branch",
			wantAPICalls: 1,
		},
		{
			name:         "missing source run",
			releaseRunID: "",
			wantError:    "must set release_run_id",
			wantAPICalls: 0,
		},
		{
			name:         "non-numeric source run",
			releaseRunID: "not-a-run",
			wantError:    "must be numeric",
			wantAPICalls: 0,
		},
		{
			name:         "publisher's own run as source",
			releaseRunID: publishRunID,
			wantError:    "not this publish run",
			wantAPICalls: 0,
		},
		{
			name:         "source event is not a tag push",
			releaseRunID: sourceRunID,
			run:          makeRun(map[string]any{"event": "workflow_dispatch"}),
			jobs:         makeJobs("", ""),
			wantError:    "must be a tag push run",
			wantAPICalls: 1,
		},
		{
			name:         "source built a different commit",
			releaseRunID: sourceRunID,
			run:          makeRun(map[string]any{"head_sha": wrongCommit}),
			jobs:         makeJobs("", ""),
			wantError:    "built " + wrongCommit,
			wantAPICalls: 1,
		},
		{
			name:         "source run is for a different tag",
			releaseRunID: sourceRunID,
			run:          makeRun(map[string]any{"head_branch": "v0.0.1"}),
			jobs:         makeJobs("", ""),
			wantError:    "not tag '" + tag + "'",
			wantAPICalls: 1,
		},
		{
			name:         "source run was produced by another workflow",
			releaseRunID: sourceRunID,
			run:          makeRun(map[string]any{"path": ".github/workflows/other.yml"}),
			jobs:         makeJobs("", ""),
			wantError:    "was produced by .github/workflows/other.yml",
			wantAPICalls: 1,
		},
		{
			name:         "source build is incomplete",
			releaseRunID: sourceRunID,
			run:          makeRun(map[string]any{"status": "in_progress"}),
			jobs:         makeJobs("", ""),
			wantError:    "got status=in_progress",
			wantAPICalls: 1,
		},
		{
			name:         "required job is missing",
			releaseRunID: sourceRunID,
			run:          makeRun(nil),
			jobs:         makeJobs("", "Gold Release Gate (Layer C)"),
			wantError:    "validate, build, verify, and gold-gate jobs succeeded",
			wantAPICalls: 2,
		},
		{
			name:         "required job failed",
			releaseRunID: sourceRunID,
			run:          makeRun(nil),
			jobs:         makeJobs("Gold Release Gate (Layer C)", ""),
			wantError:    "validate, build, verify, and gold-gate jobs succeeded",
			wantAPICalls: 2,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			workDir := t.TempDir()
			outputPath := filepath.Join(workDir, "github-output")
			logPath := filepath.Join(workDir, "gh-calls")
			runJSON, err := json.Marshal(tc.run)
			if err != nil {
				t.Fatalf("marshal run metadata: %v", err)
			}
			jobsJSON, err := json.Marshal(map[string]any{"jobs": tc.jobs})
			if err != nil {
				t.Fatalf("marshal jobs metadata: %v", err)
			}
			env := []string{
				"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
				"HOME=" + os.Getenv("HOME"),
				"TMPDIR=" + os.TempDir(),
				"LC_ALL=C",
				"GITHUB_REPOSITORY=pcguest/atb",
				"GITHUB_RUN_ID=" + publishRunID,
				"GITHUB_REF_NAME=" + tag,
				"GITHUB_SHA=" + commit,
				"GITHUB_EVENT_NAME=workflow_dispatch",
				"RELEASE_RUN_ID=" + tc.releaseRunID,
				"GITHUB_OUTPUT=" + outputPath,
				"FAKE_GH_LOG=" + logPath,
				"FAKE_RUN_JSON=" + string(runJSON),
				"FAKE_JOBS_JSON=" + string(jobsJSON),
			}
			cmd := exec.Command("bash", scriptPath)
			cmd.Env = env
			var stdout, stderr bytes.Buffer
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			err = cmd.Run()
			combined := stdout.String() + stderr.String()

			apiCalls := 0
			if data, readErr := os.ReadFile(logPath); readErr == nil {
				if calls := strings.TrimSpace(string(data)); calls != "" {
					apiCalls = len(strings.Split(calls, "\n"))
				}
			} else if !errors.Is(readErr, os.ErrNotExist) {
				t.Fatalf("read fake gh log: %v", readErr)
			}
			if apiCalls != tc.wantAPICalls {
				t.Errorf("fake gh API calls = %d, want %d (log: %q)", apiCalls, tc.wantAPICalls, strings.TrimSpace(string(readFileOrEmpty(logPath))))
			}

			if tc.wantError == "" {
				if err != nil {
					t.Fatalf("valid source resolution failed: %v\n%s", err, combined)
				}
				output, readErr := os.ReadFile(outputPath)
				if readErr != nil {
					t.Fatalf("read GITHUB_OUTPUT: %v", readErr)
				}
				if got := strings.TrimSpace(string(output)); got != "source_run="+sourceRunID {
					t.Errorf("GITHUB_OUTPUT = %q, want source_run=%s", got, sourceRunID)
				}
				return
			}

			if err == nil {
				t.Fatalf("ineligible source was accepted; output=%q", combined)
			}
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
				t.Fatalf("source rejection exited with %v, want status 1", err)
			}
			if !strings.Contains(combined, tc.wantError) {
				t.Errorf("rejection output %q does not explain %q", combined, tc.wantError)
			}
		})
	}
}

// TestDockerPublishSourceResolutionExecutesMockedMetadata runs the production
// "Validate source run metadata" shell against a fake `gh`. The structural
// checks above prove ordering; this test proves the guard accepts one completed
// tag-push build whose head_branch is exactly the tag, and rejects absent,
// null, empty, or mismatched head_branch metadata for the intended reason
// before the source run's job metadata is fetched or any artefact is
// downloaded. Downloads use a disposable directory that the step must not
// touch.
func TestDockerPublishSourceResolutionExecutesMockedMetadata(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the production source-validation step is POSIX shell")
	}
	for _, tool := range []string{"bash", "jq"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is required to execute the production source-validation step: %v", tool, err)
		}
	}

	docker := readRepositoryFile(t, ".github/workflows/docker-publish.yml")
	publishJob := workflowJobSection(t, docker, "publish")
	script := workflowRunScript(t, "docker-publish.yml", publishJob, "Validate source run metadata")
	for _, marker := range []string{
		`if [ -z "${SOURCE_BRANCH}" ]; then`,
		`if [ "${SOURCE_BRANCH}" != "${TAG}" ]; then`,
		`/jobs`,
		`ok("Gold Release Gate (Layer C)")`,
	} {
		if !strings.Contains(script, marker) {
			t.Fatalf("extracted source-validation script is missing %q; refusing to execute an unrelated block", marker)
		}
	}

	const (
		sourceRunID = "4242"
		commit      = "0123456789abcdef0123456789abcdef01234567"
		wrongCommit = "fedcba9876543210fedcba9876543210fedcba98"
		tag         = "v9.9.9"
	)
	jobNames := []string{
		"Validate Release Inputs (Layers A/B/D)",
		"Build Release Artifacts (Layers A/B/D)",
		"Verify Release Artifacts (Layers A/B/D)",
		"Gold Release Gate (Layer C)",
	}
	makeRun := func(overrides map[string]any) map[string]any {
		run := map[string]any{
			"head_sha":    commit,
			"status":      "completed",
			"event":       "push",
			"path":        ".github/workflows/release.yml",
			"head_branch": tag,
		}
		for key, value := range overrides {
			run[key] = value
		}
		return run
	}
	runWithoutHeadBranch := func() map[string]any {
		run := makeRun(nil)
		delete(run, "head_branch")
		return run
	}
	makeJobs := func(failed string) []map[string]any {
		jobs := make([]map[string]any, 0, len(jobNames))
		for _, name := range jobNames {
			conclusion := "success"
			if name == failed {
				conclusion = "failure"
			}
			jobs = append(jobs, map[string]any{"name": name, "conclusion": conclusion})
		}
		return jobs
	}

	binDir := t.TempDir()
	ghPath := filepath.Join(binDir, "gh")
	fakeGH := `#!/usr/bin/env bash
set -euo pipefail
printf '%s\n' "$*" >> "${FAKE_GH_LOG:?}"
if [ "${1:-}" != "api" ]; then
  echo "fake gh: unexpected invocation: $*" >&2
  exit 1
fi
endpoint="${2:-}"
case "${endpoint}" in
  */actions/runs/*/jobs) printf '%s' "${FAKE_JOBS_JSON:?}" ;;
  */actions/runs/*) printf '%s' "${FAKE_RUN_JSON:?}" ;;
  *) echo "fake gh: unexpected endpoint: ${endpoint}" >&2; exit 1 ;;
esac
`
	if err := os.WriteFile(ghPath, []byte(fakeGH), 0o755); err != nil {
		t.Fatalf("write fake gh: %v", err)
	}
	scriptPath := filepath.Join(binDir, "validate-source-run.sh")
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write extracted source-validation script: %v", err)
	}

	type sourceCase struct {
		name         string
		run          map[string]any
		jobs         []map[string]any
		wantError    string
		wantAPICalls int
	}
	cases := []sourceCase{
		{
			name:         "matching tag",
			run:          makeRun(nil),
			jobs:         makeJobs(""),
			wantAPICalls: 2,
		},
		{
			name:         "source run has no head_branch field",
			run:          runWithoutHeadBranch(),
			wantError:    "has no head_branch",
			wantAPICalls: 1,
		},
		{
			name:         "source run head_branch is null",
			run:          makeRun(map[string]any{"head_branch": nil}),
			wantError:    "has no head_branch",
			wantAPICalls: 1,
		},
		{
			name:         "source run head_branch is empty",
			run:          makeRun(map[string]any{"head_branch": ""}),
			wantError:    "has no head_branch",
			wantAPICalls: 1,
		},
		{
			name:         "source run is for a different tag",
			run:          makeRun(map[string]any{"head_branch": "v0.0.1"}),
			wantError:    "not tag '" + tag + "'",
			wantAPICalls: 1,
		},
		{
			name:         "source built a different commit",
			run:          makeRun(map[string]any{"head_sha": wrongCommit}),
			wantError:    "built " + wrongCommit,
			wantAPICalls: 1,
		},
		{
			name:         "source build is incomplete",
			run:          makeRun(map[string]any{"status": "in_progress"}),
			wantError:    "got status=in_progress",
			wantAPICalls: 1,
		},
		{
			name:         "source event is not a tag push",
			run:          makeRun(map[string]any{"event": "workflow_dispatch"}),
			wantError:    "must be a tag push run",
			wantAPICalls: 1,
		},
		{
			name:         "source run was produced by another workflow",
			run:          makeRun(map[string]any{"path": ".github/workflows/other.yml"}),
			wantError:    "was produced by .github/workflows/other.yml",
			wantAPICalls: 1,
		},
		{
			name:         "required job failed",
			run:          makeRun(nil),
			jobs:         makeJobs("Gold Release Gate (Layer C)"),
			wantError:    "validate, build, verify, and gold-gate jobs succeeded",
			wantAPICalls: 2,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			workDir := t.TempDir()
			// Disposable downloaded artefacts: the validation step must not read,
			// write, or delete them, and must never invoke `gh run download`.
			artefactDir := filepath.Join(workDir, "artifacts", "manifest")
			if err := os.MkdirAll(artefactDir, 0o755); err != nil {
				t.Fatalf("create disposable artefact directory: %v", err)
			}
			sentinel := filepath.Join(artefactDir, "release-manifest.json")
			if err := os.WriteFile(sentinel, []byte("disposable"), 0o644); err != nil {
				t.Fatalf("write disposable artefact: %v", err)
			}

			outputPath := filepath.Join(workDir, "github-output")
			logPath := filepath.Join(workDir, "gh-calls")
			runJSON, err := json.Marshal(tc.run)
			if err != nil {
				t.Fatalf("marshal run metadata: %v", err)
			}
			jobsJSON, err := json.Marshal(map[string]any{"jobs": tc.jobs})
			if err != nil {
				t.Fatalf("marshal jobs metadata: %v", err)
			}
			env := []string{
				"PATH=" + binDir + string(os.PathListSeparator) + os.Getenv("PATH"),
				"HOME=" + os.Getenv("HOME"),
				"TMPDIR=" + os.TempDir(),
				"LC_ALL=C",
				"GITHUB_REPOSITORY=pcguest/atb",
				"GITHUB_RUN_ID=1000",
				"GITHUB_REF_NAME=" + tag,
				"GITHUB_SHA=" + commit,
				"GITHUB_EVENT_NAME=workflow_dispatch",
				"RELEASE_RUN_ID=" + sourceRunID,
				"GITHUB_OUTPUT=" + outputPath,
				"FAKE_GH_LOG=" + logPath,
				"FAKE_RUN_JSON=" + string(runJSON),
				"FAKE_JOBS_JSON=" + string(jobsJSON),
				"TAG=" + tag,
				"EXPECTED_SHA=" + commit,
			}
			cmd := exec.Command("bash", scriptPath)
			cmd.Dir = workDir
			cmd.Env = env
			var stdout, stderr bytes.Buffer
			cmd.Stdout = &stdout
			cmd.Stderr = &stderr
			err = cmd.Run()
			combined := stdout.String() + stderr.String()

			logData := strings.TrimSpace(string(readFileOrEmpty(logPath)))
			apiCalls, downloadCalls := 0, 0
			if logData != "" {
				for _, call := range strings.Split(logData, "\n") {
					switch {
					case strings.HasPrefix(call, "api "):
						apiCalls++
					case strings.HasPrefix(call, "run download"):
						downloadCalls++
					}
				}
			}
			if apiCalls != tc.wantAPICalls {
				t.Errorf("fake gh API calls = %d, want %d (log: %q)", apiCalls, tc.wantAPICalls, logData)
			}
			if downloadCalls != 0 {
				t.Errorf("source validation downloaded %d artefacts (log: %q)", downloadCalls, logData)
			}
			if data, readErr := os.ReadFile(sentinel); readErr != nil || string(data) != "disposable" {
				t.Errorf("source validation modified a disposable artefact: %v", readErr)
			}

			if tc.wantError == "" {
				if err != nil {
					t.Fatalf("valid source validation failed: %v\n%s", err, combined)
				}
				return
			}

			if err == nil {
				t.Fatalf("ineligible source was accepted; output=%q", combined)
			}
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
				t.Fatalf("source rejection exited with %v, want status 1", err)
			}
			if !strings.Contains(combined, tc.wantError) {
				t.Errorf("rejection output %q does not explain %q", combined, tc.wantError)
			}
		})
	}
}

func readFileOrEmpty(name string) []byte {
	data, err := os.ReadFile(name)
	if err != nil {
		return nil
	}
	return data
}
