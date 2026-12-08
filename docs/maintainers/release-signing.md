# Release manifest signing

This document describes maintainer-only release manifest signing: supply-chain
tooling for people who cut ATB releases, not a product feature, not part of
the public `atb` CLI, and not a claim of independent assurance.

## Purpose and trust boundary

The signature proves that the holder of the allowlisted private key authorised
the exact manifest bytes, and therefore the recorded version, source commit,
and artefact hashes. It does not prove build reproducibility, capture
completeness, truth, identity, or correct behaviour. The manifest and
signature are published so recipients can verify a release independently of
the workflow that produced it.

## Manifest format

The schema is `atb.release.manifest.v1`. The fields, in order, are:

```
{
  "schema": "atb.release.manifest.v1",
  "version": "<stable SemVer, no v>",
  "source_commit": "<40 lowercase hex>",
  "signer": {
    "key_id": "<allowlist key id>",
    "der_sha256": "<64 lowercase hex>"
  },
  "artefacts": [
    {
      "name": "<artefact name>",
      "sha256": "<64 lowercase hex>",
      "size": <bytes>
    }
  ]
}
```

The signed bytes are canonical: two-space-indented JSON in the field order
above, artefacts sorted by `name`, and one trailing newline. Version is stable
SemVer without `v`; source commit is 40 lowercase hex. The detached Ed25519
signature covers these exact bytes with no domain prefix, so verification must
use the same bytes.

The signature file is raw 64 bytes, as produced by OpenSSL
`pkeyutl -sign -rawin`, or base64 text; `atb-release` accepts both. Decode
base64 before `openssl pkeyutl -verify`, or verify with `atb-release`.

## Signer allowlist

`release/signers.json` uses schema `atb.release.signers.v1` and contains the
public key as `public_key_pem`, the `key_id`, and the DER fingerprint:

- `key_id`: `atb-release-2026`
- DER SHA-256:
  `46f098a593e93b887f03551e39f5c5e1fafd058b1924d75afb1ebd05a5ab2b9f`

The private key is offline and never in the repository or CI; no workflow
reads it. A contract test pins the entry and fingerprint. The allowlist is
repository content, so a repository writer can change it; protected branches
and tags plus review are the control. Pin the fingerprint out of band and
verify against that value rather than trusting a freshly downloaded allowlist.

## Publication gate

### `release.yml`

The build job generates an unsigned canonical `release-manifest.json` from
exactly the artefacts it will publish and uploads it as the `release-manifest`
action artifact. The publish job requires a detached signature. It resolves
the source run from the required `release_run_id`, which must name a completed
`Release` push run for the same tag and commit whose validate, build, verify,
and gold-gate jobs succeeded; the publisher never accepts its own run as the
source, its eligibility checks run unconditionally, and the source run's
`head_branch` must equal the release tag exactly, so absent, null, or empty
branch metadata is rejected instead of skipping the check. It downloads that
run's artefacts and manifest. It verifies the signature, version, commit,
and every artefact hash before its first external write, the draft GitHub
Release. PyPI and npm staging follow behind the same gate.
 The build job's GitHub Actions artifact uploads are CI storage for later
jobs, not publication.

A tag push therefore builds and verifies the artefacts and uploads the
unsigned manifest, and its publish job is skipped. Publishing requires a
manual `workflow_dispatch` of `Release` on the tag with
`release_run_id` set to the completed build run and `manifest_signature` set
to the base64 of the 64-byte signature. The manifest and signature are
attached to the draft GitHub Release.

### `docker-publish.yml`

Docker publication additionally requires `release_run_id` and
`manifest_signature`. Before Docker Hub login and the staging push, it
downloads the same release artefacts and signed manifest and
verifies the full artefact set. The image digest is produced only by the push,
so it is not bound by this pre-write check; the manifest binds the release
version, source commit, and release artefact hashes, and the image is built
from that same tag commit.

## Offline signing

Signing is founder-only and happens outside CI. Use OpenSSL 3.6.4 with
`pkeyutl -sign -rawin`, and keep the private key offline.

Before signing, review `release-manifest.json`: the version, `source_commit`,
signer key id, and artefact names and hashes. Confirm `signer.key_id` is
`atb-release-2026` and `signer.der_sha256` is
`46f098a593e93b887f03551e39f5c5e1fafd058b1924d75afb1ebd05a5ab2b9f`, compared with
a fingerprint pinned out of band: a swapped allowlist can keep the same key id,
so the fingerprint check is part of the human authorisation. The signature
authorises exactly those recorded values; signing is the human authorisation
step, not an automated one. Download the manifest from the completed build run,
then sign the exact bytes and dispatch `Release` with the single-line base64
signature:

