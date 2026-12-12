#!/usr/bin/env python3
"""Generate the provisioned Grafana dashboards from the existing audit schema."""
import argparse
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1]
DEST = ROOT / 'deploy/observability/grafana/dashboards'
DS = {'type': 'loki', 'uid': 'cell-loki'}
COLORS = {'control': 'blue', 'runtime': 'purple', 'network': 'orange', 'workload': '#008a8a',
          'completed': 'green', 'exited': 'blue', 'failed': 'red', 'deleted': 'blue', 'interrupted': 'orange',
          'Exit 0': 'green', 'Non-zero exit': 'orange', 'Execution error': 'red',
          'Allowed': 'green', 'Denied': 'red', 'Error': 'orange', 'session': 'blue', 'agent': 'purple'}


def stream(source=None):
    labels = 'service_name="relayna-cell"' + (f',source="{source}"' if source else '')
    return '{'+labels+'} | cell_id=~"${cell_id:raw}"'


def kind(source, name):
    return stream(source) + f' | event_kind="{name}"'


def unique(query, key='event_id', group=None):
    """Deduplicate stable event IDs for whole-window totals (replay-safe)."""
    labels = key + (','+group if group else '')
    outer = 'count' + (f' by ({group})' if group else '')
    return f'{outer}(sum by ({labels}) (count_over_time({query} | __error__="" [$__range])))'


def count(query):
    return unique(query) + ' or vector(0)'


def bucket(query, group=None):
    keep = group or 'source'
    return 'sum'+(f' by ({group})' if group else '')+f'(count_over_time({query} | __error__="" | keep {keep} [$__interval]))'


def target(expr, legend='', instant=False, ref='A', lines=None):
    t = {'refId': ref, 'expr': expr, 'queryType': 'instant' if instant else 'range',
         'legendFormat': legend, 'datasource': DS, 'editorMode': 'code'}
    if lines:
        t['maxLines'] = lines
        t['direction'] = 'backward'
    return t


def overrides(names):
    return [{'matcher': {'id': 'byName', 'options': name},
             'properties': [{'id': 'color', 'value': {'mode': 'fixed', 'fixedColor': COLORS[name]}}]}
            for name in names]


def panel(pid, title, ptype, rect, queries, description=''):
    x, y, w, h = rect
    return {'id': pid, 'title': title, 'type': ptype, 'gridPos': {'x': x, 'y': y, 'w': w, 'h': h},
            'datasource': DS, 'description': description, 'targets': queries,
            'fieldConfig': {'defaults': {'unit': 'short', 'decimals': 0, 'min': 0,
                                         'color': {'mode': 'palette-classic'}, 'noValue': '—'}, 'overrides': []},
            'options': {}}


def stat(pid, title, x, y, query, color, description, unit='short', alarm=False, width=8):
    p = panel(pid, title, 'stat', (x, y, width, 3), [target(query, title, True)], description)
    d = p['fieldConfig']['defaults']
    d.update(unit=unit, color={'mode': 'fixed', 'fixedColor': color})
    if unit == 'percent':
        d.update(decimals=1, max=100, color={'mode': 'thresholds'},
                 thresholds={'mode': 'absolute', 'steps': [
                     {'color': 'red', 'value': None}, {'color': 'orange', 'value': 0.001},
                     {'color': 'green', 'value': 100}]},
                 mappings=[{'type': 'special', 'options': {
                     'match': 'nan', 'result': {'text': 'No executions', 'color': 'text'}}}])
    if alarm:
        d.update(color={'mode': 'thresholds'}, thresholds={'mode': 'absolute', 'steps': [
            {'color': 'text', 'value': None}, {'color': color, 'value': 1}]})
    p['options'] = {'reduceOptions': {'calcs': ['lastNotNull'], 'fields': '', 'values': False},
                    'orientation': 'auto', 'textMode': 'value', 'colorMode': 'value',
                    'graphMode': 'none', 'justifyMode': 'center', 'wideLayout': True}
    return p


