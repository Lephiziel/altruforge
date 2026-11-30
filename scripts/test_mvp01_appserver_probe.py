"""Regression tests for the temporary app-server evidence client."""

from __future__ import annotations

import importlib.util
import queue
import unittest
from collections import deque
from pathlib import Path


PROBE_PATH = Path(__file__).with_name("mvp01-appserver-probe.py")
SPEC = importlib.util.spec_from_file_location("mvp01_appserver_probe", PROBE_PATH)
if SPEC is None or SPEC.loader is None:
    raise RuntimeError("could not load app-server probe module")
PROBE = importlib.util.module_from_spec(SPEC)
SPEC.loader.exec_module(PROBE)


class AppServerQueueTests(unittest.TestCase):
    def test_notification_before_rpc_response_is_available_to_event_loop(self) -> None:
        server = PROBE.AppServer.__new__(PROBE.AppServer)
        server.messages = queue.Queue()
        server.pending_notifications = deque()
        server.pending_responses = {}
        server.next_id = 1
        server.send = lambda message: None
        notification = {
            "method": "turn/completed",
            "params": {
                "threadId": "thread-1",
                "turn": {"id": "turn-1", "status": "interrupted"},
            },
        }
        server.messages.put(notification)
        server.messages.put({"id": 1, "result": {"accepted": True}})

        result = server.request("turn/interrupt", {}, timeout=1)

        self.assertEqual(result, {"accepted": True})
        self.assertEqual(server.next_notification(timeout=1), notification)
        self.assertTrue(server.messages.empty())


class TurnCompletionTests(unittest.TestCase):
    def test_failed_terminal_status_does_not_mark_checkpoint_interrupted(self) -> None:
        checkpoint = {"status": "interrupt_requested"}
        params = {
            "threadId": "thread-1",
            "turn": {"id": "turn-1", "status": "failed"},
        }

        with self.assertRaisesRegex(RuntimeError, "observed 'failed'"):
            PROBE.accept_turn_completion(
                checkpoint, params, "thread-1", "turn-1", interrupt_requested=True
            )

        self.assertEqual(checkpoint["status"], "interrupt_requested")

    def test_unmatched_thread_or_turn_is_rejected(self) -> None:
        params = {
            "threadId": "other-thread",
            "turn": {"id": "other-turn", "status": "interrupted"},
        }
        with self.assertRaisesRegex(RuntimeError, "unexpected thread id"):
            PROBE.validate_turn_completion(
                params, "thread-1", "turn-1", interrupt_requested=True
            )

        params["threadId"] = "thread-1"
        with self.assertRaisesRegex(RuntimeError, "unexpected turn id"):
            PROBE.validate_turn_completion(
                params, "thread-1", "turn-1", interrupt_requested=True
            )

    def test_expected_terminal_statuses_are_accepted(self) -> None:
        params = {
            "threadId": "thread-1",
            "turn": {"id": "turn-1", "status": "interrupted"},
        }
        self.assertEqual(
            PROBE.validate_turn_completion(
                params, "thread-1", "turn-1", interrupt_requested=True
            ),
            "interrupted",
        )
        params["turn"]["status"] = "completed"
        self.assertEqual(
            PROBE.validate_turn_completion(
                params, "thread-1", "turn-1", interrupt_requested=False
            ),
            "completed",
        )


if __name__ == "__main__":
    unittest.main()
