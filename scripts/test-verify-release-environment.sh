#!/usr/bin/env bash
# Local regression fixtures for verify-release-environment.sh. The verifier is
# driven through RELEASE_ENV_JSON, RELEASE_DEPLOYMENT_POLICIES_JSON and
# ATB_RELEASE_ENV_FIXTURE so these tests never call GitHub. GITHUB_ACTIONS is
# cleared for fixture cases because the verifier refuses fixture mode inside
# GitHub Actions.
set -euo pipefail

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
verifier="${script_dir}/verify-release-environment.sh"

make_environment() {
  python3 - "$@" <<'PY'
import json
import sys

name, reviewer, self_review, bypass, custom, protected = sys.argv[1:]

def boolean(value):
    return {"true": True, "false": False, "missing": None}[value]

rule = {
    "type": "required_reviewers",
    "reviewers": [
        {"type": "User", "reviewer": {"login": reviewer}}
    ],
}

if self_review != "missing":
    rule["prevent_self_review"] = boolean(self_review)

result = {
    "name": name,
    "protection_rules": [rule],
    "deployment_branch_policy": {
        "custom_branch_policies": boolean(custom),
        "protected_branches": boolean(protected),
    },
}

if bypass != "missing":
    result["can_admins_bypass"] = boolean(bypass)

print(json.dumps(result))
PY
}

make_policies() {
  python3 - "$@" <<'PY'
import json
import sys

count = int(sys.argv[1])
entries = []

for item in sys.argv[2:]:
    kind, name = item.split(":", 1)
    entries.append({"type": kind, "name": name})

print(json.dumps({
    "total_count": count,
    "branch_policies": entries,
}))
PY
}

duplicate_review_rule() {
  python3 - "$1" <<'PY'
import json
import sys

environment = json.loads(sys.argv[1])
review_rules = [
    rule
    for rule in environment.get("protection_rules", [])
    if isinstance(rule, dict) and rule.get("type") == "required_reviewers"
]
if len(review_rules) != 1:
    raise SystemExit("fixture helper requires exactly one required_reviewers rule")

rule = review_rules[0]
environment["protection_rules"] = [rule, json.loads(json.dumps(rule))]
print(json.dumps(environment))
PY
}

run_case() {
  local description="$1"
  local expected="$2"
  local environment="$3"
  local environment_json="$4"
  local policies_json="$5"
  local output status

  set +e
  output="$(
    env -u GITHUB_ACTIONS \
      ATB_RELEASE_ENV_FIXTURE=1 \
      RELEASE_ENV_JSON="$environment_json" \
      RELEASE_DEPLOYMENT_POLICIES_JSON="$policies_json" \
      bash "$verifier" "$environment" 2>&1
  )"
  status=$?
  set -e

  if [ "$expected" = success ]; then
    if [ "$status" -ne 0 ]; then
      printf 'FAIL: %s (exit %s)\n%s\n' \
        "$description" "$status" "$output" >&2
      exit 1
    fi
  elif [ "$status" -ne 1 ]; then
    printf 'FAIL: %s (exit %s, expected 1)\n%s\n' \
      "$description" "$status" "$output" >&2
    exit 1
  fi

  printf 'PASS: %s\n' "$description"
}

release_env="$(make_environment release pcguest false false true false)"
docker_env="$(make_environment docker-release pcguest false false true false)"

release_patterns="$(make_policies 1 'tag:v*.*.*')"
docker_patterns="$(make_policies 1 'branch:main')"

run_case "founder release environment" success release \
  "$release_env" "$release_patterns"

run_case "founder Docker environment" success docker-release \
  "$docker_env" "$docker_patterns"

run_case "self-review blocked" failure release \
  "$(make_environment release pcguest true false true false)" \
  "$release_patterns"

run_case "self-review flag missing" failure release \
  "$(make_environment release pcguest missing false true false)" \
  "$release_patterns"

run_case "administrator bypass enabled" failure release \
  "$(make_environment release pcguest false true true false)" \
  "$release_patterns"

run_case "administrator bypass missing" failure release \
  "$(make_environment release pcguest false missing true false)" \
  "$release_patterns"

run_case "wrong reviewer" failure release \
  "$(make_environment release another-user false false true false)" \
  "$release_patterns"

run_case "zero reviewers" failure release \
  "${release_env/\"reviewers\": [{\"type\": \"User\", \"reviewer\": {\"login\": \"pcguest\"}}]/\"reviewers\": []}" \
  "$release_patterns"