def timeseries(pid, title, rect, queries, colors, description, bars=False):
    p = panel(pid, title, 'timeseries', rect, queries, description)
    p.update(interval='1s', maxDataPoints=360)
    p['fieldConfig']['defaults']['custom'] = {
        'drawStyle': 'bars' if bars else 'line', 'lineInterpolation': 'linear',
        'barAlignment': -1, 'lineWidth': 1 if bars else 2, 'fillOpacity': 65 if bars else 12,
        'showPoints': 'never', 'spanNulls': False,
        'stacking': {'mode': 'normal', 'group': 'A'},
        'axisPlacement': 'left', 'axisLabel': 'Events', 'axisCenteredZero': False,
        'scaleDistribution': {'type': 'linear'}, 'hideFrom': {'legend': False, 'tooltip': False, 'viz': False}}
    p['fieldConfig']['overrides'] = overrides(colors)
    p['options'] = {'legend': {'displayMode': 'list', 'placement': 'bottom', 'showLegend': True},
                    'tooltip': {'mode': 'multi', 'sort': 'desc'}}
    return p


def pie(pid, title, rect, expr, legend, colors, description):
    p = panel(pid, title, 'piechart', rect, [target(expr, legend, True)], description)
    # Loki instant vectors arrive as table rows in Grafana. Turn each category
    # into a named numeric field before reducing, or only the last row is shown.
    p['transformations'] = category_fields(legend)
    p['fieldConfig']['overrides'] = overrides(colors)
    p['options'] = {'pieType': 'donut', 'displayLabels': ['percent'],
                    'legend': {'displayMode': 'table', 'placement': 'bottom', 'showLegend': True, 'values': ['value']},
                    'tooltip': {'mode': 'single', 'sort': 'desc'},
                    'reduceOptions': {'values': False, 'calcs': ['lastNotNull'], 'fields': ''}}
    return p


def bars(pid, title, rect, expr, legend, description, color='blue'):
    p = panel(pid, title, 'bargauge', rect, [target(expr, legend, True)], description)
    p['transformations'] = category_fields(legend)
    p['transformations'].insert(1, {'id': 'sortBy', 'options': {
        'sort': [{'field': 'Value #A', 'desc': True}]}})
    p['fieldConfig']['defaults']['color'] = {'mode': 'fixed', 'fixedColor': color}
    p['options'] = {'orientation': 'horizontal', 'displayMode': 'gradient', 'valueMode': 'color',
                    'namePlacement': 'left', 'showUnfilled': True, 'minVizHeight': 16, 'minVizWidth': 8,
                    'reduceOptions': {'values': False, 'calcs': ['lastNotNull'], 'fields': ''},
                    'sizing': 'auto', 'text': {'titleSize': 12, 'valueSize': 16}}
    return p


def category_fields(legend):
    return [{'id': 'organize', 'options': {'excludeByName': {'Time': True}}},
            {'id': 'rowsToFields', 'options': {'mappings': [
        {'fieldName': legend.strip('{}'), 'handlerKey': 'field.name'},
        {'fieldName': 'Value #A', 'handlerKey': 'field.value'},
    ]}}]


def logs(pid, title, rect, query, description, limit=100, trusted=True):
    if trusted:
        # Loki's text heuristic mistakes an empty error key or command argument
        # for an error. Derive display severity only from trusted envelope data.
        severity = (
            '{{if or .audit_error (eq .event_kind "audit.gap") (eq .event_kind "network.error") '
            '(eq .event_kind "cell.prepare_failed") (eq .event_kind "execution.failed") '
            '(eq .verdict "failed") (eq .decision "error") '
            '(and (eq .decision "result") (ne .verdict "200"))}}error'
            '{{else if or (eq .event_kind "network.deny") (eq .decision "deny")}}warn{{else}}info{{end}}')
        stage = (' | json audit_error="data.error", verdict="data.status", decision="data.decision"'
                 ' | label_format detected_level=`'+severity+'` | label_format level="{{.detected_level}}"')
        query = query.replace(' | line_format ', stage+' | line_format ', 1) if ' | line_format ' in query else query+stage
    p = panel(pid, title, 'logs', rect, [target(query, lines=limit)], description)
    p['options'] = {'showTime': True, 'showLabels': False, 'showCommonLabels': False,
                    'sortOrder': 'Descending', 'wrapLogMessage': True, 'prettifyLogMessage': False,
                    'enableLogDetails': True, 'dedupStrategy': 'exact'}
    return p


