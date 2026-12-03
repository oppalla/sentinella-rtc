"""Regressoes locais com kernel, relogio e systemctl simulados."""
import copy
import datetime as dt
import importlib.util
import json
from pathlib import Path
import runpy
import struct
import subprocess
import tempfile
import time
import unittest
from unittest.mock import patch

import gerenciar
import settings

HERE = Path(__file__).resolve().parent


class DistributionTests(unittest.TestCase):
    def setUp(self):
        self.config = settings.load(HERE / 'config.example.json')

    def module(self, name):
        spec = importlib.util.spec_from_file_location('fixture_' + name, HERE / (name + '.py'))
        module = importlib.util.module_from_spec(spec)
        with patch.object(settings, 'load', return_value=self.config):
            spec.loader.exec_module(module)
        return module

    def test_render_uses_custom_configuration(self):
        config = dict(self.config, listen='192.0.2.11:9444', media_port=9558)
        with tempfile.TemporaryDirectory() as folder:
            gerenciar.render(config, Path(folder))
            text = (Path(folder) / 'sentinella-portable.service').read_text()
            self.assertIn('192.0.2.11:9444', text)
            self.assertIn('AF_NETLINK', text)
            self.assertIn('--main-source nvr-rtsp', text)
            self.assertIn('Requires=sentinella-portable-protecao.service', text)
            self.assertNotIn('${', text)
            self.assertEqual(len(list(Path(folder).glob('*.service'))), 3)

    def test_rejects_injection_and_unsafe_paths(self):
        for field, value in [('unit_base', 'x\nExecStart=/bin/sh'), ('prefix', '/'),
                             ('state', '/var/lib/../etc'), ('listen', '0.0.0.0:8444'),
                             ('viewer_user', 'root'), ('nvr_unit', 'bad.service\n')]:
            with self.subTest(field=field), tempfile.TemporaryDirectory() as folder:
                target = Path(folder) / 'config.json'
                target.write_text(json.dumps(dict(self.config, **{field: value})))
                with self.assertRaises(ValueError):
                    settings.load(target)

    def test_inventory_rejects_secrets_and_duplicate_aliases(self):
        for cameras in [[dict(self.config['cameras'][0], password='fixture'), *self.config['cameras'][1:]],
                        [self.config['cameras'][0]] * 5, self.config['cameras'][:4]]:
            with tempfile.TemporaryDirectory() as folder:
                target = Path(folder) / 'config.json'
                target.write_text(json.dumps(dict(self.config, cameras=cameras)))
                with self.assertRaises(ValueError):
                    settings.load(target)

    def test_binary_checks_hash_and_architecture(self):
        data = bytearray(84)
        data[:6] = b'\x7fELF\x01\x01'
        struct.pack_into('<H', data, 18, 40)
        struct.pack_into('<I', data, 28, 52)
        struct.pack_into('<HH', data, 42, 32, 1)
        with tempfile.TemporaryDirectory() as folder:
            target = Path(folder) / 'gateway'
            target.write_bytes(data)
            self.assertEqual(gerenciar.binary(target, gerenciar.digest(data)), data)
            with self.assertRaises(RuntimeError):
                gerenciar.binary(target, '0' * 64)
            struct.pack_into('<I', data, 52, 3)
            target.write_bytes(data)
            with self.assertRaises(RuntimeError):
                gerenciar.binary(target, gerenciar.digest(data))

    def test_camera_loss_and_stale_metadata_preserve_viewer_with_live_progress(self):
        guard = self.module('proteger-viewer')
        row = {'cpuPercentMachine': 10, 'availableMiB': 600, 'temperatureC': 50,
               'nvrStateAge': 120, 'recordingProgressHealthy': True,
               'receiving': [], 'session': 'fixture', 'viewerOomKills': 0}
        self.assertIsNone(guard.Limits('fixture').evaluate(row, 0))
        self.assertEqual(guard.Limits('fixture').evaluate(dict(row, recordingProgressHealthy=False), 0),
                         'estado_do_gravador_desatualizado')
        self.assertEqual(guard.Limits('fixture').evaluate(dict(row, temperatureC=71), 0), 'temperatura_acima70')
        self.assertEqual(guard.Limits('fixture').evaluate(dict(row, viewerOomKills=1), 0), 'oom_viewer')
        policy = guard.Limits('fixture')
        self.assertIsNone(policy.evaluate(dict(row, cpuPercentMachine=90), 0))
        self.assertEqual(policy.evaluate(dict(row, cpuPercentMachine=90), 30), 'cpu_total_acima85por30s')
        policy = guard.Limits('fixture')
        self.assertIsNone(policy.evaluate(dict(row, availableMiB=100), 0))
        self.assertEqual(policy.evaluate(dict(row, availableMiB=100), 15), 'memoria_disponivel_abaixo200por15s')

    def test_progress_rejects_expired_or_foreign_processes(self):
        readiness = self.module('aguardar-nvr')
        heartbeat = {'time': dt.datetime.now(dt.timezone.utc).isoformat(), 'supervisor': 10,
                     'recorders': [{'pid': 11, 'age': 1}]}
        def read(path, *args, **kwargs):
            return '10 11' if path.name == 'cgroup.procs' else json.dumps(heartbeat)
        with patch.object(Path, 'read_text', read):
            self.assertTrue(readiness.recording_progress())
            heartbeat['supervisor'] = 99
            self.assertFalse(readiness.recording_progress())
            heartbeat['supervisor'] = 10
            heartbeat['time'] = '2000-01-01T00:00:00+00:00'
            self.assertFalse(readiness.recording_progress())

    def test_recovery_only_controls_viewer_after_safe_window(self):
        calls = []
        counter = 0
        temperature = '50000'
        def run(args, **kwargs):
            calls.append(args)
            text = 'enabled' if args[1] == 'is-enabled' else 'inactive'
            return subprocess.CompletedProcess(args, 0, stdout=text, stderr='')
        def read(path, *args, **kwargs):
            nonlocal counter
            if path.as_posix().endswith('/proc/stat'):
                counter += 1
                return 'cpu ' + ' '.join(str(v * counter) for v in [1, 0, 1, 98, 0, 0, 0, 0])
            if path.as_posix().endswith('/proc/meminfo'):
                return 'MemAvailable: 614400 kB\n'
            if path.name == 'temp':
                return temperature
            if path.name == 'cgroup.procs':
                return '10 11'
            if path.name == 'progresso.json':
                return json.dumps({'time': dt.datetime.now(dt.timezone.utc).isoformat(),
                                   'supervisor': 10, 'recorders': [{'pid': 11, 'age': 1}]})
            raise OSError('Fixture sem arquivo')
        with patch.object(settings, 'load', return_value=self.config), patch('subprocess.run', run), \
                patch.object(Path, 'read_text', read), patch('time.sleep') as sleep:
            with self.assertRaises(SystemExit) as result:
                runpy.run_path(str(HERE / 'recuperar-automatico.py'), run_name='__main__')
            self.assertEqual(result.exception.code, 0)
            self.assertEqual(sleep.call_count, 30)
        self.assertIn(('systemctl', 'start', 'sentinella-portable.service'), calls)
        self.assertFalse(any(self.config['nvr_unit'] in call for call in calls))
        calls.clear()
        temperature = '71000'
        with patch.object(settings, 'load', return_value=self.config), patch('subprocess.run', run), \
                patch.object(Path, 'read_text', read), patch('time.sleep'):
            with self.assertRaises(SystemExit):
                runpy.run_path(str(HERE / 'recuperar-automatico.py'), run_name='__main__')
        self.assertFalse(any(call[1] == 'start' for call in calls))

    def test_optional_producer_publishes_atomic_schema(self):
        spec = importlib.util.spec_from_file_location('producer', HERE / 'integracao_nvr/progresso_nvr.py')
        producer = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(producer)
        with tempfile.TemporaryDirectory() as folder:
            target = Path(folder) / 'progress.json'
            writer = producer.ProgressHeartbeat(target, lambda: [{'pid': 12, 'age': 1.0}])
            writer.publish()
            data = json.loads(target.read_text())
            self.assertEqual(data['recorders'], [{'pid': 12, 'age': 1.0}])
            self.assertGreater(data['supervisor'], 0)
            writer.publish()
            self.assertEqual(len(list(Path(folder).iterdir())), 1)

    def test_setup_sends_secrets_only_in_stdin(self):
        calls = []
        def run(args, **kwargs):
            calls.append((args, kwargs))
            return subprocess.CompletedProcess(args, 0)
        with tempfile.TemporaryDirectory() as folder:
            config = dict(self.config, state=folder)
            with patch.object(gerenciar, 'root'), patch('sys.stdin.isatty', return_value=True), \
                    patch('getpass.getpass', side_effect=['fixture-web-pass', 'fixture-web-pass',
                                                        *(['fixture-user', 'fixture-password', 'fixture-password'] * 5)]), \
                    patch.object(gerenciar, 'command', run), patch('subprocess.run'):
                gerenciar.setup(config)
        args, options = calls[0]
        self.assertNotIn('fixture-password', repr(args))
        self.assertNotIn('fixture-web-pass', repr(args))
        payload = json.loads(options['input'])
        self.assertEqual(payload['cameras'][0]['password'], 'fixture-password')
        self.assertEqual(payload['viewerPassword'], 'fixture-web-pass')

    def test_rollback_does_not_control_the_recorder(self):
        calls = []
        with patch.object(gerenciar, 'root'), patch.object(gerenciar, 'command', side_effect=lambda args: calls.append(args)):
            gerenciar.rollback(self.config)
        self.assertTrue(calls)
        self.assertFalse(any(self.config['nvr_unit'] in args for args in calls))
        self.assertTrue(any('sentinella-portable-recuperacao.timer' in args for args in calls))


if __name__ == '__main__':
    unittest.main()
