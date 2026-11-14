"""Closed facts for the next private TV/GVS trial; never serialize secrets.

These hooks preserve return values/exceptions and do not change token binding,
expiry, JS results, URLs, transport, or retries. Unknown facts stay absent.
"""
import contextlib
import datetime
import json
import re
import sys
import time
from urllib.parse import parse_qs, urlsplit


class ProtocolTrace:
    def __init__(self):
        self.facts = {}
        self._tokens = []
        self._binding = None
        self._expected = None

    def media_request(self, url):
        try:
            parsed = urlsplit(url)
            hostname = parsed.hostname or ''
            if (parsed.scheme != 'https' or parsed.path != '/videoplayback'
                    or not hostname.endswith('.googlevideo.com')):
                return
            query = parse_qs(parsed.query, max_num_fields=256)
            supplied = query.get('pot', [])
            self.facts['token_applied'] = (len(supplied) == 1
                                          and supplied[0] in self._tokens)
            expiry = query.get('expire', [])
            if len(expiry) == 1 and re.fullmatch(r'[0-9]{1,12}', expiry[0]):
                self.facts['url_expiry_future'] = int(expiry[0]) > time.time()
            else:
                self.facts.pop('url_expiry_future', None)
        except (ValueError, TypeError, AttributeError):
            pass

    def _provider_output(self, raw):
        try:
            if not isinstance(raw, bytes) or len(raw) > 65536:
                return
            import runner
            data = json.loads(raw.splitlines()[-1], object_pairs_hook=runner.unique_object)
            if not isinstance(data, dict):
                return
            binding = data.get('contentBinding')
            if isinstance(binding, str):
                self.facts['binding_matches'] = binding == self._binding == self._expected
                self.facts['binding_used'] = (self.facts.get('binding_expected', 'unknown')
                                              if self.facts['binding_matches'] else 'unknown')
            token = data.get('poToken')
            obtained = isinstance(token, str) and 0 < len(token) <= 32768
            self.facts['token_obtained'] = obtained
            if obtained and len(self._tokens) < 8:
                # The actual director applies this same normalization before
                # adding pot to a format URL; compare its transmitted value.
                from yt_dlp.extractor.youtube.pot._director import clean_pot
                self._tokens.append(clean_pot(token))
            expiry = data.get('expiresAt')
            if isinstance(expiry, str) and len(expiry) <= 40:
                expires = datetime.datetime.fromisoformat(expiry.replace('Z', '+00:00'))
                if expires.tzinfo is not None:
                    self.facts['token_expiry_future'] = expires.timestamp() > time.time()
        except (ValueError, TypeError, IndexError, AttributeError, OverflowError):
            pass

    def _js_results(self, requests, results):
        # The actual director has already validated provider responses. Record
        # only whether all requests of each type have valid returned solutions.
        from yt_dlp.extractor.youtube.jsc._director import validate_response
        from yt_dlp.extractor.youtube.jsc.provider import JsChallengeType
        for kind, field in ((JsChallengeType.N, 'js_n_solved'),
                            (JsChallengeType.SIG, 'js_sig_solved')):
            requested = [r for r in requests if r.type == kind]
            if not requested:
                continue
            solved = all(any(r == req and validate_response(response, req) is True
                             for r, response in results) for req in requested)
            self.facts[field] = self.facts.get(field, True) and solved

    @contextlib.contextmanager
    def observe(self):
        import runner
        from yt_dlp.extractor.youtube.pot.utils import get_webpo_content_binding, ContentBindingType
        from yt_dlp.extractor.youtube.jsc._director import JsChallengeRequestDirector
        originals = []
        self.facts.clear()
        self._tokens.clear()

        def replace(obj, name, method):
            originals.append((obj, name, getattr(obj, name)))
            setattr(obj, name, method)

        generate = runner.generate
        child = runner.run_child
        solve = JsChallengeRequestDirector.bulk_solve

        def wrapped_generate(request, binding):
            previous = self._binding, self._expected
            try:
                for field in ('binding_used', 'binding_matches', 'token_expiry_future'):
                    self.facts.pop(field, None)
                self.facts['token_obtained'] = False
                expected, kind = get_webpo_content_binding(request)
                kinds = {ContentBindingType.VIDEO_ID: 'video_id',
                         ContentBindingType.VISITOR_DATA: 'visitor_data',
                         ContentBindingType.VISITOR_ID: 'visitor_id',
                         ContentBindingType.DATASYNC_ID: 'datasync_id'}
                self.facts['binding_expected'] = kinds.get(kind, 'unknown')
                self._binding, self._expected = binding, expected
                return generate(request, binding)
            finally:
                self._binding, self._expected = previous

        def wrapped_child(argv, *args, **kwargs):
            raw = child(argv, *args, **kwargs)
            if (len(argv) >= 2 and argv[:2] == ['/usr/local/bin/node', runner.SCRIPT]
                    and '-c' in argv and self._expected is not None):
                self._provider_output(raw)
            return raw

        def wrapped_solve(director, requests):
            results = solve(director, requests)
            self._js_results(requests, results)
            return results

        replace(runner, 'generate', wrapped_generate)
        replace(runner, 'run_child', wrapped_child)
        # Also handle references imported before this context. The production
        # main normally imports this adapter after entering the observer.
        adapter = sys.modules.get('yt_dlp_plugins.extractor.getpot_tarjama')
        if adapter is not None:
            replace(adapter, 'generate', wrapped_generate)
            replace(adapter, 'run_child', wrapped_child)
        replace(JsChallengeRequestDirector, 'bulk_solve', wrapped_solve)
        try:
            yield self
        finally:
            for obj, name, original in reversed(originals):
                setattr(obj, name, original)
            self._tokens.clear()
            self._binding = self._expected = None
