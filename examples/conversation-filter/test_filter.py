"""Exercise the stock launcher's payload-only subprocess boundary offline."""

import json
import subprocess
import sys
import unittest
from pathlib import Path


def source(url, title="Title", snippet="Snippet"):
    return {"title": title, "url": url, "snippet": snippet}


def handler(data):
    return subprocess.run(
        [sys.executable, Path(__file__).with_name("task.py")],
        input=data,
        capture_output=True,
        timeout=5,
        check=False,
    )


class FilterTests(unittest.TestCase):
    def check_sources(self, sources, expected, limit=10, **options):
        payload = {"text": json.dumps(sources), "limit": limit, **options}
        proc = handler(json.dumps(payload).encode())
        self.assertEqual(proc.returncode, 0, proc.stderr)
        self.assertEqual(proc.stderr, b"")
        self.assertEqual(json.loads(proc.stdout), {"sources": expected})

    def test_first_url_wins_without_rewriting_the_source(self):
        first = source("HTTPS://News.Example/EV?utm_source=a&lang=th&UTM_x=1#one", "Original")
        duplicate = source("https://news.example/EV?lang=th#two", "Replacement")
        distinct = [
            source("https://news.example/ev?lang=th"),
            source("https://news.example/EV?lang=en"),
            source("https://news.example/EV?lang=th&lang=en"),
            source("https://news.example:8443/EV?lang=th"),
            source("http://news.example/EV?lang=th"),
        ]
        self.check_sources([first, duplicate, *distinct, first], [first, *distinct])

    def test_keyword_after_deduplication_before_limit(self):
        first = source("https://example.org/straße", "No match")
        duplicate = source("https://example.org/straße?utm_id=1", "Straße")
        title = source("https://example.org/1", "Fußgängerstraße")
        snippet = source("https://example.org/2", "ไทย", "A STRASSE in Berlin")
        last = source("https://example.org/3", "Straße")
        self.check_sources(
            [first, duplicate, title, snippet, last], [title, snippet], keyword="Strasse", limit=2
        )

    def test_invalid_urls_are_skipped(self):
        invalid = [
            "", "relative", "//example.org", "file:///tmp/data", "javascript:alert(1)",
            "https:///path", "http://bad host", "https://bad..host", "https://example.org:99999",
            "http://[bad", "http://name@example.org", "https://example.org/\nx",
            "https://example.org/%zz", "https://example.org\\other",
        ]
        valid = source("http://[::1]:8080/news")
        self.check_sources([source(url) for url in invalid] + [valid], [valid], limit=1)
        self.check_sources([], [])
        self.check_sources([valid], [], keyword="news")

    def test_payload_byte_limit(self):
        data = b'{"text":"[]","limit":1}'.ljust(256 * 1024)
        proc = handler(data)
        self.assertEqual(proc.returncode, 0, proc.stderr)
        self.assertEqual(json.loads(proc.stdout), {"sources": []})
        oversized = handler(data + b" ")
        self.assertEqual(oversized.returncode, 1)
        self.assertEqual(oversized.stdout, b"")

    def test_invalid_requests_fail_without_echoing_data(self):
        bad = [
            b"\xff", b"[]", b"{}", b'{"text":"[]"}', b'{"text":"[]","limit":1} {}',
            b"[" * 2000,
        ]
        for limit in (True, 0, -1, 11, 1.0, "2", None):
            bad.append(json.dumps({"text": "[]", "limit": limit}).encode())
        for options in (
            {"keyword": None}, {"keyword": 1}, {"action": "private"}, {"text": []},
            {"text": "private"}, {"text": "{}"}, {"text": "[null]"},
            {"text": '[{"url":"private"}]'},
            {"text": json.dumps([source("https://example.org", snippet=False)])},
            {"text": json.dumps([source("https://example.org"), {"private": "data"}])},
        ):
            bad.append(json.dumps({"text": "[]", "limit": 1, **options}).encode())
        for data in bad:
            with self.subTest(data=data[:60]):
                proc = handler(data)
                self.assertEqual(proc.returncode, 1)
                self.assertEqual(proc.stdout, b"")
                self.assertEqual(
                    proc.stderr, b"Invalid filter payload or result exceeds the Cell size limit\n"
                )