```bash
gh run download <BUILD_RUN_ID> --repo pcguest/atb -n release-manifest
openssl pkeyutl -sign \
  -inkey atb-release-2026.private.pem \
  -rawin -in release-manifest.json -out release-manifest.sig
base64 < release-manifest.sig | tr -d '\n' > release-manifest.sig.b64
gh workflow run release.yml --repo pcguest/atb --ref v<VERSION> \
  -f release_run_id=<BUILD_RUN_ID> \
  -f manifest_signature="$(cat release-manifest.sig.b64)"
```

For Docker, dispatch `docker-publish.yml` with `confirm=PUBLISH`, the tag, its
commit SHA, the same tag-push build run (`release_run_id`), and the same
`manifest_signature`. The Docker gate verifies that run's validate, build,
verify, and gold-gate jobs before Docker Hub login; it does not depend on the
`Release` publish dispatch.

## Independent verification

Extract the announced public key, check its fingerprint, and verify the
signature:

```bash
jq -r '.signers[0].public_key_pem' release/signers.json > atb-release-2026.pub.pem
openssl pkey -pubin -in atb-release-2026.pub.pem -outform DER | openssl dgst -sha256
# Must equal 46f098a593e93b887f03551e39f5c5e1fafd058b1924d75afb1ebd05a5ab2b9f.
openssl pkeyutl -verify -pubin -inkey atb-release-2026.pub.pem \
  -rawin -in release-manifest.json -sigfile release-manifest.sig
```

Compare the fingerprint with one pinned out of band; a copy from the same
repository does not establish that the allowlist itself is authentic. Decode a
base64 signature before `-sigfile`.

Or use the maintainer tool against the downloaded artefacts, one
`--artefact <name>=<path>` per manifest entry:

```bash
atb-release verify \
  --manifest release-manifest.json \
  --signature release-manifest.sig \
  --signers release/signers.json \
  --version <VERSION> \
  --commit <40 lowercase hex> \
  --artefact <name>=<path> \
  --require-all-artefacts
```

Exit codes are 0 on success, 1 on a usage error, and 2 on a verification
failure. The tool reports what it checked; it does not assess build
reproducibility or the meaning of the evidence.

## Limitations

- The signature proves authorisation of the exact manifest bytes by the
  allowlisted key holder. It does not prove build reproducibility, capture
  completeness, truth, identity, or correct behaviour.
- The allowlist is repository content, so a repository writer can change it;
  protected branches and tags plus review are the control. Pin the fingerprint
  out of band for independent verification.
- Manual approval of the staged npm version and making the GitHub Release
  public remain human actions after the verified gate.
- A tag-push release no longer publishes on its own. This is deliberate.
- Verification and the third-party publish action are separate steps: a
  compromised publish job could read different bytes after verification. The
  published manifest and signature let recipients detect a mismatch, but
  detection is after publication.
- Build-job GitHub Actions artifact uploads are CI storage for later jobs, not
  publication.
- The Docker image digest is produced by the push and is not bound by the
  pre-write check. Cypress Cloud test-history recording and CodeQL SARIF upload
  are external writes, not release-artefact publishers, and are not covered by
  this gate.
- The Docker image is a separate build with different linker flags; its `atb`
  binary is not byte-identical to the manifest's CLI binaries, and a consumer
  cannot verify the image from the manifest. The manifest proves the release
  artefact set and source commit only.
- `docker-publish.yml` executes workflow code from the dispatched ref (`main`),
  not the tag; a writer who can change `main` can weaken the gate. Protected
  `main` and the `docker-release` environment approval are the controls; the
  Docker gate is not tag-bound.
- The manifest covers the listed release artefacts, not the ATB evidence
  bundle (signed separately with `ATB_SIGNING_KEY_PEM`) and not arbitrary
  assets added to the draft GitHub Release after the workflow. Audit the draft
  asset list before making it public.
- `ATB_SIGNING_KEY_PEM` and `DOCKERHUB_TOKEN` are repository-scoped secrets; a
  repository writer who can change workflows can exfiltrate them without
  environment approval. Environment-scoped secrets are the control.

Publishing remains disabled. `RELEASE_GATE_ENABLED` must still be `true`, and
the protected `release` and `docker-release` environments must still exist
with the sole-founder reviewer policy in the [release runbook](./release.md).
This change sets neither and publishes nothing.
