"""Real yt-dlp selector/HttpFD/file pipeline, all HTTP supplied in memory."""
import contextlib
import copy
import io
import json
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

sys.path.insert(0, '/app/bgutil-candidate')
from audio_fallback import AudioFallback, AudioLimit, AudioDeadline, AUDIO_SELECTOR, PROXY, media_403
from yt_dlp import YoutubeDL
from yt_dlp.networking.common import Response
from yt_dlp.networking.common import RequestDirector
from yt_dlp.networking.exceptions import HTTPError
from yt_dlp.utils import DownloadError


def fixture():
    def fmt(identifier, codec, abr, video='none'):
        return dict(format_id=identifier, acodec=codec, abr=abr, vcodec=video,
                    protocol='https', ext='webm' if codec == 'opus' else 'mp4',
                    url='https://r.googlevideo.com/videoplayback?itag='+identifier,
                    height=720 if video != 'none' else None)
    return dict(id='YuV8IY-Bgoc', title='Synthetic transport fixture', duration=2,
                extractor='youtube', extractor_key='Youtube',
                webpage_url='https://www.youtube.com/watch?v=YuV8IY-Bgoc',
                formats=[fmt('18', 'mp4a.40.2', 96, 'avc1'),
                         fmt('140', 'mp4a.40.2', 128), fmt('251', 'opus', 160)])


