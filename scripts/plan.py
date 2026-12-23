"""Inspect the engineering backlog. This script never starts an Altruforge run."""

import argparse
import json
import re
import sys
from pathlib import Path

PLAN = Path(__file__).resolve().parents[1] / "docs" / "plan"
REPO = "https://github.com/Lephiziel/altruforge"


def unique_pairs(items):
    result = {}
    for key, value in items:
        if key in result:
            raise ValueError(f"duplicate key {key}")
        result[key] = value
    return result


def validate(queue):
    if not isinstance(queue, dict) or not queue:
        raise ValueError("expected a nonempty queue")
    issues = set()
    for key, task in queue.items():
        if not re.fullmatch(r"AF-[0-9]{2,}", key) or not isinstance(task, dict):
            raise ValueError(f"invalid task {key}")
        if set(task) != {"phase", "needs", "issue", "accepted"}:
            raise ValueError(f"{key} has missing or unknown fields")
        if type(task["phase"]) is not int or task["phase"] not in range(1, 5):
            raise ValueError(f"{key} has an invalid phase")
        issue = task["issue"]
        if issue is not None:
            if type(issue) is not int or issue < 1 or issue in issues:
                raise ValueError(f"{key} has an invalid or repeated issue")
            issues.add(issue)
        needs = task["needs"]
        if not isinstance(needs, list) or not all(isinstance(d, str) and d in queue for d in needs):
            raise ValueError(f"{key} has an invalid dependency")
        if len(set(needs)) != len(needs):
            raise ValueError(f"{key} has duplicate dependencies")
        ref = task["accepted"]
        if ref is not None and (not isinstance(ref, str) or not re.fullmatch(
                re.escape(REPO) + r"/pull/[1-9][0-9]*", ref)):
            raise ValueError(f"{key} requires a merged PR link for acceptance")

    visited, active = set(), set()

    def visit(key):
        if key in active:
            raise ValueError(f"cycle at {key}")
        if key in visited:
            return
        active.add(key)
        for dep in queue[key]["needs"]:
            if queue[dep]["phase"] > queue[key]["phase"]:
                raise ValueError(f"{key} depends on a later phase")
            if queue[key]["accepted"] and not queue[dep]["accepted"]:
                raise ValueError(f"{key} was accepted before {dep}")
            visit(dep)
        active.remove(key)
        visited.add(key)

    for key in queue:
        visit(key)


def load_plan(folder=PLAN):
    queue = json.loads((folder / "queue.json").read_text(encoding="utf-8"),
                       object_pairs_hook=unique_pairs)
    validate(queue)
    if {p.stem for p in folder.glob("AF-*.md")} != set(queue):
        raise ValueError("task files and queue IDs differ")
    cards = {}
    for key in queue:
        card = (folder / f"{key}.md").read_text(encoding="utf-8").strip()
        headers = re.findall(r"^## (.+)$", card, re.M)
        if not card.startswith(f"# {key} ") or headers != [
            "Read first", "Acceptance Criteria", "Boundaries", "Validation"
        ]:
            raise ValueError(f"{key} has an incomplete brief")
        criteria = card.split("## Acceptance Criteria")[1].split("## Boundaries")[0]
        if not re.search(r"^- \[ \] \S", criteria, re.M):
            raise ValueError(f"{key} needs observable acceptance criteria")
        for path in re.findall(r"\]\((\.\./\.\./[^)]+)\)", card):
            if not (folder / path).exists():
                raise ValueError(f"{key} references a missing path {path}")
        cards[key] = card
    return queue, cards


def blockers(queue, key):
    return [dep for dep in queue[key]["needs"] if not queue[dep]["accepted"]]


def main(argv=None):
    cli = argparse.ArgumentParser(description=__doc__)
    commands = cli.add_subparsers(dest="command", required=True)
    commands.add_parser("check", help="validate the graph, cards and local references")
    commands.add_parser("ready", help="list tasks with recorded prerequisites")
    commands.add_parser("brief", help="print a ready task for an agent").add_argument("id")
    args = cli.parse_args(argv)
    try:
        queue, cards = load_plan()
    except (ValueError, OSError) as exc:
        cli.error(str(exc))
    if args.command == "check":
        print(f"Validated {len(queue)} task cards and their dependency graph.")
        return 0
    if args.command == "ready":
        print("Prerequisites recorded locally. Check open PRs and owners before assigning.")
        for key, task in queue.items():
            if not task["accepted"] and not blockers(queue, key):
                issue = f"#{task['issue']}" if task["issue"] else "no issue yet"
                print(f"{cards[key].splitlines()[0][2:]} ({issue})")
        return 0

    key = args.id.upper()
    if key not in queue:
        cli.error(f"unknown task {key}")
    task = queue[key]
    if task["accepted"]:
        print(f"{key} already accepted in {task['accepted']}", file=sys.stderr)
        return 3
    missing = blockers(queue, key)
    if missing:
        print(f"{key} waits for {', '.join(missing)}", file=sys.stderr)
        return 3
    print(f"Work only on {key} in {REPO}. Start from current main in an isolated branch.")
    print("Read AGENTS.md, docs/agents/START_HERE.md and docs/adr/0006-distributed-development.md.")
    print("Check live issue scope, open PRs, accepted evidence and shared files before editing.")
    print("If blocked or already owned, report the reason and do not switch assignments.")
    if task["issue"]:
        print(f"Tracking issue: {REPO}/issues/{task['issue']}")
    if task["phase"] == 4:
        print(f"Verify an affirmative pilot decision in {REPO}/issues/82 before starting.")
    for dep in task["needs"]:
        print(f"Verify {dep} in {queue[dep]['accepted']}")
    print("Keep all project content in English. Use fixtures by default.")
    print("No merge, release, spending, public test submissions or permission changes.")
    print("Use docs/agents/HANDOFF.md to report actual validation results in one focused PR.")
    print("Leave the acceptance record in docs/plan/queue.json and tracker #86 to the integrator.")
    print()
    print(cards[key].replace("](../../", "](" + REPO + "/blob/main/"))
    return 0


if __name__ == "__main__":
    sys.exit(main())
