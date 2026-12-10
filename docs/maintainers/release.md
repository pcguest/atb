# Release runbook

Steps to cut a new ATB release. Replace `<NEW>` with the target version
(e.g. `1.10.0`) and `<OLD>` with the version being superseded.

For the standing maintainer workflow and versioning rules, see
[`CONTRIBUTING.md`](../../CONTRIBUTING.md) and
[`VERSIONING.md`](../../VERSIONING.md).

## Release provenance and credentials

Release-line commits and tags use the maintainer identity and signing-key
fingerprint recorded in the protected release configuration. A release must
not move an existing public tag or replace immutable registry bytes. Before
tagging, verify commit and tag signatures, search commit bodies for unintended
authorship trailers, run `make gate-gold-release`, and confirm version
agreement across the CLI, SDKs, and viewer.

The release workflow uses secret names only; values never belong in source or
logs:

- `GITHUB_TOKEN`: job-scoped GitHub release automation token.
- `ATB_SIGNING_KEY_PEM`: protected PKCS#8 Ed25519 key for the final release
  evidence bundle. See [key management](../evidence/key-management.md).
- `DOCKERHUB_USERNAME` and `DOCKERHUB_TOKEN`: Docker publication credentials,
  used only by the protected `docker-release` publish job.

PyPI uses GitHub OIDC trusted publishing, not a repository token. npm
publication is staged with GitHub OIDC trusted publishing for
`@pcguest/atb-sdk`: the publish job keeps `id-token: write` and stages a version
without `NODE_AUTH_TOKEN`, an npm token, or a token-auth `.npmrc`. There is no
repository or environment npm token. The trusted publisher must be configured
on npm for repository `pcguest/atb`, workflow `release.yml`, environment
`release` (the publish job's environment), and package `@pcguest/atb-sdk`.
Staged publishing requires npm CLI >= 11.15.0 and Node >= 22.14.0 (the workflow
installs `npm@11.15.0` on Node 22), and the workflow runs
`npm stage publish "$package_tarball" --access public --provenance`. Configure
the trusted publisher as stage-only (`--allow-stage-publish`) and do not grant
`--allow-publish` initially. Staging does not make the package public: a
maintainer must review the staged version and approve it with 2FA through the
npm CLI or UI. This workflow never publishes the package publicly on its own.
First-time package registration remains a separate, founder-authorised
operation; this workflow does not publish a placeholder.

Residual risk: a repository writer can edit this workflow. Environment reviewer
restrictions, deployment restrictions, and tag protection are the controls for
a publication run; the OIDC exchange only grants a short-lived credential to
the approved run.

Optional S3 WORM automation uses `ATB_WORM_S3_ACCESS_KEY_ID` and
`ATB_WORM_S3_SECRET_ACCESS_KEY`, scoped to the minimum required object-write
and retention operations.

## Release gate

Publication is founder-controlled and fails closed. Part of the gate is
enforced by tracked source; the rest is administered by GitHub. A release
cannot publish until all of the following repository settings exist:

- Repository variable `RELEASE_GATE_ENABLED` set to `true`.
- A protected `release` environment, used by the `Release` workflow's publish
  job, with `pcguest` as the sole required reviewer, founder self-review
  permitted, administrative bypass disabled, and a single custom deployment
  tag restriction `tag:v*.*.*`.
- A protected `docker-release` environment, used by the `Docker Publish`
  workflow's publish job, with the same sole-founder reviewer policy and a
  single custom deployment branch restriction `branch:main`.

### Source-enforced checks

The workflows fail closed on checks that are visible in the repository:

- Both publish jobs order their first steps as checkout → exact tag/SHA
  validation → environment API protection check → publication. Each job runs
  its `Revalidate ...` step before the environment-protection script
  (`scripts/verify-release-environment.sh <environment>`), so code from the
  checkout is not executed until the checked-out commit and tag are confirmed
  to resolve to the expected SHA. The environment check reads the environment
  and its deployment branch policies from the GitHub API using the job's
  `GH_TOKEN`. It exits non-zero unless there is exactly one
  `required_reviewers` rule naming `pcguest` as the sole reviewer, with
  `prevent_self_review` explicitly `false` and `can_admins_bypass` explicitly
  `false`. The `release` environment must have exactly one custom deployment
  tag restriction, `tag:v*.*.*`; `docker-release` must have exactly one custom
  deployment branch restriction, `branch:main`. API errors, malformed JSON, a
  missing or duplicate rule, a different reviewer, a missing or wrong flag,
  extra or wrong deployment restrictions, and a mismatched environment name
  all fail the job. The `v*.*.*` tag pattern is only the environment's
  deployment restriction: `release.yml` separately enforces the stable
  `vMAJOR.MINOR.PATCH` version-tag format before publication.
- `ci.yml` runs a read-only `Release Environment Verification` job on every
  same-repository pull request targeting `main`. It checks out with
  `persist-credentials: false` and runs
  `scripts/verify-release-environment.sh release` and
  `scripts/verify-release-environment.sh docker-release` with the job's
  `GH_TOKEN` under `permissions: contents: read`. The job has no deployment
  environment, publication steps, registry calls, or release secrets; fork
  pull requests are skipped because their token cannot attest this
  repository's configuration. A pass means GitHub currently reports the
  sole-founder policy for both environments — configuration-drift detection
  before merge, not evidence that this pull request or any release was
  independently reviewed.
- Both publish gates verify the signed release manifest before their first
  external write: `release.yml` before creating the draft GitHub Release, and
  `docker-publish.yml` before Docker Hub login and the staging push. Each
  requires a detached signature over the canonical manifest, resolves a
  completed `Release` push run at the same commit whose validate, build,
  verify, and gold-gate jobs succeeded, and checks the version, source commit,
  and every artefact hash before any external write. A tag push therefore
  builds and verifies the artefacts and uploads the unsigned manifest, and
  its publish job is skipped; see
  [release manifest signing](./release-signing.md).
- `docker-publish.yml` pushes only a unique staging tag
  (`staging-<version>-<run-id>-<run-attempt>`) first. It resolves the staging
  index digest and each `linux/amd64` and `linux/arm64` child manifest digest,
  pulls and verifies each child's OCI version label and embedded ELF
  architecture, executes the binary only on the runner's native platform, and
  only then promotes the verified index digest to `vMAJOR.MINOR.PATCH` and
  `vMAJOR.MINOR`. No public release tag is assigned before verification.
- `release.yml` keeps the GitHub Release in draft after staging the npm
  package; it does not make the release public from CI.

### Signed release manifest

Release publication is gated on a detached Ed25519 signature over a canonical
manifest of the exact release artefacts. The build job in `release.yml`
generates an unsigned `release-manifest.json` from the artefacts it will
publish and uploads it as the `release-manifest` action artifact. The publish
job requires a signature: it resolves from `release_run_id` a completed
`Release` push run at the same commit whose validate, build, verify, and
gold-gate jobs succeeded, downloads that run's artefacts and manifest,
verifies the signature, version, commit, and every artefact hash, and only
then makes its first external write (the draft GitHub Release).
PyPI and npm staging follow the same gate. `docker-publish.yml` runs the same
verification before Docker Hub login and the staging push. A tag push skips
the publish job entirely; publication needs an explicit signed dispatch
carrying the manifest signature. This proves that the allowlisted key holder
authorised those exact bytes, not that the build is reproducible or that the
artefacts are correct. See [release manifest signing](./release-signing.md).

### Provider-administered controls

GitHub, not this repository, administers the actual protection settings:

- The reviewer identity and count, the `prevent_self_review` and
  `can_admins_bypass` settings, and the deployment restrictions are configured
  by repository administrators on each environment. The policy is deliberately
  `pcguest` as the sole reviewer, with founder self-review permitted and
  administrative bypass disabled; this is an operator control, not independent
  review. The API check can confirm the configuration that GitHub reports for
  this run; it cannot prove who authored or reviewed the release.
- Branch protection, tag protection, deployment branch policies, environment
  secrets, and organisation policies are also provider-side. They are not
  encoded in these workflows.

Approving the environment run is a deliberate action to publish. This document
does not assert that the provider settings are configured: they are repository
configuration, not tracked files. Until they are in place, the source check and
the existing gate stop the workflow and publish nothing. The `release`
workflow separately rejects tags that do not match the stable
`vMAJOR.MINOR.PATCH` version-tag format, independent of the environment's
`v*.*.*` tag restriction.

Environment protection is a deliberate-action control, not an authorization
boundary. An environment approval records that a person approved that specific
run; founder self-review means it may be the same person who prepared the
release. It does not prevent a repository writer from editing these workflow
files or the environment settings. Treat the gate as evidence of intent to
publish, not as proof that only trusted code can reach the registry.

The workflows do not claim independent human approval in YAML. They require the
provider to report the sole-founder policy: `pcguest` as the only reviewer,
self-review explicitly permitted, and administrator bypass disabled. Founder
self-review is intentional, so the check is not evidence of independent review
or that a human inspected the release artifacts.

Recommended hardening, not yet verified: move `DOCKERHUB_USERNAME`,
`DOCKERHUB_TOKEN`, and `ATB_SIGNING_KEY_PEM` from repository secrets to
environment-scoped secrets on the `release` and `docker-release` environments,
so a workflow change cannot read them without an approved run. The source now
fails closed unless the environment API reports the sole-founder policy
(`pcguest` only, `prevent_self_review: false`, `can_admins_bypass: false`) and
the expected deployment restriction, but the actual provider settings and the
secret scope change remain administrator actions not verified by repository
tests.

### Docker publication is manual

`docker-publish.yml` has no tag trigger. Publish an image by dispatching the
workflow with five required inputs:

- `confirm`: must be exactly `PUBLISH`.
- `tag`: a stable SemVer tag, `vMAJOR.MINOR.PATCH`.
- `expected_sha`: the full 40-character lowercase hex commit SHA that the tag
  must resolve to.
- `release_run_id`: the completed `Release` push run for that tag whose
  validate, build, verify, and gold-gate jobs succeeded.
- `manifest_signature`: base64 of the detached manifest signature.

The gate rejects any repository other than `pcguest/atb`, a wrong confirmation
string, a malformed tag or SHA, a `RELEASE_GATE_ENABLED` value other than
`true`, and any tag whose commit does not match `expected_sha`. The published
manifest carries `vMAJOR.MINOR.PATCH` and `vMAJOR.MINOR` only. Promoting
`:latest` is a separate, explicitly approved operation and never happens
automatically.

Before Docker Hub login and the staging push, the workflow downloads that
run's release artefacts and signed manifest and verifies the full artefact
set. The image digest is produced only by the push, so it is not bound by
that pre-write check; the manifest binds the release version, source commit,
and release artefact hashes, and the image is built from that same tag commit.

Limits of this gate:

- The image is a separate build with different linker flags; its `atb` binary
  is not byte-identical to the manifest's CLI binaries, and a consumer cannot
  verify the image from the manifest. The manifest proves the release artefact
  set and source commit only.
- `docker-publish.yml` executes workflow code from the dispatched ref (`main`),
  not the tag, so a writer who can change `main` can weaken the gate. Protected
  `main` and the `docker-release` environment approval are the controls; the
  Docker gate is not tag-bound.

The unprivileged `build` jobs have no registry credentials and never push;
they validate the tag locally. Publication rebuilds the multi-architecture
image, but pushes only a unique staging tag
(`staging-<version>-<run-id>-<run-attempt>`) inside the protected
`docker-release` environment, after revalidating both the checked-out `HEAD`
and the tag against `expected_sha` immediately before the registry login. It
then resolves the staging index digest and the `linux/amd64` and `linux/arm64`
child manifest digests from `docker buildx imagetools inspect --raw`, pulls each
child by digest, re-checks the OCI version label and the embedded ELF
architecture, and executes the `atb version` output only on the publish
runner's native platform (`linux/amd64`), because that job does not install
QEMU/binfmt emulation for `linux/arm64`. Only after all child checks pass does
it promote the verified index digest to `vMAJOR.MINOR.PATCH` and `vMAJOR.MINOR`
with `docker buildx imagetools create`, then verify both promoted tags resolve
to that same index digest and record it. No public release tag is assigned
before verification.

Publication is serialized per release tag (`concurrency.group` is
`docker-publish-<tag>`) with `cancel-in-progress: false`, so a second dispatch
for the same tag waits instead of racing the first. Before the build and push,
the publish job inspects the immutable `vMAJOR.MINOR.PATCH` manifest with
`docker buildx imagetools inspect` and fails if it already exists: the
immutable version tag is never overwritten, and replacing it requires a
separate, explicitly approved operation. Only an absent manifest proceeds; any
other inspection failure fails closed. The documented mutable `vMAJOR.MINOR`
tag is not checked. The staging tag is logged before the push, and the staging
index digest is resolved, verified, and recorded before promotion.

## 1. Consolidate CHANGELOG

Move the `[Unreleased]` content into a new `## [v<NEW>] - <date>` block.
Leave `[Unreleased]` with only `<!-- No unreleased changes. -->`.

```bash
$EDITOR CHANGELOG.md
```

## 2. Bump version strings

Each location must be updated manually. `scripts/check-versions.sh` uses
the latest git tag as the release source of truth and checks the tracked
version locations against it.

Use the portable `sed -i.bak ... && rm -f ...bak` form shown below. Bare
`sed -i ''` is BSD/macOS-only and fails on GNU/Linux.

### Go CLI

```bash
sed -i.bak 's/version[[:space:]]*= "<OLD>"/version         = "<NEW>"/' cmd/atb/main.go && rm -f cmd/atb/main.go.bak
go build ./...   # confirm it compiles
```

### Python SDK

```bash
sed -i.bak 's/^version = "<OLD>"/version = "<NEW>"/' sdk/python/pyproject.toml && rm -f sdk/python/pyproject.toml.bak
sed -i.bak 's/__version__ = "<OLD>"/__version__ = "<NEW>"/' sdk/python/atb/__init__.py && rm -f sdk/python/atb/__init__.py.bak
```

### TypeScript SDK

```bash
cd sdk/typescript
npm version <NEW> --no-git-tag-version
npm install --package-lock-only   # updates package-lock.json without touching node_modules
sed -i.bak 's/^export const SDK_VERSION = "<OLD>";/export const SDK_VERSION = "<NEW>";/' src/index.ts && rm -f src/index.ts.bak
cd ../..
```

### Web

```bash
cd web
npm version <NEW> --no-git-tag-version
npm install --package-lock-only
cd ..
```

### Security policy

Update the supported-version table in `SECURITY.md` so `<NEW>` is the first
`Yes` row and the superseded line is `No`.

### Verify agreement

```bash
ATB_SKIP_TAG_CHECK=1 bash scripts/check-versions.sh   # must exit 0
```

## 3. README badge

```bash
sed -i.bak 's/release-v<OLD>-blue/release-v<NEW>-blue/' README.md && rm -f README.md.bak
sed -i.bak "s/Source version: \[\`v<OLD>\`\]/Source version: [\`v<NEW>\`]/" README.md && rm -f README.md.bak
```

## 4. Run all test suites

For the authoritative clean-clone founder and package-consumer sequence, use
[local release-candidate acceptance](./local-acceptance.md). It covers the
isolated Python and Node environments, flagship incident, tamper failures,
Firefox viewer, packed SDKs, and installed CLI path.

```bash
go build ./...
go test -race ./...
cd sdk/typescript && npm run typecheck && npm test && cd ../..
cd sdk/python && python -m pytest && cd ../..
```

Run the release preflight before opening the release PR. Contributors without
a running Docker daemon may skip the local Docker smoke build; the
`docker-publish.yml` workflow validates the image in unprivileged build jobs
and pushes only from the protected publish job after release-gate approval.
The local Docker smoke requires Docker Buildx and either native execution or
binfmt/emulation for both `linux/amd64` and `linux/arm64`. It independently
checks the embedded ELF architecture because an emulated runtime pass does not
prove that the executable matches the image platform. If the local Docker
smoke is skipped, both native hosted platform jobs remain mandatory.

```bash
SKIP_DOCKER=1 scripts/release-check.sh
```

## 5. Commit and open a release PR

```bash
git switch -c release/v<NEW>

git add CHANGELOG.md
git commit -m "chore(changelog): write v<NEW> block"

git add cmd/atb/main.go sdk/python/pyproject.toml sdk/python/atb/__init__.py \
        sdk/typescript/package.json sdk/typescript/package-lock.json \
        sdk/typescript/src/index.ts web/package.json web/package-lock.json
git commit -m "chore(release): bump version strings to <NEW>"

git add README.md SECURITY.md
git commit -m "docs(release): bump badge, supported version and docs to v<NEW>"

# Stage any other files changed by this release explicitly (for example docs/).
# Do not use `git add -A`: .venv-release/ is not ignored.

git push -u origin release/v<NEW>

gh pr create \
  --title "chore(release): prepare v<NEW>" \
  --body "Prepare v<NEW> for merge to main and tagging."
```

Merge the release PR to `main` after CI passes.

## 6. Tag from `main`, build, and sign the manifest

```bash
git switch main
git pull origin main
git tag -a v<NEW> -m "v<NEW>"
git push origin v<NEW>
```

Wait for the tag-triggered `Release` run's validate, build, verify, and
gold-gate jobs to succeed. Its publish job is skipped because publication
runs only on a manual dispatch; a tag push never enters the publish job or
reaches the signature gate. The build produces an unsigned canonical
`release-manifest.json` from exactly the artefacts the publish job will ship
and uploads it as the `release-manifest` action artifact.

A tag push no longer publishes on its own. Do not create a GitHub Release
manually: the `Release` workflow owns the draft, registry publication, and
retained evidence bundle. It leaves the GitHub Release in draft; a maintainer
makes it public only after the npm package is public.

Download that build's manifest (see
[release manifest signing](./release-signing.md)):

