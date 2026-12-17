#!/usr/local/bin/python3
"""One offline Cell segment. Only the payload crosses this boundary."""

import json
import re
import sys

MAX_BYTES = 256 * 1024


def summarize(payload):
    if not isinstance(payload, dict) or payload.keys() != {"text", "bullets"}:
        raise ValueError
    text, bullets = payload["text"], payload["bullets"]
    if not isinstance(text, str) or type(bullets) is not int or bullets < 1:
        raise ValueError

    sentences = re.split(r"(?<=[.!?])\s+|(?<=[。！？])\s*", " ".join(text.split()))
    return {"text": "\n".join("- " + s for s in sentences[:bullets] if s)}


def main():
    try:
        data = sys.stdin.buffer.read(MAX_BYTES + 1)
        if len(data) > MAX_BYTES:
            raise ValueError
        result = summarize(json.loads(data.decode("utf-8")))
        output = (json.dumps(result, ensure_ascii=False) + "\n").encode("utf-8")
        if len(output) > MAX_BYTES:
            raise ValueError
    except (ValueError, RecursionError):
        # Cell audits both streams. Never echo the request in a diagnostic.
        sys.exit("Invalid summary payload or result exceeds the Cell size limit")
    sys.stdout.buffer.write(output)


if __name__ == "__main__":
    main()
