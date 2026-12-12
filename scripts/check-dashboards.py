#!/usr/bin/env python3
"""Check live Loki panel queries and reconcile totals against raw event envelopes.

Requires the local Grafana/Loki stack; writes only a small verification report.
Run after a smoke test to exercise non-empty categories as well as empty states.
"""
import argparse
import collections
import json
import math
from pathlib import Path
import time
import urllib.parse
import urllib.request

ROOT = Path(__file__).resolve().parents[1]
BASE = 'http://localhost:3300'
LOKI = '/api/datasources/proxy/uid/cell-loki/loki/api/v1/'
END = time.time_ns()
WINDOW = 6 * 3600
START = END - WINDOW * 10**9


def get(url, params=None):
    if params:
        url += '?' + urllib.parse.urlencode(params)
    with urllib.request.urlopen(url, timeout=30) as response:
        return json.load(response)


def query(base, expr, instant=False, limit=5000):
    params = {'query': expr, 'limit': limit}
    if instant:
        params['time'] = END
    else:
        params.update(start=START, end=END, step=60, direction='backward')
    doc = get(base + LOKI + ('query' if instant else 'query_range'), params)
    assert doc['status'] == 'success', doc
    assert not any(r.get('stream', {}).get('__error__') for r in doc['data']['result']), f'Log parsing failed: {expr}'
    return doc['data']['result']


def scalar(result):
    return float(result[0]['value'][1]) if result else 0


def categories(result, label):
    return {r['metric'][label]: int(float(r['value'][1])) for r in result}


def close(actual, expected):
    return (math.isnan(actual) and math.isnan(expected)) or math.isclose(actual, expected)


def all_panels(panels):
    for panel in panels:
        yield panel
        yield from all_panels(panel.get('panels', []))


def expected_totals(events):
    """Calculate expected results from envelopes independently of the LogQL."""
    unique = {e['event_id']: e for e in events}.values()

    def select(source, kind):
        return [e for e in unique if e['source'] == source and e['event_kind'] == kind]

    def cells(kind):
        return {e['cell_id'] for e in select('control', kind)}

    execution = {e['execution_id']: 'Exit 0' if e['data']['exit_code'] == 0 else 'Non-zero exit'
                 for e in select('control', 'execution.finished')}
    # The exit can be recorded before delivery fails. Failure wins even if
    # replay delivers the corresponding records in the opposite order.
    for event in select('control', 'execution.failed'):
        execution[event['execution_id']] = 'Execution error'
    outcomes = collections.Counter(execution.values())
    tasks = {e['cell_id']: e['data']['status'] for e in select('control', 'task.finished')}
    inference = [e['data'] for e in select('network', 'task.inference')]
    prepared_failed = select('control', 'cell.prepare_failed')
    states = collections.Counter(e['data']['state'] for e in select('control', 'cell.finished'))
    states.update('failed' for _ in prepared_failed)
    states.update('interrupted' for _ in select('control', 'cell.interrupted'))
    processes = select('runtime', 'process.exec')
    totals = {
        1: len(cells('cell.requested')), 2: len(execution),
        3: 100 * outcomes['Exit 0'] / len(execution) if execution else float('nan'),
        4: len(processes), 5: len(select('network', 'network.deny')), 6: len(select('control', 'audit.gap')),
        7: list(tasks.values()).count('completed'), 8: list(tasks.values()).count('failed'),
        9: len(cells('cell.prepare_failed')),
        17: sum(d['decision'] == 'deny' for d in inference),
        19: sum(d['decision'] == 'error' or (d['decision'] == 'result' and d.get('status') != 200) for d in inference),
    }
    groups = {
        11: ('state', states), 12: ('outcome', outcomes),
        14: ('binary', collections.Counter(e['data']['binary_path'] for e in processes if e['data'].get('binary_path'))),
        15: ('destination', collections.Counter(e['data']['destination'] for e in unique if e['source'] == 'network'
                                                and e['event_kind'] in ['network.allow', 'network.deny', 'network.error'])),
        16: ('mode', collections.Counter(mode for _, mode in {(e['cell_id'], e['data']['mode'])
                                                              for e in select('control', 'cell.requested')})),
    }
    return totals, groups


def exit_p95(events):
    # The duration metric explicitly describes received records, including replay.
    values = sorted(e['data']['duration_ms'] for e in events if e['source'] == 'control'
                    and e['event_kind'] == 'execution.finished' and 'duration_ms' in e['data'])
    if not values:
        return None
    index = (len(values) - 1) * 0.95
    low, high = math.floor(index), math.ceil(index)
    return values[low] + (values[high] - values[low]) * (index - low)


