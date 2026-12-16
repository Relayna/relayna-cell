#!/usr/local/bin/python3
"""Filter a source list in one offline Cell attempt."""

import json
import re
import sys
from urllib.parse import unquote_plus, urlsplit

MAX_BYTES = 256 * 1024


def url_key(url):
    # Reject ambiguous input before urlsplit can silently strip controls.
    if re.search(r'[\s\x00-\x1f\x7f\\<>"^`{|}]|%(?![0-9a-fA-F]{2})', url):
        return None
    try:
        parts = urlsplit(url)
        host = parts.hostname
        if parts.scheme not in ("http", "https") or not host or parts.username is not None:
            return None
        # urlsplit checks bracketed IPv6 literals but accepts arbitrary DNS labels.
        if not parts.netloc.startswith("["):
            domain = host.encode("idna").removesuffix(b".")
            if len(domain) > 253 or not all(
                re.fullmatch(rb"[a-zA-Z0-9](?:[a-zA-Z0-9-]*[a-zA-Z0-9])?", label)
                for label in domain.split(b".")
            ):
                return None
        # Accessing port checks its syntax and range. Keep explicit ports distinct.
        port = parts.port
    except ValueError:
        return None

    # Preserve order, repeated keys and the encoding of non-tracking parameters.
    query = tuple(
        field for field in parts.query.split("&")
        if field and not unquote_plus(field.partition("=")[0]).casefold().startswith("utm_")
    )
    return parts.scheme.lower(), host.lower(), port, parts.path, query


def filter_sources(payload):
    if not isinstance(payload, dict) or payload.keys() - {"text", "limit", "keyword"}:
        raise ValueError
    text, limit = payload.get("text"), payload.get("limit")
    keyword = payload.get("keyword", "")
    if not isinstance(text, str) or type(limit) is not int or not 1 <= limit <= 10:
        raise ValueError
    if not isinstance(keyword, str):
        raise ValueError

    sources = json.loads(text)
    if not isinstance(sources, list):
        raise ValueError
    keyword = keyword.casefold()
    seen = set()
    matches = []
    for source in sources:
        if not isinstance(source, dict) or source.keys() != {"title", "url", "snippet"}:
            raise ValueError
        if not all(isinstance(value, str) for value in source.values()):
            raise ValueError
        key = url_key(source["url"])
        if key is None or key in seen:
            continue
        seen.add(key)
        if keyword in source["title"].casefold() or keyword in source["snippet"].casefold():
            matches.append(source)
    return {"sources": matches[:limit]}


def main():
    try:
        data = sys.stdin.buffer.read(MAX_BYTES + 1)
        if len(data) > MAX_BYTES:
            raise ValueError
        result = filter_sources(json.loads(data.decode("utf-8")))
        output = (json.dumps(result, ensure_ascii=False) + "\n").encode("utf-8")
        if len(output) > MAX_BYTES:
            raise ValueError
    except (ValueError, RecursionError):
        # Both streams can appear in the journal. Keep input out of errors.
        sys.exit("Invalid filter payload or result exceeds the Cell size limit")
    sys.stdout.buffer.write(output)


if __name__ == "__main__":
    main()
