# Resume a summary in a fresh Cell

A trusted worker can stop between revisions without keeping a sandbox alive.
This example runs one revision at a time. The first invocation saves the source
and a one-bullet draft on the host. A second invocation reads that checkpoint
and asks a new Cell for two bullets from the original text.

## Try the handler offline

From the checkout root with Python 3.10+ installed, run the handler directly
on synthetic data, then run the tests. These checks use no Cell server.

```sh
printf '%s\n' '{"text":"Rain stopped. Trains resumed. Roads reopened.","bullets":2}' |
  python3 examples/interactive-summary/task.py
python3 -m unittest discover -s examples/interactive-summary
```

Expect `{"text": "- Rain stopped.\n- Trains resumed."}`. The handler extracts
up to the requested number of sentences in order, normalizes whitespace and
keeps punctuation. It splits after `.`, `!` or `?` followed by whitespace and
after `。`, `！` or `？`. It does no model inference. Abbreviations can split a
sentence early. Blank text returns an empty string.

The payload must contain exactly a string `text` and a positive integer
`bullets`. The [stock launcher](../relayna-sdk-task/README.md) limits the
whole request and handler stdout to 256 KiB each. Invalid input or an oversized
result produces a nonzero exit and a generic diagnostic.

## Run two isolated revisions

Use a verified Linux Cell installation and a checkout containing this example.
Build or load the image on the **engine used by Cell**. If Cell runs against a
separate engine, building on the outer host alone is insufficient. Use a fixed
image ID or digest in a deployment.

```sh
sudo docker build -t relayna-interactive/summary-cell:v1 examples/interactive-summary
state=$(sudo mktemp -d)
run_cell_summary() {
  sudo env INTERACTIVE_SUMMARY_CELL_IMAGE=relayna-interactive/summary-cell:v1 \
    python3 -I examples/interactive-summary/supervisor.py \
      --launcher /opt/relayna-cell/bin/cell-task \
      --checkpoint "${state:?}/summary.db" --task-id summary-1 "$@"
}

printf '%s\n' 'Rain stopped. Trains resumed. Roads reopened.' |
  run_cell_summary --revision 0 --bullets 1
run_cell_summary --revision 1 --bullets 2
run_cell_summary --revision 1 --bullets 2
```

The first two results have the same `task_id`, different `attempt_id` and
`cell_id` values, and one then two bullets in `result.text`. The last command
replays the second result with the same IDs. Try `run_cell_summary --revision 1 --bullets 3`
to see a conflict. It exits before launching a Cell. Look up the two successful
Cells with `sudo /opt/relayna-cell/bin/cell events CELL_ID`. Check the trusted
[`task.finished` verdict and cleanup](../../docs/evidence.md#inspect-the-journal).
After the exercise remove the private checkpoint with
`sudo rm "${state:?}/summary.db"` and `sudo rmdir "$state"`.

## Connect a trusted worker

The supervisor models the execution step **after** the worker has authorized
a revision. It uses the existing `cell-task` protocol. No Cell API changes
or sandbox feedback channel are required.

1. Configure `INTERACTIVE_SUMMARY_CELL_IMAGE` on the trusted worker to opt in.
   The supervisor defaults to `/usr/local/bin/cell-task` and the launcher uses
   `/run/relayna-cell/api.sock`. Mount these only in the trusted worker if it
   runs in a container. Socket access grants operator privileges. Keep the
   launcher, image and checkpoint path in operator configuration. An unset
   image fails closed in this example.
2. Assign a private directory per service and a separate database per task.
   Choose paths independently of request data. Serialize decisions for that
   task. At revision zero supply the original UTF-8 text on stdin. For each
   subsequent summary revision supply only the next revision and bullet count.
   For example, the host sends this object to the launcher and closes stdin.

   ```json
   {"task_id":"summary-1","attempt_id":"r1-example","payload":{"text":"Rain stopped. Trains resumed.","bullets":2}}
   ```

   Only `payload` reaches `/opt/relayna-cell/task`. The image contains just
   the handler on a Python base. It gets no socket, checkpoint, broker or
   inference credentials, network grant or interaction stream.
3. Require exit zero, matching IDs, completed status and stage, Cell and
   execution IDs and a string result. The supervisor commits source, revision,
   count and validated outcome in host SQLite before returning. The latest
   identical invocation reuses that outcome. Another task, a stale, conflicting
   or skipped revision, or an unconfirmed outcome leaves the checkpoint intact.
   A crash between launch and commit can leave an attempt in the journal.
   Reconcile before retrying. Every new launch has a fresh attempt ID.
4. Keep interaction receipts, deduplication and task status in the service.
   A `202` acknowledges receipt only. Validate the task, allowed action,
   expected revision and any question ID and expiry before applying input.
   Publish applied or rejected feedback with the interaction ID, action,
   disposition and revision. A rejection keeps the current revision. Wait,
   pause and handle cancellation on the host. Seal the interaction stream
   before publishing final completion. A successful Cell finishes one segment.

Use non-sensitive data here. The database contains source and results in
plain text, and the Cell journal can capture workload output. Keep both
private, set retention and omit inputs and results from status metadata.
