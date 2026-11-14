"""Offline review of the effective TV/GVS image, not a CDN acceptance test.

Run inside candidate25bd with this file and the pinned upstream review mounted
read-only. All provider subprocesses are mocked; no token is generated.
"""
import hashlib
import importlib.metadata
import json
import sys
import unittest
from pathlib import Path
from unittest.mock import patch

sys.path.insert(0, '/app/bgutil-candidate')
import runner
import yt_dlp
from yt_dlp.extractor.youtube._base import INNERTUBE_CLIENTS
from yt_dlp.extractor.youtube.pot.provider import PoTokenContext, PoTokenRequest
from yt_dlp.extractor.youtube.pot.utils import ContentBindingType, get_webpo_content_binding


class EffectiveTVContractTest(unittest.TestCase):
    def request(self, **changes):
        fields = dict(context=PoTokenContext.GVS,
                      innertube_context={'client': {'clientName': 'TVHTML5_SIMPLY',
                                                   'clientVersion': '1.0'}},
                      internal_client_name='tv_simply', visitor_data='FAKE_VISITOR',
                      video_id='FAKE_VIDEO1', request_proxy=runner.PROXY)
        fields.update(changes)
        return PoTokenRequest(**fields)

    def test_installed_extractor_and_pot_sources_equal_reviewed_upstream(self):
        review = json.loads(Path('/review/upstream-review-20261114.json').read_text())
        self.assertTrue(review['all_reviewed_files_identical'])
        self.assertEqual(len(review['files']), 5)
        root = Path(yt_dlp.__file__).parent.parent
        for record in review['files']:
            with self.subTest(file=record['file']):
                digest = hashlib.sha256((root / record['file']).read_bytes()).hexdigest()
                self.assertEqual(digest, record['installed_sha256'])
                self.assertTrue(record['unchanged_between_reviewed_commits'])
                self.assertEqual(digest, record['upstream_latest_sha256'])

    def test_tv_requires_player_js_and_has_installed_ejs(self):
        self.assertTrue(INNERTUBE_CLIENTS['tv_simply']['REQUIRE_JS_PLAYER'])
        self.assertFalse(INNERTUBE_CLIENTS['tv_simply']['SUPPORTS_COOKIES'])
        self.assertEqual(importlib.metadata.version('yt-dlp-ejs'), '0.8.0')

    def test_anonymous_gvs_binding_is_exact_visitor_data(self):
        self.assertEqual(get_webpo_content_binding(self.request()),
                         ('FAKE_VISITOR', ContentBindingType.VISITOR_DATA))

    def test_experiment_changes_binding_to_exact_video_id(self):
        self.assertEqual(get_webpo_content_binding(self.request(_gvs_bind_to_video_id=True)),
                         ('FAKE_VIDEO1', ContentBindingType.VIDEO_ID))

    def test_missing_binding_does_not_mint_an_unrelated_identity(self):
        request = self.request(visitor_data=None)
        binding, _ = get_webpo_content_binding(request)
        self.assertIsNone(binding)
        with patch.object(runner, 'run_child') as child:
            with self.assertRaises(runner.ProviderFailure):
                runner.generate(request, binding)
            child.assert_not_called()

    def test_exact_binding_context_and_bypass_reach_pinned_node_script(self):
        for experiment in (False, True):
            request = self.request(_gvs_bind_to_video_id=experiment, bypass_cache=True)
            binding, _ = get_webpo_content_binding(request)
            # Fake output; this test does not validate expiry or remote acceptance.
            with patch.object(runner, 'run_child', return_value=b'{"poToken":"FAKE_TOKEN"}') as child:
                self.assertEqual(runner.generate(request, binding), 'FAKE_TOKEN')
            argv = child.call_args.args[0]
            self.assertEqual(argv[:4], ['/usr/local/bin/node', runner.SCRIPT, '-p', runner.PROXY])
            self.assertEqual(argv[argv.index('-c') + 1], binding)
            self.assertEqual(json.loads(argv[argv.index('--innertube-context') + 1]),
                             request.innertube_context)
            self.assertEqual(argv[-1], '--bypass-cache')

    def test_transport_and_context_guards_prevent_subprocess(self):
        for fields in ({'request_proxy': 'http://invalid'}, {'request_verify_tls': False},
                       {'request_source_address': '127.0.0.2'}, {'internal_client_name': 'mweb'},
                       {'context': PoTokenContext.PLAYER}):
            with self.subTest(fields=fields), patch.object(runner, 'run_child') as child:
                with self.assertRaises(runner.ProviderFailure):
                    runner.generate(self.request(**fields), 'FAKE_BINDING')
                child.assert_not_called()


if __name__ == '__main__':
    unittest.main()
