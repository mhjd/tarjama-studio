"""Test the real entrypoint with a read-only mounted realm configuration."""
import os
from pathlib import Path
import subprocess
import tempfile
import unittest


class KeycloakEntrypointTests(unittest.TestCase):
    def test_image_uses_versioned_entrypoint_as_unprivileged_user(self):
        dockerfile = (Path(__file__).resolve().parents[1] / 'deploy/keycloak/Dockerfile').read_text()
        self.assertIn('COPY --chown=1000:1000 entrypoint.sh /opt/keycloak/bin/tarjama-start', dockerfile)
        self.assertIn('USER 1000:1000', dockerfile)
        self.assertIn('ENTRYPOINT ["/bin/bash", "/opt/keycloak/bin/tarjama-start"]', dockerfile)

    def test_import_realm_is_readable_when_config_is_0444(self):
        entrypoint = Path(__file__).resolve().parents[1] / 'deploy/keycloak/entrypoint.sh'
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            for name in ('configuration', 'database', 'client', 'bootstrap', 'data', 'bin'):
                (root / name).mkdir()
            realm = root / 'configuration/tarjama-realm.json'
            realm.write_text('{"realm":"qualification"}')
            realm.chmod(0o444)
            (root / 'database/password').write_text('test-only')
            (root / 'client/client_secret').write_text('test-only')
            stub = root / 'bin/kc.sh'
            stub.write_text('#!/bin/sh\nexit 0\n')
            stub.chmod(0o755)
            text = entrypoint.read_text()
            for old, new in [('/configuration', root / 'configuration'),
                             ('/run/keycloak-db', root / 'database'),
                             ('/run/keycloak-client', root / 'client'),
                             ('/run/keycloak-bootstrap', root / 'bootstrap'),
                             ('/tmp/keycloak-data', root / 'data'),
                             ('/opt/keycloak/bin/kc.sh', stub)]:
                text = text.replace(old, str(new))
            script = root / 'entrypoint.sh'
            script.write_text(text)
            env = {**os.environ, 'KC_HOSTNAME': 'https://example.invalid', 'KC_DB_URL': 'jdbc:test',
                   'KC_HTTP_RELATIVE_PATH': '/', 'TARJAMA_PUBLIC_ORIGIN': 'https://example.invalid',
                   'TARJAMA_BACKCHANNEL_URL': 'https://example.invalid/logout'}
            subprocess.run(['/bin/bash', str(script)], env=env, check=True, capture_output=True)
            subprocess.run(['/bin/bash', str(script)], env=env, check=True, capture_output=True)
            copied = root / 'data/import/tarjama-realm.json'
            self.assertEqual(copied.read_text(), realm.read_text())
            self.assertEqual(copied.stat().st_mode & 0o777, 0o444)
