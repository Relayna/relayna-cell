# Filter search results in one Cell

This handler selects sources from a search result without resolving hosts,
fetching URLs or calling a model. A trusted worker supplies the list and runs
one attempt with the [stock launcher](../relayna-sdk-task/README.md).

## Try it offline

From the checkout root with Python 3.10+ installed, run the handler and tests.

```sh
payload='{"text":"[{\"title\":\"EV sales\",\"url\":\"https://News.example/ev#today\",\"snippet\":\"Thailand\"},{\"title\":\"EV update\",\"url\":\"https://news.example/ev?utm_source=feed\",\"snippet\":\"Thailand\"}]","limit":5,"keyword":"ev"}'
printf '%s\n' "$payload" | python3 examples/conversation-filter/task.py
python3 -m unittest discover -s examples/conversation-filter
```

Expect one source, with its original fields.

```json
{"sources": [{"title": "EV sales", "url": "https://News.example/ev#today", "snippet": "Thailand"}]}
```

The payload requires a string `text` containing a JSON array and an integer
`limit` from 1 through 10. The worker supplies the limit when the service
request omits it. The optional `keyword` is a string. Each source must contain
exactly three strings named `title`, `url` and `snippet`.

1. Skip malformed URLs, URLs with credentials and schemes other than HTTP
   and HTTPS. URL checks are syntactic. Treat returned content as untrusted.
2. Keep the first record for each URL in input order. For comparison only,
   lowercase the scheme and host and ignore the fragment and `utm_*` query
   parameters, regardless of parameter name case. Path case, explicit ports
   and the order of other query parameters matter.
3. Match the keyword as a case-insensitive substring of either title or
   snippet. An omitted or empty keyword matches all records. Return up to
   `limit` matches. No matches yields `{"sources":[]}`.

## Use the launcher

On a verified Linux Cell host, build the image on the engine used by the
server or load it there. From the same checkout and shell, use the synthetic
payload above.

```sh
sudo docker build -t relayna-conversation/filter-cell:v1 examples/conversation-filter
printf '{"task_id":"filter-1","attempt_id":"a1","payload":%s}\n' "$payload" |
  sudo /opt/relayna-cell/bin/cell-task --image relayna-conversation/filter-cell:v1
```

Require exit zero, matching task and attempt IDs, `completed` status and stage,
and valid Cell and execution IDs. The launcher wraps the object above in
`result`. The worker can encode `result.sources` as a JSON array string for
the conversation service's `result.text`. Keep the operator socket, image
selection, credentials and status publication in the trusted worker. Use a
fixed image ID or digest in deployments.

The launcher limits the entire request and handler stdout to 256 KiB each.
An invalid payload or malformed record fails the attempt with no partial
result. To try a failure, use `{"text":"[]","limit":0}` as the payload and
choose a fresh attempt ID. Expect a nonzero exit and stage `execution`.
[Inspect the journal](../../docs/evidence.md#inspect-the-journal) for
`task.finished` and cleanup. Keep the journal private. The handler emits
a generic error on failure, but successful stdout can contain source data.
