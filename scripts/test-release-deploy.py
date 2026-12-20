#!/usr/bin/env python3
"""Exercise deployment and recovery with isolated Docker/PostgreSQL doubles."""

import json
import os
from pathlib import Path
import platform
import subprocess
import tempfile
import unittest


DOCKER = r'''#!/usr/bin/env python3
import json, os, sys
from pathlib import Path
root = Path(os.environ['OPS_APP_DIR'])
args = sys.argv[1:]
with (root / 'docker-calls.jsonl').open('a') as log:
    log.write(json.dumps(args) + '\n')
current = root / 'current-image'
if args[:2] == ['image', 'inspect']:
    if '--format' in args:
        template = args[args.index('--format') + 1]
        print(os.environ['IMAGE_ARCH'] if '.Architecture' in template else 'a' * 40)
    else:
        print('{}')
elif args[:1] == ['inspect']:
    template = args[2] if len(args) > 2 and args[1] == '-f' else ''
    prev_image = os.environ.get('PREV_IMAGE', 'ohlao-ops:v0.0.1')
    if '.Config.Image' in template:
        print(current.read_text())
    elif '.State.Health.Status' in template:
        print('unhealthy' if os.environ['FAILURE'] == 'rollback' or (current.read_text() != prev_image and os.environ['FAILURE'] == 'health') else 'healthy')
    elif '.RestartCount' in template:
        print('0')
    else:
        print('[]')
elif args[:1] == ['compose'] and 'up' in args:
    compose_files = [args[i + 1] for i, a in enumerate(args) if a == '-f' and i + 1 < len(args)]
    target = ''
    for cf in compose_files:
        text = Path(cf).read_text()
        if 'image: ' in text:
            target = text.split('image: ', 1)[1].splitlines()[0]
    current.write_text(target)
    next_image = os.environ.get('NEXT_IMAGE', 'ohlao-ops:v0.0.2')
    if target == next_image:
        with (root / 'activity').open('a') as database:
            database.write('during-deploy\n')
    if target == next_image and os.environ['FAILURE'] == 'compose':
        sys.exit(1)
elif args[:1] == ['images']:
    prev_image = os.environ.get('PREV_IMAGE', 'ohlao-ops:v0.0.1')
    next_image = os.environ.get('NEXT_IMAGE', 'ohlao-ops:v0.0.2')
    print(f'{prev_image}\n{next_image}')
elif args[:1] == ['exec'] and 'pg_dump' in ' '.join(args):
    if os.environ['FAILURE'] == 'dump':
        sys.exit(1)
    print((root / 'activity').read_text(), end='')
elif args[:1] == ['exec'] and 'pg_restore' in args:
    assert sys.stdin.read() == 'before-deploy\n'
    if os.environ['FAILURE'] == 'restore-list':
        sys.exit(1)
    print('archive list verified')
'''


