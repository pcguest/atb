#!/usr/bin/env bash
# Fail closed unless the named GitHub environment enforces the explicitly
# configured sole-founder approval policy and deployment restrictions.
#
# Usage: verify-release-environment.sh ENVIRONMENT_NAME
#
# The GitHub API is used in CI. Tests and local checks may inject a fixture
# response with RELEASE_ENV_JSON, but only when ATB_RELEASE_ENV_FIXTURE=1 is
# also set outside GitHub Actions; otherwise the override is ignored.
set -euo pipefail

if [ "$#" -ne 1 ]; then
  echo "usage: $0 ENVIRONMENT_NAME" >&2
  exit 2
fi

ENVIRONMENT_NAME="$1"

if [ "${ATB_RELEASE_ENV_FIXTURE:-}" = "1" ]; then
  if [ "${GITHUB_ACTIONS:-}" = "true" ]; then
    echo "ATB_RELEASE_ENV_FIXTURE=1 is not permitted when GITHUB_ACTIONS=true." >&2
    exit 1
  fi
  if [ "${RELEASE_ENV_JSON+x}" != "x" ]; then
    echo "RELEASE_ENV_JSON is required when ATB_RELEASE_ENV_FIXTURE=1." >&2
    exit 1
  fi
  ENVIRONMENT_RESPONSE="${RELEASE_ENV_JSON}"

  if [ "${RELEASE_DEPLOYMENT_POLICIES_JSON+x}" != "x" ]; then
    echo "RELEASE_DEPLOYMENT_POLICIES_JSON is required in fixture mode." >&2
    exit 1
  fi
  DEPLOYMENT_POLICIES_RESPONSE="${RELEASE_DEPLOYMENT_POLICIES_JSON}"
else
  if [ -z "${GITHUB_REPOSITORY:-}" ]; then
    echo "GITHUB_REPOSITORY is required to read the release environment." >&2
    exit 1
  fi
  if [ -z "${GH_TOKEN:-}" ]; then
    echo "GH_TOKEN is required to read the release environment." >&2
    exit 1
  fi
  if ! ENVIRONMENT_RESPONSE="$(gh api "repos/${GITHUB_REPOSITORY}/environments/${ENVIRONMENT_NAME}")"; then
    echo "failed to read GitHub environment ${ENVIRONMENT_NAME}" >&2
    exit 1
  fi

  if ! DEPLOYMENT_POLICIES_RESPONSE="$(gh api "repos/${GITHUB_REPOSITORY}/environments/${ENVIRONMENT_NAME}/deployment-branch-policies?per_page=100")"; then
    echo "failed to read deployment restrictions for ${ENVIRONMENT_NAME}" >&2
    exit 1
  fi
fi

RELEASE_ENV_RESPONSE="${ENVIRONMENT_RESPONSE}" \
RELEASE_DEPLOYMENT_POLICIES_RESPONSE="${DEPLOYMENT_POLICIES_RESPONSE}" \
python3 - "${ENVIRONMENT_NAME}" <<'PY'
import json
import os
import sys

environment_name = sys.argv[1]
raw = os.environ.get("RELEASE_ENV_RESPONSE", "")

try:
    response = json.loads(raw)
except json.JSONDecodeError as exc:
    raise SystemExit(f"malformed environment JSON: {exc}")

if not isinstance(response, dict):
    raise SystemExit("environment response is not a JSON object")

rules = response.get("protection_rules")
if not isinstance(rules, list):
    raise SystemExit("environment response has no protection_rules list")

review_rules = [
    rule
    for rule in rules
    if isinstance(rule, dict) and rule.get("type") == "required_reviewers"
]
if not review_rules:
    raise SystemExit("environment has no required_reviewers protection rule")
if len(review_rules) > 1:
    raise SystemExit(
        "environment must have exactly one required_reviewers protection rule"
    )
review_rule = review_rules[0]

reviewers = review_rule.get("reviewers")
if not isinstance(reviewers, list) or len(reviewers) == 0:
    raise SystemExit("environment required_reviewers rule has no reviewers")

# Sole-founder approval is intentional, not independent review.
if review_rule.get("prevent_self_review") is not False:
    raise SystemExit(
        "environment must explicitly permit founder self-review"
    )

if response.get("can_admins_bypass") is not False:
    raise SystemExit(
        "environment must explicitly disable administrator bypass"
    )

if len(reviewers) != 1:
    raise SystemExit(
        "environment must have exactly one authorised founder reviewer"
    )

reviewer = reviewers[0]
if (
    not isinstance(reviewer, dict)
    or reviewer.get("type") != "User"
    or not isinstance(reviewer.get("reviewer"), dict)
    or reviewer["reviewer"].get("login") != "pcguest"
):
    raise SystemExit("environment reviewer must be pcguest")

policy = response.get("deployment_branch_policy")
if not isinstance(policy, dict):
    raise SystemExit("environment has no deployment branch policy")

if (
    policy.get("custom_branch_policies") is not True
    or policy.get("protected_branches") is not False
):
    raise SystemExit(
        "environment must enforce custom deployment restrictions"
    )

expected_patterns = {
    "release": ("tag", "v*.*.*"),
    "docker-release": ("branch", "main"),
}

if environment_name not in expected_patterns:
    raise SystemExit("unrecognised publishing environment")

try:
    patterns_response = json.loads(
        os.environ.get("RELEASE_DEPLOYMENT_POLICIES_RESPONSE", "")
    )
except json.JSONDecodeError as exc:
    raise SystemExit(f"malformed deployment policy response: {exc}")

if not isinstance(patterns_response, dict):
    raise SystemExit("deployment policy response is not an object")

patterns = patterns_response.get("branch_policies")
count = patterns_response.get("total_count")

if (
    not isinstance(patterns, list)
    or type(count) is not int
    or count != 1
    or len(patterns) != 1
):
    raise SystemExit("environment must have exactly one deployment restriction")

pattern = patterns[0]
expected_type, expected_name = expected_patterns[environment_name]

if (
    not isinstance(pattern, dict)
    or pattern.get("type") != expected_type
    or pattern.get("name") != expected_name
):
    raise SystemExit("environment deployment restriction does not match policy")

name = response.get("name")
if name != environment_name:
    raise SystemExit("environment name does not match requested environment")

print(f"deployment_restriction: {expected_type}:{expected_name}")
print(f"Environment: {name}")
print("Approval model: sole-founder")
print("required_reviewer: pcguest")
print("prevent_self_review: false")
print("can_admins_bypass: false")
print("custom_deployment_restrictions: enabled")
print(f"Founder-operated environment protection verified for {name}.")
PY
