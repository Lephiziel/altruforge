"""Validate the trusted-main request before allocating a persistent runner."""

import json
import os
import re
from pathlib import Path


def validate(request, env):
    if env.get("GITHUB_REPOSITORY") != "Lephiziel/altruforge":
        raise ValueError("unexpected repository")
    if env.get("GITHUB_REF") != "refs/heads/main":
        raise ValueError("only protected main may run")
    if env.get("GITHUB_EVENT_NAME") not in ("push", "workflow_dispatch"):
        raise ValueError("pull requests cannot allocate this runner")
    if env.get("GITHUB_ACTOR") != "Lephiziel" or env.get("GITHUB_TRIGGERING_ACTOR") != "Lephiziel":
        raise ValueError("only the maintainer may request or rerun acceptance")
    if env.get("GITHUB_REF_PROTECTED") != "true":
        raise ValueError("main must remain protected")
    expected = {"id", "phase", "repository", "max_duration_seconds", "max_attempts", "expected_issue"}
    if set(request) != expected or not re.fullmatch(r"windows-[a-z0-9-]{1,60}", request["id"]):
        raise ValueError("invalid request shape or identity")
    if request["phase"] not in ("preflight", "live", "inspect", "no_work"):
        raise ValueError("invalid phase")
    mode = env.get("ALTRUFORGE_ACCEPTANCE_MODE")
    if mode not in (None, "standard", "no_work"):
        raise ValueError("invalid acceptance workflow mode")
    if mode == "standard" and request["phase"] == "no_work":
        raise ValueError("the standard workflow cannot run a no-work request")
    if mode == "no_work" and request["phase"] != "no_work":
        raise ValueError("the no-work workflow accepts only its dedicated request")
    if request["repository"] != "SkinyFlash/test":
        raise ValueError("only the designated disposable fixture is authorized")
    if type(request["max_duration_seconds"]) is not int or not 1 <= request["max_duration_seconds"] <= 1200:
        raise ValueError("duration must be at most 20 minutes")
    if type(request["max_attempts"]) is not int or request["max_attempts"] != 1:
        raise ValueError("exactly one implementation attempt is authorized")
    if type(request["expected_issue"]) is not int or request["expected_issue"] < 0:
        raise ValueError("invalid expected issue")
    if request["phase"] == "live" and request["expected_issue"] == 0:
        raise ValueError("live requests need a preselected fixture issue")
    if request["phase"] == "no_work" and (
        request["id"] != "windows-no-work-20261221-08"
        or request["expected_issue"] != 0
        or request["max_duration_seconds"] > 120
    ):
        raise ValueError("no-work requests are bound to the frozen, bounded empty-queue fixture")
    if request["phase"] == "inspect" and (request["id"] not in ("windows-wsl-inspect-20261220-04", "windows-wsl-inspect-20261220-06") or request["expected_issue"] != 4):
        raise ValueError("inspection is restricted to the known previous Windows fixture run")
    return request


if __name__ == "__main__":
    request_path = os.environ.get("ALTRUFORGE_ACCEPTANCE_REQUEST", ".github/windows-acceptance-request.json")
    request = validate(json.loads(Path(request_path).read_text()), os.environ)
    with open(os.environ["GITHUB_OUTPUT"], "a", encoding="utf-8") as output:
        output.write(f"phase={request['phase']}\nrequest_id={request['id']}\n")
    print(f"Validated protected-main {request['phase']} request {request['id']}")