class AudioFallbackTest(unittest.TestCase):
    def pipeline(self, handler, enabled=True, limit=1073741824, clock=lambda: 0, seconds=1800,
                 data=None):
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        root = Path(directory.name)
        budget = AudioFallback(enabled, root, max_bytes=limit, clock=clock, seconds=seconds)
        calls = []
        def urlopen(request):
            calls.append(request.url)
            response = handler(request.url, root)
            budget.guard_response(request.url, response)
            return response
        ydl = YoutubeDL(dict(format=AUDIO_SELECTOR, outtmpl=str(root/'media'), quiet=True,
                             no_warnings=True, noprogress=True, fixup='never', cachedir=False,
                             proxy=PROXY,
                             retries=2, socket_timeout=20, max_filesize=1073741824))
        self.addCleanup(ydl.close)
        def run():
            with patch.object(ydl, 'urlopen', urlopen), contextlib.redirect_stderr(io.StringIO()):
                with budget.observe():
                    return ydl.process_ie_result(copy.deepcopy(data or fixture()), download=True)
        return run, budget, calls, root

    def refusal(self, url):
        return HTTPError(Response(io.BytesIO(b''), url, {}, status=403))

    def response(self, url, payload=b'GOOD_AUDIO'):
        return Response(io.BytesIO(payload), url, {'Content-Length': str(len(payload))})

    def test_slash_selector_alone_does_not_retry_an_existing_format_after_403(self):
        def handler(url, root):
            if '251' in url: raise self.refusal(url)
            return self.response(url)
        run, budget, calls, root = self.pipeline(handler, enabled=False)
        with self.assertRaises(DownloadError): run()
        self.assertEqual(len(calls), 1)
        self.assertIn('251', calls[0])

    def test_first_403_then_real_native_download_of_next_best_audio(self):
        def handler(url, root):
            if '251' in url: raise self.refusal(url)
            return self.response(url)
        run, budget, calls, root = self.pipeline(handler)
        result = run()
        self.assertEqual([a['format_id'] for a in budget.attempts], ['251', '140'])
        self.assertEqual([a['status'] for a in budget.attempts], ['http_403', 'success'])
        self.assertEqual(len(calls), 2)
        self.assertEqual((root/'media').read_bytes(), b'GOOD_AUDIO')
        self.assertEqual(budget.bytes, 10)
        self.assertFalse((root/'media.part').exists())
        self.assertEqual(result['requested_downloads'][0]['acodec'], 'mp4a.40.2')

    def test_no_third_format_after_both_audio_formats_are_refused(self):
        run, budget, calls, root = self.pipeline(lambda url, root: (_ for _ in ()).throw(self.refusal(url)))
        with self.assertRaises(DownloadError): run()
        self.assertEqual(len(calls), 2)
        self.assertEqual([a['status'] for a in budget.attempts], ['http_403', 'http_403'])
        self.assertEqual(list(root.iterdir()), [])

    def test_message_containing_403_does_not_trigger_fallback(self):
        error = ValueError('403 googlevideo.com forbidden')
        run, budget, calls, root = self.pipeline(lambda url, root: (_ for _ in ()).throw(error))
        with self.assertRaises(ValueError) as got: run()
        self.assertIs(got.exception, error)
        self.assertEqual(len(calls), 1)
        self.assertEqual(budget.attempts[0]['status'], 'failed')
        self.assertFalse(media_403(error))

    def test_partial_first_format_is_removed_and_counts_against_global_budget(self):
        test = self
        class Partial(Response):
            count = 0
            def read(self, size=None):
                self.count += 1
                if self.count == 1: return b'PART'
                raise test.refusal(self.url)
        def handler(url, root):
            if '251' in url:
                return Partial(io.BytesIO(), url, {'Content-Length': '8'})
            self.assertFalse((root/'media.part').exists())
            return self.response(url, b'OK')
        run, budget, calls, root = self.pipeline(handler, limit=8)
        run()
        self.assertEqual((root/'media').read_bytes(), b'OK')
        self.assertEqual(budget.bytes, 6)
        self.assertEqual(len(calls), 2)

    def test_second_format_cannot_receive_a_fresh_byte_budget(self):
        test = self
        class Partial(Response):
            count = 0
            def read(self, size=None):
                self.count += 1
                if self.count == 1: return b'PART'
                raise test.refusal(self.url)
        def handler(url, root):
            if '251' in url: return Partial(io.BytesIO(), url, {'Content-Length': '8'})
            return self.response(url, b'OVERSIZE')
        run, budget, calls, root = self.pipeline(handler, limit=8)
        with self.assertRaises(AudioLimit): run()
        self.assertEqual(budget.bytes, 4)
        self.assertEqual(len(calls), 2)
        self.assertEqual(list(root.iterdir()), [])
        self.assertEqual(budget.attempts[-1]['status'], 'byte_limit')

    def test_deadline_is_not_reset_when_switching_format(self):
        now = [0]
        def handler(url, root):
            now[0] = 11
            raise self.refusal(url)
        run, budget, calls, root = self.pipeline(handler, clock=lambda: now[0], seconds=10)
        with self.assertRaises(AudioDeadline): run()
        self.assertEqual(len(calls), 1)
        self.assertEqual(list(root.iterdir()), [])
        self.assertEqual(budget.attempts[-1]['status'], 'timeout')

    def test_deadline_crossed_in_last_read_cannot_publish_success(self):
        now = [0]
        class Late(Response):
            def read(self, size=None):
                now[0] = 11
                return b'DATA'
        run, budget, calls, root = self.pipeline(
            lambda url, root: Late(io.BytesIO(), url, {'Content-Length': '4'}),
            clock=lambda: now[0], seconds=10)
        with self.assertRaises(AudioDeadline): run()
        self.assertEqual(len(calls), 1)
        self.assertEqual(list(root.iterdir()), [])

    def test_success_with_exact_known_length_budget_and_unknown_length_refusal(self):
        b = AudioFallback(True, max_bytes=4, clock=lambda: 0)
        b.active = True
        response = self.response('https://r.googlevideo.com/videoplayback', b'FOUR')
        b.guard_response(response.url, response)
        self.assertEqual(response.read(), b'FOUR')
        self.assertEqual(response.read(), b'')
        self.assertEqual(b.bytes, 4)
        b = AudioFallback(True, max_bytes=4, clock=lambda: 0)
        b.active = True
        response = Response(io.BytesIO(b'FIVE!'), 'https://r.googlevideo.com/videoplayback', {})
        b.guard_response(response.url, response)
        self.assertEqual(response.read(), b'FIVE')
        with self.assertRaises(AudioLimit): response.read()
        self.assertEqual(b.bytes, 4)

    def test_combined_fallback_only_when_no_other_audio_and_constraints_unchanged(self):
        data = fixture();data['formats'] = [data['formats'][0], data['formats'][2]]
        def handler(url, root):
            if '251' in url: raise self.refusal(url)
            return self.response(url)
        run, budget, calls, root = self.pipeline(handler, data=data)
        run()
        self.assertEqual([a['format_id'] for a in budget.attempts], ['251', '18'])
        self.assertEqual(budget.attempts[1]['kind'], 'combined')
        for field, value in [('height', 1440), ('protocol', 'http')]:
            data = fixture();data['formats'] = [data['formats'][0], data['formats'][2]]
            data['formats'][0][field] = value
            run, budget, calls, root = self.pipeline(handler, data=data)
            with self.assertRaises(DownloadError): run()
            self.assertEqual(len(calls), 1)

    def test_cleanup_does_not_follow_links_or_delete_other_files(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory); (root/'evidence').write_bytes(b'KEEP')
            (root/'media.part').symlink_to(root/'evidence')
            with self.assertRaises(AudioLimit): AudioFallback(True, root).cleanup()
            self.assertEqual((root/'evidence').read_bytes(), b'KEEP')

    def test_alternative_does_not_launch_hidden_format_probes(self):
        data = fixture()
        data['formats'][1]['__needs_testing'] = True
        def handler(url, root):
            if '251' in url: raise self.refusal(url)
            return self.response(url)
        run, budget, calls, root = self.pipeline(handler, data=data)
        run()
        self.assertEqual([a['format_id'] for a in budget.attempts], ['251', '18'])
        self.assertEqual(len(calls), 2)

    def test_alternative_cannot_switch_to_another_youtube_dub_language(self):
        data = fixture()
        data['formats'][2].update(language='ar', language_preference=10)
        data['formats'][1].update(language='fr', language_preference=0)
        data['formats'][0].update(language='ar', language_preference=10)
        def handler(url, root):
            if '251' in url: raise self.refusal(url)
            return self.response(url)
        run, budget, calls, root = self.pipeline(handler, data=data)
        run()
        self.assertEqual([a['format_id'] for a in budget.attempts], ['251', '18'])

    def test_http_403_on_other_host_does_not_trigger_format_retry(self):
        error = self.refusal('https://www.youtube.com/watch?v=SECRET')
        run, budget, calls, root = self.pipeline(lambda url, root: (_ for _ in ()).throw(error))
        with self.assertRaises(DownloadError): run()
        self.assertEqual(len(calls), 1)
        self.assertFalse(media_403(error))

    def test_real_observer_wires_fallback_body_budget_and_closed_trace(self):
        # Uses the actual fixed output path in a fresh private tmpfs, the real
        # RequestDirector boundary and HttpFD. Only HTTP responses are mocked.
        import network_trace
        root = Path('/outputs')
        self.assertTrue(root.is_dir())
        self.assertEqual(list(root.iterdir()), [])
        calls = []
        def send(director, request):
            calls.append(request.url)
            if '251' in request.url: raise self.refusal(request.url)
            return self.response(request.url)
        stderr = io.StringIO()
        try:
            with YoutubeDL(dict(format=AUDIO_SELECTOR, outtmpl=str(root/'media'), quiet=True,
                                 no_warnings=True, noprogress=True, fixup='never', cachedir=False,
                                 proxy=PROXY)) as ydl:
                with patch.object(sys, 'argv', ['main.py', '--format', AUDIO_SELECTOR]), \
                        patch.object(RequestDirector, 'send', send), contextlib.redirect_stderr(stderr):
                    with network_trace.observe():
                        ydl.process_ie_result(fixture(), download=True)
            self.assertEqual((root/'media').read_bytes(), b'GOOD_AUDIO')
            self.assertEqual(len(calls), 2)
            records = [line.split('=', 1)[1] for line in stderr.getvalue().splitlines()
                       if line.startswith('TARJAMA_HTTP_TRACE=')]
            self.assertEqual(len(records), 1)
            trace = json.loads(records[0])
            self.assertEqual(trace['audio_media_bytes'], 10)
            self.assertEqual([a['status'] for a in trace['audio_attempts']], ['http_403', 'success'])
            self.assertNotIn('videoplayback', records[0])
            self.assertNotIn('itag=', records[0])
        finally:
            (root/'media').unlink(missing_ok=True)


if __name__ == '__main__':
    unittest.main()
