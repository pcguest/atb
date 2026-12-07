# GitHub workflows

| Workflow | Purpose |
| --- | --- |
| `ci.yml` | Cross-platform build, tests, SDK parity, version/support checks, docs, smoke gates, and read-only verification of the protected `release` and `docker-release` environments on same-repository pull requests to `main` |
| `security.yml` | History, source, dependency, filesystem, and image security scans |
| `codeql.yml` | GitHub CodeQL analysis |
| `release.yml` | Validate, build, verify, gate, and publish non-Docker release artefacts behind the signed-manifest gate |
| `release-rehearsal.yml` | Manual-only, non-publishing rehearsal of the signed release-manifest hand-off: one dispatch builds release artefacts and the unsigned manifest with a disposable in-run Ed25519 key; a second dispatch retrieves them from the source run with the job token, verifies the detached signature and every artefact hash, and proves rejection of an in-progress source run and a modified artefact |
| `docker-publish.yml` | Build multi-architecture images without credentials; publish only in the protected `docker-release` environment |
| `ops.yml` | Weekly registry health and lightweight repository triage |

The repository-local composite action under `.github/actions/go-module`
exposes the checkout as a local Go module to downstream integration jobs.

A tag push triggers `release.yml` only. A tag push builds and verifies the
artefacts and uploads the unsigned release manifest; the publish job is
skipped. Publication requires a manual dispatch of `release.yml` with the
completed build `release_run_id` and the
`manifest_signature`. `docker-publish.yml` has no tag trigger; it publishes only
when dispatched manually with the same `release_run_id` and
`manifest_signature`, plus `confirm=PUBLISH`, a stable SemVer tag, and that
tag's commit SHA.

`release-rehearsal.yml` is dispatch-only and non-publishing. It substitutes
branch dispatch metadata for the production tag-push metadata and a
disposable in-run Ed25519 key for the offline founder key, so the tag-push
event check, tag-ref revalidation, the release gate and gold-gate job
requirement, the protected environments, offline founder signing, registry
preflights, publication steps, and independent version binding stay
unexercised; everything else transcribes the production manifest build,
cross-run retrieval, and verification code, with release-contract tests
pinning the shared step markers against drift.
It runs under `contents: read` (plus `actions: read` for retrieval), enters
no environment, holds no credential beyond the job token, and never reads
the repository release-gate variable.

Every same-repository pull request to `main` also runs a read-only
`Release Environment Verification` job in `ci.yml`. It checks out with
`persist-credentials: false` and runs `scripts/verify-release-environment.sh`
for both the `release` and `docker-release` environments with
`GH_TOKEN: ${{ github.token }}` under `permissions: contents: read`. The job
has no deployment environment, publication steps, registry calls, or release
secrets; fork pull requests are skipped. A pass reports the environment
configuration GitHub returns at check time: it is configuration-drift
detection, not evidence of independent review.

Environment protection is a deliberate-action control, not an authorization
boundary. Requiring reviewers on the `release` and `docker-release`
environments makes an approval a deliberate act; it does not stop a repository
writer from changing these workflows or the environment settings. npm and PyPI
publication use OIDC trusted publishing, so neither needs an npm or PyPI token
secret. npm is staged for maintainer review and approval with 2FA; the workflow
does not direct-publish the package. Recommended hardening, not yet verified:
move `DOCKERHUB_USERNAME`, `DOCKERHUB_TOKEN`, and `ATB_SIGNING_KEY_PEM` to
environment-scoped secrets on
those environments, and prevent self-review of environment approvals.

Actions are pinned to full commit SHAs. Update a pin by reviewing the upstream
release and changing the `uses:` line in a focused pull request.
