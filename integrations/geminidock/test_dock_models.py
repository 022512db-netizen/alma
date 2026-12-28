from pathlib import Path
from tempfile import TemporaryDirectory
import unittest
from unittest.mock import patch

import dock_models as catalog
from register_geminidock import with_profiles


class DiscoveryTests(unittest.TestCase):
    def setUp(self):
        tmp = TemporaryDirectory(dir=catalog.ROOT)
        self.addCleanup(tmp.cleanup)
        self.account = 'local1'
        self.busy = False
        self.calls = 0
        def fake_ax(command):
            if command == 'check':
                return dict(active_user_alias=self.account, gemini_running=True)
            self.assertEqual(command, 'list-models')
            self.calls += 1
            if self.busy:
                raise catalog.DockError('busy')
            return dict(active_user_alias=self.account, available_models=['Neon', 'Carbon', 'Neon'],
                        model_tier='Neon', model_changed=False)
        resources = patch.multiple(catalog, CACHE=Path(tmp.name)/'models.json', _ax=fake_ax)
        resources.start()
        self.addCleanup(resources.stop)

    def test_cache_and_manual_refresh(self):
        for _ in range(2):
            self.assertEqual(catalog.available_models(), ['Carbon', 'Neon'])
        self.assertEqual(self.calls, 1)
        self.assertEqual(catalog.available_models(force=True), ['Carbon', 'Neon'])
        self.assertEqual(self.calls, 2)

    def test_busy_and_account_change(self):
        names = catalog.available_models()
        self.busy = True
        with self.assertRaises(catalog.DockError):
            catalog.available_models(force=True)
        self.assertEqual(catalog.available_models(), names)
        self.account = 'local2'
        self.assertEqual(catalog.available_models(), [])

    def test_model_names(self):
        self.assertEqual(catalog.clean_names(['Carbon', 'carbon', 'default', '--dir', 'x:y', '', 'bad\n', 'Neon']), ['Carbon', 'Neon'])

    def test_expert_registration(self):
        old = [{'id': 'developer', 'model': 'test:original'}]
        new = with_profiles(old, ['gemini-app','Carbon','Neon'])
        self.assertEqual(new[0], old[0])
        self.assertEqual(new[-1]['model'], 'geminidock-local:Neon')
        self.assertEqual(with_profiles(new, ['Neon', 'Carbon']), new)
        with self.assertRaises(SystemExit):
            with_profiles([{'id':'gemini-app-neon','model':'other:x'}], ['Neon'])
