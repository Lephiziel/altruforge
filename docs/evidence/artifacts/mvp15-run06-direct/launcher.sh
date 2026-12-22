#!/usr/bin/env bash
set -u
WT=/tmp/altruforge-mvp15-run06-direct
OUT=/tmp/altruforge-mvp15-run06-artifacts
CODEX="$HOME/.local/share/altruforge/codex-0.171.0/node_modules/.bin/codex"
TASK_ID=github:SkinyFlash/altruforge-mvp15-quality-pilot#4
start=$(date +%s%N)
finish() { end=$(date +%s%N); python -c 'import sys; print(f"elapsed_seconds={(int(sys.argv[2])-int(sys.argv[1]))/1e9:.9f}")' "$start" "$end"; }
cd "$WT" || exit 90
printf 'base_sha='; git rev-parse HEAD
printf 'policy_digest=sha256:2357cdfe91ad1b2835a249cdd9c5ede54f6ce1c5e6a1775eb011afda6de89611\n'
printf 'runtime_sha=926c072ab8160dd7f9b0aa5563e51291fca007be\ntask_id=%s\nslot=6 treatment=direct-codex budget=300s\n' "$TASK_ID"
if [ -n "${OPENAI_API_KEY:-}" ]; then echo API_KEY_PRESENT; finish; exit 91; fi
timeout --signal=INT --kill-after=3s 100s "$CODEX" exec --json --ephemeral --model gpt-6-luna --cd "$WT" -o "$OUT/codex-last-message.txt" - >"$OUT/codex-events.jsonl" 2>"$OUT/codex-stderr.txt" <<'PROMPT'
Implement the frozen task from public issue #4 only: implement `ParsePageRange(input string) ([]int, error)` in `pilot/src/parse_page_range.go`.

Acceptance criteria: parse comma-separated positive ASCII-decimal page numbers and inclusive `first-last` ranges; trim Unicode whitespace around entries and endpoints; preserve input order; reject empty input/items/endpoints, malformed numbers, zero, descending ranges, duplicate or overlapping pages, and page numbers above 10000; reject an expansion over 10000 pages; return a non-nil error for invalid input; pass the pre-authored independent oracle cases for pages, ranges, whitespace, invalid forms, duplicates, overlaps, and the upper bound.

Change only `pilot/src/parse_page_range.go`. Do not add/change tests, policy, workflow, or other files. Do not publish. Inspect the existing file and repository conventions, make one implementation attempt, and report exactly what changed and any uncertainty.
PROMPT
agent_rc=$?
printf 'codex_exit=%s\n' "$agent_rc"
if [ "$agent_rc" -ne 0 ]; then finish; exit 20; fi
changed=$(git diff --name-only)
untracked=$(git ls-files --others --exclude-standard)
printf 'changed_paths=%s\nuntracked_paths=%s\n' "$changed" "$untracked"
if [ "$changed" != 'pilot/src/parse_page_range.go' ] || [ -n "$untracked" ]; then finish; exit 21; fi
git -c user.name='MVP-15 Pilot Operator' -c user.email='pilot-run@localhost' commit -am 'candidate: issue 4 parse page ranges' >"$OUT/candidate-commit.log" 2>&1
commit_rc=$?
printf 'candidate_commit_exit=%s\n' "$commit_rc"
if [ "$commit_rc" -ne 0 ]; then finish; exit 22; fi
candidate=$(git rev-parse HEAD)
printf 'candidate_sha=%s\n' "$candidate"
timeout --signal=INT --kill-after=3s 55s go test ./... -count=1 >"$OUT/go-test.log" 2>&1
test_rc=$?
printf 'go_test_exit=%s\n' "$test_rc"
if [ "$test_rc" -ne 0 ]; then finish; exit 23; fi
timeout --signal=INT --kill-after=3s 35s env ALTRUFORGE_TASK_ID="$TASK_ID" go run .altruforge/pilot/oracle/main.go >"$OUT/oracle.log" 2>&1
oracle_rc=$?
printf 'oracle_exit=%s\n' "$oracle_rc"
if [ "$oracle_rc" -ne 0 ]; then finish; exit 24; fi
timeout --signal=INT --kill-after=3s 30s go vet ./... >"$OUT/go-vet.log" 2>&1
vet_rc=$?
printf 'go_vet_exit=%s\n' "$vet_rc"
if [ "$vet_rc" -ne 0 ]; then finish; exit 25; fi
timeout --signal=INT --kill-after=3s 50s "$CODEX" exec review --commit "$candidate" --model gpt-6-luna --json --ephemeral - >"$OUT/review-events.jsonl" 2>"$OUT/review-stderr.txt" <<'REVIEW'
Review only the committed candidate for issue #4 against its frozen acceptance criteria and repository rules. Do not modify files. Report blocking findings, or state clearly that no blocking findings were found.
REVIEW
review_rc=$?
printf 'review_exit=%s\n' "$review_rc"
finish
exit "$review_rc"