run_case "missing required reviewer rule" failure release \
  '{"name":"release","can_admins_bypass":false,"deployment_branch_policy":{"custom_branch_policies":true,"protected_branches":false},"protection_rules":[]}' \
  "$release_patterns"

run_case "duplicate required reviewer rule" failure release \
  "$(duplicate_review_rule "$release_env")" "$release_patterns"

run_case "custom restrictions disabled" failure release \
  "$(make_environment release pcguest false false false false)" \
  "$release_patterns"

run_case "protected branches instead of custom restrictions" failure release \
  "$(make_environment release pcguest false false false true)" \
  "$release_patterns"

run_case "environment name mismatch" failure release \
  "$docker_env" "$release_patterns"

run_case "missing release deployment pattern" failure release \
  "$release_env" "$(make_policies 0)"

run_case "wrong release tag pattern" failure release \
  "$release_env" "$(make_policies 1 'tag:v*')"

run_case "wildcard release pattern" failure release \
  "$release_env" "$(make_policies 1 'tag:*')"

run_case "release pattern wrong type" failure release \
  "$release_env" "$(make_policies 1 'branch:v*.*.*')"

run_case "extra release pattern" failure release \
  "$release_env" "$(make_policies 2 'tag:v*.*.*' 'tag:*')"

run_case "release pattern count mismatch" failure release \
  "$release_env" "$(make_policies 2 'tag:v*.*.*')"

run_case "wrong Docker branch" failure docker-release \
  "$docker_env" "$(make_policies 1 'branch:develop')"

run_case "Docker wildcard branch" failure docker-release \
  "$docker_env" "$(make_policies 1 'branch:*')"

run_case "Docker pattern wrong type" failure docker-release \
  "$docker_env" "$(make_policies 1 'tag:main')"

run_case "extra Docker branch" failure docker-release \
  "$docker_env" "$(make_policies 2 'branch:main' 'branch:develop')"

run_case "missing policy count" failure release \
  "$release_env" '{"branch_policies":[{"name":"v*.*.*","type":"tag"}]}'

run_case "malformed policy response" failure release \
  "$release_env" '{"branch_policies":['

run_case "malformed environment response" failure release \
  '{"protection_rules":[' "$release_patterns"

run_case "empty environment response" failure release \
  '{}' "$release_patterns"

run_case "unrecognised environment" failure unknown-environment \
  "$release_env" "$release_patterns"

set +e
missing_policy_output="$(
  env -u GITHUB_ACTIONS -u RELEASE_DEPLOYMENT_POLICIES_JSON \
    ATB_RELEASE_ENV_FIXTURE=1 \
    RELEASE_ENV_JSON="$release_env" \
    bash "$verifier" release 2>&1
)"
missing_policy_status=$?
set -e

expected_missing_policy_message='RELEASE_DEPLOYMENT_POLICIES_JSON is required in fixture mode.'
if [ "$missing_policy_status" -ne 1 ] ||
  [ "$missing_policy_output" != "$expected_missing_policy_message" ]; then
  printf 'FAIL: missing deployment-policy fixture JSON should be rejected (exit 1)\n' >&2
  printf 'Actual exit: %s\nActual output: %s\n' \
    "$missing_policy_status" "$missing_policy_output" >&2
  exit 1
fi

echo 'PASS: missing deployment-policy fixture JSON rejected'

set +e
guard_output="$(
  GITHUB_ACTIONS=true \
  ATB_RELEASE_ENV_FIXTURE=1 \
  RELEASE_ENV_JSON="$release_env" \
  RELEASE_DEPLOYMENT_POLICIES_JSON="$release_patterns" \
  bash "$verifier" release 2>&1
)"
guard_status=$?
set -e

expected_guard_message='ATB_RELEASE_ENV_FIXTURE=1 is not permitted when GITHUB_ACTIONS=true.'
if [ "$guard_status" -ne 1 ] ||
  [ "$guard_output" != "$expected_guard_message" ]; then
  printf 'FAIL: expected fixture rejection in GitHub Actions (exit 1)\n' >&2
  printf 'Actual exit: %s\nActual output: %s\n' "$guard_status" "$guard_output" >&2
  exit 1
fi

echo "PASS: fixture injection rejected inside GitHub Actions"
echo "Founder release-environment regression fixtures passed"
