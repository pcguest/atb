#!/usr/bin/env bash
#
# Offline release-signing rehearsal. Generates disposable Ed25519 keys, builds
# and signs a canonical release manifest, and proves that verification rejects
# every tampered variant. It never reads a real key, never touches /Users/Shared,
# and performs no publication, registry, or network action.
set -euo pipefail

for tool in openssl python3 go; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    echo "rehearsal: required tool '$tool' is not available" >&2
    exit 1
  fi
done

REPO_ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT

passes=0
failures=0

pass() {
  printf 'PASS %s\n' "$1"
  passes=$((passes + 1))
}

fail() {
  printf 'FAIL %s\n' "$1"
  failures=$((failures + 1))
}

expect_exit_2() {
  local name="$1"
  local expected="$2"
  shift 2
  local status=0
  set +e
  "$@" >"$WORK/case.out" 2>"$WORK/case.err"
  status=$?
  set -e
  if [ "$status" -ne 2 ]; then
    fail "$name (expected exit 2, got $status)"
    sed 's/^/  /' "$WORK/case.err" >&2 || true
    return
  fi
  if ! grep -F -- "$expected" "$WORK/case.err" >/dev/null; then
    fail "$name (stderr does not contain '$expected')"
    sed 's/^/  /' "$WORK/case.err" >&2 || true
    return
  fi
  pass "$name"
}

echo "Building atb-release verifier..."
(cd "$REPO_ROOT" && go build -tags noembed -o "$WORK/atb-release" ./cmd/atb-release)

echo "Generating disposable Ed25519 keys..."
openssl genpkey -algorithm ED25519 -out "$WORK/key-a.pem" >/dev/null 2>&1
openssl genpkey -algorithm ED25519 -out "$WORK/key-b.pem" >/dev/null 2>&1
openssl pkey -in "$WORK/key-a.pem" -pubout -out "$WORK/key-a.pub" >/dev/null 2>&1
openssl pkey -in "$WORK/key-b.pem" -pubout -out "$WORK/key-b.pub" >/dev/null 2>&1

fingerprint() {
  openssl pkey -pubin -in "$1" -outform DER | openssl dgst -sha256 -r | awk '{print $1}'
}

FINGERPRINT_A="$(fingerprint "$WORK/key-a.pub")"
FINGERPRINT_B="$(fingerprint "$WORK/key-b.pub")"
if [ "$FINGERPRINT_A" = "$FINGERPRINT_B" ]; then
  echo "rehearsal: disposable keys unexpectedly share a fingerprint" >&2
  exit 1
fi

python3 - "$WORK/key-a.pub" "$FINGERPRINT_A" "$WORK/signers.json" <<'PY'
import json
import sys

public_key_path, fingerprint, output_path = sys.argv[1], sys.argv[2], sys.argv[3]
with open(public_key_path, encoding="utf-8") as handle:
    public_key_pem = handle.read()
document = {
    "schema": "atb.release.signers.v1",
    "signers": [
        {
            "key_id": "rehearsal-key-a",
            "public_key_pem": public_key_pem,
            "der_sha256": fingerprint,
        }
    ],
}
with open(output_path, "w", encoding="utf-8") as handle:
    json.dump(document, handle, indent=2)
    handle.write("\n")
PY

COMMIT="0123456789abcdef0123456789abcdef01234567"
VERSION="9.9.9"
printf 'synthetic artefact one\n' > "$WORK/first.txt"
printf 'synthetic artefact two\n' > "$WORK/second.txt"

"$WORK/atb-release" manifest \
  --version "$VERSION" \
  --commit "$COMMIT" \
  --signers "$WORK/signers.json" \
  --key-id rehearsal-key-a \
  --artefact "first.txt=$WORK/first.txt" \
  --artefact "second.txt=$WORK/second.txt" \
  --output "$WORK/manifest.json"

openssl pkeyutl -sign -inkey "$WORK/key-a.pem" -rawin -in "$WORK/manifest.json" -out "$WORK/manifest.sig"
openssl pkeyutl -verify -pubin -inkey "$WORK/key-a.pub" -rawin -in "$WORK/manifest.json" -sigfile "$WORK/manifest.sig" >/dev/null

