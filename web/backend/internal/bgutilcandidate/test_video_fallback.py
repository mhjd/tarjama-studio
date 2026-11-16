"""Real yt-dlp selector and HttpFD with in-memory HTTP only; no extractor/network."""
import contextlib
import copy
import io
import json
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

sys.path.insert(0, '/app/bgutil-candidate')
from audio_fallback import AudioLimit, AudioDeadline, PROXY
from video_fallback import VideoFallback, VIDEO_SELECTOR, binding
from yt_dlp import YoutubeDL
from yt_dlp.networking.common import Response, RequestDirector
from yt_dlp.networking.exceptions import HTTPError
from yt_dlp.utils import DownloadError


def fixture():
    def fmt(identifier,codec,height,rate):
        return dict(format_id=identifier,vcodec=codec,acodec='none',height=height,width=1920 if height==1080 else 1280,
          fps=24,vbr=rate,protocol='https',ext='mp4' if codec.startswith(('av01','avc1')) else 'webm',
          url='https://r.googlevideo.com/videoplayback?itag='+identifier+'&c=TV&cver=7&pot=SENSITIVE')
    return dict(id='YuV8IY-Bgoc',title='Synthetic transport fixture',duration=2,extractor='youtube',extractor_key='Youtube',
      webpage_url='https://www.youtube.com/watch?v=YuV8IY-Bgoc',formats=[fmt('136','avc1.4d401f',720,500),
      fmt('248','vp9',1080,1000),fmt('399','av01.0.08M.08',1080,1500)])