def dashboard(uid, title, description):
    return {'uid': uid, 'title': title, 'description': description, 'schemaVersion': 41,
            'version': 3, 'editable': False, 'tags': ['relayna-cell'], 'refresh': '15s',
            'timezone': 'browser', 'time': {'from': 'now-1h', 'to': 'now'},
            'timepicker': {'refresh_intervals': ['5s', '15s', '30s', '1m', '5m']},
            'links': [{'title': name, 'type': 'link', 'url': url, 'includeVars': keep_filter,
                       'keepTime': True, 'targetBlank': False, 'icon': 'dashboard'}
                      for name, url, keep_filter in [
                          ('Overview', '/d/relayna-cell/relayna-cell', True),
                          ('Investigate', '/d/relayna-cell-audit/relayna-cell-investigation', True),
                          ('All Cells', '/d/'+uid+'?var-cell_id=.%2A', False)]],
            'templating': {'list': [{'name': 'cell_id', 'type': 'textbox', 'label': 'Cell ID or regex · .* for all',
                                    'current': {'text': '.*', 'value': '.*'}, 'query': '.*'}]},
            'panels': []}


def execution_ids(query):
    # Delivery of the final frame can fail after execution.finished. Preserve
    # both events in logs, but count each execution once in the selected range.
    return ('sum by (execution_id) (count_over_time(' + query +
            ' | execution_id!="" | __error__="" [$__range]))')


def outcome_series(ids, label):
    return f'label_replace(count({ids}), "outcome", "{label}", "", "")'


def recent(pid, title, y, query, template, columns, description, height=7):
    # Only interpolate server-generated IDs, enums and integer exit codes into
    # JSON. Free-form workload output and error details belong in the log panels.
    p = panel(pid, title, 'table', (0, y, 24, height),
              [target(query+' | line_format `'+template+'`', lines=100)], description)
    p['transformations'] = [
        {'id': 'extractFields', 'options': {'source': 'Line', 'format': 'json', 'replace': True, 'keepTime': True}},
        # Replay can deliver the same record more than once. Keep one copy
        # of each row, including time, without hiding separate outcomes.
        {'id': 'groupBy', 'options': {'fields': {
            name: {'operation': 'groupby', 'aggregations': []} for name in columns}}},
        {'id': 'organize', 'options': {'indexByName': {name: idx for idx, name in enumerate(columns)}}},
    ]
    p['fieldConfig']['defaults'].update(custom={'align': 'auto', 'cellOptions': {'type': 'auto'}, 'inspect': False}, min=None)
    p['fieldConfig']['overrides'] = [
        {'matcher': {'id': 'byName', 'options': 'Time'}, 'properties': [
            {'id': 'unit', 'value': 'dateTimeAsLocal'}, {'id': 'custom.width', 'value': 185}]},
        {'matcher': {'id': 'byName', 'options': 'Cell'}, 'properties': [
            {'id': 'custom.width', 'value': 335}, {'id': 'links', 'value': [{
                'title': 'Investigate this Cell',
                'url': '/d/relayna-cell-audit/relayna-cell-investigation?var-cell_id=${__value.raw}&from=${__from}&to=${__to}',
                'targetBlank': False}]}]},
        {'matcher': {'id': 'byName', 'options': columns[2]}, 'properties': [
            {'id': 'custom.cellOptions', 'value': {'type': 'color-text'}},
            {'id': 'mappings', 'value': [{'type': 'value', 'options': {
                s: {'text': s.capitalize(), 'color': COLORS[s]}
                for s in ['completed', 'exited', 'failed', 'deleted', 'interrupted']}}]}]},
    ]
    p['options'] = {'showHeader': True, 'cellHeight': 'sm', 'footer': {'show': False},
                    'sortBy': [{'displayName': 'Time', 'desc': True}]}
    return p


requested = kind('control', 'cell.requested')
prepared_failed = kind('control', 'cell.prepare_failed')
tasks = kind('control', 'task.finished') + ' | json result="data.status", stage="data.stage"'
completed = execution_ids(stream('control') + ' | event_kind=~"execution[.](finished|failed)"')
failed = execution_ids(kind('control', 'execution.failed'))
finished = kind('control', 'execution.finished') + ' | json code="data.exit_code"'
success = execution_ids(finished+' | code="0"')+' unless '+failed
nonzero = execution_ids(finished+' | code!="0"')+' unless '+failed
executions = 'count('+completed+') or vector(0)'
exit_p95 = ('quantile_over_time(0.95, '+kind('control', 'execution.finished')+' | json elapsed="data.duration_ms" | elapsed!=""'
            ' | unwrap elapsed | __error__="" [$__range]) by ()')
success_rate = '100 * (count('+success+') or vector(0)) / ('+executions+')'
outcomes = ' or '.join([outcome_series(success, 'Exit 0'), outcome_series(nonzero, 'Non-zero exit'),
                        outcome_series(failed, 'Execution error')])
