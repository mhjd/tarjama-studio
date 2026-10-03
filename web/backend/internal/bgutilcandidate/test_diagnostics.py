import contextlib
import io
import json
import sys
import unittest
from unittest.mock import patch
import collector
import download_diagnostics as diagnostics
import test_candidate
candidate = test_candidate.candidate

class DiagnosticsTest(unittest.TestCase):
    def run_wrapper(self, download):
        import yt_dlp
        stream = io.StringIO()
        with patch.object(sys, 'argv', ['candidate', *test_candidate.CandidateTest().valid_args()]), patch.object(yt_dlp, 'main', side_effect=download), contextlib.redirect_stderr(stream):
            code = candidate.main()
        raw = stream.getvalue().encode()
        self.assertNotIn(b'SENSITIVE_MARKER', raw)
        report = collector.sanitize(raw)
        self.assertEqual(code, 1)
        return report

    def test_failure_before_provider_reaches_collector(self):
        def download(args): raise SystemExit(2)
        report = self.run_wrapper(download)
        self.assertEqual(report['category'], 'downloader_failed')
        self.assertEqual(report['terminal_stage'], 'downloader')
        self.assertEqual(report['yt_dlp_exit_code'], 2)
        self.assertFalse(report['provider_availability_checked'])

    def test_first_failure_at_each_provider_stage_survives(self):
        for stage in ('provider_availability', 'provider_invocation', 'download'):
            with self.subTest(stage=stage):
                def download(args):
                    from yt_dlp_plugins.extractor.getpot_tarjama import state
                    state.update(provider_availability_checked=True,
                                 provider_available=stage != 'provider_availability',
                                 provider_invoked=stage != 'provider_availability',
                                 token_nonempty=stage == 'download', token_supplied=stage == 'download')
                    diagnostics.enter(stage)
                    diagnostics.capture(TimeoutError('SENSITIVE_MARKER'))
                    diagnostics.enter('downloader')
                    diagnostics.note('provider_required')
                    raise SystemExit(1)
                report = self.run_wrapper(download)
                self.assertEqual(report['terminal_stage'], stage)
                self.assertEqual(report['category'], 'timeout')
                self.assertEqual(report['token_supplied'], stage == 'download')

    def test_typed_http_and_wrapped_cause_are_filtered(self):
        from yt_dlp.networking.exceptions import HTTPError
        from yt_dlp.networking.common import Response
        from yt_dlp.utils import ExtractorError
        def download(args):
            diagnostics.enter('extraction')
            response = Response(io.BytesIO(b'SENSITIVE_MARKER'), 'https://www.google.com/sorry?SENSITIVE_MARKER', {}, status=403)
            raise ExtractorError('SENSITIVE_MARKER', cause=HTTPError(response))
        report = self.run_wrapper(download)
        self.assertEqual(report['category'], 'http_error')
        self.assertEqual(report['http_status'], '403')
        self.assertEqual(report['host_family'], 'google')
        self.assertEqual(report['terminal_stage'], 'extraction')

    def test_exception_cycle_is_bounded(self):
        error = ValueError('SENSITIVE_MARKER'); error.__cause__ = error
        self.assertEqual(diagnostics.typed_failure(error), ('unknown', {}))

if __name__ == '__main__': unittest.main()
