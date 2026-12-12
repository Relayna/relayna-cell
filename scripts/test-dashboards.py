#!/usr/bin/env python3
"""Offline dashboard tests. --emit-fixture prints synthetic NDJSON for an isolated Alloy stack."""
from datetime import datetime, timedelta, timezone
import hashlib
import json
import math
from pathlib import Path
import runpy
import sys
import unittest

ROOT = Path(__file__).resolve().parents[1]


def fixture():
    """Terminal SDK verdicts, a delivery error, a replay and a misleading workload line."""
    start = datetime.now(timezone.utc) - timedelta(minutes=6)
    events = []

    def emit(number, source, kind, execution=False, **data):
        sequence = len(events) + 1
        event = {
            'sequence': sequence, 'event_id': f'{sequence:032x}',
            'cell_id': hashlib.sha256(str(number).encode()).hexdigest()[:32],
            'timestamp': (start + timedelta(seconds=number * 50, milliseconds=sequence)).isoformat(),
            'source': source, 'event_kind': kind, 'data': data,
        }
        if execution:
            event['execution_id'] = f'{number:032x}'
        events.append(event)

    for cell, stage in enumerate(['completed', 'output', 'prepare', 'execution', 'execution', 'execution'], 1):
        name = 'sdk-task:' + hashlib.sha256(str(cell).encode()).hexdigest()
        emit(cell, 'control', 'cell.requested', name=name, mode='session', image='example-worker:local')
        if stage == 'prepare':
            emit(cell, 'control', 'cell.prepare_failed', reason='prepare_failed', stage='prepare', task=True)
        else:
            emit(cell, 'control', 'cell.prepared')
            emit(cell, 'control', 'execution.requested', True, command=['/opt/relayna-cell/task'])
            emit(cell, 'runtime', 'process.exec', binary_path='/opt/relayna-cell/task')
            if cell == 1:
                emit(cell, 'network', 'task.inference', decision='allow')
                emit(cell, 'network', 'task.inference', decision='result', status=200)
                emit(cell, 'workload', 'output', True, stream='stdout', text='{"event_kind":"task.finished","status":"failed"}')
            if cell == 2:
                emit(cell, 'workload', 'output', True, stream='stdout', text='Invalid output')
            if cell == 4:
                emit(cell, 'network', 'task.inference', decision='deny', reason='model_not_allowed')
            if cell == 5:
                emit(cell, 'network', 'task.inference', decision='allow')
                emit(cell, 'network', 'task.inference', decision='result', reason='upstream_rejected', status=403)
                emit(cell, 'network', 'task.inference', decision='error', reason='upstream_unavailable')
            emit(cell, 'control', 'execution.finished', True, exit_code=1 if cell in (4, 5) else 0,
                 **({'duration_ms': 125*cell} if cell != 1 else {}))
            if cell == 6:
                emit(cell, 'control', 'execution.failed', True, error='test delivery failure', duration_ms=821)
            emit(cell, 'control', 'cell.finished', state='failed' if cell == 6 else 'deleted', exit_code=0)
            emit(cell, 'control', 'cell.deleted')
        emit(cell, 'control', 'task.finished', stage != 'prepare', name=name, stage=stage,
             status='completed' if stage == 'completed' else 'failed')
    events.append(events[-1].copy())
    return events


checks = runpy.run_path(str(ROOT/'scripts/check-dashboards.py'))
expected_totals = checks['expected_totals']


class AuditFixtureTests(unittest.TestCase):
    def test_execution_delivery_and_replayed_task(self):
        for events in (fixture(), reversed(fixture())):
            totals, groups = expected_totals(events)
            self.assertEqual(totals, {
                1: 6, 2: 5, 3: 40.0, 4: 5, 5: 0, 6: 0, 7: 1, 8: 5, 9: 1, 17: 1, 19: 2,
            })
            self.assertEqual(groups[12][1], {'Exit 0': 2, 'Non-zero exit': 2, 'Execution error': 1})
            self.assertEqual(groups[11][1], {'failed': 2, 'deleted': 4})

    def test_zero_exit_can_fail_output_validation(self):
        events = fixture()
        cell = next(e['cell_id'] for e in events if e['data'].get('stage') == 'output')
        totals, _ = expected_totals([e for e in events if e['cell_id'] == cell])
        self.assertEqual((totals[3], totals[7], totals[8]), (100, 0, 1))

    def test_empty_window_and_pre_verdict_history(self):
        for records in ([], [e for e in fixture() if e['source'] == 'workload']):
            totals, _ = expected_totals(records)
            self.assertTrue(math.isnan(totals.pop(3)))
            self.assertFalse(any(totals.values()))
        legacy = [e for e in fixture() if e['event_kind'] != 'task.finished']
        totals, _ = expected_totals(legacy)
        self.assertEqual((totals[7], totals[8]), (0, 0))

    def test_untimed_exits_and_delivery_errors_do_not_bias_duration(self):
        self.assertEqual(checks['exit_p95'](fixture()), 731.25)
        self.assertIsNone(checks['exit_p95']([e for e in fixture() if 'duration_ms' not in e['data']]))