execs = kind('runtime', 'process.exec')
denied = kind('network', 'network.deny')
inference = kind('network', 'task.inference') + ' | json decision="data.decision", status="data.status"'
inference_denied = inference+' | decision="deny"'
inference_errors = inference+' | decision="error" or (decision="result" and status!="200")'
gaps = kind('control', 'audit.gap')
cell_end = (stream('control')+' | event_kind=~"cell[.](finished|prepare_failed|interrupted)"'
            ' | json state="data.state", code="data.exit_code", reason="data.reason"'
            ' | label_format state=`{{if eq .event_kind "cell.prepare_failed"}}failed'
            '{{else if eq .event_kind "cell.interrupted"}}interrupted{{else}}{{.state}}{{end}}`')
attention = (stream()+' | source=~"control|network"'
             ' | json destination="data.destination", reason="data.reason", error="data.error",'
             ' stage="data.stage", status="data.status", decision="data.decision"'
             ' | event_kind=~"network[.](deny|error)|audit[.]gap|execution[.]failed|cell[.](prepare_failed|cleanup_failed)"'
             ' or (event_kind="task.finished" and status="failed")'
             ' or (event_kind="task.inference" and (decision=~"deny|error" or (decision="result" and status!="200")))'
             ' | line_format `{{.event_kind}}  {{.decision}} {{.status}} {{.stage}} {{.reason}} {{.destination}} {{.error}}  cell={{.cell_id}}`')
network = (stream('network')+' | json destination="data.destination", method="data.method", ip="data.ip", reason="data.reason",'
           ' decision="data.decision", status="data.status"'
           ' | line_format `{{if eq .event_kind "task.inference"}}Inference  {{.decision | upper}}'
           '{{if .status}}  HTTP {{.status}}{{end}}{{else}}{{.event_kind}}  {{.method}} {{.destination}}'
           '{{if .ip}}  ip={{.ip}}{{end}}{{end}}  {{.reason}}`')
output = stream('workload')+' | json text="data.text", channel="data.stream" | line_format `{{.channel}}  {{.text}}`'
default_scope = 'Counts reflect the selected Cell filter and time range in Loki.'
window_note = 'Interval counts can lag the latest events by one bucket. Use the tables for recent activity.'
execution_note = 'Distinct API execution IDs, including file transfers. Delivery failures take precedence over exit codes within this time range.'
task_note = 'Only SDK attempts with a recorded final verdict appear. A command exit or Cell deletion alone cannot determine task success.'


def last_event():
    query = ('max(max_over_time('+stream()+' | label_format stampms=`{{ __timestamp__ | unixEpochMillis }}`'
             ' | unwrap stampms | __error__="" [$__range]))')
    p = stat(18, 'Latest matching event', 16, 0, query, 'text',
             'Time of the newest matching record in Loki. If empty, widen the range or choose All Cells. Check delivery separately.',
             unit='dateTimeAsLocal')
    p['fieldConfig']['defaults']['noValue'] = 'No events in range'
    return p


def task_panels(investigation=False):
    return [
        stat(7, 'SDK tasks completed', 0, 0, unique(tasks+' | result="completed"', 'cell_id')+' or vector(0)',
             'blue', task_note),
        stat(8, 'SDK tasks failed', 8, 0, unique(tasks+' | result="failed"', 'cell_id')+' or vector(0)',
             'red', task_note, alarm=True),
        last_event(),
        stat(9, 'Preparation failures', 0, 3, unique(prepared_failed, 'cell_id')+' or vector(0)',
             'red', 'All Cells that failed during preparation. SDK preparation failures also appear in the failed task count.', alarm=True),
        stat(17, 'Inference denials', 8, 3, count(inference_denied), 'orange',
             'SDK inference requests denied locally. Gateway rejections appear as inference errors.', alarm=True),
        stat(19, 'Inference errors', 16, 3, count(inference_errors), 'red',
             'Inference errors and non-200 gateway results. See network decisions for status and reason.', alarm=True),
        recent(25, 'SDK task results' if investigation else 'SDK task results · open a Cell to investigate', 6, tasks,
               '{"Cell":"{{.cell_id}}","Result":"{{.result}}","Stage":"{{.stage}}"}',
               ['Time', 'Cell', 'Result', 'Stage'], 'Latest 100 verdict records. '+task_note, height=7 if investigation else 9),
    ]


