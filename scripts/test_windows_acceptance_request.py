import unittest
from windows_acceptance_request import validate


class TrustedRequestTests(unittest.TestCase):
    def setUp(self):
        self.env = dict(GITHUB_REPOSITORY="Lephiziel/altruforge", GITHUB_REF="refs/heads/main",
                        GITHUB_EVENT_NAME="push", GITHUB_ACTOR="Lephiziel",
                        GITHUB_TRIGGERING_ACTOR="Lephiziel", GITHUB_REF_PROTECTED="true")
        self.request = dict(id="windows-preflight-01", phase="preflight", repository="SkinyFlash/test",
                            max_duration_seconds=1200, max_attempts=1, expected_issue=0)

    def test_trusted_main_and_manual_request(self):
        validate(self.request, self.env)
        validate(self.request, dict(self.env, GITHUB_EVENT_NAME="workflow_dispatch"))

    def test_untrusted_events_and_reruns_cannot_allocate_runner(self):
        for key, value in (("GITHUB_EVENT_NAME", "pull_request"), ("GITHUB_EVENT_NAME", "pull_request_target"),
                           ("GITHUB_REF", "refs/heads/feature"), ("GITHUB_REPOSITORY", "attacker/altruforge"),
                           ("GITHUB_ACTOR", "attacker"), ("GITHUB_TRIGGERING_ACTOR", "attacker"),
                           ("GITHUB_REF_PROTECTED", "false")):
            with self.subTest(key=key, value=value), self.assertRaises(ValueError):
                validate(self.request, dict(self.env, **{key: value}))

    def test_budget_target_and_selection_are_not_freeform(self):
        for key, value in (("repository", "other/project"), ("id", "../escape"),
                           ("max_duration_seconds", 1201), ("max_duration_seconds", True),
                           ("max_attempts", 2), ("expected_issue", -1), ("phase", "live")):
            with self.subTest(key=key, value=value), self.assertRaises(ValueError):
                validate(dict(self.request, **{key: value}), self.env)

    def test_explicit_live_selection(self):
        validate(dict(self.request, phase="live", expected_issue=7), self.env)

    def test_inspection_is_bound_to_the_known_failed_fixture_run(self):
        request = dict(self.request, phase="inspect", id="windows-wsl-inspect-20261220-04", expected_issue=4)
        validate(request, self.env)
        validate(dict(request, id="windows-wsl-inspect-20261220-06"), self.env)
        for change in (dict(id="windows-other-inspection"), dict(expected_issue=7)):
            with self.assertRaises(ValueError):
                validate(dict(request, **change), self.env)

    def test_no_work_request_is_bound_to_a_unique_short_empty_queue_run(self):
        request = dict(
            self.request,
            id="windows-no-work-20261221-08",
            phase="no_work",
            max_duration_seconds=120,
            expected_issue=0,
        )
        validate(request, self.env)
        validate(request, dict(self.env, GITHUB_EVENT_NAME="workflow_dispatch"))
        validate(request, dict(self.env, ALTRUFORGE_ACCEPTANCE_MODE="no_work"))
        with self.assertRaises(ValueError):
            validate(request, dict(self.env, ALTRUFORGE_ACCEPTANCE_MODE="standard"))
        for change in (
            dict(id="windows-wsl-live-20261221-07"),
            dict(expected_issue=4),
            dict(max_duration_seconds=121),
            dict(max_attempts=2),
        ):
            with self.subTest(change=change), self.assertRaises(ValueError):
                validate(dict(request, **change), self.env)

    def test_workflow_modes_keep_request_paths_separate(self):
        live = dict(self.request, id="windows-wsl-live-20261221-07", phase="live", expected_issue=4)
        validate(live, dict(self.env, ALTRUFORGE_ACCEPTANCE_MODE="standard"))
        with self.assertRaises(ValueError):
            validate(live, dict(self.env, ALTRUFORGE_ACCEPTANCE_MODE="no_work"))