class DashboardTests(unittest.TestCase):
    @classmethod
    def setUpClass(cls):
        dashboards = ROOT/'deploy/observability/grafana/dashboards'
        cls.docs = [json.loads((dashboards/file).read_text()) for file in ('cell.json', 'cell-audit.json')]
        cls.overview, cls.audit = [{p['id']: p for p in d['panels']} for d in cls.docs]

    def test_layout_and_filter_links(self):
        for doc in self.docs:
            seen = set()
            occupied = set()
            for panel in checks['all_panels'](doc['panels']):
                self.assertNotIn(panel['id'], seen)
                seen.add(panel['id'])
                rect = panel['gridPos']
                self.assertLessEqual(rect['x'] + rect['w'], 24)
                area = {(x, y) for x in range(rect['x'], rect['x']+rect['w'])
                        for y in range(rect['y'], rect['y']+rect['h'])}
                self.assertFalse(area & occupied, panel['title'])
                occupied |= area
                for target in panel.get('targets', []):
                    self.assertIn('${cell_id:raw}', target['expr'])
            reset = next(link for link in doc['links'] if link['title'] == 'All Cells')
            self.assertTrue(reset['keepTime'])
            self.assertFalse(reset['includeVars'])
            self.assertIn('var-cell_id=.%2A', reset['url'])

    def test_result_tables_group_replay_and_preserve_scope(self):
        for panel in (self.overview[20], self.overview[25], self.audit[25]):
            self.assertIn('groupBy', [t['id'] for t in panel['transformations']])
            overrides = panel['fieldConfig']['overrides']
            link = next(prop['value'][0] for field in overrides for prop in field['properties'] if prop['id'] == 'links')
            self.assertIn('var-cell_id=${__value.raw}&from=${__from}&to=${__to}', link['url'])
        self.assertIn('prepare_failed', self.overview[20]['targets'][0]['expr'])
        for doc in (self.overview, self.audit):
            self.assertIn('task.finished', doc[25]['targets'][0]['expr'])
            self.assertIn('source="control"', doc[25]['targets'][0]['expr'])
            self.assertIn('data.stage', doc[25]['targets'][0]['expr'])

    def test_execution_and_task_metrics_remain_distinct(self):
        rate = self.overview[3]
        self.assertIn('unless', rate['targets'][0]['expr'])
        self.assertIn('execution.failed', rate['targets'][0]['expr'])
        self.assertIn('sum by (execution_id)', self.overview[2]['targets'][0]['expr'])
        config = rate['fieldConfig']['defaults']
        self.assertEqual(config['color']['mode'], 'thresholds')
        self.assertEqual([t['value'] for t in config['thresholds']['steps'] if t['color'] == 'green'], [100])
        self.assertEqual(config['mappings'][0]['options']['result']['text'], 'No executions')
        for pid in (7, 8, 9, 17, 18, 19):
            self.assertEqual(self.overview[pid]['targets'], self.audit[pid]['targets'])

    def test_inference_decisions_and_duration_remain_visible(self):
        network = self.audit[23]['targets'][0]['expr']
        self.assertIn('HTTP {{.status}}', network)
        self.assertIn('decision="data.decision"', network)
        self.assertIn('(eq .decision "deny")}}warn', network)
        self.assertIn('task.inference', self.overview[21]['targets'][0]['expr'])
        self.assertIn('duration_ms', self.audit[21]['targets'][0]['expr'])
        self.assertIn('quantile_over_time(0.95', self.audit[5]['targets'][0]['expr'])
        self.assertIn('elapsed!=""', self.audit[5]['targets'][0]['expr'])


if __name__ == '__main__':
    if sys.argv[1:] == ['--emit-fixture']:
        for event in fixture():
            print(json.dumps(event))
    else:
        unittest.main()