overview = dashboard('relayna-cell', 'Relayna Cell', 'Task results, execution outcomes and policy decisions from Loki. Choose All Cells or widen the time range if there are no matches. These historical records include integration tests.')
overview['panels'] = task_panels() + [
    stat(1, 'Cells requested', 0, 15, unique(requested, 'cell_id')+' or vector(0)', 'blue', default_scope+' Distinct Cell IDs with a cell.requested record.'),
    stat(2, 'API executions', 8, 15, executions, '#008a8a', execution_note),
    stat(3, 'API execution success', 16, 15, success_rate, 'text', 'Share with a zero exit and no execution failure. '+execution_note, 'percent'),
    stat(4, 'Process exec events', 0, 18, count(execs), 'purple', 'Successful exec transitions observed by SecCheck. Initial container starts and clone events are separate.'),
    stat(5, 'Destination denials', 8, 18, count(denied), 'orange', 'Proxy-denied network destinations. Intentional restriction tests are included.', alarm=True),
    stat(6, 'Audit gap reports', 16, 18, count(gaps), 'red', 'Zero means no gap reports were received. Check delivery separately.', alarm=True),
    recent(20, 'Cell lifecycle · open a Cell to investigate', 21, cell_end,
           '{"Cell":"{{.cell_id}}","State":"{{.state}}","Exit code":{{if eq .state "exited"}}{{.code}}{{else}}null{{end}},'
           '"Reason":"{{if eq .event_kind "cell.prepare_failed"}}prepare · {{.reason}}{{end}}"}',
           ['Time', 'Cell', 'State', 'Exit code', 'Reason'],
           'Latest 100 lifecycle outcomes including preparation failures and interruptions. Exit code is shown only on exit. A deleted Cell can have a failed task.'),
    logs(21, 'Failures, denials and audit gaps', (0, 28, 24, 8), attention,
         'Latest 100 exceptions. A task and the event that caused its failure may both appear. Expand a record for details.'),
    timeseries(10, 'Audit activity over time', (0, 36, 16, 8), [target(bucket(stream(), 'source'), '{{source}}')],
               ['control', 'runtime', 'network', 'workload'], window_note+' Runtime activity includes process clones and exits.', True),
    pie(11, 'Cell lifecycle states', (16, 36, 8, 8), unique(cell_end, group='state'), '{{state}}',
        ['exited', 'failed', 'deleted', 'interrupted'], 'Completion, interruption and preparation failure records. A deletion or exit does not determine the task verdict.'),
    pie(12, 'API execution outcomes', (0, 44, 8, 8), outcomes, '{{outcome}}',
        ['Exit 0', 'Non-zero exit', 'Execution error'], execution_note),
    timeseries(13, 'Destination decisions over time', (8, 44, 16, 8), [
        target(bucket(kind('network', 'network.allow')), 'Allowed'),
        target(bucket(denied), 'Denied', ref='B'), target(bucket(kind('network', 'network.error')), 'Error', ref='C')],
        ['Allowed', 'Denied', 'Error'], window_note+' Allowed is an authorization decision. Inference decisions have separate totals.', True),
    bars(14, 'Most executed binaries', (0, 52, 9, 7),
         'topk(6, '+unique(execs+' | json binary="data.binary_path" | binary!=""', group='binary')+')', '{{binary}}',
         'Successful process.exec events, deduplicated by event ID. Shows up to six binary paths.', 'purple'),
    bars(15, 'Most requested destinations', (9, 52, 8, 7),
         'topk(6, '+unique(stream('network')+' | event_kind=~"network.allow|network.deny|network.error" | json destination="data.destination"', group='destination')+')', '{{destination}}',
         'All proxy decisions grouped by destination, including allowed, denied and lookup-error records.', 'orange'),
    pie(16, 'Workload modes', (17, 52, 7, 7), unique(requested+' | json mode="data.mode"', 'cell_id', 'mode'), '{{mode}}',
        ['session', 'agent'], 'Distinct requested Cells by mode. Session delegates commands. Agent runs the entire workload inside Cell.'),
    logs(22, 'Recent workload output', (0, 59, 24, 9), output, 'Workload-provided text. Expand a line to see its Cell and execution IDs.', trusted=False),
]

