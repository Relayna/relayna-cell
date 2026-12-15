"""Offline checks for the handler and the trusted side of the launcher boundary."""

import json
import sys
import tempfile
import unittest
from pathlib import Path
from subprocess import CompletedProcess, TimeoutExpired, run
from unittest.mock import patch

import supervisor


def handler(data):
    return run(
        [sys.executable, Path(__file__).with_name("task.py")],
        input=data,
        capture_output=True,
        timeout=5,
        check=False,
    )


class HandlerTests(unittest.TestCase):
    def test_sentences(self):
        for text, count, expected in (
            (" First.\nSecond?  Third!", 2, "- First.\n- Second?"),
            ("Café costs 1.50.  Last\nline", 8, "- Café costs 1.50.\n- Last line"),
            ("一。二！三？", 2, "- 一。\n- 二！"),
            ("  ", 1, ""),
        ):
            with self.subTest(text=text):
                proc = handler(json.dumps({"text": text, "bullets": count}).encode())
                self.assertEqual(proc.returncode, 0, proc.stderr)
                self.assertEqual(json.loads(proc.stdout), {"text": expected})

    def test_invalid_or_oversized_input_and_expanded_output(self):
        bad = [
            b"[]",
            b"{}",
            b'{"text":"private","bullets":1} {}',
            b'{"text":42,"bullets":1}',
            b'{"text":"private","bullets":1,"action":"pause"}',
            b"\xff",
            b" " * (256 * 1024 + 1),
        ]
        for count in (True, 0, -1, 1.2, "2", None):
            bad.append(json.dumps({"text": "private", "bullets": count}).encode())
        bad.append(json.dumps({"text": "A. " * 50000, "bullets": 50000}).encode())
        for data in bad:
            with self.subTest(data=data[:60]):
                proc = handler(data)
                self.assertNotEqual(proc.returncode, 0)
                self.assertEqual(proc.stdout, b"")
                self.assertNotIn(b"private", proc.stderr)
                self.assertNotIn(b"Traceback", proc.stderr)


class SupervisorTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.db = Path(temp.name) / "checkpoint.db"
        self.launcher = Path("/usr/local/bin/cell-task")
        self.requests = []
        self.overrides = {}
        self.code = 0
        image = patch.dict("os.environ", INTERACTIVE_SUMMARY_CELL_IMAGE="summary:test")
        image.start()
        self.addCleanup(image.stop)
        launcher = patch("supervisor.subprocess.run", side_effect=self.fake_launcher)
        self.proc = launcher.start()
        self.addCleanup(launcher.stop)

    def fake_launcher(self, args, *, input, env, capture_output, timeout, check):
        self.assertEqual(args, [self.launcher, "--image", "summary:test"])
        self.assertEqual(env, {})
        self.assertGreater(timeout, 100)
        self.assertTrue(capture_output)
        self.assertFalse(check)
        request = json.loads(input)
        self.requests.append(request)
        self.assertEqual(request.keys(), {"task_id", "attempt_id", "payload"})
        self.assertEqual(request["payload"].keys(), {"text", "bullets"})
        proc = handler(json.dumps(request["payload"]).encode())
        self.assertEqual(proc.returncode, 0, proc.stderr)
        reply = {
            "task_id": request["task_id"],
            "attempt_id": request["attempt_id"],
            "status": "completed",
            "stage": "completed",
            "cell_id": f"{len(self.requests):032x}",
            "execution_id": "exec",
            "result": json.loads(proc.stdout),
            **self.overrides,
        }
        return CompletedProcess(args, self.code, json.dumps(reply).encode())

    def segment(self, revision, bullets, source=None, task_id="task-1"):
        return supervisor.run_revision(self.db, self.launcher, task_id, revision, bullets, source)

    def test_restart_from_source_and_replay_latest(self):
        first = self.segment(0, 1, "First. Second.")
        self.assertEqual(first["result"], {"text": "- First."})
        self.assertEqual(first, self.segment(0, 1, "First. Second."))
        second = self.segment(1, 2)
        self.assertEqual(second["result"], {"text": "- First.\n- Second."})
        self.assertEqual(second, self.segment(1, 2))
        self.assertNotEqual(first["attempt_id"], second["attempt_id"])
        self.assertNotEqual(first["cell_id"], second["cell_id"])
        self.assertEqual(len(self.requests), 2)
        self.assertEqual(self.requests[1]["payload"], {"text": "First. Second.", "bullets": 2})

    def test_denied_transitions_never_launch(self):
        with self.assertRaises(ValueError):
            self.segment(1, 2)
        self.segment(0, 1, "Source")
        for args in (
            (0, 1, "Changed"),
            (0, 2, "Source"),
            (1, 1, None, "other"),
            (2, 1),
            (1, True),
            (1, 2, "Replacement"),
        ):
            with self.subTest(args=args), self.assertRaises(ValueError):
                self.segment(*args)
        self.segment(1, 2)
        with self.assertRaises(ValueError):
            self.segment(0, 1, "Source")
        self.assertEqual(len(self.requests), 2)

    def test_unconfirmed_outcome_preserves_checkpoint(self):
        before = self.segment(0, 1, "First. Second.")
        for change in (
            {"status": "failed"},
            {"stage": "cleanup"},
            {"task_id": "other"},
            {"attempt_id": "other"},
            {"execution_id": ""},
            {"result": {"text": 3}},
            {"result": {"text": "private", "action": "cancel"}},
        ):
            self.overrides = change
            with self.subTest(change=change), self.assertRaises(RuntimeError):
                self.segment(1, 2)
        self.overrides = {}
        self.code = 1
        with self.assertRaisesRegex(RuntimeError, "Cell ID"):
            self.segment(1, 2)
        self.code = 0
        self.assertEqual(before, self.segment(0, 1, "First. Second."))
        self.assertEqual(self.segment(1, 2)["revision"], 1)
        self.assertEqual(len({r["attempt_id"] for r in self.requests}), len(self.requests))

    def test_no_fallback_on_missing_image_or_timeout(self):
        with (
            patch.dict("os.environ", INTERACTIVE_SUMMARY_CELL_IMAGE=""),
            self.assertRaises(ValueError),
        ):
            self.segment(0, 1, "Source")
        self.proc.assert_not_called()
        self.proc.side_effect = TimeoutExpired("cell-task", 110)
        with self.assertRaises(RuntimeError):
            self.segment(0, 1, "Source")
        with self.assertRaises(ValueError):
            self.segment(1, 2)

    def test_invalid_launcher_output_is_not_logged_or_committed(self):
        self.proc.side_effect = None
        self.proc.return_value = CompletedProcess([], 0, b"private diagnostic")
        with self.assertRaises(RuntimeError) as caught:
            self.segment(0, 1, "Source")
        self.assertNotIn("private", str(caught.exception))
        with self.assertRaises(ValueError):
            self.segment(1, 2)
