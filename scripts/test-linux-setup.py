#!/usr/bin/env python3
"""Host-safe installer regression checks; real VM checks live in verify-linux-setup.py."""
import importlib.util
import json
import os
from pathlib import Path
import pty
import subprocess
import tempfile
import unittest
from unittest.mock import patch

SCRIPTS = Path(__file__).resolve().parent
spec = importlib.util.spec_from_file_location('setup', SCRIPTS/'linux-setup.py')
setup = importlib.util.module_from_spec(spec)
spec.loader.exec_module(setup)


class BinaryTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.bundle = Path(temp.name)
        root = patch.object(setup, 'ROOT', self.bundle/'installed')
        root.start()
        self.addCleanup(root.stop)
        self.launcher = setup.ROOT/'bin/cell-task'
        # Little-endian ELF64 ET_EXEC header for x86_64.
        self.header = b'\x7fELF\x02\x01\x01'.ljust(16, b'\0') + b'\x02\0\x3e\0' + bytes(44)
        for name in ('cell', 'cell-init', 'cell-server'):
            (self.bundle/name).write_bytes(self.header)

    def check(self, name, ok, advice=''):
        self.assertTrue(ok, name+' '+advice)

    def test_default_and_prebuilt_include_executable_launcher(self):
        names = setup.check_binaries('', self.check)
        self.assertEqual(names, ('cell', 'cell-init', 'cell-server', 'cell-task'))
        (self.bundle/'cell-task').write_bytes(self.header)
        with patch.object(setup.platform, 'machine', return_value='x86_64'):
            self.assertEqual(setup.check_binaries(self.bundle, self.check), names)
        setup.install_binaries(self.bundle, names)
        self.assertEqual(self.launcher.read_bytes(), self.header)
        self.assertEqual(self.launcher.stat().st_mode & 0o777, 0o755)

    @patch.object(setup.platform, 'machine', return_value='x86_64')
    def test_prebuilt_rejects_bad_launcher(self, _):
        for header in (b'bad', self.header[:20], self.header[:18] + b'\xb7\0' + self.header[20:]):
            (self.bundle/'cell-task').write_bytes(header)
            with self.assertRaisesRegex(AssertionError, 'Native Linux binary: cell-task'):
                setup.check_binaries(self.bundle, self.check)

    @patch.object(setup.platform, 'machine', return_value='x86_64')
    def test_legacy_bundle_warns_and_cannot_leave_a_stale_launcher(self, _):
        with patch('builtins.print') as warning:
            names = setup.check_binaries(self.bundle, self.check)
            self.assertIn('no cell-task', warning.call_args.args[0])
        setup.install_binaries(self.bundle, names)
        self.assertFalse(self.launcher.exists())
        self.assertTrue((setup.ROOT/'bin/cell-server').is_file())
        self.launcher.write_bytes(b'previous version')
        with self.assertRaisesRegex(AssertionError, 'include cell-task in --bin-dir'):
            setup.check_binaries(self.bundle, self.check)
        self.assertEqual(self.launcher.read_bytes(), b'previous version')


class SetupTests(unittest.TestCase):
    def cli(self, *args):
        return subprocess.run(['bash', str(SCRIPTS/'setup-linux.sh'), *args], input='', text=True,
                              stdout=subprocess.PIPE, stderr=subprocess.STDOUT)

    def test_noninteractive_requires_both_choices(self):
        for args in ((), ('--engine', 'docker'), ('--inference', 'ollama')):
            result = self.cli(*args)
            self.assertEqual(result.returncode, 2)
            self.assertIn('--engine and --inference', result.stdout)

    def test_invalid_selection_never_falls_back(self):
        for args in (('--engine', 'unknown', '--inference', 'none'),
                     ('--engine', 'docker', '--inference', 'unknown')):
            self.assertEqual(self.cli(*args).returncode, 2)

    def test_help_lists_all_choices(self):
        result = self.cli('--help')
        self.assertEqual(result.returncode, 0)
        for value in ('docker', 'podman', 'ollama', 'llama.cpp', 'vllm', 'sglang', '--check', '--bin-dir', 'cell-task'):
            self.assertIn(value, result.stdout)

    def test_interactive_choice_order(self):
        master, slave = pty.openpty()
        try:
            process = subprocess.Popen(['bash', str(SCRIPTS/'setup-linux.sh'), '--check'],
                                       stdin=slave, stdout=subprocess.PIPE, stderr=subprocess.STDOUT, text=True)
            os.close(slave)
            os.write(master, b'2\n2\n\n')
            output = process.communicate(timeout=30)[0]
            self.assertLess(output.index('Container engine:'), output.index('Inference engine:'))
            self.assertLess(output.index('Inference engine:'), output.index('Model ['))
        finally:
            os.close(master)

    def test_hash_mismatch_aborts(self):
        with tempfile.TemporaryDirectory() as tmp:
            destination = Path(tmp)/'archive'
            def fake_download(*args):
                destination.write_bytes(b'corrupt download')
            with patch.object(setup, 'run', side_effect=fake_download):
                with self.assertRaisesRegex(RuntimeError, 'checksum mismatch'):
                    setup.download('https://example.invalid/archive', destination, '0'*64)

    def test_foreign_named_resources_are_rejected(self):
        for engine in ('docker', 'podman'):
            e = setup.services.Engine(engine)
            result = subprocess.CompletedProcess([], 0, json.dumps([{'Config': {'Labels': {}}}]), '')
            with patch.object(e, 'run', return_value=result) as command:
                with self.assertRaisesRegex(RuntimeError, 'not owned'):
                    e.container('relayna-linux-loki', [], 'image')
                self.assertEqual(command.call_count, 1)  # only inspect, no removal

    def test_changed_config_is_backed_up(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp)/'config.json'
            path.write_text('{"keep":true}\n')
            setup.write(path, '{"keep":true,"runtime":"runsc-cell"}\n')
            backups = list(Path(tmp).glob('config.json.before-setup-*'))
            self.assertEqual(len(backups), 1)
            self.assertEqual(json.loads(backups[0].read_text()), {'keep': True})
            setup.write(path, path.read_text())
            self.assertEqual(len(list(Path(tmp).glob('*.before-setup-*'))), 1)

    def test_skip_inference_removes_old_containers_but_keeps_volumes(self):
        with tempfile.TemporaryDirectory() as tmp:
            config_path = Path(tmp)/'setup.json'
            for name in ('model-cell.json', 'inference.json'):
                config_path.with_name(name).write_text('{}')
            with patch.object(setup.services, 'Engine') as factory, patch.object(setup.services, 'CONFIG', config_path):
                e = factory.return_value
                e.inspect.return_value = {'owned': True}
                setup.services.start({'engine': 'docker', 'inference': 'none',
                                      'images': dict.fromkeys(('loki', 'alloy', 'grafana'), 'image')})
                self.assertEqual([call.args for call in e.run.call_args_list], [
                    ('rm', '--force', 'relayna-linux-gateway'),
                    ('rm', '--force', 'relayna-linux-inference')])
                self.assertFalse(config_path.with_name('inference.json').exists())
                self.assertFalse(config_path.with_name('model-cell.json').exists())


if __name__ == '__main__':
    unittest.main()