```bash
gh run download <BUILD_RUN_ID> --repo pcguest/atb -n release-manifest
```

Before signing, review `release-manifest.json`: the version, `source_commit`,
signer key id, and artefact names and hashes. Confirm `signer.key_id` is
`atb-release-2026` and `signer.der_sha256` is
`46f098a593e93b887f03551e39f5c5e1fafd058b1924d75afb1ebd05a5ab2b9f`, compared with
a fingerprint pinned out of band: a swapped allowlist can keep the same key id,
so the fingerprint check is part of the human authorisation. The signature
authorises exactly those recorded values, and signing is the human
authorisation step, not an automated one.

Sign the exact bytes as the founder and encode the signature on one line:

```bash
openssl pkeyutl -sign -inkey atb-release-2026.private.pem \
  -rawin -in release-manifest.json -out release-manifest.sig
base64 < release-manifest.sig | tr -d '\n' > release-manifest.sig.b64
```

Then dispatch `Release` on the tag with the completed build run and the base64
signature:

```bash
gh workflow run release.yml --repo pcguest/atb --ref v<NEW> \
  -f release_run_id=<BUILD_RUN_ID> \
  -f manifest_signature="$(cat release-manifest.sig.b64)"
```

The dispatch requires a completed `Release` push run at the same commit whose
validate, build, verify, and gold-gate jobs succeeded. The manifest and
signature are attached to the draft GitHub Release.

