import contextlib
import http.client
import importlib.util
import io
import json
import sys
import tempfile
import unittest
from pathlib import Path
from unittest.mock import patch

sys.path.insert(0,str(Path(__file__).parent))
import network_trace as trace
import patch_network_trace as patcher
from yt_dlp.networking.common import RequestDirector,Request,Response
from yt_dlp.networking.exceptions import HTTPError,ProxyError

class NetworkTraceTest(unittest.TestCase):
    def observed(self,original,call):
        stderr=io.StringIO()
        with patch.object(RequestDirector,'send',original),contextlib.redirect_stderr(stderr):
            with trace.observe():call()
        raw=stderr.getvalue()
        self.assertEqual(raw.count('TARJAMA_HTTP_TRACE='),1)
        for secret in ('SENSITIVE','signature=','cookie','Authorization','/videoplayback','/sorry','?v='):
            self.assertNotIn(secret,raw)
        return json.loads(raw.split('=',1)[1])

    def test_director_http403_preserves_response_and_not_redirect_flag(self):
        response=Response(io.BytesIO(b'BODY_UNCHANGED'),'https://SENSITIVE.googlevideo.com/videoplayback?signature=SENSITIVE',{},status=403)
        original_error=HTTPError(response,redirect_loop=True)
        request=Request(response.url,headers={'Authorization':'SENSITIVE'})
        def send(self,r):
            self.assert_identity=r is request
            raise original_error
        def call():
            with self.assertRaises(HTTPError) as got:RequestDirector({}).send(request)
            self.assertIs(got.exception,original_error)
        # Constructing the director is version-specific; its __new__ is enough
        # because send is the only method exercised by this observation test.
        def call():
            director=object.__new__(RequestDirector)
            with self.assertRaises(HTTPError) as got:director.send(request)
            self.assertIs(got.exception,original_error)
        out=self.observed(send,call)
        self.assertEqual(out['redirects'],[])
        self.assertEqual(out['refusals'][0]['code'],403)
        self.assertEqual(out['refusals'][0]['host'],'googlevideo.com')
        self.assertEqual(out['refusals'][0]['class'],'media')
        self.assertEqual(out['refusals'][0]['source'],'yt_dlp')
        self.assertEqual(response.read(),b'BODY_UNCHANGED')

    def test_success_does_not_mutate_request_or_body(self):
        request=Request('https://www.youtube.com/youtubei/v1/player?SENSITIVE',data=b'PRIVATE_BODY',headers={'Cookie':'SENSITIVE'})
        response=Response(io.BytesIO(b'UNCHANGED'),'https://www.youtube.com/youtubei/v1/player',{},status=200)
        before=dict(request.headers)
        def send(self,r):
            if r is not request:raise AssertionError()
            return response
        def call():self.assertIs(object.__new__(RequestDirector).send(request),response)
        out=self.observed(send,call)
        self.assertEqual(request.headers,before);self.assertEqual(request.data,b'PRIVATE_BODY')
        self.assertEqual(response.read(),b'UNCHANGED');self.assertEqual(out['network'][-1]['code'],200)

    def test_proxy_error_remains_unattributed(self):
        def send(self,r):raise ProxyError('SENSITIVE 403')
        def call():
            with self.assertRaises(ProxyError):object.__new__(RequestDirector).send(Request('https://www.youtube.com/watch?v=SENSITIVE'))
        out=self.observed(send,call);e=out['network'][-1]
        self.assertEqual(e['event'],'transport_error');self.assertEqual(e['category'],'proxy_error');self.assertNotIn('code',e)

    def test_real_connect_failure_is_distinct(self):
        def fail(self):raise OSError('Tunnel connection failed: 403 Forbidden')
        def send(self,r):return None
        def call():
            conn=http.client.HTTPConnection('127.0.0.1');conn.set_tunnel('www.youtube.com')
            with self.assertRaises(OSError):conn._tunnel()
        with patch.object(http.client.HTTPConnection,'_tunnel',fail):out=self.observed(send,call)
        self.assertEqual(out['network'][-1]['event'],'connect');self.assertEqual(out['network'][-1]['code'],403)
        self.assertEqual(out['network'][-1]['source'],'http_client')

    def test_only_actual_3xx_location_is_redirect(self):
        class Fake:
            status=302
            def getheader(self,name):return 'https://www.google.com/sorry/index?signature=SENSITIVE' if name=='Location' else None
        def call():
            conn=http.client.HTTPConnection('www.youtube.com');conn._tarjama_observed_target='/watch?v=SENSITIVE'
            self.assertEqual(conn.getresponse().status,302)
        with patch.object(http.client.HTTPConnection,'getresponse',lambda self:Fake()):out=self.observed(lambda self,r:None,call)
        self.assertEqual(out['redirects'][0]['code'],302);self.assertEqual(out['redirects'][0]['class'],'anti_bot')

    def test_ring_is_bounded_and_first_denial_survives(self):
        def call():
            trace.record('response','https://www.youtube.com/watch?v=SENSITIVE',403)
            for _ in range(200):trace.record('response','https://x.googlevideo.com/videoplayback?signature=SENSITIVE',200)
        out=self.observed(lambda self,r:None,call)
        self.assertEqual(len(out['network']),6);self.assertEqual(out['refusals'][0]['code'],403)

    def test_patcher_refuses_unknown_image_wrapper(self):
        with tempfile.TemporaryDirectory() as d:
            p=Path(d)/'main.py';p.write_text('not the qualified wrapper')
            with self.assertRaises(ValueError):patcher.patch(p)

    def test_patcher_changes_only_qualified_entrypoint(self):
        p=Path('/effective/0-main.py')
        if not p.exists():self.skipTest('effective image wrapper fixture required')
        with tempfile.TemporaryDirectory() as d:
            target=Path(d)/'main.py';original=p.read_bytes();target.write_bytes(original);patcher.patch(target)
            got=target.read_bytes();self.assertIn(b'youtube:player_client=tv_simply;fetch_pot=always',got)
            self.assertEqual(got.replace(b'    import network_trace\n    with network_trace.observe():\n        sys.exit(main())',b'    sys.exit(main())'),original)

if __name__=='__main__':unittest.main()