class VideoTest(unittest.TestCase):
    def refusal(self,url):return HTTPError(Response(io.BytesIO(),url,{},status=403))
    def response(self,url,payload=b'VIDEO'):return Response(io.BytesIO(payload),url,{'Content-Length':str(len(payload))})
    def pipeline(self,handler,data=None,limit=1073741824,clock=lambda:0,seconds=1800,enabled=True):
        directory=tempfile.TemporaryDirectory();self.addCleanup(directory.cleanup);root=Path(directory.name)
        budget=VideoFallback(enabled,root,max_bytes=limit,clock=clock,seconds=seconds);calls=[]
        def urlopen(request):
            calls.append(request.url);response=handler(request.url,root);budget.guard_response(request.url,response);return response
        ydl=YoutubeDL(dict(format=VIDEO_SELECTOR,outtmpl=str(root/'media'),quiet=True,no_warnings=True,noprogress=True,
          fixup='never',cachedir=False,proxy=PROXY,retries=2,socket_timeout=20,max_filesize=1073741824))
        self.addCleanup(ydl.close)
        def run():
            with patch.object(ydl,'urlopen',urlopen),contextlib.redirect_stderr(io.StringIO()),budget.observe():
                return ydl.process_ie_result(copy.deepcopy(data or fixture()),download=True)
        return run,budget,calls,root

    def test_real_native_video_fallback_no_reextract_or_third_attempt(self):
        def handler(url,root):
            if 'itag=399' in url:raise self.refusal(url)
            return self.response(url)
        run,budget,calls,root=self.pipeline(handler);run()
        self.assertEqual([a['format_id'] for a in budget.attempts],['399','248'])
        self.assertEqual([a['codec'] for a in budget.attempts],['av1','vp9'])
        self.assertEqual([a['status'] for a in budget.attempts],['http_403','success'])
        self.assertEqual(len(calls),2);self.assertEqual((root/'media').read_bytes(),b'VIDEO')
        run,budget,calls,root=self.pipeline(lambda url,root:(_ for _ in ()).throw(self.refusal(url)))
        with self.assertRaises(DownloadError):run()
        self.assertEqual(len(calls),2);self.assertEqual(list(root.iterdir()),[])

    def test_h264_next_when_vp9_not_available_and_no_quality_raise(self):
        data=fixture();data['formats'].pop(1)
        def handler(url,root):
            if 'itag=399' in url:raise self.refusal(url)
            return self.response(url)
        run,budget,calls,root=self.pipeline(handler,data);run()
        self.assertEqual([a['codec'] for a in budget.attempts],['av1','h264'])
        self.assertEqual(len(calls),2)

    def test_different_binding_language_transport_or_unverified_format_is_refused(self):
        mutations=[('language','fr'),('height',1440),('width',3840),('protocol','http'),('has_drm',True),
                   ('__needs_testing',True),('vcodec','hevc'),('__yt_dlp_client','web'),('http_headers',{'User-Agent':'OTHER'})]
        for key,value in mutations:
            data=fixture();data['formats']=data['formats'][1:];data['formats'][0][key]=value
            run,budget,calls,root=self.pipeline(lambda url,root:(_ for _ in ()).throw(self.refusal(url)),data)
            with self.subTest(key=key),self.assertRaises(DownloadError):run()
            self.assertEqual(len(calls),1)
        for old,new in [('pot=SENSITIVE','pot=DIFFERENT'),('c=TV','c=WEB'),('cver=7','cver=8')]:
            data=fixture();data['formats']=data['formats'][1:];data['formats'][0]['url']=data['formats'][0]['url'].replace(old,new)
            run,budget,calls,root=self.pipeline(lambda url,root:(_ for _ in ()).throw(self.refusal(url)),data)
            with self.subTest(binding=old),self.assertRaises(DownloadError):run()
            self.assertEqual(len(calls),1)

    def test_only_typed_media403_qualifies(self):
        for error in (ValueError('403 googlevideo.com'),self.refusal('https://www.youtube.com/watch?v=X'),
                      HTTPError(Response(io.BytesIO(),'https://r.googlevideo.com/videoplayback',{},status=429))):
            run,budget,calls,root=self.pipeline(lambda url,root:(_ for _ in ()).throw(error))
            with self.subTest(error=type(error).__name__),self.assertRaises(Exception):run()
            self.assertEqual(len(calls),1);self.assertEqual(list(root.iterdir()),[])

    def test_cumulative_partial_bytes_and_cleanup_before_retry(self):
        test=self
        class Partial(Response):
            count=0
            def read(self,size=None):
                self.count+=1
                if self.count==1:return b'PART'
                raise test.refusal(self.url)
        def handler(url,root):
            if 'itag=399' in url:return Partial(io.BytesIO(),url,{'Content-Length':'8'})
            self.assertFalse((root/'media.part').exists());return self.response(url,b'OK')
        run,budget,calls,root=self.pipeline(handler,limit=8);run()
        self.assertEqual(budget.bytes,6);self.assertEqual((root/'media').read_bytes(),b'OK')
        def oversized(url,root):
            if 'itag=399' in url:return Partial(io.BytesIO(),url,{'Content-Length':'8'})
            return self.response(url,b'OVERSIZE')
        run,budget,calls,root=self.pipeline(oversized,limit=8)
        with self.assertRaises(AudioLimit):run()
        self.assertEqual(budget.bytes,4);self.assertEqual(list(root.iterdir()),[])

    def test_common_deadline_and_final_read_guard(self):
        now=[0]
        def handler(url,root):now[0]=11;raise self.refusal(url)
        run,budget,calls,root=self.pipeline(handler,clock=lambda:now[0],seconds=10)
        with self.assertRaises(AudioDeadline):run()
        self.assertEqual(len(calls),1);self.assertEqual(list(root.iterdir()),[])
        now=[0]
        class Late(Response):
            def read(self,size=None):now[0]=11;return b'DATA'
        run,budget,calls,root=self.pipeline(lambda url,root:Late(io.BytesIO(),url,{'Content-Length':'4'}),clock=lambda:now[0],seconds=10)
        with self.assertRaises(AudioDeadline):run()
        self.assertEqual(list(root.iterdir()),[])

    def test_cleanup_never_follows_links_or_removes_evidence(self):
        with tempfile.TemporaryDirectory() as directory:
            root=Path(directory);(root/'evidence').write_bytes(b'KEEP');(root/'media.part').symlink_to(root/'evidence')
            with self.assertRaises(AudioLimit):VideoFallback(True,root).cleanup()
            self.assertEqual((root/'evidence').read_bytes(),b'KEEP')

    def test_real_observer_filtered_video_trace(self):
        import network_trace
        root=Path('/outputs');self.assertEqual(list(root.iterdir()),[]);stderr=io.StringIO();calls=[]
        def send(director,request):
            calls.append(request.url)
            if 'itag=399' in request.url:raise self.refusal(request.url)
            return self.response(request.url)
        try:
            with YoutubeDL(dict(format=VIDEO_SELECTOR,outtmpl=str(root/'media'),quiet=True,no_warnings=True,noprogress=True,
                 fixup='never',cachedir=False,proxy=PROXY)) as ydl:
                with patch.object(sys,'argv',['main.py','--format',VIDEO_SELECTOR]),patch.object(RequestDirector,'send',send),contextlib.redirect_stderr(stderr),network_trace.observe():
                    ydl.process_ie_result(fixture(),download=True)
            raw=next(line.split('=',1)[1] for line in stderr.getvalue().splitlines() if line.startswith('TARJAMA_HTTP_TRACE='))
            trace=json.loads(raw);self.assertEqual([a['format_id'] for a in trace['video_attempts']],['399','248'])
            self.assertEqual(trace['video_media_bytes'],5);self.assertNotIn('audio_attempts',trace)
            for forbidden in ('SENSITIVE','videoplayback','pot=','cver=','https://'):self.assertNotIn(forbidden,raw)
            self.assertEqual(len(calls),2)
        finally:(root/'media').unlink(missing_ok=True)


if __name__=='__main__':unittest.main()
