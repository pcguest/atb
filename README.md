# ATB: portable evidence for AI-agent incidents

Source version: [`v2.0.1`](CHANGELOG.md) (unreleased source candidate; not a publication claim).

[![CI](https://github.com/pcguest/atb/actions/workflows/ci.yml/badge.svg)](https://github.com/pcguest/atb/actions/workflows/ci.yml)
[![Go version](https://img.shields.io/badge/go-1.26.11-blue)](https://go.dev/)
[![MIT licence](https://img.shields.io/badge/licence-MIT-green.svg)](LICENSE)

ATB captures agent and tool activity in portable, tamper-evident bundles that
can be verified offline.

**ATB proves the integrity and order of records in a bundle. It does not prove
that every relevant event was captured, that the actor was honest, or that a
recorded claim is true.**

The pinned CLI code revision for this developer preview is
`07ec8ba793a5f0cf5ca99a95e7e280131b6863b4`. It covers local capture, portable
bundles, integrity verification, optional signing, profile evaluation, and
machine-readable output. This documentation correction sits above that code
revision and does not alter CLI behaviour. This preview is not a published
release, a custody service, or a compliance certification.

The preview scope is the Go CLI only. The Python and TypeScript SDK examples
are supporting documentation; their execution is not part of the preview
scope. ATB retains its tested Python 3.9 SDK contract for the v1 patch line.
Its install path is verified by the Python 3.9 compatibility CI job; the
security audit runs on Python 3.11. Python 3.9 reached upstream end of life in
October 2025; retention is a dated compatibility decision. See the
[support matrix](docs/maintainers/support-matrix.md) and
[security gate policy](docs/maintainers/security-gate-policy.md).

The source-built investigation UI remains an experimental local surface. It
is implemented, and independent manual keyboard, screen-reader, focus-order,
and 200%/400% zoom acceptance has not been run or recorded for the pinned code
revision. This page records the candidate and its boundary, not acceptance.

## Quickstart

Choose an installation route:

| Route | CLI verification | Visual investigation |
| --- | --- | --- |
| Published CLI release | Features of that release; use its matching docs | Check that release’s assets and documentation |
| `go install` | Yes, for the module version Go resolves | Install-guidance page only; no embedded investigation UI |
| Source checkout + `make build` | Yes | Experimental embedded UI; implemented, manual accessibility acceptance not run |

Manual check against the linked release and registry pages on **2026-12-11**
(not an independent audit; registry state can change): the latest published
[GitHub release](https://github.com/pcguest/atb/releases/latest),
[Python SDK](https://pypi.org/project/atb-sdk/) and
[TypeScript SDK](https://www.npmjs.com/package/@pcguest/atb-sdk) are **1.18.1**.
The `v2.0.0` tag exists at `fb0c7b6235b3589eca1d75ccff4177dbc353fa8e`; the
[CHANGELOG release record](CHANGELOG.md) reports that its tag-triggered Release
run failed the Gold Release Gate (Layer C), and no 2.0.0 registry publication is
recorded. The current source reports **2.0.1**, prepared to supersede it; a tag
is source availability, not registry publication. SDK packages are libraries,
not the full Go CLI or viewer. Hosted CI, remote tag state and registry
publication are not independently verified by this page; check them separately
before treating this page as release evidence.

Install the pinned CLI code revision without the embedded UI:

```sh
atb_install_dir="$HOME/.local/bin"
GOBIN="$atb_install_dir" go install github.com/pcguest/atb/v2/cmd/atb@07ec8ba793a5f0cf5ca99a95e7e280131b6863b4
export PATH="$atb_install_dir:$PATH"
"$atb_install_dir/atb" version
go version -m "$atb_install_dir/atb"
```

The module version at this checkpoint for that commit is
`v2.0.0-20261109054510-07ec8ba793a5`,
commit `07ec8ba793a5f0cf5ca99a95e7e280131b6863b4`. `atb version` still prints
`2.0.0` from the pinned source string. That pinned string is not a published
release.
`go install github.com/pcguest/atb/v2/cmd/atb@latest` remains the unpinned
module query. It follows [Go’s version-selection rules](https://go.dev/ref/mod#version-queries)
and is not a reproducible pin; it may resolve to a different pseudo-version as
`main` advances. For prerequisites, see
[installation options](docs/getting-started/quickstart.md#2-installation-options).

Create a bundle, record an event, and verify it:

```sh
atb bundle new
atb append ai.request.received --data='{"request_id":"req-1042"}'
atb verify run.atb/bundle.atb
```

For a complete walkthrough, including supporting Python and TypeScript SDK
examples, see the
[five-minute quickstart](docs/getting-started/quickstart.md).

The source build below is optional. It is outside the CLI preview acceptance
sequence. The embedded viewer is implemented and remains experimental.
Independent manual keyboard, screen-reader, focus-order, and 200%/400% zoom
acceptance has not been run or recorded for the pinned code revision.

```sh
git clone https://github.com/pcguest/atb.git
cd atb
git checkout 07ec8ba793a5f0cf5ca99a95e7e280131b6863b4
make build
./atb version
./atb bundle new
./atb append ai.request.received --data='{"request_id":"req-1042"}'
./atb view run.atb/bundle.atb
```

Use Go 1.26.11 and Node.js 22 with npm; dependency downloads require network
access. `make build` builds the web assets before embedding them in `./atb`.
`go install` does not embed that UI.

## Use ATB

- [Examples](examples/README.md), including a reproducible incident walkthrough
- [Capture and integrations](docs/integrations/README.md)
- [Go, Python, and TypeScript SDKs](sdk/README.md)
- [Offline verification](docs/investigate/verify.md)
- [Incident investigation and evidence export](docs/investigate/incidents.md)

Verification is local. Optional signing, timestamp, encryption, and external
custody integrations add capabilities without changing ATB's capture boundary.

## Documentation

Start with the [quickstart](docs/getting-started/quickstart.md) →
[architecture](docs/concepts/architecture.md) →
[verification and limitations](docs/verification-meaning.md) →
[integrations](docs/integrations/README.md) →
[contributing](CONTRIBUTING.md). See the [documentation hub](docs/README.md) for
reference material and task guides.

[Documentation hub](docs/README.md) ·
[Architecture](docs/concepts/architecture.md) ·
[Trust model](docs/concepts/trust-model.md) ·
[Bundle format](docs/specification/bundle-v1.md) ·
[Event semantics](docs/specification/events.md) ·
[Local viewer API](docs/api/README.md)

## Security and contributing

See [SECURITY.md](SECURITY.md) for private vulnerability reporting and
[CONTRIBUTING.md](CONTRIBUTING.md) for setup, development, and validation.
ATB's licence is [MIT](LICENSE).