def check_scope(base, docs, cell_filter, records):
    selected = [(ts, e) for ts, e in records if cell_filter == '.*' or e.get('cell_id') == cell_filter]
    events = [event for _, event in selected]
    totals, groups = expected_totals(events)
    latest = max((ts // 1_000_000 for ts, _ in selected), default=None)
    checked = 0
    for doc in docs:
        overview = doc['uid'] == 'relayna-cell'
        expected = totals.copy() if overview else {
            1: totals[2], 2: totals[4], 3: totals[5], 4: len({e['event_id'] for e in events
                if e['source'] == 'workload' and e['event_kind'] == 'output'}), 5: exit_p95(events),
            **{pid: totals[pid] for pid in (7, 8, 9, 17, 19)},
        }
        expected[18] = latest
        for panel in all_panels(doc['panels']):
            pid = panel['id']
            for target in panel.get('targets', []):
                expr = (target['expr'].replace('${cell_id:raw}', cell_filter)
                        .replace('$__range', f'{WINDOW}s').replace('$__interval', '60s'))
                result = query(base, expr, target['queryType'] == 'instant', target.get('maxLines', 5000))
                checked += 1
                if pid in expected:
                    value = expected[pid]
                    if value is None:
                        assert not result, (cell_filter, panel['title'], 'expected no value')
                    else:
                        assert len(result) == 1, (cell_filter, panel['title'], 'expected one value')
                        actual = scalar(result)
                        assert close(actual, value), (cell_filter, panel['title'], actual, value)
                if overview and pid in groups:
                    label, counts = groups[pid]
                    actual = categories(result, label)
                    if pid in (14, 15) and len(counts) > 6:
                        assert len(actual) == 6 and all(v == counts[k] for k, v in actual.items())
                        assert min(actual.values()) >= sorted(counts.values(), reverse=True)[5]
                    else:
                        assert actual == dict(counts), (cell_filter, panel['title'], actual, dict(counts))
                if pid == 25:
                    # Verify rendered rows carry the verdict even when an attempt failed in preparation.
                    rows = [json.loads(line) for stream in result for _, line, *_ in stream['values']]
                    verdicts = {(e['cell_id'], e['data']['status'], e['data']['stage']) for e in events
                                if e['source'] == 'control' and e['event_kind'] == 'task.finished'}
                    observed = {(r['Cell'], r['Result'], r['Stage']) for r in rows}
                    assert observed <= verdicts
                    if len(rows) < target['maxLines']:
                        assert observed == verdicts, (cell_filter, panel['title'], 'missing verdict')
    print(f'{cell_filter}: {checked} queries passed, totals and categories match raw Loki records')
    return {'cell_filter': cell_filter, 'queries_checked': checked,
            'totals': {str(k): (v if math.isfinite(v) else None) for k, v in totals.items()}}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--base-url', default=BASE, help='Grafana base URL (default: %(default)s)')
    base = parser.parse_args().base_url.rstrip('/')
    streams = query(base, '{service_name="relayna-cell"}')
    records = [(int(ts), json.loads(line)) for stream in streams for ts, line, *_ in stream['values']]
    assert len(records) < 5000, 'Raw verification window reached the limit, narrow it before comparing totals'
    assert records, 'Run make smoke or make model-smoke first to provide real audit events'
    ids = [e['cell_id'] for _, e in records if e.get('cell_id')]
    assert ids, 'Verification requires events for at least one Cell'
    sample = next((e['cell_id'] for _, e in records if e.get('cell_id') and e['source'] == 'network'), ids[0])
    docs = [json.loads(p.read_text()) for p in sorted((ROOT/'deploy/observability/grafana/dashboards').glob('*.json'))]
    for doc in docs:
        deployed = get(base+'/api/dashboards/uid/'+doc['uid'])
        assert deployed['meta']['provisioned'], doc['uid']
        assert deployed['dashboard']['panels'] == doc['panels'], f'{doc["uid"]} is not current, run make dashboards-up'
    report = {'start_ns': START, 'end_ns': END, 'raw_records': len(records),
              'unique_events': len({e['event_id'] for _, e in records}),
              'scopes': [check_scope(base, docs, scope, records) for scope in ['.*', sample, 'no-such-cell']]}
    path = ROOT/'.state/dashboard/verification.json'
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(report, indent=2)+'\n')
    print(f'Wrote {path}')


if __name__ == '__main__':
    main()