audit = dashboard('relayna-cell-audit', 'Relayna Cell · Investigation', 'Select a Cell using a table link or enter a Cell ID. Choose All Cells to clear the filter. Raw JSON is available in the collapsed final section.')
audit['panels'] = task_panels(investigation=True) + [
    logs(23, 'Network decisions · destination and inference', (0, 13, 24, 7), network,
         'Inference decisions include local denials and gateway status when available. Direct socket observations remain in raw runtime events.'),
    stat(1, 'API executions', 0, 20, executions, '#008a8a', execution_note, width=6),
    stat(5, 'API exit time · p95', 6, 20, exit_p95, 'blue',
         '95th percentile across received execution.finished records with duration, including replays. Older records without timing are excluded.',
         unit='ms', width=6),
    stat(2, 'Process exec events', 12, 20, count(execs), 'purple', default_scope, width=6),
    stat(3, 'Destination denials', 18, 20, count(denied), 'orange', 'Proxy-denied destinations in this selection.', alarm=True, width=6),
    logs(20, 'Lifecycle', (0, 23, 12, 10), stream('control')+' | event_kind=~"cell.*|audit.gap" | json state="data.state", mode="data.mode", image="data.image", error="data.error", reason="data.reason" | line_format `{{.event_kind}}  {{if .state}}state={{.state}} {{end}}{{if .mode}}mode={{.mode}} {{end}}{{.image}} {{.reason}} {{.error}}`', 'Cell admission, preparation, completion, deletion and audit gaps. Select a Cell ID to isolate one lifecycle.'),
    logs(21, 'API commands and results', (12, 23, 12, 10), stream('control')+' | event_kind=~"execution.*" | json command="data.command", code="data.exit_code", elapsed="data.duration_ms", error="data.error" | line_format `{{.event_kind}}  {{if .code}}exit={{.code}} {{end}}{{if .elapsed}}{{.elapsed}} ms {{end}}{{.error}} {{.command}} exec={{.execution_id}}`', 'Commands submitted through the API and their results. Includes workspace file helpers. Contained-agent child commands appear in Observed processes.'),
    logs(22, 'Observed processes', (0, 33, 24, 8), stream('runtime')+' | event_kind=~"container.start|process.exec|process.exit" | json pid="data.context_data.thread_group_id", binary="data.binary_path", argv="data.argv", args="data.args", status="data.exit_status" | line_format `{{.event_kind}}  pid={{.pid}}  {{.binary}} {{.argv}}{{.args}}{{if .status}} status={{.status}}{{end}}`', 'Runtime observation of starts, exec transitions and exits. Clone noise is hidden here. Exit status is the runtime wait status.'),
    stat(4, 'Workload log records', 0, 41, count(kind('workload', 'output')), 'blue', 'Journal output chunks, independent of line breaks or tokens.'),
    logs(24, 'Workload output · stdout and stderr', (8, 41, 16, 11), output, 'Untrusted workload output. Expand a line to correlate Cell and execution IDs.', 300, trusted=False),
    pie(11, 'Evidence sources', (0, 44, 8, 8), 'sum by (source)(count_over_time('+stream()+' | keep source [$__range]))', '{{source}}',
        ['control', 'runtime', 'network', 'workload'], 'Received record counts by producer. Workload content is self-reported.'),
    timeseries(10, 'Cell activity', (0, 52, 24, 7), [target(bucket(stream(), 'source'), '{{source}}')],
               ['control', 'runtime', 'network', 'workload'], window_note, True),
    {'id': 30, 'type': 'row', 'title': 'Raw audit events · full JSON', 'collapsed': True,
     'gridPos': {'x': 0, 'y': 59, 'w': 24, 'h': 1}, 'panels': [
         logs(31, 'Raw audit events', (0, 60, 24, 14), stream(), 'Original event envelopes, including process clones and syscall records. Latest 500 records in the selected range.', 500, trusted=False)]},
]

DEST.mkdir(parents=True, exist_ok=True)
parser = argparse.ArgumentParser(description=__doc__)
parser.add_argument('--check', action='store_true', help='Fail if the committed JSON needs regeneration')
args = parser.parse_args()
for name, doc in [('cell.json', overview), ('cell-audit.json', audit)]:
    rendered = json.dumps(doc, indent=2)+'\n'
    if args.check:
        if not (DEST/name).exists() or (DEST/name).read_text() != rendered:
            raise SystemExit(f'{name} is stale; run python3 scripts/build-dashboards.py')
        print(f'Checked {name}')
    else:
        (DEST/name).write_text(rendered)
        print(f'Wrote {name}: {len(doc["panels"])} panels')
