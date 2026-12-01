# `atb verify --format json` schema

Source of truth: `internal/verify/report.go` (`VerifierReport`, `VerifyReportVersion = "verify.report.v1"`).

This is the **stable automation contract**. For chain internals, nested `integrity`, corroboration bonus, and `effective_score`, use `atb verify --json` (diagnostic mode).

## JSON shape

```json
{
  "report_version": "verify.report.v1",
  "bundle_path": "run.atb/bundle.atb",
  "profile_id": "atb.profile.rag_answer",
  "profile_version": 1,
  "pass": true,
  "gate_result": {
    "pass": true,
    "chain_valid": true,
    "profile_pass": true,
    "anchor_required": false,
    "anchor_pass": null
  },
  "cas_score": 0.87,
  "cas_grade": "High",
  "sub_scores": {
    "EC": 1,
    "FC": 1,
    "RC": 1,
    "TC": 1,
    "SC": 0.8,
    "XC": 0,
    "AC": 0,
    "GC": 1
  },
  "critical_failures": [],
  "obligations": [
    {
      "id": "required:ai.request.received",
      "kind": "required_event",
      "event_type": "ai.request.received",
      "severity": "critical",
      "status": "pass",
      "message": ""
    }
  ],
  "required_warnings": [],
  "informational_notes": [],
  "exclusions": [
    "Limitation: retrieval completeness beyond recorded corpus/version. | Mitigation: ai.retrieval.executed with corpus metadata (L2). | Residual: corpus content not attested."
  ],
  "signatures": [],
  "latest_signature_valid": false,
  "all_signatures_valid": false,
  "provability_gaps": [],
  "residual_risk": {
    "level": "Low",
    "drivers": [],
    "recommended_next_evidence": []
  }
}
```

## Top-level fields

| Field | Type | Description |
|-------|------|-------------|
| `report_version` | string | Always `verify.report.v1`. |
| `bundle_path` | string | Bundle path used for evaluation. |
| `retrospective` | boolean | Optional. Set when evaluating a historical bundle outside live capture. |
| `profile_id` | string | Canonical profile ID when matched or selected. Empty when no profile result. |
| `profile_version` | integer | Profile schema version when a profile result is present. Omitted when no profile matched. |
| `pass` | boolean | Combined gate. True only when the chain is valid, a profile result exists and passed, and any required anchor passed. False when no profile was evaluated, including when `chain_valid` is true and `critical_failures` is empty. That false value is not a hash-chain failure. |
| `gate_result` | object | Decomposed gate outcome (see below). |
| `cas_score` | number | Weighted CAS overall (`CAS.Overall`). Omitted when profile does not support CAS. |
| `cas_grade` | string | `High`, `Medium`, `Low`, or `Insufficient`. |
| `corroboration_bonus` | number | Optional bonus applied when corroboration policy is active (`--with-anchor`). |
| `effective_score` | number | Optional `cas_score + corroboration_bonus`, capped at 1.0. |
| `sub_scores` | object | Map keyed by `EC`, `FC`, `RC`, `TC`, `SC`, `XC`, `AC`, `GC`. |
| `critical_failures` | array | Blocking failures. Each item: `id?`, `kind`, `detail`. |
| `obligations` | array | Structured obligation results with `id`, `kind`, `event_type`, `severity`, `status`, `message`. |
| `required_warnings` | array[string] | Non-blocking warnings from the profile. |
| `informational_notes` | array[string] | Non-blocking verification notes. |
| `exclusions` | array[string] | Profile blind-spot declarations (out-of-scope items). |
| `signatures` | array | Bundle and source signature provenance when present. |
| `latest_signature_valid` | boolean | Whether the latest recorded signature verified. False when no signature was recorded. |
| `all_signatures_valid` | boolean | Whether every recorded signature verified. False when no signature was recorded or any signature failed. |
| `snapshot_checked` | boolean | Optional. True when snapshot obligations were requested for this evaluation. |
| `snapshot_failures` | array | Optional. Structured snapshot failures: `sequence`, `detail`. Each also appears in `critical_failures` with kind `snapshot_failure` and id `snapshot:<seq>`. |
| `error` | object | Optional. Stable machine error (`code`, `message`) emitted when a bundle cannot be loaded or validated. |
| `provability_gaps` | array | Known provability limitations with mitigation guidance. |
| `residual_risk` | object | Residual risk assessment (see below). |

## `gate_result`