The `Release` workflow contains its own gold gate (`make gate-gold-release`,
including the repository's ≥80% aggregate Go coverage threshold). A tag push
triggers only `Release`; `Docker Publish` has no tag trigger and does not run
on a tag push. Dispatch it with `confirm=PUBLISH`, the tag, its commit SHA, the
same tag-push build run (`release_run_id`), and the same `manifest_signature`.
The Docker gate checks that run's validate, build, verify, and gold-gate jobs
before Docker Hub login. Both publication paths must complete before
announcing the release.

Publication stages immutable artefacts in a fixed order: publish already
verified artefacts, append all capture evidence before signing the retained
evidence bundle, and leave the GitHub Release in draft. The workflow does not
make the GitHub Release public, because the npm package is only staged for
maintainer approval. Publication is not retried automatically: if it stops
partway, resuming the remaining steps is a manual operator action (see step 7).

## 7. Verify automated publication

```bash
gh run list --repo pcguest/atb --workflow release.yml --limit 3
gh run list --repo pcguest/atb --workflow docker-publish.yml --limit 3
gh release view v<NEW> --repo pcguest/atb
```

The `Release` workflow first creates a draft, publishes the already verified
Python artifact, stages the verified npm package for maintainer approval, signs
and attaches the final ATB release-evidence bundle, and leaves the GitHub
Release in draft. After the run, review the staged npm version and approve it
with 2FA through the npm CLI or UI; the workflow itself never publishes the
package publicly. Make the GitHub Release public only after the npm version is
public.

Verify the signed manifest before treating the run as authoritative:

```bash
openssl pkeyutl -verify -pubin -inkey atb-release-2026.pub.pem \
  -rawin -in release-manifest.json -sigfile release-manifest.sig
```

Alternatively, run `atb-release verify ... --require-all-artefacts` against the
downloaded
artefacts, as described in [release manifest signing](./release-signing.md).
The manifest and signature are release assets on the draft GitHub Release.

If any step fails, leave the draft and registry state intact, record which
immutable registries accepted the version, and fix the workflow without
changing published bytes. GitHub does not automatically retry a partial
registry publication, and the resumption boundary depends on how far
publication got. A publish dispatch without `skip_pypi` cannot resume after
PyPI has accepted the version: the pre-publication existence check fails
closed. Likewise, once `docker-publish.yml` has created the public
`vMAJOR.MINOR.PATCH` image tag, re-dispatching it stops at the immutable-tag
guard, so re-dispatch is not a valid post-promotion recovery; it is only
usable while that public tag is still absent. For the `Release` registries,
the only manual resumption is a `workflow_dispatch` of `Release` on the
release tag with the appropriate skip input and the signed-manifest inputs
(`release_run_id` and `manifest_signature`), used only after separately
verifying that the exact version and artefact hashes already exist. Anything
that changes published bytes, or a promoted image, requires a new version.

Registry publication is serialized per ref: the `Release` workflow keeps its
workflow-level `release-<ref>` lock for build and validation, and the `publish`
job adds a separate `atb-release-<ref>` lock with `cancel-in-progress: false`.
A second run for the same ref waits rather than cancelling an in-progress
publication.

`Release` also accepts two `workflow_dispatch` boolean inputs, `skip_pypi` and
`skip_npm`, both defaulting to `false`. Tag pushes cannot set them and do not
reach publication. Use a skip only to resume a partial publication after
manually verifying that the exact version and the same artefact hashes already
exist in that registry: the input removes that registry's publish step and its
pre-publication existence check for that dispatch. With both `false` (the
default), both registries are checked and published. A dispatch without
`skip_pypi` therefore cannot resume after PyPI publication; it fails the
existence check. Resume by dispatching `Release` against the release tag with
the appropriate skip input and the signed-manifest inputs. Do not set a skip
to work around a version collision.

## 8. Close tracking issues

Comment on any issues resolved by the release, then close them.

```bash
gh issue comment <N> --repo pcguest/atb --body "Closed by v<NEW>. <brief note>."
gh issue close <N> --repo pcguest/atb
```

## Hosted release-workflow rehearsal

`.github/workflows/release-rehearsal.yml` is a manual-only, non-publishing
rehearsal of the signed release-manifest hand-off. It enters no release
environment, holds no registry credential, requests no OIDC permission,
performs no publication step, and does not read the release-gate variable;
publishing stays gated exactly as before. Its evidence is the run record
itself: source and consumer run ids, the commit SHA, the manifest SHA-256,
and the job outcomes.

The rehearsal substitutes branch dispatch metadata for the production
tag-push metadata, so these production checks are deliberately left
unexercised:

- the source-run tag-push (`event == push`) check;
- tag-ref binding: comparing the source run's head branch to the release
  tag, and revalidating `refs/tags/<tag>^{commit}` against the workflow SHA;
- the release gate and the `release` environment protection policy;
- the gold-gate job-conclusion requirement in source-run resolution;
- offline founder signing with the retained `atb-release-2026` key and the
  committed `release/signers.json` allowlist (the rehearsal signs in-run
  with a disposable Ed25519 key and rebuilds the allowlist from the
  dispatch public key);
- tag-bound version source: production verifies the version taken from the
  release tag (`GITHUB_REF_NAME#v`) against the manifest, while the
  rehearsal has no tag and derives the expected version from the trusted
  checked-out source (it builds `cmd/atb` from this commit and reads that
  build's version). The expected version is therefore independent of both
  the manifest and the retrieved binary, and the retrieved binary is never
  executed;
- registry existence preflights and every publication step.

Everything else transcribes the production path (a release-contract test
pins the shared step markers against drift): the `atb-release` verifier
build, the unsigned manifest generation with its artefact-count guard, the
source-run resolution guard (head branch, head SHA, completed status,
workflow path, and job conclusions, with the substituted values), the
`gh run download` retrieval with the job token, the detached-signature
intake with the 64-byte check, and
`atb-release verify --require-all-artefacts` over the retrieved artefacts.
The consumer treats every retrieved file as data: it verifies the detached
signature and each artefact hash without executing a downloaded artefact,
and the expected version used by both positive verification and the
modified-artefact control comes from the checked-out source.

Run it after landing the workflow on a rehearsal branch, dispatching both
runs from the same ref with no commits in between (the consumer's head-SHA
guard rejects a source run from any other commit):

```bash
BRANCH=<rehearsal-branch>
gh workflow run release-rehearsal.yml --ref "$BRANCH"
# After the source run completes, capture its run id as SOURCE_RUN, then:
SIG="$(gh run view "$SOURCE_RUN" --log | sed -n 's/.*REHEARSAL_MANIFEST_SIGNATURE=//p' | tail -n 1)"
PUB="$(gh run view "$SOURCE_RUN" --log | sed -n 's/.*REHEARSAL_SIGNER_PUBLIC_KEY=//p' | tail -n 1)"
gh workflow run release-rehearsal.yml --ref "$BRANCH" \
  -f source_run_id="$SOURCE_RUN" \
  -f manifest_signature="$SIG" \
  -f signer_public_key="$PUB"
```

The consumer run proves three things and fails otherwise: the retrieved
artefacts verify against the disposable-key signature, a wrong source run
(the consumer's own in-progress run id) is rejected by the completed-status
guard, and a byte-modified artefact is rejected with a size mismatch. The
consumer's job summary records the acceptance evidence: source and consumer
run ids, commit SHA, manifest SHA-256, and the outcome of each check.

Optionally, dispatch the consumer once with `source_run_id` pointing at any
other completed run in the repository to watch the resolution guard reject
a real mis-dispatch end to end; that dispatch is expected to fail.

## Recovery exercise

Quarterly, restore the project from a fresh clone, run the full gate, restore
only the named CI credentials from the secret manager, verify PyPI OIDC trust,
and dry-run the build portion of the release workflow. Record date, operator,
result, and blockers. The pragmatic targets are a restore time under two hours
and a recovery point at the latest pushed commit or tag.
