# Changelog

All notable changes to ATB will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

<!-- No unreleased changes. -->

## [v2.0.1] - 2026-12-10

### Fixed
- Viewer Evidence status now uses foreground text for the verified-badge label while keeping the verified tone on the icon, border and background tint, so the label meets the WCAG colour-contrast threshold enforced by the accessibility checks in both light and dark themes. Added unit coverage and live Firefox Cypress checks in both themes. The remediation merged as PR #120 (`6efbf99c22e0889ecab570098282f9a7198f59f4`, head `d6c58a1a77ab17e5732f064faa26055c91143fc5`), and its hosted Gold Release Gate passed as the `Gold Release Gate (Layer C)` job in run [48215068824](https://github.com/pcguest/atb/actions/runs/48215068824).

### Release
- **`v2.0.0` is superseded.** The historical tag remains at `fb0c7b6235b3589eca1d75ccff4177dbc353fa8e`. Its tag-triggered Release run [48204279424](https://github.com/pcguest/atb/actions/runs/48204279424) failed the `Gold Release Gate (Layer C)` job at the `Run gold release gate` step (exit 2), and the `Release Gate` job also failed closed on its approval/configuration check; the publish job was skipped. `v2.0.1` supersedes it as the current 2.0.x source candidate.
- **Source availability is not registry publication.** No 2.0.0 GitHub release, PyPI `atb-sdk` distribution, npm `@pcguest/atb-sdk` version, or Docker Hub image is published. The tag run's publish job was skipped, and `v2.0.1` publication remains a separate gated operation after merge, tag, manifest signing and approval; this entry does not claim any registry publication.

### Changed
- Coordinated release version `2.0.1` for the Go CLI, Python SDK, TypeScript SDK and embedded viewer, so their package metadata, runtime version constants and release tooling agree at one tag. Bundle NDJSON, RFC 8785 canonicalisation, SHA-256 chain hashes, signature records, manifest version support/defaults (read v1/v2/v3; write v1 by default, v3 for import), `schemas/event.v1.json`, `verify.report.v1` and HTTP route names are unchanged. This is a product/package patch, not a bundle-format or API-route change.

## [v2.0.0] - 2026-12-09

### Breaking Changes
- **2.0.0:** The authenticated `GET /api/v1/sessions` and `GET /api/v1/sessions/by-actor` endpoints reject non-empty `bundle_dir` query values, including whitespace and any non-empty value among repeated parameters, with HTTP 400 and the fixed API error `invalid query parameters`. Malformed query encoding is rejected with the same response. Rejection occurs before filesystem selection or session indexing, without returning or logging the supplied path. Missing and empty values retain server-configured indexing, including configured multi-bundle indexes; callers must select evidence through server configuration or the existing CLI `--sessions` option instead. This is a deliberate compatibility break, not a security exception or v1 patch. Bundle formats, canonical hashes and SDK contracts are unchanged. This change is limited to these two endpoints, not a claim that every viewer route rejects filesystem selectors. See the session-list migration notes in `docs/specification/viewer.md`.
- **2.0.0 Go module path:** the Go module is now `github.com/pcguest/atb/v2`, as required for a new major version. Install the CLI with `go install github.com/pcguest/atb/v2/cmd/atb@latest`. Go consumers of `pkg/custody`, `pkg/jcs`, `pkg/otel`, `pkg/auth`, `pkg/corroborate`, `pkg/proxy` and the other public Go packages must update import paths from `github.com/pcguest/atb/...` to `github.com/pcguest/atb/v2/...`; the v1 module path continues to identify v1 releases. The independent `github.com/pcguest/atb/tools` tooling module is unchanged.

### Changed
- Coordinated release version `2.0.0` for the Go CLI, Python SDK, TypeScript SDK and embedded viewer, so their package metadata, runtime version constants and release tooling agree at one tag. Bundle NDJSON, RFC 8785 canonicalisation, SHA-256 chain hashes, signature records, manifest version support/defaults (read v1/v2/v3; write v1 by default, v3 for import), `schemas/event.v1.json`, `verify.report.v1` and HTTP route names are unchanged. This is a product/package major, not a bundle-format or API-route major.

- Release environments now enforce the sole-founder policy: exactly one `required_reviewers` rule naming `pcguest`, founder self-review permitted, administrative bypass disabled, and a single deployment restriction (`tag:v*.*.*` for `release`, `branch:main` for `docker-release`). The `release` workflow separately enforces stable `vMAJOR.MINOR.PATCH` tags.
- CI now re-verifies the protected `release` and `docker-release` environments read-only on every same-repository pull request targeting `main`. The new `ci.yml` job checks out with `persist-credentials: false` and runs `scripts/verify-release-environment.sh` for both environments with `GH_TOKEN: ${{ github.token }}` under `permissions: contents: read`; it has no deployment environment, publication steps, registry calls, or release secrets, and fork pull requests skip it. A failure reports environment-configuration drift before merge; a pass is the configuration GitHub reports at check time, not evidence of independent review.
- Tightened recorded-sequence validation in the Python and TypeScript SDKs, and covered the same contract for Go, so all three agree on which recorded `seq` values are acceptable. A recorded `seq` must be a JSON integer lexeme (optional leading `-`, digits only; no decimal point, no exponent) whose value equals the expected position and whose magnitude is at most `9007199254740991` (the signed 53-bit range). Python now requires an `int` that is not a `bool` and checks the range before verification instead of relying on `!=` (where `true == 1` and `1.0 == 1`); the signature-evidence path no longer coerces `int(record.event.get("seq", 0))`. TypeScript rejects non-integer `"seq"` lexemes before `JSON.parse` (so `1.0` and `1e0` are no longer normalised to `1`) and requires an integer safe value in `parseEvent`/verification. Go already rejected `true` and `1.0` when unmarshalling into its integer field and is unchanged. This is a validation change, not a hashing or canonicalisation change: hashes and emitted bundle bytes are unchanged. It may reject bundles that previously loaded with a boolean or float `seq`, or an out-of-range value, and those bundles could not have verified against a correct recorded integer position.
- Added the non-production `atb-jcs-rfc8785-2` canonical-output-closed JCS profile in Go, Python, and TypeScript. It is additive: `atb-jcs-rfc8785-1` remains frozen with unchanged bytes, error classes, entry points, and fixtures. v2 retains the v1 plain-integer input cap and additionally rejects a canonical output that is a plain integer outside ±(2^53−1) with `number_out_of_policy`; it accepts `1e21` because its output is exponential, while plain `10^21` remains rejected by the input cap. No production hash, bundle, manifest-v4, reader, verifier, or SDK dispatch selects v2, and no legacy canonicaliser or golden vector changes.
- Tightened locator grammar acceptance. `Parse` now rejects surrounding whitespace (spaces, tabs, newlines) instead of trimming it, consistent with rejecting non-canonical forms rather than normalising them; `Locator.EventSequence` is now a signed 64-bit `int64` parsed with `ParseInt`, still constrained to non-negative canonical decimals (the wire grammar is unchanged; values above `9223372036854775807` are rejected); and the grammar is exposed for consumers at `pkg/locator` (`Locator`, `GrammarVersion`, the sentinel errors, `Parse`, `Format`, and `Validate` through the alias). Resolution remains internal: `pkg/locator` does not expose `Resolve` or any bundle type. This is a grammar-acceptance tightening for non-canonical input, not a bundle, canonicalisation, hash, or API-route change.
- Documented the existing `atb verify` contract for an intact unsigned bundle with no selected profile: stable `--format json` keeps `pass` and `profile_pass` false, with an empty `profile_id` and empty `critical_failures`, while exit 0 and `chain_valid: true` report the hash chain. A present signature that does not verify still exits 2. Diagnostic `--json` can still label an absent optional anchor `anchoring.status: "failed"`; with `anchor_present` and `anchor_required` both false, that label means no timestamp check ran. Markdown trust-report headings `Operational Safety` and `Test Coverage` are documented as ATB file-presence checks. JSON values, schema, and exit codes are unchanged.
- The embedded local viewer now shares one navigation shell across `/workspace`, `/sessions`, and `/view`, with Library links, breadcrumbs, preserved bundle/session/surface/evidence context, trailing-slash static routes, and a system/light/dark theme preference. The existing seven investigation destinations and verification semantics are unchanged. The public homepage screenshot was regenerated from the current build.
- Docker image publication is manual and gated. `docker-publish.yml` has no tag trigger and runs only when dispatched with `confirm=PUBLISH`, a stable SemVer tag, and that tag's commit SHA; it revalidates the tag commit before the registry login, then records each published manifest digest and re-pulls every platform by that digest to re-check the OCI version label and embedded architecture, executing `atb version` only on the publish runner's native `linux/amd64` platform because that job does not install QEMU/binfmt emulation for `linux/arm64`. The workflow publishes only the immutable `vMAJOR.MINOR.PATCH` and `vMAJOR.MINOR` tags; `:latest` is no longer published. The `Release` workflow's publish job also revalidates that the checked-out `HEAD` and the tag ref both resolve to the workflow SHA before any credential is used. A publication that stops partway is resumed manually, not retried automatically. No version logic, bundle format, or existing artifact bytes change.
- ATB Go, Python, and TypeScript Mortise clients now accept both `custos.receipt.v1` (frozen legacy) and `custos.receipt.v2` (org-bound current) receipt versions, and reject unknown receipt versions. No bundle or wire format change.
- Publication is now serialized and refuses immutable-tag overwrites. `docker-publish.yml` uses `concurrency.group: docker-publish-<tag>` with `cancel-in-progress: false`, and before the build/push it inspects the immutable `vMAJOR.MINOR.PATCH` manifest and fails if it already exists (overwriting it requires a separate, explicitly approved operation); the mutable `vMAJOR.MINOR` tag is unchanged. The exact tag and post-push digest are logged. `release.yml` adds an `atb-release-<ref>` publish-job lock (its existing workflow-level build lock is preserved) and `skip_pypi`/`skip_npm` workflow_dispatch booleans, default `false`, so an operator can manually resume only a missing registry after verifying the exact version and hashes. Tag-triggered behaviour is unchanged when both remain `false`; no version logic, bundle format, or artifact bytes change.
- The npm release path now uses staged publishing with GitHub OIDC and npm 11.15.0 instead of a direct `npm publish`. The workflow stages the verified package for maintainer review and 2FA approval against a stage-only trusted publisher, so it no longer publishes the package publicly on its own. Package contents, tag, and version are unchanged.

- Added a manual-only, non-publishing hosted rehearsal workflow, `release-rehearsal.yml`, for the signed release-manifest hand-off. One dispatch builds release artefacts and the unsigned canonical manifest with a disposable in-run Ed25519 key and uploads them as workflow artefacts; a second dispatch resolves the source run with the production guard set substituted for dispatch metadata (branch for tag, `workflow_dispatch` for tag push, the rehearsal workflow path and build job name), retrieves the artefacts from that different run with the job token, verifies the detached base64 signature and every artefact hash with `atb-release verify --require-all-artefacts`, and proves rejection of an ineligible source run and a byte-modified artefact. The rehearsal runs under `contents: read` (plus `actions: read` for retrieval), enters no release environment, holds no registry credential or OIDC permission, performs no publication step, and never reads the release-gate variable. Production checks it deliberately leaves unexercised: the tag-push event check, tag-ref binding and revalidation, the release gate and gold-gate job requirement, the protected environments, offline founder signing with the retained key, registry preflights, and all publication steps. A release-contract test pins the workflow to manual-only, non-publishing, and the explicit guard substitutions. No release, bundle, SDK, or workflow-publication surface changes.

### Fixed
- Viewer Evidence status now reports an absent timestamp anchor as absent instead of failed, while a present but unverifiable anchor still reports failed. `ProfileReportSummary` and the investigation trust response add the additive `anchor_present` field; verifier status semantics are unchanged.
- Updated the pinned Go toolchain and builder images to Go 1.26.10 to address CVE-2026-111943 in `crypto/x509`; aligned CI, local validation, and support-matrix pins.
- Updated the web runtime Zod dependency to 4.6.7 to address the High severity [oversized-array validation memory exhaustion advisory](https://github.com/advisories/GHSA-mrhx-c7xc-m3w5).
- Signature verification recognises the exact original preimage when the signer inserted a single separator LF after an unterminated final input record. Newline-terminated inputs retain their full byte preimage; no arbitrary whitespace or extra blank lines are ignored. Existing signed output, signer calls, digest preimages, bundle hashes and formats are unchanged. This corrects reading of previously emitted signatures; older readers may still reject this input shape.
- Continuous capture (`atb intercept`) now correlates each `atb.exchange.complete` with its own request record per request, rather than through a session-global "last request" hash. Two requests that overlapped in one session (same thread key: connection, thread id, or `X-Session-Id`) could both reference the later request's record, misattributing the exchange — and its tool activity — to the wrong request during investigation. The committed request-record hash and the exchange start time are now carried per request, and the response reuses the session the request resolved to, so a body-derived thread key (for example `openai-thread:*`) no longer places the response in a different session than its request. The bundle schema and existing bundles are unchanged; only the recorded values of `request_event_id`, `session_id` (for body-derived thread keys) and `latency_ms` in newly captured exchanges are now correct.

- The TypeScript SDK's `Bundle.load` no longer treats a short `readSync` (fewer bytes than requested, but not EOF) as end of file and silently accept a truncated prefix of a valid NDJSON bundle. It now continues until a `0`-byte read or the `maxBytes + 1` bound, still reading in 64 KiB chunks so oversized input fails with `BundleResourceLimitError` without allocating the whole file. The chunk loop is exposed internally for tests covering 1-byte, 7-byte and 64 KiB − 1 reads, including a final NDJSON line split across reads. Accepted bundle bytes, load limits, error types and messages, and verification semantics are unchanged.
- One authoritative verdict now drives every verification consumer. `atb trust-report` text, Markdown and JSON (and the trust report embedded in compliance exports) use the same `verify` decision: blocking checks are added for signature, expected-evidence, snapshot and profile failures, so failed evidence can no longer render `PASS` or exit 0. Text/Markdown print `NOT EVALUATED` rather than `PASS` when no profile ran. Exit codes match `atb verify` (2 integrity/signature/commitment/snapshot, 3 profile-only, 0 pass/not-evaluated), and incident reports aggregate per-signature results (total, valid, all-valid, latest-valid, failed sequences) instead of describing a mixed bundle as simply valid.
- `atb trust-report --format json` now folds the verification verdict into its residual risk before projection, so a mixed-signature, expected-head or snapshot failure reports `residual_risk: "Critical"` with the same drivers as `atb verify`. The additive `residual_risk_drivers` array exposes `signature_failure`, `expected_evidence_mismatch` and `snapshot_mismatch`; the existing `residual_risk` string is unchanged.
- `atb verify --with-snapshot-check` is now part of the authoritative verdict and all output modes. A requested snapshot mismatch sets `pass:false`, `gate_result.pass:false`, a `critical_failures` entry of kind `snapshot_failure` with id `snapshot:<seq>`, residual-risk driver `snapshot_mismatch`, and exit 2; diagnostic JSON exposes structured `snapshot_failures` with sequences. `atb verify --remote` now applies `--with-snapshot-check`, `--strict-source-signatures`, `--expected-signer` and `--expected-head`, and rejects `--with-anchor`, `--roots` and `--corroboration-policy` up front as unsupported for downloaded streams.
- Machine-mode verification errors now share one contract. A missing or malformed bundle in either `--format json` or `--json` emits a `verify.report.v1` document with `pass:false`, `gate_result.pass:false`, a stable `error` object (`code`, `message`), empty failure/warning/note arrays and empty residual-risk drivers; human stderr is preserved. The legacy `verifyResult` error document is no longer used by the CLI.
- The investigation trust API now aggregates per-signature results. `signature_status` returns `verified` only when every recorded signature is valid, `partial` for a mixed bundle, and `failed` when none is valid; additive fields `signatures_total`, `signatures_valid`, `all_signatures_valid` and `latest_signature_valid` expose the counts, and the viewer labels a partial result explicitly.
- `verify.report.v1.schema.4` adds optional `latest_signature_valid`, `all_signatures_valid`, `snapshot_checked`, `snapshot_failures` and `error` fields. Existing field names and meanings are unchanged.
- `atb verify` now accepts `--expected-signer <base64-std Ed25519 public key>` and `--expected-head <64 lowercase hex>` for offline handover checks. With `--expected-signer`, at least one recorded signature must exist and every recorded signature must use the expected key; with `--expected-head`, the terminal record hash must equal the expected head. Any mismatch or missing signature exits 2 and takes precedence over profile failure (exit 3), while requested JSON output is still emitted. Both flags are rejected as user errors with `--dry-run`, `--schema`, or `--schema-out`.
- `atb verify` no longer reports PASS in its stable (`--format json`), diagnostic (`--json`), or text output when `--expected-signer` or `--expected-head` mismatches while the process already exits 2. The report body is updated using existing `verify.report.v1` fields (`pass` and `gate_result.pass` false, a `critical_failures` entry of kind `expected_evidence_mismatch`, `residual_risk.level` `Critical`), the diagnostic report adds `expected_evidence_failure`, and the text report prints an Expected Evidence section followed by `Verification: FAIL`; that fix did not require a schema change. `--expected-signer` currently accepts Ed25519 keys only, so P-256 and KMS signature records are rejected as a mismatch, and repeating either flag is a user error.
- `pkg/custody.Evaluate` now delegates to the same full evaluator path as `atb verify` (`verify.EvaluateBundle` followed by `ReportFromVerifyWithBundle`) and rejects unknown profile IDs with an error wrapping `verify.ErrProfileUnknown` instead of returning a report with no selected profile. The previously reported report divergence is not reachable through custody's current inputs: `verify.Verify` already delegates to `evaluateLoadedBundle`, and custody exposes no anchor, strict-source-signature, or corroboration options. No bundle, report-schema, or canonicalisation change.
- Python and TypeScript SDKs now reject determinable manifest versions above the supported maximum with a distinct `UnsupportedManifestVersionError`; this includes numeric fractions above the maximum and strings whose leading decimal-digit run exceeds it. Python/TypeScript verification now validates each record's recorded `seq` and `prev_hash` rather than overwriting them, and `atb verify` exits 2 if any recorded signature is invalid, not only the latest. Go was already authoritative for the manifest-version ceiling and per-record chain-field checks.
- `atb intercept` now binds its TCP listener synchronously before reporting success or printing proxy setup hints. A busy or invalid listen address returns exit code 3 (system error) with an error on stderr, without the stdout setup hints or a misleading "proxy listening" log. `Proxy.ListenAndServe` binds synchronously and shares the same serving path, and port 0 logs the actual bound address. No capture, bundle, or wire-format semantics change.

### Security
- Bundle signing bounds its initial single-open input read to the existing 512 MiB loader policy plus one detection byte and rejects an emitted signed bundle that would exceed the same policy before allocating the combined payload or writing output. Input over the read bound is rejected before parsing or signing; output over the bound is rejected after signature encoding. The emitted size is the original bytes, one separator LF only when the input is unterminated, the encoded signature record, and one final LF. Signed-output capacity arithmetic is checked before allocation. Accepted bundle bytes, signature digest preimages, newline framing, locking, and atomic-write behavior are unchanged; this does not bound separate signature-verification rereads or claim a process-wide memory ceiling.
- Custom capture `Handler` errors are no longer logged verbatim. A request handler receives sensitive request data (including the API key, headers and body), and a response handler receives response headers and body (the response API key is passed separately, not populated on `ResponseRecord`); handler error text could therefore embed sensitive content in the operator log. These errors now surface through this capture path as fixed, non-sensitive stage messages (`proxy: capture request handler failed` / `proxy: capture response handler failed`); the underlying error still propagates and remains reachable through `errors.Unwrap`.

- Added maintainer-only release-manifest signing. The new `cmd/atb-release` tool (built from source; not part of the public `atb` CLI) and `internal/release` generate and verify the canonical `atb.release.manifest.v1` manifest, which binds a stable version, exact 40-hex source commit, signer key id and DER SHA-256 fingerprint, and the sorted SHA-256 and size of each shipped artefact. The signed bytes are two-space-indented JSON in field order with a trailing newline, and the detached Ed25519 signature covers exactly those bytes with no domain prefix; the tool accepts a raw 64-byte signature or base64 text. `release/signers.json` (`atb.release.signers.v1`) pins the `atb-release-2026` public key and fingerprint `46f098a593e93b887f03551e39f5c5e1fafd058b1924d75afb1ebd05a5ab2b9f`, and a contract test pins both; the private key stays offline and no workflow reads it. `release.yml` now builds an unsigned `release-manifest.json` from exactly the artefacts it will publish, while its publish job requires `release_run_id` and `manifest_signature`, resolves a completed `Release` push run at the same commit whose validate, build, verify, and gold-gate jobs succeeded, verifies the signature, version, commit, and every artefact hash, and only then makes its first external write, the draft GitHub Release; PyPI and npm staging follow the same gate. `docker-publish.yml` requires the same inputs and verifies the full artefact set before Docker Hub login and the staging push, though the image digest is produced only by that push and is not bound pre-write. The Docker image is a separate build and is not bound by the manifest, which covers the release artefact set, not the evidence bundle or arbitrary assets added to the draft GitHub Release later. A tag push now skips the publish job entirely, so publication requires an explicit signed dispatch. The publish job also rejects a `release_run_id` equal to its own run before fetching any source-run metadata, and its source eligibility checks run unconditionally; the source run's `head_branch` must equal the release tag exactly, and absent, null, or empty branch metadata is rejected rather than skipping the check. This proves that the holder of the allowlisted key authorised those exact bytes; it does not prove build reproducibility, capture completeness, truth, identity, or correct behaviour, and a repository writer can still change the allowlist, so protected branches and tags plus out-of-band fingerprint pinning are the control. Publishing remains disabled: `RELEASE_GATE_ENABLED` and the protected environments are unchanged, and this change publishes nothing. No bundle format, canonicalisation, existing artefact bytes, or public `atb` CLI surface changes.
- Rebuilt the Go CLI and Docker builder on Go 1.26.11 to remediate CVE-2026-97054 / GO-2026-6859, a `net/http` HTTP/1 `MaxBytesReader`/`MaxBytesHandler` header race present in affected Go versions before 1.26.11. The toolchain pin now matches across `go.mod`, the `Makefile`, CI `setup-go`, scanner bootstrap, release checks, and documentation; the `golang:1.26.11-alpine` and `golang:1.26.11` builder images are digest-pinned, and the support-matrix gate now fails on drift in either image pin. No bundle format, wire identifier, or verification semantics change.
- Corrected `atb.profile.privileged_tool_action` (now profile schema version 2) to fail closed on approval timing and correlation. `ai.human.approval` remains warning-level, but when `ai.action.executed` is present it must precede that execution for the same `action_id` and record an `approved` outcome. Each execution requires a distinct approval; one approval cannot satisfy multiple executions with the same `action_id`, and reusing a correlated approval produces a critical `reused_correlated_event` failure. Missing or invalid timestamps, uncorrelated approvals, and approvals recorded only after execution now produce critical profile failures, so a historical bundle whose approval is recorded only after execution reports a critical profile failure rather than a hash failure. Ordering is established only from recorded RFC 3339 timestamps; bundle position and backdating are writer-controlled, and profile success does not prove independent human authorisation. Canonical event bytes and hashes are unchanged.
- Updated development-only web and TypeScript tooling dependencies for current Dependabot advisories: `minimatch` 11.0.10 is scoped to `@typescript-eslint/typescript-estree`, whose declared range is the vulnerable `^10.2.2`; ESLint's declared `minimatch` 3.1.x stays in place. Also `follow-redirects` 1.16.2, `qs` 6.17.1, and `systeminformation` 5.33.19. The same web lockfile update moves `joi` from 18.2.9 to 18.3.2 for GHSA-4528-x5fx-h6hg, which `npm audit` reported and Dependabot had not yet opened. These packages are installed by lint, test, or browser-test tooling. The Go CLI, bundle format, and embedded viewer runtime do not import them.
- Removed Black from the Python SDK development extra. CI formatting and linting remain Ruff. GHSA-cg8m-r9f2-5wm2 concerns Black's bundled GitHub Action when `use_pyproject` is enabled, not standalone `black` CLI use, and this repository does not use that Action. The advisory-fixed package, Black 26.10.1, requires Python >=3.10 and reformats `sdk/python/atb/pageindex.py` in a way Ruff 0.16.1 rejects, so upgrading the pin would change the enforced formatting contract.

- `atb view` no longer prints the session token to routine startup output. The startup message and tamper warning now show a credential-free display address, while error paths no longer expose the token; the token is delivered only through the auto-opened browser launch URL (fragment) or, when the operator explicitly requests manual access with the new `--print-session-url` flag, in the printed credential-bearing URL. A token still passed to the OS browser launcher (`open`/`xdg-open`/`rundll32`) is briefly visible to same-user process inspection on the local machine. API authentication, the URL-fragment delivery model, and `--session-token` behaviour are otherwise unchanged.

### Removed
- Removed the presentation-only role selector from `/view`; it had no visible presentation or authorisation effect.

## [v1.18.1] - 2026-10-10

### Fixed
- Continuous capture (`atb intercept`) now journals every derived observation for an exchange even when an earlier evidence commit fails. Previously a bundle-save failure (permission or disk) during a multi-event exchange returned on the first append error, so `atb.exchange.complete`, `atb.tool.call` and `ai.action.error` were never journalled; after restart the recovered state reported `healthy` with the tool evidence silently dropped. The observations are now durable, recoverable backlog and replay exactly once.
- A journal write/fsync failure that leaves no torn tail (a zero-byte write or a lost fsync) now records a best-effort durable degradation marker beside the journal, so `atb capture status` and `atb capture handoff` normally report `degraded` with `known_gap = true` instead of `healthy` over a dropped observation. The marker shares the journal's storage, so if that storage cannot accept any write (for example total exhaustion), offline disclosure cannot be guaranteed and the live process still degrades. A rejected oversized entry is recorded the same way while the journal remains usable. A stale session request hash is cleared when a request commit fails, so `atb.exchange.complete` cannot reference a stale or non-existent request record. No canonical evidence or existing-bundle bytes change.

### Security
- Bumped `golang.org/x/net` from v0.58.0 to v0.60.0 (CVE-2026-78669, HIGH: HTTP/2 denial of service) and the coupled `golang.org/x/crypto`, `x/sync`, `x/sys` and `x/text` transitive dependencies in the root and tools modules; regenerated `THIRD_PARTY_NOTICES`.
- Bumped the pinned Go toolchain from 1.26.7 to 1.26.9 to remediate net/http denial-of-service CVEs in the Go 1.26.7 standard library (CVE-2026-78667, CVE-2026-78669) across the CLI, released binaries and the Docker builder image.

## [v1.18.0] - 2026-10-07

### Added
- First continuous-capture vertical slice on `atb intercept`. Intercept now runs an explicit commit protocol: each observed event is durably journalled (`internal/capturejournal`, append-only NDJSON under `<bundle-dir>/.atb/capture/`, fsync per entry, hash-chained), then materialised as live ATB evidence (`AcquisitionInfo.Mode = "live"`) on a manifest-v3 bundle, then the acquisition checkpoint is bound to the committed bundle head, and only then is the journal position committed. A crash between the durable journal append and the evidence commit cannot silently lose the observation: startup recovery replays durable-but-uncommitted entries idempotently (keyed by observation identity and representation digest). `atb intercept --source-incarnation <token>` establishes the source incarnation; a token that differs from the checkpoint's incarnation, a changed adapter version, a corrupt/ahead/foreign checkpoint, or interior journal corruption all fail closed. `atb capture status [--bundle <path>]` reports offline continuity state (journal backlog, last observation, last durable commit, known/possible-unknown gaps) while explicitly separating process health from capture continuity, and `atb capture handoff [--bundle <path>] [--seq <n>]` emits a portable, Mortise-independent incident handoff carrying the exact evidence identity and the capture limitations. The journal and checkpoint are operational state, not evidence. Existing bundle formats are unchanged; intercept now emits manifest-v3 bundles whose acquisition envelope is hashed as before, so no encoding or existing-bundle bytes change.

### Security
- Hardened the Python release/publishing toolchain: regenerated `sdk/python/requirements-release.txt` so `urllib3` advances from `2.7.0` to `2.8.0`, remediating `PYSEC-2026-4175`, `PYSEC-2026-4176`, and `PYSEC-2026-4177` (all fixed in `2.8.0`). This is release-tooling/supply-chain hardening; it does not change the SDK runtime dependency graph or any product behaviour.
- Added a pinned `pip-audit` dependency gate (`scripts/pip-audit-gate.sh`, `pip-audit==2.10.1`) that audits the release-tooling lock, the SDK runtime dependency graph (`sdk/python/requirements-runtime.txt`, compiled from `pyproject.toml`), and the security-tooling lock itself, with `--no-deps --strict`, and fails closed (exit `2`) if the tool is unavailable. It is additive to the existing Bandit source scan, which is unchanged. The runtime lock is pinned at the audit interpreter (3.11) because pip-audit requires Python 3.10+ and skips marker-guarded entries; the Python 3.9 install path is proven by the "Python 3.9 Runtime Compatibility" job.

- Capture secret boundary: the unresolved-identity fallback no longer derives an actor label from credential material. `identity.FallbackDisplayName` previously returned `api-key:<last-4>`, writing a partial credential into `actor.display_name`/`actor_id` in captured bundles, collector logs, exports, and the Mortise handoff. It now returns the constant sentinel `unresolved` (never derived from the key), and `identity.IsUnresolvedDisplayName` recognises both the sentinel and the legacy `api-key:` form so historic bundles remain inspectable. Operators that need to correlate events from the same unresolved key must derive a separate, non-secret identity. No canonical evidence bytes change for events that already carried an explicit identity mapping.

### Changed
- ATB viewer investigation shell (UX1-A): the seven investigation surfaces are now presented as a grouped, keyboard-complete navigation (Run → Findings → Timeline → Context → Relationships → Evidence → Evidence status) beneath an evidence-object identity header that states the object, its recorded-record count and the active surface without fabricating a run/session identity. Investigation location is encoded in the URL (`?surface=<slug>&seq=<n>`) so Back/Forward and direct deep links restore continuity; `?focus=` still resolves the referenced record, and the `#session=` token stays in the fragment and is never copied into the query string or navigation state.
- Coverage is presented as a deterministic state rather than a score: a selected profile's recorded grade, or "Not assessed", or "Unavailable while integrity is invalid". A broken hash chain is an integrity failure and is no longer relabelled as "untrusted" coverage; no numeric coverage/confidence/trust value is rendered. Integrity, coverage and corroboration remain distinct.
- Timeline rows omit raw digests at orientation; search still matches the full hash, and the full hash and canonical record remain available through the Evidence surface and the selected-record inspector (progressive disclosure). No new score is introduced.
- UX1-B evidence-workbench hierarchy: the verification banner now leads with an L1 integrity summary (verified / integrity check failed), shows the recorded-event count, and keeps the head hash behind an `Integrity details` disclosure rather than showing a raw hash at orientation; object identity stays in the identity header, avoiding duplication. A failed hash-chain check is described as an integrity-check failure, not as evidence of tampering, cause or intent.
- Timeline and Evidence now serve distinct jobs: Timeline is a recorded-sequence view whose inspector is a record summary with previous/next movement and a route to exact evidence, while Evidence keeps the canonical forensic inspector (hashes, identifiers, canonical record).
- Evidence status gains scan hierarchy headings (`Assurance questions`, `Verification metadata`) without weakening the separation of integrity, coverage, corroboration, signature, anchor, custody and canonicalisation.
- Context's not-recorded state is more compact and actionable (follow the timeline / open related evidence) while preserving "absent recorded context does not prove retrieval did not occur".
- Relationships rows show the recorded event label alongside the source/target sequence links.
- The investigation overview now exposes the bundle head hash as stable, content-addressed evidential identity, and the identity header shows it alongside the bundle path (a locator that can be reused or moved, not an identity). The record inspector's pretty-printed projection is relabelled `Rendered record (projection)` and states explicitly that it is not the canonical event bytes used for hashing and that revealed fields reflect a privacy-reveal overlay. No canonical evidence bytes change.
- Accessibility and history refinements: the navigation finding count is announced via `aria-describedby`; within-surface record selection uses `replaceState` so Back leaves the surface rather than replaying selections; re-selecting the active surface (including from the command palette) is a no-op; the skip link no longer alters the `#session` fragment; malformed `?surface=` links are reported honestly instead of silently falling back to Run; and a session-scope reset clears stale presentation params while preserving the `?focus=` evidence locator.

### Fixed
- Acquisition continuity correctness (chatlog/OTel import). A checkpoint is now bound to the committed bundle head hash and record count **after** the bundle has been durably saved, and continuation fails closed with `ErrCheckpointBundleMismatch` if the loaded bundle head no longer matches, instead of silently resuming as if the checkpoint described the current evidence. Legacy checkpoints with no binding are still accepted. Checkpoint writes are now durable (unique temp file, fsync, atomic rename, parent-directory fsync) instead of a shared `path + ".tmp"` write. The library `ImportChatlog`/`ImportOTel` now deduplicate a re-import when the caller sets `Continue` without `Reconcile`, matching the CLI; previously only the CLI forced reconcile and the library re-appended duplicate evidence. Checkpoint state remains operational, not evidence; no canonical event or bundle bytes change.
- Regenerated `THIRD_PARTY_NOTICES` so it matches a clean `npm ci`; the committed file listed an extraneous `immer@10.2.0` that no lockfile declares, which made `make check-notices` fail in a fresh checkout.
- Hardened `?surface`/`from` parsing against prototype-key query values (e.g. `surface=constructor`) and prevented the skip link from destroying the session-token fragment.
- Bounded the viewer's hash-chain failure wording: the failure state now reads `Integrity check failed` (static viewer wall and verification banner) instead of `TAMPER DETECTED`, so a failed verification is not presented as evidence of tampering, intent or cause. The verification banner keeps the head hash and raw verifier output behind `Integrity details`.
- Acquisition continuity hardening (chatlog/OTel import). Checkpoints now record the adapter version and an optional, opaque source-incarnation token, and `Checkpoint.Validate` fails closed with `ErrCheckpointAdapterMismatch` or `ErrCheckpointIncarnationMismatch` when a continuation presents a different adapter version or a different incarnation of the logical source (empty/legacy values remain accepted). This prevents two same-named source instances from silently resuming one another's checkpoint. Reconciliation now suppresses an identical source record repeated within a single import pass (idempotent replay) instead of appending it twice, while a changed representation of the same identity within one pass surfaces one `source_record_changed` finding. `ImportResult.SkippedRecords` now counts records the mapper deliberately dropped (e.g. chatlog system turns, untranslatable OTel spans) in addition to unchanged records, so silent omission is visible. The CLI snapshot path now re-binds the acquisition checkpoint to the post-snapshot bundle head, so `import --snapshot` followed by `import --continue` no longer fails closed against a stale binding. Checkpoint state remains operational, not evidence.
- The agent `/healthz` endpoint no longer reports unconditional `ok`: it returns `503` with `status:"degraded"` and the last durability error when the bundle manager has observed a failed append/save/close since start, so process health is not presented as evidence that capture is working.
- Extended bounded verification wording to the verifier and signing error primitives and the OpenAPI error contract: a failing hash chain now reports `record hash mismatch`, and a failing signature reports `signature does not match bundle bytes`, instead of `tamper detected`; OpenAPI `403` descriptions now state the bounded reason (bundle not verified, or insufficient role) instead of `tamper detected`. A failed hash-chain or signature check establishes a mismatch, not a cause or intent. The `ErrTamper` sentinel's name and its `errors.Is` matching are unchanged; only its message text changed.

## [v1.17.0] - 2026-10-05

### Added
- Versioned ATB semantic evidence locators
  (`atb://evidence/1/<bundle_head_hash>?seq=<event_sequence>[&record=<record_hash>]`),
  a stable reference to one evidence record independent of ATB's file paths and UI
  routes. Added `atb view --focus '<locator>'`, a `GET /api/v1/bundle/locate` viewer
  endpoint, and stable viewer record focusing. Locators identify evidence; they do
  not verify integrity, grant authority, or imply approval. No canonical event or
  bundle schema changes and no golden-vector changes.
- Acquisition continuity for `atb import chatlog` and `atb import otel`: retrospective source provenance (`mode`, `source_system`, `source_record_id`, `source_timestamp`, `acquired_at`, `source_digest`, `adapter`, `adapter_version`, optional checkpoint), checkpoint persistence and validation (`--checkpoint`, `--continue`), and reconciliation of re-imports (`--reconcile`) into NEW / UNCHANGED / CHANGED / UNKNOWN.
- A bounded `atb.acquisition.finding` event (`source_record_changed`) recorded once per changed source record when a re-import observes the same source identity with a different source digest. The event is registered in the generated `event.v1` bindings and the frozen schema checksum is advanced deliberately.
- Documented the chatlog source-digest contract (exchange granularity, exact bytes digested, encoding, join, field inclusion, and equality/inequality meaning) in `docs/integrations/chatlog-import.md`, and distinguished source change from tampering in `docs/verification-meaning.md`.

### Fixed
- The normative `schemas/event.v1.json` canonical envelope now declares the optional top-level `acquisition` field that the Go runtime already serialises and canonically hashes for imported/captured events. This is a schema-representation correction: it does **not** change the canonical bytes or hash of any event that does not carry `acquisition`, and events that do carry it are hashed exactly as before. (The field is itself a canonical-hash input — introducing it changed the hashes of *new* acquisition-bearing bundles, which is why those bundles now declare manifest v3; see Changed below.) The frozen schema checksum is advanced deliberately. `docs/specification/bundle-v1.md` (envelope table, canonical hash-input field table, and schema-evolution list) and `docs/specification/events.md` now list `acquisition` alongside the other optional envelope fields.

### Changed
- `atb import chatlog` and `atb import otel` now create new bundles that declare **manifest version 3**, the acquisition-aware canonical profile. The `acquisition` envelope is part of the canonical hash input, so an unversioned acquisition-bearing bundle could be silently mis-hashed by a reader that predates the field, producing a spurious tamper report. Declaring v3 makes that failure loud: a reader whose `ManifestVersionMax` is below 3 rejects the bundle with `ErrMalformed` ("requires a newer version of atb") instead of dropping the field. `ManifestVersionMax` is now 3; the default writer for non-acquisition bundles remains v1. Reconciling an acquisition-bearing import onto an existing pre-v3 bundle is refused only when it would actually append a record (re-import into a new bundle) rather than producing a mixed-version chain; a re-import that reconciles every source record as UNCHANGED writes nothing and is accepted. New golden-corpus vector added for the acquisition canonical form.
- A chatlog source record is identified at exchange granularity (the request that opened the exchange) rather than per source line or derived event. A request/response exchange therefore reconciles as one record: an unchanged re-import appends no duplicate evidence, and a changed exchange yields exactly one finding.
- `atb import chatlog` and `atb import otel` with `--reconcile`/`--continue` now verify the existing bundle's hash chain first and fail explicitly if it is invalid, rather than reconciling onto an unverified chain. Plain imports are unchanged.

### Security
- Bumped the web UI's `next` dependency from `16.3.3` to `16.3.8`, remediating the critical `next/og` ImageResponse remote-code-execution advisory (`GHSA-vcvr-r3jv-pc5j`).
- Added an `axios` override (`1.20.0`) to remediate the high-severity Axios advisory cluster (including `GHSA-m8m8-qj5v-23w3`), which is reached transitively through the `start-server-and-test` → `wait-on` development dependency.
- Changed the Node dependency security gate to a two-signal model (see `docs/maintainers/security-gate-policy.md`): production/runtime dependencies remain release-blocking at HIGH/CRITICAL (`npm audit --omit=dev`, fail-closed), while the full dependency tree is still audited and its advisories are printed for visibility. Audit execution failures fail closed; the npm exit code is not trusted as the sole signal. This is a gate-scope policy, not a suppression — no advisory is ignored, downgraded, or whitelisted.
- Known outstanding and tracked: the `braces` stack-exhaustion advisory (`GHSA-vfj7-8cjw-p6xm`, affected range `<=3.0.3`) has no fixed release upstream; it cascades to `micromatch`, `fast-glob`, `chokidar`, `tailwindcss`, and `eslint-config-next`. Every affected path is a development/build dependency and absent from the production tree (`npm audit --omit=dev` reports zero vulnerabilities), so it is visible but not release-blocking under the policy above. It remains tracked and must be re-checked when upstream publishes a fix.

## [v1.16.0] - 2026-09-03

### Changed
- Documentation now matches the shipped `data_export` profile (`data.export.*` as the critical path), `verify.report.v1.schema.3` as the current custody schema, and `residual_risk` as an object on `atb verify --format json`.
- `coverage_score` is omitted when the hash chain is invalid; `cas_score` remains `0` on integrity failure.
- MCP initialize/`server/discover` advertise only `2024-11-05` until modern protocol fields exist. RAG retrieval records a query digest by default.
- OTel `atb.event_type` is an allowlisted hint, not a taxonomy authority.
- View Context is labelled evidence, not “supplied to model”; coverage percentages are hidden when the chain is invalid; Relationships is table-first.
- Investigation View is the shipped surface: Incident-first, three-question Trust, findings sequences open Evidence, and the command palette traps focus.
- View and the public landing page now share a restrained forensic visual grammar, explicit loading/empty/error states, accessible navigation labels, and a stable Incident → Findings → Timeline → Context → Relationships → Evidence → Trust sequence.
- The public quickstart now distinguishes the local v1.16.0 candidate from the independently published Python and TypeScript registry versions.
- OpenAPI `info.version` is `1.16.0`. `pkg/api/v1` is documented as the local viewer HTTP API, not a product SDK.
- MCP docs state the shipped handshake is `2024-11-05` and do not claim MCP `2026-07-28` completeness.
- Historical changelog entries that describe `custosd` HTTP refer to a removed in-repo daemon. Current optional custody is the Mortise client; the receipt wire identifier remains `custos.receipt.v1`.
- Text help lists `atb intercept`. `atb serve` and `atb identity` remain compatibility commands, not the public product surface.

### Removed
- Unused Python packaging glob `atb_cli_stub*`.
- Unmounted health-score, dashboard-stat, anomaly, legacy timeline, and duplicate compliance panel experiments, together with their stale browser specs.

### Security
- Agent bundle access is confined to the configured bundle root, including symlink escape checks.
- The agent server revalidates loopback binding at startup even when configuration validation is bypassed by an in-process caller.
- Short fallback API keys are fully redacted rather than partially disclosed.

## [v1.15.4] - 2026-08-30

### Fixed
- Multi-architecture Docker builds now compile the ATB executable for the requested target architecture, correcting arm64 images without changing ATB evidence semantics.

## [v1.15.3] - 2026-08-29

### Added
- The local intercept proxy now enforces a configurable per-body limit and a fixed bounded aggregate in-flight memory budget. Rejected or incomplete exchanges emit privacy-safe `atb.capture.rejected` evidence; the additive event is registered in the checked, generated `event.v1` bindings and the frozen schema checksum is advanced deliberately.

### Changed
- Bundle readers now enforce cross-language defaults of 16 MiB per record,
  512 MiB total input, and one million non-empty records. The bundle format and
  canonical hashes are unchanged; files above the new process-safety defaults
  may require splitting at a session boundary before loading.
- PageIndex is now an explicit Python SDK extra instead of pulling its OpenAI
  and Pydantic dependency graph into every default installation.
- CI, release, Docker, Python, npm, and security-scanner inputs are reproducibly pinned; release workflows validate source/tag/image version parity and refuse registry publication states that could appear falsely green.
- Clean-machine release checks now provision their cross-language Python environment before Go parity tests, pin the static web export to webpack, and reject local Trivy or gosec binaries whose versions differ from the release gate.
- CI validates workflow scripts with pinned actionlint and uses array-safe package, process and multi-architecture digest handling.
- The local viewer now scopes query caches by bundle and a non-secret session-token fingerprint, removes prior-scope data on credential changes, and uses accessible session controls and semantic theme tokens.
- Go builds and workflows require Go 1.26.7, the latest patched release on the project's 1.26 line. High-severity Go, web, and TypeScript dependency advisories are remediated, and Trivy is pinned to 0.73.0.
- Current documentation now uses one evidence-led ATB/Tenon/Mortise product model, distinguishes independent Go/Python/TypeScript implementations, and separates the tagged source baseline from GitHub and registry publication state.

### Security
- Viewer API authentication fails closed when neither a valid session token nor configured JWT authorizes the request, and `atb view` refuses non-loopback binds.
- Proxy header evidence uses a conservative allowlist instead of a secret-header denylist. Local MITM CA keys must be owner-only on Unix, and guidance limits CA trust to the captured process.
- `govulncheck` fails on every reported vulnerability, RFC 3161 responses are capped at 4 MiB, OIDC key-miss refreshes are time-bounded, and raw proxy-body capture emits an explicit sensitive-content warning.

### Fixed
- Packed TypeScript declarations no longer require Node ambient types: the public signing input is `string | Uint8Array`, and the package build includes a consumer declaration gate with `types: []`.
- Ordinary single-bundle viewer mode indexes only the explicitly selected bundle, so damaged sibling `.atb` files cannot suppress the intact session finding; explicit `--sessions` aggregation is unchanged.
- The viewer now describes `tool_without_approval` as no matching earlier approval in captured evidence and explicitly states that this does not prove approval did not occur elsewhere.
- Selected default-family events meet strict colour-contrast requirements, with the standard Firefox accessibility fixture covering that state.

## [v1.15.2] - 2026-07-08

### Fixed
- The gosec Docker fallback in `make security-scan` now uses a non-login shell, so the Gold Release Gate passes on runners without gosec installed (`sh -lc` sourced `/etc/profile` inside `golang:1.26.4` and dropped `/usr/local/go/bin` from PATH). This blocked the v1.15.1 release pipeline at its gate stage; v1.15.1 remains tagged but unpublished, superseded by this release. The canonical event contract is unchanged.

## [v1.15.1] - 2026-07-01

### Added
- Python and TypeScript SDKs now provide optional, authenticated Mortise clients for non-persisting bundle verification, custody ingest, pinned-key receipt verification, and reverse lookup.
- `atb compliance pack --mortise-endpoint` lodges the authoritative bundle and includes the complete signed receipt at `mortise/receipt.json` under manifest and checksum coverage.

### Changed
- The Gold Release Gate is now reproducible and blocking: generated Go/Python/TypeScript event bindings, the frozen `event.v1` contract hash, race detection, 80% aggregate Go coverage, production viewer builds, live authenticated Firefox E2E, accessibility, Trivy, gosec, and npm audits must all pass.
- Release publication now keeps the GitHub Release in draft until verified CLI, Python, npm, web, SBOM, checksums, and signed provenance evidence are attached and registry publication succeeds.
- CLI, Python, TypeScript, web, package-lock, runtime, README, and supported-security-release markers are aligned to `1.15.1` and checked by the local hygiene gate.
- Mortise is now an explicit separate-repository boundary: the obsolete in-repo custody daemon scaffold is removed, internal client/conformance paths use Mortise naming, and `--mortise`, `--mortise-endpoint`, and `ATB_MORTISE_TOKEN` are canonical. Custos spellings remain deprecated compatibility aliases; `custos.receipt.v1` remains the frozen historical wire identifier.

### Fixed
- Dashboard muted text now meets the WCAG colour-contrast threshold. v1.15.1 supersedes the signed v1.15.0 gated baseline; the canonical event contract is unchanged.
- Proxy shutdown and session finalisation no longer race, and mutation commands return JSON through their configured writers rather than bypassing callers.
- OIDC key refresh stops with its lifecycle context; TSA and browser-launch URLs are validated; sensitive generated files use private permissions; and S3 response-close failures are propagated without losing the HTTP error classification.

## [v1.15.0] - 2026-06-17

### Added
- Optional digest-only reviewer identity evidence for policy, action, approval, and override events across Go, Python, and TypeScript. Verify, trust, incident, and compliance reports label it as caller-provided and not independently verified by ATB.
- Deterministic offline `atb compliance pack` export with the authoritative bundle, `verify.report.v1`, trust reports, CAS and obligation results, incident artifacts, EU AI Act/profile mappings, checksums, and relevant retention operations.
- Retention audit events for policy set/change, local archive completion, and accepted S3 Object Lock requests, recorded in the separate `.atb/operations.atb` hash chain.
- Offline Python agent-incident demo covering a denied policy decision, unapproved tool call, failed action, reviewer override, verification, trust reporting, and incident reconstruction.

### Changed
- The `verify.report.v1` JSON Schema file revision advanced to `.schema.2` for the additive optional `reviewer_identities` field. The consumer contract is unchanged: `report_version` stays `verify.report.v1` and every existing field keeps its name and meaning. See [VERSIONING.md](VERSIONING.md).
- Viewer event families and labels now surface capture, action failure, human oversight, reviewer identity, and retention events more clearly.
- Laptop guidance now explains proxy CA scoping, clients that bypass `HTTPS_PROXY`, `capture run` environment behavior, and the complete local incident-review flow.
- EU AI Act, security, public-surface, profiles, roadmap, and SDK documentation now describe the Article 12, Article 14, retention, and compliance-pack trust boundaries consistently.

### Fixed
- Revealing a masked field in `atb view` no longer writes to the authoritative bundle. Reveal audit events are recorded in a separate `<bundle>.reveals` sidecar with its own hash chain, bound to the source bundle by id and chain head. Inspecting evidence no longer changes it. The sidecar verifies independently with `atb verify`.
- The Custos push path now conforms to the Custos ingest API. `atb intercept --custos` and `atb incident export --custos-endpoint` post the completed bundle to `POST /ingest` and surface the signed receipt; the previous client targeted a non-existent `/bundle` endpoint and pushed per-event or zip payloads that Custos does not accept. `atb compliance pack` is now local-only (`--out`); custody of the bundle is via incident export or intercept.
- Release publication now preflights signing on a temporary bundle copy, then signs and verifies the retained evidence only after all capture steps. This prevents a post-signature capture append from invalidating the retained byte-level signature.
- CodeQL continues to run local analysis when the repository is private but skips SARIF upload when GitHub code scanning is unavailable; public repositories continue to upload results.

## [v1.14.5] - 2026-06-13

### Changed
- Consolidated human-facing documentation around `docs/README.md`, merged capture and incident-forensics guides, moved maintainer invariants into `CONTRIBUTING.md`, and removed stale duplicate guidance.
- Compliance exports now fall back to the consolidated compliance mapping when a removed format-specific document is unavailable, and record that fallback as a manifest warning.

### Fixed
- Release publication now validates, signs, and verifies its ATB evidence bundle before publishing externally. npm retries detect an already-published exact package version instead of attempting an immutable-version republish.
- Pinned transitive esbuild tooling to `0.28.1`, addressing `GHSA-gv7w-rqvm-qjhr` and `GHSA-g7r4-m6w7-qqqr`; the TypeScript SDK audit, build, typecheck, and test suite pass with the patched version.

## [v1.14.4] - 2026-06-13

### Fixed
- `atb intercept` shutdown now finalises sessions once: listener graceful shutdown runs before a single `CloseAll`, removing the duplicate close path on Ctrl-C/SIGTERM that could skip `atb.session.close` and Custos auto-push.
- Session index and `atb incident list` no longer infer `atb.profile.background_automation` for generic proxy-only traffic; background automation is inferred only when `ai.job.*` events are present.
- Evidence pack Markdown governance section renders as separate lines (fixed variadic `Fprintln` misuse).
- README and CISO acceptance guide soften operator-trust and CAS-grade claims to match never-claims boundaries.
- Incident forensics guide example output matches the unsigned shipped fixture unless §2 signing was performed.
- Stable verifier JSON now includes an `integrity_failure` entry in `critical_failures` when hash-chain verification fails, including the verifier's diagnostic detail.
- Cross-SDK integration tests discover the repository root from their source path instead of embedding a maintainer-specific absolute path.
- Security support and ATB/Custos integration-baseline documentation now name the current supported releases.

## [v1.14.3] - 2026-06-13

### Fixed
- `atb intercept` startup hints and help text now describe the working capture flow. The proxy is an HTTPS forward proxy (clients set `HTTPS_PROXY` and trust the local capture CA — `SSL_CERT_FILE` for Python, `NODE_EXTRA_CA_CERTS` for Node.js; the CA path comes from the proxy's default CA location and is printed at startup). The previous hints suggested `OPENAI_BASE_URL`/`ANTHROPIC_BASE_URL` path overrides (`http://localhost:<port>/openai`) that the proxy has never routed — such requests were rejected with `403 host not allowed`. Tests now assert no base-URL claim can return to the hints or help output.
- `docs/guides/agent-incident-forensics.md` capture section aligned to the same forward-proxy flow, with the target-allowlist boundary stated (only `--target` hosts are intercepted; other CONNECT requests are refused) and a daily capture-ritual subsection covering dated session bundles under `~/.atb/sessions/` and keeping captured bundles out of version control.

## [v1.14.2] - 2026-06-11

### Added
- `atb intercept --custos` now authenticates auto-pushes: when `ATB_CUSTOS_TOKEN` is set in the environment, every bundle POST to the Custos ingest endpoint carries it as an `Authorization: Bearer` header, so token-guarded `custos-ingestd` deployments work directly (previously the push was always unauthenticated). The token is read from the environment rather than a flag so it never lands in shell history or process listings; startup output states whether auth is attached.
- EU AI Act Article 12 logging is now enforced across every **automatic capture surface**: the SDK capture wrappers (`wrap_openai`/`wrap_anthropic` in Python, `wrapOpenAI`/`wrapAnthropic` in TypeScript) record the `atb.capture.scope` boundary attestation at wrap time — once per recorder — exactly as the intercept proxy has done at startup. `capture_mode` derives from the privacy mode (`off` → `raw`, `hash`/`redact` → `digest`) and `out_of_scope` states the wrapper's documented blind spots (streaming, non-chat endpoints, out-of-wrapper calls). Auto-capture bundles are now self-describing about what the recorder could and could not see. Completes the "Enforce EU AI Act Article 12 logging in automatic capture path" roadmap item.

### Changed
- `go install github.com/pcguest/atb/cmd/atb@latest` now works without build tags: a placeholder asset is committed under `web/out/`, so the default embed compiles from the module proxy. Install docs drop the `-tags noembed` workaround; a `go install` build still serves the minimal install-guidance page for `atb view` (build from a checkout with `make build` for the full review UI).
- `ai.job.step` criticality corrected from `critical` to `required` in the event registry (`schemas/event.v1.json`, generated constants, `docs/specification/events.md`). The `background_automation` verifier has never required it — `docs/evidence/profiles.md` and the spec already documented it as warning-level evidence — so the registry now matches shipped verification behaviour. No verifier behaviour change.

### Removed
- Three event types that were defined but never emitted by any runtime (Go, Python, or TypeScript) are cut from the event registry, schema catalogue, generated constants, and viewer labels: `atb.bundle.pushed` (its design conflicts with WORM custody — appending after push would change the bundle after the immutable copy; `atb push` has never emitted it), `ai.override.requested` (zero emitters; the human-override workflow records `ai.human.approval`), and `snapshot.build` (tooling marker, never emitted). Old bundles containing these types still chain-verify — event types are an open namespace and unknown types are not rejected; the types simply no longer appear in the documented registry. The overlapping `atb.human.override`/`atb.human.approval` family merge is deferred to a deliberate schema-version bump.

## [v1.14.1] - 2026-06-10

### Added
- `pkg/jcs`: public wrapper exposing ATB's RFC 8785 (JCS) canonicalisation (`Marshal` / `MarshalRaw`, delegating to the golden-tested `internal/canonicalize`). Downstream custody layers — specifically the Custos transparency log, whose Merkle leaf preimage is the RFC 8785 canonical receipt — can now reuse ATB's canonical form instead of reimplementing RFC 8785 and risking silent divergence. No behaviour change to ATB itself.

## [v1.14.0] - 2026-06-08

### Added
- SDK capture adapters for the **direct OpenAI and Anthropic clients** — `wrapOpenAI` / `wrapAnthropic` (TypeScript, `sdk-capture.ts`) and `wrap_openai` / `wrap_anthropic` (Python, `atb.sdk_capture`). Unlike LangChain or the Vercel AI SDK, the first-party `openai`/`anthropic` clients expose no callback hook, so the adapter wraps the bound `chat.completions.create` / `messages.create` method: it records the request, calls through to the real SDK, records the response (text, token usage, finish/stop reason, and any tool calls) or the error, and returns the untouched value. Opt-in and privacy-moded (`off`/`hash`/`redact`), profile-bound (emits the `ai.request.received` → `ai.model.invoked` → `ai.model.output` triplet alongside `ai.llm.call`), and **optional-dependency** — no hard import of the provider SDKs, so the adapters type-check and test against plain fakes. All emission delegates to the existing recorders (`atbMiddleware` / `ATBCallbackHandler`); the new code only maps each SDK's request/response shape, adding no second emit path. **Documented blind spots:** streaming responses (`stream: true`) raise rather than silently under-capture (use `atb intercept` for token-level streaming capture), and only the chat/messages create call is instrumented (embeddings/files/other endpoints pass through unrecorded).
- Viewer polish (ported from `private/demo-prep`): hash truncation with click-to-copy (`HashValue` / `lib/hash-display.ts`), a warning that revealing a masked field appends a `privacy.reveal` event to the bundle, role-aware friendly event labels in the timeline (`lib/event-labels.ts`), and CAS sub-score definitions surfaced as tooltips (`lib/cas-subscores.ts`).
- `custosd`: end-to-end custody test (`TestE2EIngestAttestationAndDigestLookup`) drives the **real daemon routing** (`newMux`) with a real ATB-produced fixture bundle through the full path a submission takes — `POST /ingest` → `201` receipt → `GET /receipts/{id}/attestation` (verifies valid) → `GET /receipts/by-hash` (finds the receipt by its bundle hash) → `GET /receipts/{id}`. Skips gracefully when the profile fixture has not been generated. Proves the wire contract `atb intercept --custos` relies on, exactly as a client sees it.
- `custosd`: `GET /receipts/by-hash?bundle_hash=<hash>` surfaces the new receipt + digest registry over HTTP — the digest-keyed reverse lookup (returns every receipt custodying a given bundle hash, `{bundle_hash, count, receipts}`). Receipt IDs are content-addressed, so an auditor holding a bundle's chain-head hash rather than its receipt ID can still find its custody receipts. Auth-gated like `GET /receipts`; the registry is rebuilt from the durable receipt store per request (a production custodian would maintain the index incrementally). Registered as an exact route so it is not shadowed by the `/receipts/{id}` subtree.
- `custos/registry`: implements the **receipt + digest registry** ([optional custody integration](docs/integrations/mortise.md)), replacing the previously stub-only package. `InMemoryRegistry` indexes ingested receipts by receipt ID **and by bundle hash**, providing the reverse, digest-keyed lookup the receipt store lacks — an auditor holding a bundle's hash (not its content-addressed receipt ID) can ask "which receipts custody this bundle?" (`FindByBundleHash`). `Register` is an idempotent upsert keyed by receipt ID and never mutates receipt content (receipts stay immutable custody records); `Build(ctx, store)` pre-populates the index from any receipt store at daemon startup. Concurrency-safe, deterministic ordering (submitted-time then receipt ID), context-cancellation honoured. The package was formerly a tool-signature scaffold; that concept remains deferred.
- Viewer `/sessions` route now **mounts** the cross-bundle session index (`SessionList`) and the schema contract-health view (`SchemaStatus`), replacing the static "not connected" placeholder. Both components were previously built and unit-tested but orphaned (imported by nothing); they now read through the authenticated `web/lib/api-client.ts` (new `useSchemaStatusQuery` / `getSchemaStatus` plus a zod schema mirroring the `SchemaStatusResponse` DTO), so the viewer session token delivered in the URL fragment is attached — a raw `fetch()` would be rejected by the authenticated viewer. Clicking a session row navigates to `/view` preserving the token fragment. The session-index data still requires `atb view --sessions <dir-or-glob>`; single-bundle mode reports no sessions. (`ActorSessions` and `RoleSelector` remain built-but-unmounted.)
- `pkg/otel`: `DecodeTraceJSON` decodes an OTLP/JSON `ExportTraceServiceRequest` payload into `OTelTrace` batches (grouped by trace id, first-seen order) ready for `Receiver.Receive`. Implements the OTLP/JSON wire encoding directly — hex trace/span ids, unix-nano timestamps as JSON strings, the `AnyValue` union (string/bool/int64-as-string/double/array/kvlist/bytes), and span kind / status code as either integer enum or proto string name — with **no OpenTelemetry SDK dependency**. Resource- and scope-level attributes merge into each span (span attributes win), so context like `gen_ai.system` recorded once per resource reaches the translator. Closes the decode half of the "OTLP decode and GenAI semconv mapping" roadmap item (the mapping half already existed); OTLP/protobuf gRPC transport remains deferred.
- `atb import otel` and `pkg/otel.Receiver.ReceiveJSON`: the OTLP/JSON **ingest path** — the previously unconnected `DecodeTraceJSON` and `Receiver.Receive` are now wired end to end. `ReceiveJSON` decodes an OTLP/JSON export and translates every span across every trace, aggregating events and a skipped-span count; `atb import otel --input <path|-> [--bundle <path>] [--snapshot <name>]` reads a trace export (file or stdin, size-capped) and appends the translated events to a bundle with their W3C trace linkage (`trace_id`/`span_id`/`parent_span_id`) preserved, stamping retrospective provenance on a freshly created bundle. The ingest is strict — a span that maps to no ATB event type surfaces `ErrUnmappableSpan` rather than being silently dropped. OTLP/protobuf (gRPC) transport remains deferred (it would require an OpenTelemetry proto dependency).
- `custos/signing`: `SigningPolicy.Validate()` plus `InMemoryPolicyStore` and `FileSystemPolicyStore` implementing the previously stub-only `PolicyStore` interface — per-org automatic-signing policy (key source/reference, RFC 3161 TSA toggle, cron rotation schedule) is now persistable and retrievable. The filesystem store writes one owner-only JSON document per org via the temp-fsync-rename protocol and rejects org IDs that would escape its directory. Validation enforces a non-empty org ID and key reference, a known key source, and a well-formed 5-field cron schedule (empty = rotation disabled). Custos records the policy; ATB core still performs the actual signing at capture time. Completes the Phase 10 "automatic bundle signing policy per org" roadmap item.

### Changed
- CI: the `custos` module (a separate Go module, previously **never run in CI**) is now vetted and tested with `-race` on Linux and macOS. The daemon targets POSIX semantics (owner-only perms, directory fsync), so it is excluded from the Windows matrix leg; the policy-store directory-permission test is GOOS-guarded so it is correct if run on Windows locally.

### Fixed
- `internal/bundle`: Windows now performs **real exclusive advisory locking** via `LockFileEx` (`LOCKFILE_EXCLUSIVE_LOCK | LOCKFILE_FAIL_IMMEDIATELY`) instead of the previous no-op placeholder, so concurrent bundle writers on Windows are serialised and contention surfaces `ErrBundleLocked` exactly as on Unix (`flock`). The lock-file create/open helper (`openLockFile`) is extracted into `lock_open.go` so both platforms share identical sidecar semantics; `lock_windows_test.go` validates exclusive contention, re-acquisition after release, and release on the Windows CI runner. Cross-platform bundle integrity under Windows multi-process writes no longer depends on cooperative timing.

## [v1.13.0] - 2026-06-03

### Added
- `custosd`: `GET /custody/key` publishes the receipt-signing Ed25519 public key (`{signing_enabled, algorithm, pubkey}`) so a receipt holder can verify an attestation against a published key out-of-band and detect key rotation. Intentionally unauthenticated even when `CUSTOS_AUTH_TOKEN` is set — a public verification key is not a secret — with a GET-only auth bypass; a daemon with no signer returns 503 `signing_enabled:false`. Completes the independent custody-verification loop (published key matches the key embedded in every receipt).
- `custosd`: `GET /receipts` enumerates the custody log (`{count, receipts[]}`, each receipt carrying its embedded attestation) — Custos was previously write-only over HTTP (you could fetch a receipt only if you already knew its ID).
- `custosd`: `GET /receipts/:id/attestation` verifies the receipt's Ed25519 custody attestation server-side and returns `{receipt_id, bundle_hash, algorithm, pubkey, signed_at, valid, error}`. Distinct from `/verify` (bundle-byte integrity): `/attestation` proves Custos actually attested receiving the bundle. Together they are the full custody proof.
- `atb incident report`: a **Findings** section that explains each raised anomaly flag instead of leaving the reviewer to re-derive it — per flag a severity, a plain-English meaning, and the sequence number(s) of the triggering event(s). The session index stays the sole authority on whether a flag fires; the report explains and locates it against the session's own events (`internal/incident/findings.go`, with markdown/JSON rendering and tests).
- `atb incident report --format ndjson`: each event line now carries `triggered_flags`, the subset of the session's anomaly flags that *this specific record* triggered, so a SIEM can alert on the offending event rather than the whole session.
- `atb incident export`: the chain-of-custody `MANIFEST.json` now carries an always-present `signature_status` field, stated plainly as `none (unsigned bundle)` when there is no signature — the manifest no longer silently omits signature provenance for unsigned bundles, and the package README wording matches.
- Composite demo bundle `examples/bundles/demo-workflow/` (~20-event support escalation narrative; passes `policy_decision` and `human_override`).
- Profile workflow demo scripts under `examples/demo/` (Python and TypeScript) with CLI verify.
- LangGraph reference integration (`examples/python/langgraph_demo.py`, `docs/integrations/langgraph.md`, optional `langgraph` Python extra).
- `pkg/corroborate`: shared corroboration package defining `Actor`, `Event`, `CorrobResult` (including `QueryURL`), `Corroborator`, and `ErrEventTypeNotSupported`; both adapters import this shared contract.
- `pkg/corroborate/langchain`: `LangChainCorroborator` constructing LangSmith run query URLs for `atb.tool.call`, `atb.data.export`, and `atb.retrieval.*` events using `url.Values`. Live HTTP lookup deferred.
- `pkg/corroborate/github`: `GitHubCorroborator` constructing GitHub Audit Log API query URLs for `atb.tool.call`, `atb.data.export`, `atb.policy.decision`, and `atb.human.override` events. Prefers actor email over display name. Live HTTP lookup deferred.
- `pkg/otel`: OTel inbound transport scaffold with stub `Translate(span OTelSpan) (*Event, error)` interface.
- `internal/sessionindex`: `BuildIndex` and `GroupByActor`, with canonical profile inference and anomaly detection rules per `spec-dashboard.md`.
- View server: `GET /api/v1/sessions` and `GET /api/v1/sessions/by-actor` endpoints returning `SessionEntry` arrays and actor-grouped maps.
- `atb view --sessions` flag: accepts a directory or glob of `.atb` bundles to populate the session index at startup.
- `custos/internal/receipt`: `FileSystemWORMStore` with atomic POSIX write protocol (`tmp` -> `fsync` -> `rename`), idempotent by SHA-256 content hash, and pre-write head-hash integrity check.
- `custos/internal/receipt`: `FileSystemReceiptStore` with JSON save/get/list, typed `ErrReceiptNotFound` sentinel, and ascending `SubmittedAt` sort on list.
- `custosd`: `--worm-dir` and `--receipt-dir` flags with tilde expansion and in-memory store fallback when both flags are explicitly empty.
- `custosd` HTTP API: `POST /ingest`, `GET /receipts/:id`, and `GET /receipts/:id/verify` endpoints.
- `custosd`: `--max-ingest-bytes` flag (default 32 MiB) bounding the `/ingest` request body via `http.MaxBytesReader`; oversize uploads return HTTP 413 before the body is buffered into memory or verified. `custos/cmd/custosd/main_test.go` covers the 413/422/400 ingest paths and the bind-config guard; `worm_fs_test.go` adds a path-traversal regression for `Retrieve`.
- `internal/proxy`: `CustosPusher` with `PushBytes(ctx, []byte)`, one retry on network fault, and locked bundle byte snapshot taken on `atb.session.close` before the recorder mutex is released.
- `atb intercept --custos` flag to configure the Custos ingest endpoint; prints configured endpoint or disabled status on startup.
- Web viewer: `SessionList`, `ActorSessions`, `AnomalyBadge`, and `SchemaStatus` components with Vitest coverage (**not yet mounted** on `/view/` or `/sessions/`; see `docs/maintenance/baseline-handoff.md`).
- Web viewer: `/sessions` route is a placeholder; session API is consumed from `/view/` via `SessionAnomalies` when `--sessions` is set.
- `internal/event`: `TypeToolCall`, `TypeDataExport`, `TypeHumanOverride`, `TypeHumanApproval` constants and Registry entries for the four canonical oversight event types.
- `internal/emit`: new `Emitter` package; `ToolCall`, `DataExport`, `HumanOverride`, `HumanApproval` emitters with required-field validation and British English error messages; seven unit tests (stub appendFn, no file I/O).
- `sdk/python/atb/oversight.py`: `ToolCallEmitter`, `DataExportEmitter`, `HumanOverrideEmitter`, `HumanApprovalEmitter`; duck-typed event sink (emit/append dispatch); seven pytest tests.
- `sdk/typescript/src/oversight.ts`: matching four TypeScript emitter classes with options interfaces, session_id propagation, and JSDoc; seven Vitest tests.
- `internal/proxy/export_test.go`: test seams (`NewProxyForTest`, `CaptureRequestForTest`, `CaptureResponseForTest`) for black-box proxy tests.
- `Makefile`: `check-generated` target regenerates the schema-driven bindings (`internal/event/types_generated.go`, `sdk/python/atb/event_types_generated.py`, `sdk/typescript/src/eventTypes_generated.ts`) and fails if any drift from the committed output. Wired into `hygiene-quick`, so the gold-release gate now rejects a schema change that was not regenerated, or a hand-edit to a generated file.
- `internal/proxy`: `CountToolCallsFromResponse` helper counts tool/function invocations in a provider response body (Anthropic `tool_use`, OpenAI `tool_calls`/`function_call`); used to populate `tool_calls_count` on `atb.exchange.complete`.
- `test/schema/emitter_contract_test.go`: executable contract test that drives the Go oversight emitters (`internal/emit`) and the proxy lifecycle records (`SessionCloseRecord`, `ExchangeCompleteRecord`) and asserts every emitted field is declared in `schemas/event.v1.json` `documented_event_types.properties` and every required field is present — turns required/optional field drift into a build failure rather than a silent divergence.
- `internal/event`: `TestRegistryMatchesGenerated` asserts the legacy hand-maintained `Registry` and the schema-generated `RegistryGenerated` describe exactly the same event-type set.
- `docs/custos-handoff.md`: production hardening checklist making the `custosd` threat model explicit — the bearer token is a transport guard, not an identity system, so TLS termination, token rotation, per-tenant/per-user identity, rate limiting, and the hash-chain-only scope of `GET /receipts/{id}/verify` are called out as operator responsibilities before any non-local exposure.
- View server: `GET /api/v1/schema/status` endpoint returning ecosystem-level contract health for the loaded bundle — declared-vs-observed event types, per-type required-field completeness, and any undeclared (unknown) types. Gated by the same session-token auth and verification check as the other read endpoints; covered by `pkg/api/v1/schema_status_test.go` (logic, auth gating, and method rejection).
- Web viewer: `SchemaStatus` component (**built, not mounted**; `/sessions` remains a placeholder) surfacing `GET /api/v1/schema/status` — summary cards plus a per-type table that flags `undeclared`, `N incomplete` (with the missing field names), `complete`, and `not observed` states so contract drift is visible at a glance rather than buried in per-session detail. Vitest coverage in `web/components/SchemaStatus.test.tsx`.
- `ai.action.error` forensic event type (schema + Go/Python/TypeScript bindings) recording a privileged action that was attempted but did not succeed (`error_class`: `failed|blocked|timeout|exception|denied_at_sink`), distinct from the success-shaped `ai.action.executed`.
- `atb.llm.request` / `atb.llm.response` registered as capture event types (previously emitted by `atb intercept` but absent from the schema registry).
- `atb intercept` now derives accountability events from captured traffic: `atb.tool.call` per tool the model requests (Anthropic `tool_use`, OpenAI Chat `tool_calls`, OpenAI Responses `function_call`) and `ai.action.error` per failed Anthropic `tool_result` (`is_error: true`). Arguments and error detail are digested, never stored raw.
- `atb incident list` and `atb incident report` commands (`internal/incident`): discover the sessions captured in a bundle, and produce a session-scoped forensic report — integrity, bundle signature provenance, anomaly flags (e.g. `tool_without_approval`), and an ordered event list with each record's hash (markdown or JSON).
- `examples/bundles/incident-capture/`: deterministic agent-incident demo bundle (privileged tool call with no approval + a failed action), wired into `make goldens`.
- `docs/guides/agent-incident-forensics.md`: capture → discover → review walkthrough.
- `internal/emit.ActionError` and Python `atb.oversight.ActionErrorEmitter`: standalone `ai.action.error` writers for direct SDK instrumentation.
- Web viewer: shared `web/lib/event-family.ts` (`eventFamily` / `eventFamilyClass` / `eventSummary`); the timeline colour-codes capture and action events (new `ev-action` family) and the event inspector shows a one-line summary for forensic events.
- Web viewer: `SessionAnomalies` banner on the `/view` dashboard surfacing the loaded bundle's session anomaly flags (e.g. `tool_without_approval`), via an authenticated `getSessions` / `useSessionsQuery` and `web/lib/schemas/session.ts`.
- `data.export.error` event for failed data exports (schema + Go/Python/TS bindings); the TypeScript and Python `DataExportGate` emit it on failure instead of `data.export.executed` with `execution_outcome="error"`.
- Acting-principal attribution: an optional `principal` (`type` human/agent/tool, `id_hash`, `on_behalf_of`) on `ai.action.precommit`, recorded by the `ActionGate` and `HumanOverrideGate` (TypeScript + Python; exported as `ActionPrincipal`).
- `effective_scope` (optional) on `ai.action.executed` — the permission scope/role/grant the action ran under — recorded by the `ActionGate`. Completes the accountability-core schema (principal + execution scope + error event).
- `ai.action.error` writers for direct instrumentation: Go `emit.ActionError` and Python `oversight.ActionErrorEmitter`; the TypeScript and Python `ActionGate` and `HumanOverrideGate` emit `ai.action.error` on failure. The forensic summaries (incident report + viewer) render `ai.action.precommit`/`executed` with principal and scope, and the data-export and action-error events.
- `atb.capture.scope` capture-coverage attestation written by `atb intercept` at startup (captured targets, capture mode, redacted headers, and a plain out-of-scope statement of what the proxy cannot see), surfaced in the incident report header.
- `atb incident export --bundle <path> --session <id> --out <pack.zip>` — a self-contained, independently verifiable incident evidence package (bundle, incident report, verifier report, and a `MANIFEST.json` chain-of-custody record digesting every file; the packed bundle re-verifies on its own).
- Custos signs custody receipts: each receipt carries an Ed25519 `attestation` (`custos/internal/receipt.Signer`) proving Custos received bundle `<hash>` at `<submitted_at>`, verifiable with `receipt.VerifyAttestation` against the embedded public key; `custosd` generates and persists a stable receipt-signing key on first run.
- Detection: session-index anomaly rules over the `ai.*` gate/proxy events — `policy_denied_executed` (an `ai.policy.decision` denied an action_id that an `ai.action.executed`/`committed` later ran) and `action_failed` (an `ai.action.error` was observed). They flow through the incident report, `/view` anomaly banner, and session list automatically.
- Streamed (SSE) tool-call extraction: `atb intercept` now reassembles tool calls from OpenAI Chat Completions and Anthropic Messages event streams (previously only single-JSON responses were parsed), so streamed tool invocations still produce `atb.tool.call` events.
- `atb incident report --format ndjson`: one JSON object per session event, denormalised with integrity status and anomaly flags, for direct SIEM (Splunk/Elastic) ingestion.

### Fixed
- **`custosd` could not ingest any bundle into filesystem storage.** The ingest handler passed the bundle's hash-chain *head* hash to the content-addressed WORM store, which expects the SHA-256 of the bundle *bytes* — two different values — so every `POST /ingest` returned HTTP 500 (`content hash mismatch`) under the production filesystem stores. Every test used the in-memory store, which ignored the hash, so the break was invisible. The handler now content-addresses storage by the byte SHA-256 (receipt ID `sha256-<content-hash>`) and keeps the chain-head hash as the receipt's `bundle_hash` integrity anchor; `InMemoryWORMStore` is now idempotent on identical content to match `FileSystemWORMStore`; added a filesystem end-to-end ingest→retrieve→attestation round-trip test (`custos/test/ingest_filesystem_test.go`) that exercises the real custody path.
- `atb incident` usage: the top-line summary for `report` listed `--format markdown|json`, omitting `ndjson`; corrected to match the detailed help and actual behaviour.
- Viewer session token is re-read from the URL hash on each API request so navigating to a new `atb view` session works without a hard refresh.
- Removed cross-module internal import of Custos receipt types from `internal/proxy` (Items 1-2, Findings 1-2).
- Removed unused imports in `internal/sessionindex` and `custos/internal/receipt` (Findings 3, 6).
- Corrected Custos module import paths in `custosd` and ingest handler from `github.com/pcguest/atb/custos/...` to `github.com/pcguest/custos/...` (Findings 4-5).
- Replaced forbidden `atb/internal/verify` usage in Custos integration tests with public `pkg/custody` types (Finding 7).
- Updated stale `NewBundleRecorder` call sites to pass nil `CustosPusher` (Finding 8).
- Added nil-store guard in Custos ingest handler to prevent panic on valid bundle with uninitialised stores (Finding 10).
- Async Custos push now uses an immutable locked byte snapshot, preventing a file-level race between session close and concurrent bundle appends (Finding 11).
- Session close is now idempotent under lock; idle timer stop with channel drain prevents duplicate `atb.session.close` events and duplicate Custos pushes (Finding 12).
- `internal/sessionindex`: profile inference now matches the canonical event types `ai.policy.decision` and `ai.retrieval.*` (previously the non-existent `atb.policy.decision` / `atb.retrieval.*`), so `policy_decision` and `rag_answer` profiles are correctly inferred.
- `internal/sessionindex`: the `tool_without_approval` anomaly now respects record order — an `atb.human.approval` only closes the flag when it precedes the `atb.tool.call` in the same session; a later approval no longer retroactively clears it. Flags remain scoped per `session_id`.
- `custosd`: refuses to start when bound to a non-loopback `--host` while `CUSTOS_AUTH_TOKEN` is empty (previously only warned). A loopback bind without a token remains allowed for local development.
- Web viewer tests: `SessionList.test.tsx` and `ActorSessions.test.tsx` now import `beforeEach` from `vitest` (the suites previously threw `ReferenceError: beforeEach is not defined` because vitest runs without `globals`).
- Web viewer test harness: `vitest.setup.ts` now registers a global `afterEach(cleanup)` so rendered output no longer accumulates across `it` blocks; without it, `getByText` queries collided with lingering DOM from earlier tests ("found multiple elements").
- View server: `actorsForRequest` and `sessionsForRequest` now return a cloned session index on the cached-error path as well as the success path, so an `sessionIndexErr` response can no longer alias the server's shared session slice/actor map.
- Web viewer: `ActorSessions` actor headers and session rows are keyboard-accessible (`role="button"`, `tabIndex={0}`, Enter/Space activation, and `aria-expanded` on the expandable header) rather than mouse-only `onClick` targets.
- `internal/sessionindex`: bundle-level records (manifest, signature, anchor, push marker, snapshot) no longer seed a path-derived pseudo-session — signing a captured bundle no longer adds a spurious second session to `atb incident list` / `/api/v1/sessions`.
- `internal/proxy`: the `ai.action.error` emitted for a failed tool result now carries `session_id`, so it groups with its capture session instead of a separate path-derived one.
- `examples/bundles/demo-workflow`: verifies PASS without an explicit `--profile` by declaring its workflow class (`policy_decision`) via the `ai.request.received` `purpose_tag`, instead of falling through to the `privileged_tool_action` heuristic.

### Changed
- `internal/proxy/session.go`: `actor_id` now unconditionally emitted on `atb.session.close`; was previously omitted when identity resolution returned an empty string.
- `internal/proxy/recorder.go`: `AppendEventHash` returns the appended record hash to enable provability linkage from `atb.exchange.complete` → hashed request record.
- `internal/proxy/forward.go`: `atb.exchange.complete` now emits a superset payload — `actor_id`, `model`, `input_tokens`, `output_tokens`, `tool_calls_count`, `latency_ms`, `completed_at`, and `request_event_id` sourced from the real append hash — in addition to the original required fields.
- `internal/proxy/session.go`: `tool_calls_count` on `atb.exchange.complete` now reflects a real count parsed from the response body (`CountToolCallsFromResponse`: Anthropic `tool_use` blocks, OpenAI Chat Completions `tool_calls`, OpenAI Responses `function_call`/`tool_call` items) instead of a hardcoded `0`. Best-effort: an unrecognised or unparseable body yields `0` and never blocks recording.
- `docs/specification/events.md`: the `atb.exchange.complete` subsection now distinguishes required, always-emitted (`actor_id`, `completed_at`, `tool_calls_count`), and optional fields, matching the emitted payload exactly.
- `schemas/event.v1.json`: added the four canonical oversight event types (`atb.tool.call`, `atb.data.export`, `atb.human.override`, `atb.human.approval`) and the two proxy-internal session types (`atb.session.close`, `atb.exchange.complete`) to the schema source of truth, with `required_fields` and matching `documented_event_types` entries. Regenerated the Go/Python/TypeScript bindings; the generated `internal/event/types_generated.go` now owns the canonical type constants (previously hand-declared in `types.go`), removing the duplicate-declaration drift between the generator and the committed output.
- `internal/emit`, `sdk/python/atb/oversight.py`, `sdk/typescript/src/oversight.ts`: renamed the optional tool-call digest fields from `input_hash`/`output_hash` to `tool_input_digest`/`tool_output_digest` to follow the ATB `*_digest` naming convention used elsewhere in the schema. The Go emitter validation error prefix is now `atb:` (was `emit:`), matching the Python and TypeScript surfaces.
- `docs/specification/events.md`: reconciled the `atb.tool.call`, `atb.data.export`, `atb.human.override`, and `atb.human.approval` field tables with the shipped SDK contract (required fields are the essential identifier plus `session_id`; `actor_id`, digests, `record_count`, and `classification` are optional) and added `atb.bundle.pushed` to the complete event type registry table.
- `tools/eventgen`: the generator now maps the generic `atb.<namespace>.<name>` form to the canonical hand-named constants (e.g. `atb.tool.call` to `TypeToolCall`) so schema-driven generation matches the existing Go and SDK constant names.
- `schemas/event.v1.json`: `documented_event_types` for `atb.session.close` and `atb.exchange.complete` now declare their always-emitted and optional fields as `properties` (`model`, `exchange_count`, `total_tokens`, `closed_at` for session close; `actor_id`, `completed_at`, `tool_calls_count`, `model`, `input_tokens`, `output_tokens`, `latency_ms` for exchange complete), matching the proxy payload exactly. The `required` arrays are unchanged, so the schema-consistency test and generated bindings are unaffected.
- `docs/specification/events.md`: the `atb.session.close` subsection now documents its always-emitted fields (`model`, `exchange_count`, `total_tokens`, `closed_at`), matching the schema and emitted payload.
- `internal/event/types.go`: the legacy deprecated `Registry` now includes `atb.session.close` and `atb.exchange.complete`, ending its silent divergence from the schema-generated `RegistryGenerated` (guarded by the new parity test).
- `internal/proxy/session.go`: simplified `NoteExchange` token accumulation to `TotalTokens += promptTokens + outputTokens`, removing a tautological no-op branch; behaviour is unchanged.
- `atb intercept` records request/response bodies as a SHA-256 digest (`body_sha256`) and byte length (`body_bytes`) by default, not raw content; pass `--capture-bodies` to retain raw bodies. `ScanHeaders` now also strips `Proxy-Authorization`, `Cookie`, and `Set-Cookie` (in addition to `Authorization` / `X-Api-Key`), so no credential or session secret is persisted.
- SDK action gates emit `ai.action.error` when a gated action fails, instead of a success-shaped `ai.action.executed` with `execution_outcome="error"` — TypeScript and Python `ActionGate` (sync + async) and `HumanOverrideGate`. Success still emits `ai.action.executed`.
- `docs/roadmap.md` and `README.md`: record the shipped agent-incident-forensics capability (capture, `ai.action.error`, `atb incident list`/`report`, viewer rendering) and mark Phase 10 proxy capture complete.
## [v1.12.0] - 2026-05-25

### Added
- Custos development handoff (historical document, removed during repository convergence): layer model, stable contracts, Custos build phases, and demo script for custodian-of-record development.
- Custos ingest conformance test (`test/custos/conformance_test.go`) locking `verify.report.v1` on pass fixtures and checking emitted top-level report fields against the frozen custody schema.
- Profile workflow SDK helpers (TypeScript and Python): `DataExportGate`, `PolicyDecisionRecorder`, `HumanOverrideGate`, and `BackgroundJobTracker` for emitting canonical events aligned with built-in obligation profiles.
- `examples/bundles/generate-profile-fixtures.sh` to regenerate passing and failing `.atb` fixtures for all six built-in profiles.
- `go run ./scripts/generate_profile_fixtures.go` as the canonical fixture generator (also available via the shell wrapper).
- Viewer API endpoint `GET /api/v1/bundle/verify/report` returning the stable `verify.report.v1` JSON contract for auditors.
- Optional `corroboration_bonus` and `effective_score` fields in `atb verify --format json` output when corroboration policy applies.
- `atb evidence pack` to verify multiple local bundles and emit a combined JSON or Markdown evidence summary.
- `atb agent run` CLI entrypoint for the optional local Agent service, including loopback health/info, capture session open/append/close, and read-only workspace bundle listing APIs.
- TypeScript and Python `AutomationSession` helpers for multi-hop workflow capture, with optional routing through the local ATB Agent when `ATB_AGENT_URL` or `ATB_AGENT_AUTO` is set.
- Internal TypeScript and Python Agent HTTP clients used by `AutomationSession` for local session open/append/close flows.

### Changed
- Expanded `docs/evidence/cas.md` with canonical sub-score table, grade bands, and per-profile interpretation examples.
- Updated `docs/specification/verify-report.md` and `docs/evidence/profiles.md` (blind spots, `required_when` semantics) to match verifier behaviour.
- `verify.report.v1` now includes `profile_version` and propagates `residual_risk.drivers` / `recommended_next_evidence` from the internal verifier report.
- Human-readable `atb verify` text output opens with a concise Summary block (integrity, profile, CAS, top issues, exclusion count).
- Fixed stale integration tests that used `ai.action.*` events for the `atb.profile.data_export` profile.
- ATB Agent and automation docs now describe the implemented local capture/workspace APIs rather than the earlier health/info-only placeholder.

### Fixed
- `atb.profile.policy_decision` test fixtures now include required `ai.action.precommit` (triggered by `required_when` when `ai.request.received` is present).
- Pinned the `verify.report.v1.schema.1` SHA-256 in tests so custody schema changes are reviewed deliberately.

## [v1.11.0] - 2026-05-23

### Docs
- Added `AGENTS.md` as the canonical maintainer and coding-agent harness and aligned the core Markdown estate around it.
- Tightened README scope and quickstart flow so current capability, non-goals, and planned work are more clearly separated.
- Aligned contributing, release, roadmap, security, and versioning docs with the current local-first viewer and release model.

### Changed
- Main branch CI and toolchain hygiene now align with the agent-safe subset from
  `audit/complete-atb`: Go 1.26.3, support-matrix drift checks, quality evidence,
  and refreshed npm lockfiles for the TypeScript SDK and web viewer.

### Added
- `atb capture run` — wrap any child command with ATB capture environment
  variables; stamps the resulting bundle with a capture run ID for provenance.
- `atb import chatlog` — import saved AI chat logs (Claude, OpenAI, generic
  JSONL) into a local ATB bundle, mapping turns onto the canonical event taxonomy.
- Capture v1 event mapping: user turns become `ai.request.received`, assistant
  turns become `ai.model.invoked` + `ai.model.output` + `ai.response.sent`,
  tool turns become `ai.tool.exec`, and system context turns are recorded as
  prompt-window context.
- `internal/evidence` package and `atb evidence --bundle <path> [--format text|json]`
  for structured local bundle evidence summaries, including manifest, snapshot, and
  per-signature provenance.
- `exitLockContention = 9` for advisory bundle lock contention so automation can
  distinguish retryable contention from general system failures.
- Python SDK local signing provenance fields (`backend`, `key_id`, `signed_at`) and
  a `verify()` signatures array matching the Go JSON shape.
- `atb.corroboration.external` event type in the new `atb.corroboration.*` namespace.
  Required fields: `source`, `reference_id`, `digest`, `retrieved_at`. Optional fields:
  `adapter`, `raw_evidence` (base64, capped at 4 KB), `truncated`. Schema locked at v1.
- HTTP gateway receipt adapter in `internal/corroboration/`. Fetches a JSON receipt from a
  configured URL, computes the SHA-256 digest of the response body, and returns a record
  ready to append as an `atb.corroboration.external` event. Raw evidence is stored up to
  4 KB; payloads larger than 4 KB set `Truncated=true` and omit the raw body.
- `atb corroborate` subcommand: fetches a receipt from an external adapter and appends an
  `atb.corroboration.external` event to the active bundle. Flags: `--source` (required),
  `--url` (required for `http-gateway`), `--ref` (required), `--bundle` (optional),
  `--dry-run`, `--format text|json`.
- Verifier awards XC sub-score credit for well-formed `atb.corroboration.external` events.
  One valid corroboration event earns XC=1.0. Bundles without corroboration events return
  their anchor-based XC score unchanged — identical to v1.9.0 behaviour.
- `internal/push/`: `Push` interface, `S3Pusher`, and `QueuePusher` for signed queue
  gateway envelopes.
- `atb push`: `--queue <endpoint-url>` and `--hmac-key <hex-key>` flags. Queue pushes
  POST a signed JSON envelope after any S3 upload completes.
- `atb push --dry-run`: previews the queue endpoint and envelope JSON as well as the
  existing S3 target resolution path.
- S3 push coverage now checks that Object Lock PUT requests carry
  `x-amz-object-lock-mode: COMPLIANCE` and
  `x-amz-object-lock-retain-until-date`.

### Fixed
- Bundle signature append now uses `writeAtomic` (temp file, fsync, rename) instead
  of truncate-in-place writes, preserving the original bundle if the final write fails.
- Stale documentation and maintenance references to the removed legacy viewer flag.

### Docs
- `docs/specification/bundle-v1.md` and `schemas/event.v1.json`: signature provenance fields
  documented as current optional `atb.bundle.signature` payload fields.
- `docs/specification/events.md`: `atb.corroboration.*` namespace and required field schema
  documented, corroboration event added to the complete event type registry table.
- `docs/concepts/architecture.md`: corroboration model section added, covering the problem addressed,
  what the event records, XC scoring, the trust limitation, and adapter extension points.
- All six built-in profile templates: blind-spot text updated to note XC credit conditions.
- `docs/integrations/push-transports.md`: S3 WORM headers, queue gateway envelope and
  HMAC signing, and the transport security boundary.

## [v1.10.0] - 2026-04-21

### Fixed
- Viewer events endpoint returning incorrect data
- Version string consistency across all packages (cmd/atb/main.go, SDKs, web)
- Integration test golden value updated to v1.10.0
- check-versions.sh now derives expected version from latest git tag

## [v1.9.0] - 2026-04-20

### Added
- **CAS v1 corroboration bonus**: `CorroborationPolicy` struct (`AnchorBonus` 0.05,
  `SignatureBonus` 0.03, `SnapshotBonus` 0.02, `MaxBonus` 0.10) with `Validate()` and
  `DefaultCorroborationPolicy()`. `EvaluateBundle` accepts a new `WithCorroborationPolicy`
  option; when set, `CASResult` gains `corroboration_bonus` and `effective_score` fields
  (grade derives from `effective_score`; nil policy produces output identical to v1.8.0).
  `atb verify` automatically applies the default policy when `--with-anchor` is present.
- **`--corroboration-policy <path>`** flag on `atb verify`: accepts a JSON file matching
  `CorroborationPolicy` to override the default bonus values.
- **Typed error sentinels** in `internal/verify/evaluate.go`: `ErrBundleNotFound`,
  `ErrChainInvalid` (returned when `RequireValidChain` is set and the chain fails), and
  `ErrProfileUnknown` (all supplied profiles were nil). Callers can use `errors.Is`.
- **`--policy-doc <path>`** flag on `atb append` (`ai.policy.decision` events only):
  reads the file, computes `SHA-256(contents)` hex, and embeds it as `policy_doc_hash`.
  When `--sign-policy` is also set, stores a compound Ed25519 `policy_doc_signature`
  over `SHA-256(canonical payload) || SHA-256(doc bytes)`.
- **`VerifyPolicyDocSignature`** in `internal/sign`: verifies the compound policy-doc
  signature. `policy_doc_signature_valid` boolean surfaced in `TrustReport` (nil when
  no `policy_doc_hash` present, true/false otherwise).
- **`atb version --json`**: outputs `{"version":"1.9.0","algorithm":"SHA-256+RFC8785","anchor":"RFC3161-optional"}` and exits 0.
- **TypeScript SDK `version()` and `SDK_VERSION`**: `version()` returns
  `{ version: SDK_VERSION, algorithm: "SHA-256+RFC8785" }`; `SDK_VERSION` exported as
  a named constant.

### Fixed / CI
- CodeQL workflow upgraded from floating `@v3` to SHA-pinned `@v4` refs; UI embed seed
  step added before Autobuild to resolve the `uiembed.go` pattern error.
- `version-gate.yml` floating `@v4` tag replaced with pinned SHA (`actions/checkout`).

### Tests
- `atb profiles validate --format json` snapshot test: asserts exit 0, all built-in
  profiles present, every entry reports `valid: true` with no errors.
- Corroboration bonus: nil-policy, signature-only, signature+snapshot, all-three-capped
  test cases in `internal/verify/evaluate_test.go`.
- Policy-doc signature: round-trip, absent-signature, tampered-doc, tampered-event
  cases in `internal/sign/policy_test.go` and CLI integration tests in
  `cmd/atb/main_test.go`.
- `TrustReport.PolicyDocSignatureValid`: nil-when-absent, true-when-verified,
  false-when-absent-signature test cases in `internal/verify/trust_report_test.go`.

### Docs
- `docs/roadmap.md` updated to reflect CAS v1 corroboration bonus and policy-doc compound
  signature shipped in v1.9.0; long-term objective section added.

## [v1.8.0] - 2026-04-19

### Added
- Added a verifier evaluation shim in `internal/verify/evaluate.go`: `EvaluateBundle` and `EvaluateConfig` centralise bundle loading, hash-chain integrity, RFC 3161 anchor verification, CAS normalisation, profile stamping, residual risk, and post-profile transformations in one place. The CLI, viewer, and API surfaces now derive reports from this function.
- Added `atb profiles validate`: validates all built-in profiles and any additional profiles supplied via `--file` or `--dir`; checks required fields, duplicate IDs, and CAS weight-vector sums; exits 0 or 1 and supports text or stable JSON output via `--format json`.
- Added `docs/roadmap.md`: in-repo roadmap covering short-term hardening for the profile DSL and verifier report path, medium-term CAS v1 and source signatures, and longer-term corroboration adapters, queue and storage gateways, reconciliation, and assurance-pack exports. Linked from `README.md`.

### Fixed
- TypeScript SDK parity suite now passes after completing the TypeScript 6.0.3 migration; `sdk/typescript/tsconfig.json` now carries the TS 6 declaration-build compatibility setting required by the updated toolchain.

### Tests
- Added `internal/verify/evaluate_test.go`: shim tests covering healthy bundles, broken hash-chains, and missing-event obligation failures.
- Added `cmd/atb/profiles_test.go`: coverage for built-in profile validation, malformed DSL files with bad weight sums and missing required fields, duplicate profile IDs, and JSON output format.

### Docs
- Added `docs/roadmap.md` and linked it from `README.md` under Planned work.

## [v1.7.3] - 2026-04-18

### Added
- Added a GitHub CodeQL static analysis workflow for Go on pushes and pull requests to `main`, plus a weekly scheduled scan.

### Changed
- Bumped `golang.org/x/crypto` to `v0.50.0`.
- Bumped `actions/setup-python` from `v5.6.0` to `v6.2.0`.
- Updated the `/web` dependency group: `next` to `16.2.3`, `axios` to `1.15.0`, `basic-ftp` to `5.3.0`, `follow-redirects` to `1.16.0`, `lodash` to `4.18.1`, and `vite` to `7.3.2`.
- Updated `llama-index` in `sdk/python` to `>=0.14.16`.
- Added `.atb-agent/` to `.gitignore` to prevent local agent tool binaries from being committed accidentally.

### Fixed
- Static Cypress runner now passes `--env MOCK_API=true` so the dashboard reaches loaded state before assertions run; fixes the gold release gate E2E failure introduced when `waitForDashboard` began checking that `trust-score-value` leaves the loading (`TEST-MODE`) state.

### Fixed
- Trust Score dashboard card: background colour corrected to comma-separated
  `hsl(H, S%, L%)` syntax on the `motion.div` wrapper and inner `Card` (loaded
  state) and on the loading-state `Card`; resolves axe `color-contrast`
  violations caused by space-separated HSL being rejected by some browsers.
- Accessibility test (`cypress/support/e2e.ts`): `waitForDashboard` now waits
  for the trust-score value element to leave the loading state before running
  axe, ensuring the audit targets rendered content rather than skeletons;
  violation details are now written to stderr via `console.error` so they
  surface in headless CI logs.

## [v1.7.2] - 2026-04-16

### Added
- Profile DSL v1: user-defined profile format defined in YAML. Custom profiles are
  evaluated identically to built-in profiles; `atb verify --profile <path>` and
  `atb trust-report --profile <path>` both accept a YAML file.
- CAS support for custom profiles via `genericSchemaSubScores`; any DSL profile with
  `supports_cas: true` now produces a full CAS object including sub-scores.
- `atb push` supports S3-compatible storage endpoints via `--endpoint-url`; push
  defaults (`target`, `endpoint-url`, `region`, `lock-mode`, `lock-until`,
  `credentials-source`) can be stored in `.atb/config.json` under a `push` key.
- `atb view --profile <id-or-path>`: evaluates the bundle against a named built-in
  profile or a DSL YAML file at startup and serves the result at
  `GET /api/v1/bundle/profile` (204 when no report; 200 + `ProfileReportSummary` when
  computed). `POST /api/v1/bundle/verify` recomputes and caches a fresh report.
- Legacy viewer redirect guidance added during the transition to the current single-view dashboard.

### Fixed
- Bundle save is now atomic: written to a temp file then renamed, preventing partial
  writes on crash or disk-full.
- `loadSchemaIfAvailable` replaced panic-recover with a proper error return.
- `classifyAnchorRoots` global eliminated; root certificates are now passed through
  the call chain, removing a global mutable state hazard.
- Misaligned `else` brace and struct field alignment in `verify.go` corrected.
- Read-only directory test skipped on Windows where the permission model differs.
- Go toolchain pinned to 1.24.2 across `go.mod`, Makefile, CI, and Dockerfile;
  all affected stdlib CVEs cleared.

### Changed
- Anchor verification consolidated: `internal/anchorverify` package removed; logic
  merged into `internal/trust`. No change to the public `atb verify` behaviour.

### CI
- Security scans now run on every push and PR, not only on schedule.
- `-race` flag added to the Go test step; TypeScript SDK tests added to CI.
- `check-versions.sh` runs in CI via a dedicated version-gate workflow.

### Tests
- Added RAG GC fixed-score, empty-bundle verify, and MCP RAG tool round-trip tests.
- Integration CAS assertions updated to expect non-nil for all named profiles.

### Docs
- `docs/integrations/worm-s3.md`: S3-compatible endpoint support documented; push
  event language removed to match implementation (local bundle is not modified on export).
- `docs/specification/viewer.md`: `--profile` CLI interface, new API routes, and
  Profile/CAS summary panel spec added.
- `docs/compliance/eu-ai-act.md`: identity attribution boundary section clarifies
  ATB proves non-alteration but not truthfulness of claimed actor identities.
- `docs/concepts/trust-model.md`: identity attribution caveat strengthened; recommended controls
  updated to require an independent identity layer or signing scheme.
- Quickstart Python example corrected to use canonical `rag_answer` event types.
- PageIndex event type mismatch with `rag_answer` profile and fixed GC sub-score
  documented.

## [v1.6.0] - 2026-04-15

### Added
- `atb trust-report --format text` adds a human-readable trust report with ANSI
  status colour (PASS/FAIL/WARN) and a conditional CAS block showing profile,
  grade, anchor quality label, and all eight sub-scores.
- `atb snapshot <name>` appends an `atb.snapshot` record containing `name`,
  `bundle_hash` (SHA-256 hex of serialised bundle), `record_count`, and
  `snapshot_at` (RFC 3339 UTC). Accepts `--bundle` and `--quiet`.
- `internal/event` adds `TypeSnapshot = "atb.snapshot"`.
- `internal/verify` adds an offline RFC 3161 fixture
  (`testdata/anchor_token_verified.tsr`) and generator, and unskips
  `TestClassifyAnchor_Verified`.
- SDK version parity updates `sdk/python` and `sdk/typescript` to `1.6.0`.

### Changed
- `cmd/atb/main.go` replaces the snapshot stub with the real command in
  `snapshot.go`.
- `internal/verify/anchor_classify.go` adds a narrow root-pool hook for test
  override while leaving the production path unchanged.

### Pre-launch surface polish

- `atb view` now accepts `--profile <id-or-path>`: evaluates the bundle against the
  named built-in profile or a DSL YAML file at startup and exposes the result via
  `GET /api/v1/bundle/profile`. Without `--profile`, a "Run verify" button triggers
  `POST /api/v1/bundle/verify` to compute and cache a fresh `ProfileReportSummary`.
- Added `GET /api/v1/bundle/profile` (204 No Content when no report; 200 +
  `ProfileReportSummary` when computed) and `POST /api/v1/bundle/verify` to the
  dashboard API server.
- Rewrote README above-the-fold: explicit Why ATB bullets, What ATB does not do
  sub-section, `atb push` WORM export added to multi-surface list, demo asset hooks.
- Updated `docs/specification/viewer.md` with new API routes, `--profile` CLI interface,
  and Profile/CAS summary panel spec; updated `docs/getting-started/quickstart.md` section 4 to cover
  `--profile` usage and the verify report screenshot reference.
- Added `docs/launch/assets/` canonical path table to `docs/launch/README.md` with
  regeneration reminders for demo GIF and verify-report screenshot.

## [v1.5.1] - 2026-04-13

### Changed
- Align version constants to v1.5.1 across CLI, Python SDK, TypeScript SDK, and web package.

## [v1.5.0] - 2026-04-13

### Added
- MCP in-process integration test (`TestServeMCPVerifyIntegration`) exercises `atb_init` and `verify` via the MCP server without shelling out: initialises a bundle, appends an event via the bundle package, calls `verify` through the MCP tool handler, and asserts `exit_code=0` with no critical failures (implies `chain_valid=true`). Closes the test gap noted by the TODO in `internal/mcp/server_test.go`.
- `docs/integrations/mcp.md`: Claude Code CLI configuration example (`claude mcp add` and `.mcp.json`); MCP `initialize` handshake response shape; full input schemas and required-field tables for `verify`, `rag_index_record`, and `rag_retrieval_record`; tool list order now matches the implementation.

## [v1.4.0] - 2026-04-12

### Added
- `atb verify --with-snapshot-check` validates each `atb.snapshot` `bundle_hash` against the serialised prefix; mismatches report `snapshot_hash_mismatch at seq N`.
- `cas` object on `atb trust-report --json` output (alongside existing `cas_score` / `cas_grade`), aligned with verify report CAS.
- EU AI Act Article 12 mapping (`docs/compliance/eu-ai-act.md`) with profile table and limitations.
- Text verify output note when obligations fail: CAS is diagnostic only and does not overturn FAIL.
- NIST AI RMF practitioner mapping (`docs/compliance/nist-ai-rmf.md`) for CAS sub-scores and built-in profiles.
- End-to-end quickstart example under `examples/quickstart/`, including a runnable script and captured terminal output for a verifiable `privileged_tool_action` bundle with a CAS grade line.
- OpenTelemetry comparison guide (`docs/comparisons/opentelemetry.md`).

### Changed
- CAS weight vectors for `background_automation`, `policy_decision`, and `human_override` YAML templates to the documented profile-specific values (`data_export` unchanged).
- README: Install moved to follow Trust Model (verification narrative before installation).
- `docs/concepts/trust-model.md` Limitations expanded: intra-bundle integrity vs capture completeness, local-first filesystem trust boundary.
- `docs/specification/bundle-v1.md`: snapshot `bundle_hash` definition, `--with-snapshot-check` behaviour, and that the field is not verified without the flag.
- `docs/compliance/eu-ai-act.md` rewritten to match the Article 12 mapping structure (overview, profile table, out-of-scope paragraph).
- `atb view` keeps a loopback default host and accepts an explicit `--host` override.
- `atb verify` and `atb trust-report` now report RFC 3161 anchor state explicitly as verified, partial, or failed.
- `docs/concepts/trust-model.md` now states the local viewer exposure boundary and the exact RFC 3161 checks performed during `--with-anchor`.
- `docs/evidence/key-management.md` now states the versioned PBKDF2-SHA256 parameters for new and legacy encrypted bundles.
- CI now checks internal Markdown links under `docs/` and `README.md`.
- `sdk/python/README.md` now reflects the actual exported Python SDK import paths, append flow, and event type constants from `sdk/python/atb/`.
- `sdk/typescript/README.md` now reflects the actual exported TypeScript SDK package imports, append flow, and event type constants from `sdk/typescript/src/`.
- Docs and examples navigation updated to add the quickstart and comparison entries after auditing the edited index links.

### Fixed
- `--sign-policy` exits non-zero when no signing key is present (`no signing key found; run 'atb keygen' before using --sign-policy`).
- `atb verify` no longer reports a successfully validated TSA anchor as unverified in text or JSON output.

### Security
- `atb encrypt` writes ATBE wire version `0x02` with PBKDF2-SHA256 at `600000` iterations; `atb decrypt` accepts `0x01` (`100000`) and `0x02`.
- `atb verify --with-anchor` now requires TSA certificate-chain verification against the system roots in production before AC receives anchor credit.

### Tests
- CLI: `--sign-policy` without keypair; `--with-snapshot-check` tamper path and verify without the flag unchanged.
- `internal/verify`: CAS scenarios for extended profiles; trust-report JSON asserts `cas` when present.
- Viewer listener test now asserts that the default bind address is `127.0.0.1`.
- Anchor verification tests now cover verified, partial, and failed reporting states.

## [v1.0.0.1] - 2026-04-09

### Changed
- Version metadata aligned to `v1.0.0.1` release tag
- Docker publish hang fixed; login logout disabled, timeout added
- Smoke check drift resolved in release guidance and checklist

## [v1.0.0] - 2026-04-09

### Changed
- Version bumped to `1.0.0` across CLI, Python SDK, TypeScript SDK, and web package
- GitHub Actions updated to Node 24-compatible versions
- Docker publish workflow reviewed against `DOCKERHUB_USERNAME` secret presence; no gate added because the repository secrets are configured

### Notes
- `v1.0.0-rc` tag remains at `a65a70b`; `v1.0.0` supersedes it
- `v1.0.0` tag from 2026-03-10 (`bb2cccb`) refers to an earlier development iteration and is distinct from this release

## [v1.0.0-rc] - 2026-04-09

### Added
- Ed25519 bundle signing integration test
- v1.0.0-rc release-readiness checklist
- Key rotation procedure in `docs/evidence/key-management.md`

### Changed
- Version bumped to `1.0.0-rc` across the CLI, Python SDK, TypeScript SDK, and web package
- Roadmap updated to reflect completed `v0.9.x` items and `v1.0.0-rc` scope

## [v0.9.2-beta] - 2026-04-08

### Changed
- Version bump to 0.9.2-beta; closes the April 2026 release window
- Python SDK version aligned to 0.9.2b1

## [v0.9.1-beta] - 2026-04-08

### Added
- `atb trust-report --format json` TrustReport output with profile-specific evidence sections for all six built-in profiles
- `atb export --format compliance --json` ComplianceManifest output
- MCP integration guide (`docs/integrations/mcp.md`)
- Event type constants for Python and TypeScript SDKs
- Contributor orientation and working standards documentation

### Fixed
- `background_automation` profile migrated to `ai.job.*` taxonomy; template, verifier, and auto-detection all consistent
- ResidualRisk now set to Critical when chain integrity fails
- TSA and CAS capability claims corrected in README and security.md

### Tests
- Snapshot tests for `atb verify --format json` across all six profiles
- Snapshot tests for `atb trust-report --format json` across all six profiles, including negative and edge cases
- Golden fixture for compliance manifest JSON output

## [v0.9.1-beta] - 2026-04-07

### Changed
- Align release metadata across CLI version output, README badges/status, and SECURITY supported-version table.

## [v0.9.0-beta] - 2026-04-XX

### Changed
- Versioning reset to v0.9.0-beta to accurately reflect pre-production status
- TSA verification: certificate chain validation is implemented and used for CAS scoring
- Bundle-level Ed25519 signing: fully implemented via `atb sign` and `atb verify`

## [v1.4.1] - 2026-03-31

### Added
- Add `atb bundle new` as an alias for `atb init`.

### Fixed
- Guard against a `nil` `SubScores` map in verify output and add SC fallback
  handling for unmatched profiles.
- Copy all embedded source files into the Go builder Docker stage.

### Changed
- Build web assets before `go vet` in the Gold Release Gate workflow.
- Install `sdk/typescript` dependencies before Gold Release Gate tests.
- Bump SDK versions to `1.4.0` for release tag parity.
- Pin GitHub Actions workflow steps to full commit SHAs.
- Update `vitest` from `4.0.18` to `4.1.2` to address the `flatted` CVE.
- Update `docker/setup-buildx-action` from `3.12.0` to `4.0.0` for Node 24.
- Update `actions/upload-artifact` from `4.6.2` to `7.0.0` for Node 24.