if "$WORK/atb-release" verify \
  --manifest "$WORK/manifest.json" \
  --signature "$WORK/manifest.sig" \
  --signers "$WORK/signers.json" \
  --version "$VERSION" \
  --commit "$COMMIT" \
  --require-all-artefacts \
  --artefact "first.txt=$WORK/first.txt" \
  --artefact "second.txt=$WORK/second.txt" >"$WORK/positive.out" 2>"$WORK/positive.err"; then
  if grep -F -- "status: verified" "$WORK/positive.out" >/dev/null && \
    grep -F -- "artefacts: 2 of 2 verified" "$WORK/positive.out" >/dev/null; then
    pass "signed manifest and both artefacts verify"
  else
    fail "signed manifest and both artefacts verify (output missing expected lines)"
    sed 's/^/  /' "$WORK/positive.out" >&2 || true
  fi
else
  fail "signed manifest and both artefacts verify"
  sed 's/^/  /' "$WORK/positive.err" >&2 || true
fi

expect_exit_2 "missing signature is rejected" "read signature" \
  "$WORK/atb-release" verify \
  --manifest "$WORK/manifest.json" \
  --signature "$WORK/does-not-exist.sig" \
  --signers "$WORK/signers.json" \
  --version "$VERSION" \
  --commit "$COMMIT" \
  --artefact "first.txt=$WORK/first.txt" \
  --artefact "second.txt=$WORK/second.txt"

openssl pkeyutl -sign -inkey "$WORK/key-b.pem" -rawin -in "$WORK/manifest.json" -out "$WORK/manifest-wrong-signer.sig"
expect_exit_2 "wrong signer is rejected" "verification failed" \
  "$WORK/atb-release" verify \
  --manifest "$WORK/manifest.json" \
  --signature "$WORK/manifest-wrong-signer.sig" \
  --signers "$WORK/signers.json" \
  --version "$VERSION" \
  --commit "$COMMIT" \
  --artefact "first.txt=$WORK/first.txt" \
  --artefact "second.txt=$WORK/second.txt"

cp "$WORK/manifest.json" "$WORK/manifest-altered.json"
sed -i.bak 's/"version": "9.9.9"/"version": "9.9.10"/' "$WORK/manifest-altered.json"
expect_exit_2 "altered manifest version is rejected" "verification failed" \
  "$WORK/atb-release" verify \
  --manifest "$WORK/manifest-altered.json" \
  --signature "$WORK/manifest.sig" \
  --signers "$WORK/signers.json" \
  --version "9.9.10" \
  --commit "$COMMIT" \
  --artefact "first.txt=$WORK/first.txt" \
  --artefact "second.txt=$WORK/second.txt"

cp "$WORK/first.txt" "$WORK/first-tampered.txt"
printf 'tampered\n' >> "$WORK/first-tampered.txt"
expect_exit_2 "altered artefact bytes are rejected" "size mismatch" \
  "$WORK/atb-release" verify \
  --manifest "$WORK/manifest.json" \
  --signature "$WORK/manifest.sig" \
  --signers "$WORK/signers.json" \
  --version "$VERSION" \
  --commit "$COMMIT" \
  --artefact "first.txt=$WORK/first-tampered.txt" \
  --artefact "second.txt=$WORK/second.txt"

expect_exit_2 "wrong commit is rejected" "commit mismatch" \
  "$WORK/atb-release" verify \
  --manifest "$WORK/manifest.json" \
  --signature "$WORK/manifest.sig" \
  --signers "$WORK/signers.json" \
  --version "$VERSION" \
  --commit "fedcba9876543210fedcba9876543210fedcba98" \
  --artefact "first.txt=$WORK/first.txt" \
  --artefact "second.txt=$WORK/second.txt"

expect_exit_2 "wrong version is rejected" "version mismatch" \
  "$WORK/atb-release" verify \
  --manifest "$WORK/manifest.json" \
  --signature "$WORK/manifest.sig" \
  --signers "$WORK/signers.json" \
  --version "1.2.3" \
  --commit "$COMMIT" \
  --artefact "first.txt=$WORK/first.txt" \
  --artefact "second.txt=$WORK/second.txt"

if [ "$failures" -ne 0 ]; then
  printf 'Rehearsal failed: %d passed, %d failed.\n' "$passes" "$failures" >&2
  exit 1
fi
printf 'Rehearsal passed: %d cases.\n' "$passes"
echo "No publication, registry, or network action was performed."
