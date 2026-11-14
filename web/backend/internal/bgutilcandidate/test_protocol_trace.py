"""Offline integration/negative tests against the effective Python/Node image."""
import contextlib
import io
import json
import sys
import unittest
from unittest.mock import patch

sys.path.insert(0, '/app/bgutil-candidate')
from protocol_trace import ProtocolTrace
import network_trace
import runner
from yt_dlp import YoutubeDL
from yt_dlp.extractor.youtube.jsc._director import JsChallengeRequestDirector, initialize_jsc_director
from yt_dlp.extractor.youtube.jsc.provider import (
    JsChallengeRequest, JsChallengeResponse, JsChallengeType, NChallengeInput,
    NChallengeOutput, SigChallengeInput, SigChallengeOutput,
)
from yt_dlp.extractor.youtube.pot.provider import PoTokenRequest, PoTokenContext
from yt_dlp.networking.common import RequestDirector, Request, Response
from yt_dlp.networking.exceptions import HTTPError


class ProtocolTraceTest(unittest.TestCase):
    def request(self):
        return PoTokenRequest(context=PoTokenContext.GVS,
                              innertube_context={'client': {'clientName': 'TVHTML5_SIMPLY'}},
                              internal_client_name='tv_simply', visitor_data='SECRET_VISITOR',
                              request_proxy=runner.PROXY)

    def test_provider_to_actual_media_request_redacts_secrets_and_preserves_403(self):
        raw = json.dumps({'poToken': 'SECRET_TOKEN', 'contentBinding': 'SECRET_VISITOR',
                          'expiresAt': '2099-01-01T00:00:00.000Z'}).encode()
        url = ('https://SECRET_HOST.googlevideo.com/videoplayback?pot=SECRET_TOKEN'
               '&expire=4070908800&sig=SECRET_SIG&n=SECRET_N')
        response = Response(io.BytesIO(b'UNCHANGED'), url, {}, status=403)
        error = HTTPError(response)
        def send(director, request):
            self.assertEqual(request.url, url)
            raise error
        stderr = io.StringIO()
        original_generate = runner.generate
        original_child = runner.run_child
        with patch.object(runner, 'run_child', return_value=raw), \
                patch.object(RequestDirector, 'send', send), contextlib.redirect_stderr(stderr):
            with network_trace.observe():
                self.assertEqual(runner.generate(self.request(), 'SECRET_VISITOR'), 'SECRET_TOKEN')
                with self.assertRaises(HTTPError) as got:
                    object.__new__(RequestDirector).send(Request(url))
                self.assertIs(got.exception, error)
        self.assertIs(runner.generate, original_generate)
        self.assertIs(runner.run_child, original_child)
        output = stderr.getvalue()
        for secret in ('SECRET', 'expiresAt', '4070908800', 'sig=', '?pot=', 'videoplayback'):
            self.assertNotIn(secret, output)
        facts = json.loads(output.split('=', 1)[1])['protocol']
        self.assertEqual(facts, dict(binding_expected='visitor_data', binding_used='visitor_data',
                                    binding_matches=True, token_obtained=True, token_applied=True,
                                    token_expiry_future=True, url_expiry_future=True))
        self.assertEqual(response.read(), b'UNCHANGED')

    def test_mismatched_binding_and_expired_url_are_not_reported_valid(self):
        observation = ProtocolTrace()
        raw = b'{"poToken":"SECRET_TOKEN","contentBinding":"OTHER_SECRET","expiresAt":"2000-01-01T00:00:00Z"}'
        with patch.object(runner, 'run_child', return_value=raw):
            with observation.observe():
                self.assertEqual(runner.generate(self.request(), 'SECRET_VISITOR'), 'SECRET_TOKEN')
                observation.media_request('https://r.googlevideo.com/videoplayback?pot=OTHER&expire=1')
        self.assertFalse(observation.facts['binding_matches'])
        self.assertEqual(observation.facts['binding_used'], 'unknown')
        self.assertFalse(observation.facts['token_applied'])
        self.assertFalse(observation.facts['url_expiry_future'])
        self.assertFalse(observation.facts['token_expiry_future'])
        self.assertEqual(observation._tokens, [])
        self.assertIsNone(observation._expected)

    def test_unknown_facts_stay_absent_and_malformed_input_never_becomes_text(self):
        observation = ProtocolTrace()
        with observation.observe():
            for url in ('https://r.googlevideo.com.evil/videoplayback?pot=SECRET',
                        'https://www.youtube.com/watch?SECRET', 'https://[INVALID'):
                observation.media_request(url)
            self.assertEqual(observation.facts, {})
            observation.media_request('https://r.googlevideo.com/videoplayback?expire=SECRET')
        self.assertEqual(observation.facts, {'token_applied': False})

    def test_applied_token_uses_the_actual_directors_normalization(self):
        raw = b'{"poToken":"c2VjcmV0Lw%3D%3D","contentBinding":"SECRET_VISITOR"}'
        observation = ProtocolTrace()
        with patch.object(runner, 'run_child', return_value=raw):
            with observation.observe():
                # Observer must not normalize/change the provider return.
                self.assertEqual(runner.generate(self.request(), 'SECRET_VISITOR'),
                                 'c2VjcmV0Lw%3D%3D')
                observation.media_request('https://r.googlevideo.com/videoplayback?pot=c2VjcmV0Lw%3D%3D')
        self.assertTrue(observation.facts['token_applied'])

    def test_js_director_observation_preserves_results_and_detects_missing_solution(self):
        n = JsChallengeRequest(JsChallengeType.N, NChallengeInput('SECRET_URL', ['SECRET_N']))
        sig = JsChallengeRequest(JsChallengeType.SIG, SigChallengeInput('SECRET_URL', ['SECRET_SIG']))
        result = [(n, JsChallengeResponse(JsChallengeType.N, NChallengeOutput({'SECRET_N': 'SOLVED'})))]
        def solve(director, requests):
            return result
        with patch.object(JsChallengeRequestDirector, 'bulk_solve', solve):
            observation = ProtocolTrace()
            with observation.observe():
                got = object.__new__(JsChallengeRequestDirector).bulk_solve([n, sig])
            self.assertIs(got, result)
        self.assertEqual(observation.facts, {'js_n_solved': True, 'js_sig_solved': False})
        self.assertNotIn('SECRET', json.dumps(observation.facts))

    def test_provider_exception_and_restoration_are_unchanged(self):
        error = runner.ProviderFailure('provider_timeout')
        original = runner.generate
        with patch.object(runner, 'run_child', side_effect=error):
            observation = ProtocolTrace()
            with observation.observe():
                with self.assertRaises(runner.ProviderFailure) as got:
                    runner.generate(self.request(), 'SECRET_VISITOR')
                self.assertIs(got.exception, error)
        self.assertIs(runner.generate, original)
        self.assertEqual(observation._tokens, [])

    def test_real_node_loads_hash_verified_ejs_without_network(self):
        # A real Node process runs the real EJS library/core with the flags
        # selected by yt-dlp. This is a runtime smoke test, not a player solve.
        with YoutubeDL({'quiet': True, 'no_warnings': True, 'cachedir': False,
                        'js_runtimes': {'node': {}}}) as ydl:
            ie = ydl.get_info_extractor('Youtube')
            director = initialize_jsc_director(ie)
            provider = next(p for p in director.providers.values()
                            if getattr(p, 'JS_RUNTIME_NAME', None) == 'node')
            self.assertTrue(provider.is_available())
            lib, core = provider._lib_script, provider._core_script
            self.assertEqual(lib.version, '0.8.0')
            self.assertEqual(core.version, '0.8.0')
            for script in (lib, core):
                self.assertEqual(script.source.value, 'python package')
                self.assertEqual(script.hash, provider._ALLOWED_HASHES[script.type][script.variant])
            output = provider._run_js_runtime(lib.code + '\nObject.assign(globalThis,lib);\n'
                                              + core.code + '\nconsole.log(JSON.stringify({solver:typeof jsc}));')
            self.assertEqual(json.loads(output), {'solver': 'function'})


if __name__ == '__main__':
    unittest.main()