| Field | Type | Description |
|-------|------|-------------|
| `pass` | boolean | Combined gate: chain + profile + anchor (when required). |
| `chain_valid` | boolean | Hash chain integrity. |
| `profile_pass` | boolean | True only when a selected or matched profile's obligations passed. False when no profile was evaluated or when a profile failed. An empty `profile_id` means not evaluated, not a successful assessment. |
| `anchor_required` | boolean | Whether anchor verification was requested/required. |
| `anchor_pass` | boolean \| null | Anchor verification outcome when required; null otherwise. |

## `critical_failures[]`

| Field | Type | Description |
|-------|------|-------------|
| `id` | string | Optional stable failure identifier (e.g. `required:ai.model.invoked`). |
| `kind` | string | Failure category: `missing_event`, `missing_field`, `relation_violation`, `temporal_violation`, etc. |
| `detail` | string | Human-readable description. |

## `residual_risk`

| Field | Type | Description |
|-------|------|-------------|
| `level` | string | `Low`, `Medium`, `High`, or `Critical`. |
| `drivers` | array[string] | Optional risk drivers. |
| `recommended_next_evidence` | array[string] | Optional suggested instrumentation. |

## Stable error contract

When a bundle cannot be loaded, parsed or validated in either machine mode
(`--format json` or `--json`), ATB writes one `verify.report.v1` document to
stdout before returning a non-zero exit. The document has:

- `report_version: "verify.report.v1"`
- `pass: false` and `gate_result.pass: false`
- `error: { "code": "...", "message": "..." }`
- empty `critical_failures`, `required_warnings`, `informational_notes`
- empty `residual_risk.drivers` and `residual_risk.recommended_next_evidence`

The human-readable error remains on stderr. Error codes are stable strings
such as `bundle_not_found`, `bundle_parse_error`, `bundle_validation_error`,
`bundle_permission_denied`, `bundle_locked` and `bundle_load_error`.

## Remote verify extension

When using `atb verify --remote s3://...`, the response wraps `VerifierReport` with:

| Field | Type | Description |
|-------|------|-------------|
| `remote_uri` | string | S3 URI verified. |
| `key_hash_ok` | boolean | Object key hash matches computed head hash. |
| `key_hash_warn` | string | Warning when key hash mismatch detected. |

## Semantics

- `--format json` is profile-oriented and stable for CI/automation.
- A bundle can be internally intact (`chain_valid: true`) and still return `pass: false` when required evidence is missing, and also when no profile was evaluated. For an intact unsigned bundle with no profile, `profile_id` is empty, `profile_pass` is false, `critical_failures` is empty, and the process exits 0. A broken chain with no profile sets `chain_valid` false, records an integrity failure in `critical_failures`, and exits 2. A present signature that does not verify also exits 2 while `chain_valid` can stay true. A failed selected profile exits 3 and fills `critical_failures`. A requested snapshot check (`--with-snapshot-check`) that fails is an integrity failure: `pass` and `gate_result.pass` are false, `critical_failures` contains a `snapshot_failure`, and the process exits 2.
- `cas_score` reflects base weighted completeness, not `effective_score` after corroboration bonus. Use `--json` for bonus details.
- CAS is diagnostic when `profile_pass` is false; it does not overturn a failed chain or a failed profile.
- Diagnostic `--json` can set `anchoring.status` to `failed` when `anchor_present` and `anchor_required` are both false. That legacy label means no anchor record was present. It does not mean a timestamp token was checked. See [What verification means](../verification-meaning.md#absent-optional-anchor).

## What to do next

- If `profile_id` is empty, no profile was evaluated. `pass: false` alone does not prove the hash chain failed: read `chain_valid` and `critical_failures`. Rerun with `--profile <id>` when a profile assessment is required.
- If `pass` is false and `critical_failures` is non-empty, inspect those failures. An empty `critical_failures` array does not by itself mean the profile passed.
- If `pass` is true but `residual_risk.level` is `Medium` or higher, review `required_warnings`, `sub_scores`, and the [CAS guide](../evidence/cas.md).
- Machine-readable contract: `atb verify --schema` prints frozen JSON Schema (`verify.report.v1.schema.4`); `atb verify --schema --schema-out path.json` writes it to disk.

## Schema versioning

`verify.report.v1.schema.4` is the current custody contract (`pkg/custody.VerifyReportSchemaVersion`). It adds optional signature aggregate fields (`latest_signature_valid`, `all_signatures_valid`), snapshot fields (`snapshot_checked`, `snapshot_failures`), and the stable load/validation `error` object. The embedded schema sets `additionalProperties: false`. `coverage_score` is omitted when `integrity_valid` is false; `cas_score` remains `0` on integrity failure for existing consumers. Future additions require another schema increment or `verify.report.v2` for semantic changes.