class ReleaseDeployTests(unittest.TestCase):
    def run_deploy(self, failure, preflight_error=''):
        with tempfile.TemporaryDirectory(prefix='ops-deploy-') as temp:
            root = Path(temp)
            (root / 'data').mkdir()
            (root / 'bin').mkdir()
            database = root / 'activity'
            database.write_text('before-deploy\n')
            original = 'services:\n  app:\n    image: ohlao-ops:v0.0.1\n'
            (root / 'docker-compose.ohlao.yml').write_text(original)
            (root / '.env').write_text('AUTH_ENABLED=true\n')
            (root / 'current-image').write_text('ohlao-ops:v0.0.1')
            for name, source in [('docker', DOCKER), ('sleep', '#!/bin/sh\nexit 0\n')]:
                path = root / 'bin' / name
                path.write_text(source)
                path.chmod(0o755)
            host_arch = 'arm64' if platform.machine() in ('aarch64', 'arm64') else 'amd64'
            image_arch = ('amd64' if host_arch == 'arm64' else 'arm64') if preflight_error == 'architecture' else host_arch
            env = dict(os.environ, OPS_APP_DIR=str(root), FAILURE=failure, IMAGE_ARCH=image_arch,
                       OPS_RELEASE_SHA=('b' if preflight_error == 'revision' else 'a') * 40,
                       PATH=str(root / 'bin') + os.pathsep + os.environ['PATH'])
            script = Path(__file__).resolve().parents[1] / 'deploy/ops-release-deploy.sh'
            command = ['bash', str(script), 'v0.0.2', 'ohlao-ops:v0.0.2']
            result = subprocess.run(command,
                                    env=env, capture_output=True, text=True, timeout=15)
            calls = [json.loads(line) for line in (root / 'docker-calls.jsonl').read_text().splitlines()]
            if preflight_error:
                self.assertNotEqual(result.returncode, 0, result.stdout + result.stderr)
                self.assertIn('does not match', result.stderr)
                self.assertEqual((root / 'docker-compose.ohlao.yml').read_text(), original)
                self.assertFalse((root / 'backups').exists())
                self.assertFalse(any('up' in call for call in calls))
                return
            if failure in ('dump', 'restore-list'):
                self.assertNotEqual(result.returncode, 0)
                self.assertFalse(any('up' in call for call in calls))
                self.assertEqual(database.read_text(), 'before-deploy\n')
                self.assertEqual((root / 'docker-compose.ohlao.yml').read_text(), original)
                return
            self.assertEqual(len(list((root / 'backups').glob('*/ohlao-ops.dump'))), 1)
            backup = next((root / 'backups').glob('*/ohlao-ops.dump'))
            self.assertEqual(backup.read_text(), 'before-deploy\n')
            self.assertEqual(database.read_text(), 'before-deploy\nduring-deploy\n')
            if failure:
                self.assertNotEqual(result.returncode, 0, result.stdout + result.stderr)
                self.assertEqual((root / 'docker-compose.ohlao.yml').read_text(), original)
                self.assertEqual((root / 'current-image').read_text(), 'ohlao-ops:v0.0.1')
                self.assertIn('rollback=failed' if failure == 'rollback' else 'rollback=restored', result.stderr)
                if failure == 'rollback':
                    self.assertIn('manual recovery required', result.stderr)
                self.assertEqual(sum('up' in call for call in calls), 2)
            else:
                self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
                self.assertEqual((root / 'current-image').read_text(), 'ohlao-ops:v0.0.2')
                self.assertIn('health=healthy', result.stdout)
                self.assertEqual(sum('up' in call for call in calls), 1)

    def test_success_keeps_healthy_release(self):
        self.run_deploy('')

    def test_compose_failure_restores_previous_release(self):
        self.run_deploy('compose')

    def test_health_timeout_restores_previous_release(self):
        self.run_deploy('health')

    def test_failed_rollback_preserves_evidence_for_manual_recovery(self):
        self.run_deploy('rollback')

    def test_failed_dump_stops_before_recreation(self):
        self.run_deploy('dump')

    def test_invalid_dump_stops_before_recreation(self):
        self.run_deploy('restore-list')

    def test_wrong_architecture_stops_before_production_changes(self):
        self.run_deploy('', preflight_error='architecture')

    def test_wrong_revision_stops_before_production_changes(self):
        self.run_deploy('', preflight_error='revision')

    def test_multi_instance_override_and_custom_container_rollback(self):
        with tempfile.TemporaryDirectory(prefix='ops-deploy-multi-') as temp:
            root = Path(temp)
            (root / 'data').mkdir()
            (root / 'bin').mkdir()
            (root / 'activity').write_text('before-deploy\n')
            base_compose = 'services:\n  app:\n    image: ops-staging:v0.0.1\n'
            override_compose = 'services:\n  app:\n    image: ops-staging:v0.0.1\n    ports:\n      - "127.0.0.1:8420:8420"\n'
            (root / 'docker-compose.yml').write_text(base_compose)
            (root / 'docker-compose.override.yml').write_text(override_compose)
            (root / '.env').write_text('AUTH_ENABLED=true\n')
            (root / 'current-image').write_text('ops-staging:v0.0.1')
            for name, source in [('docker', DOCKER), ('sleep', '#!/bin/sh\nexit 0\n')]:
                path = root / 'bin' / name
                path.write_text(source)
                path.chmod(0o755)
            host_arch = 'arm64' if platform.machine() in ('aarch64', 'arm64') else 'amd64'
            env = dict(
                os.environ,
                OPS_APP_DIR=str(root),
                OPS_CONTAINER_NAME='ops-staging',
                OPS_IMAGE_REPO='ops-staging',
                OPS_HEALTH_PORT='8420',
                PREV_IMAGE='ops-staging:v0.0.1',
                NEXT_IMAGE='ops-staging:v0.0.2',
                FAILURE='',
                IMAGE_ARCH=host_arch,
                OPS_RELEASE_SHA='a' * 40,
                PATH=str(root / 'bin') + os.pathsep + os.environ['PATH'],
            )
            script = Path(__file__).resolve().parents[1] / 'deploy/ops-release-deploy.sh'
            result = subprocess.run(
                ['bash', str(script), 'v0.0.2', 'ops-staging:v0.0.2'],
                env=env, capture_output=True, text=True, timeout=15,
            )
            self.assertEqual(result.returncode, 0, result.stdout + result.stderr)
            self.assertIn('image: ops-staging:v0.0.2', (root / 'docker-compose.yml').read_text())
            self.assertIn('image: ops-staging:v0.0.2', (root / 'docker-compose.override.yml').read_text())
            calls = [json.loads(line) for line in (root / 'docker-calls.jsonl').read_text().splitlines()]
            self.assertTrue(any('http://127.0.0.1:8420/healthz' in ' '.join(call) and 'ops-staging' in call for call in calls))

            # Health failure restores BOTH base compose and override file.
            (root / 'activity').write_text('before-deploy\n')
            env['FAILURE'] = 'health'
            env['PREV_IMAGE'] = 'ops-staging:v0.0.2'
            env['NEXT_IMAGE'] = 'ops-staging:v0.0.3'
            fail_res = subprocess.run(
                ['bash', str(script), 'v0.0.3', 'ops-staging:v0.0.3'],
                env=env, capture_output=True, text=True, timeout=15,
            )
            self.assertNotEqual(fail_res.returncode, 0)
            self.assertIn('rollback=restored', fail_res.stderr)
            self.assertIn('image: ops-staging:v0.0.2', (root / 'docker-compose.yml').read_text())
            self.assertIn('image: ops-staging:v0.0.2', (root / 'docker-compose.override.yml').read_text())

    def test_invalid_image_repo_rejected_before_changes(self):
        script = Path(__file__).resolve().parents[1] / 'deploy/ops-release-deploy.sh'
        env = dict(os.environ, OPS_IMAGE_REPO='bad#repo')
        result = subprocess.run(
            ['bash', str(script), 'v0.0.2', 'bad#repo:v0.0.2'],
            env=env, capture_output=True, text=True, timeout=15,
        )
        self.assertEqual(result.returncode, 2)
        self.assertIn('invalid OPS_IMAGE_REPO', result.stderr)


if __name__ == '__main__':
    unittest.main(verbosity=2)
