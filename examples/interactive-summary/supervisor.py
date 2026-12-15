"""Trusted host example. Run one already-authorized revision per invocation."""

import argparse
import json
import os
import re
import sqlite3
import subprocess
import sys
import uuid
from contextlib import closing
from pathlib import Path

MAX_BYTES = 256 * 1024


def launch(launcher, task_id, revision, text, bullets):
    image = os.environ.get("INTERACTIVE_SUMMARY_CELL_IMAGE")
    if not image or not launcher.is_absolute():
        raise ValueError("Configure INTERACTIVE_SUMMARY_CELL_IMAGE and an absolute launcher")

    attempt = f"r{revision}-{uuid.uuid4().hex}"
    request = {
        "task_id": task_id,
        "attempt_id": attempt,
        "payload": {"text": text, "bullets": bullets},
    }
    data = json.dumps(request, ensure_ascii=False).encode("utf-8")
    if len(data) > MAX_BYTES:
        raise ValueError("Cell request exceeds 256 KiB")

    # Leave time for the 60 s attempt, cleanup and outcome reporting.
    failure = f"Unconfirmed attempt {attempt}. Inspect the Cell journal before retrying."
    try:
        proc = subprocess.run(
            [launcher, "--image", image],
            input=data,
            env={},
            capture_output=True,
            timeout=110,
            check=False,
        )
        reply = json.loads(proc.stdout.decode("utf-8"))
    except (OSError, ValueError, RecursionError, subprocess.TimeoutExpired):
        raise RuntimeError(failure) from None
    if (
        not isinstance(reply, dict)
        or reply.get("task_id") != task_id
        or reply.get("attempt_id") != attempt
    ):
        raise RuntimeError(failure)
    if (
        proc.returncode != 0
        or reply.get("status") != "completed"
        or reply.get("stage") != "completed"
        or reply.get("error")
        or not all(isinstance(reply.get(k), str) and reply[k] for k in ("cell_id", "execution_id"))
        or not isinstance(reply.get("result"), dict)
        or reply["result"].keys() != {"text"}
        or not isinstance(reply["result"]["text"], str)
    ):
        if isinstance(reply.get("cell_id"), str) and re.fullmatch("[0-9a-f]{32}", reply["cell_id"]):
            failure += f" Cell ID {reply['cell_id']}"
        raise RuntimeError(failure)
    return {k: reply[k] for k in ("task_id", "attempt_id", "cell_id", "execution_id", "result")}


def run_revision(checkpoint, launcher, task_id, revision, bullets, source=None):
    if not isinstance(task_id, str) or not 1 <= len(task_id.encode("utf-8")) <= 256:
        raise ValueError("Invalid task ID")
    if type(revision) is not int or revision < 0 or type(bullets) is not int or bullets < 1:
        raise ValueError("Expected a nonnegative revision and a positive bullet count")
    if (revision == 0 and not isinstance(source, str)) or (revision > 0 and source is not None):
        raise ValueError("Supply source text only for revision zero")

    # One private database per task. Serialize launch and checkpoint for this task.
    with closing(sqlite3.connect(checkpoint)) as db, db:
        db.execute("BEGIN IMMEDIATE")
        db.execute("""CREATE TABLE IF NOT EXISTS segments (
            revision INTEGER PRIMARY KEY, task_id TEXT, source TEXT, bullets TEXT, outcome TEXT
        )""")
        first = db.execute("SELECT task_id, source FROM segments WHERE revision = 0").fetchone()
        if first is None:
            if revision != 0:
                raise ValueError("No initial checkpoint")
            text = source
        else:
            if task_id != first[0]:
                raise ValueError("Checkpoint belongs to another task")
            text = first[1]
            last, count, outcome = db.execute(
                "SELECT revision, bullets, outcome FROM segments ORDER BY revision DESC LIMIT 1"
            ).fetchone()
            if revision == last and str(bullets) == count and (source is None or source == text):
                return json.loads(outcome)
            if revision != last + 1:
                raise ValueError("Stale, conflicting or skipped revision")

        outcome = launch(launcher, task_id, revision, text, bullets)
        outcome["revision"] = revision
        db.execute(
            "INSERT INTO segments VALUES (?, ?, ?, ?, ?)",
            (revision, task_id, source, str(bullets), json.dumps(outcome)),
        )
        return outcome


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--checkpoint", type=Path, required=True)
    parser.add_argument("--launcher", type=Path, default=Path("/usr/local/bin/cell-task"))
    parser.add_argument("--task-id", required=True)
    parser.add_argument("--revision", type=int, required=True)
    parser.add_argument("--bullets", type=int, required=True)
    args = parser.parse_args()
    os.umask(0o077)
    try:
        source = (
            sys.stdin.buffer.read(MAX_BYTES + 1).decode("utf-8") if args.revision == 0 else None
        )
        print(json.dumps(run_revision(**vars(args), source=source)))
    except (ValueError, RuntimeError) as exc:
        sys.exit(str(exc))
    except (sqlite3.Error, OverflowError):
        sys.exit("Could not read or commit the checkpoint. Reconcile before retrying.")


if __name__ == "__main__":
    main()
