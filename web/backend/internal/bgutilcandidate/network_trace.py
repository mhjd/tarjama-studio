"""Filtered observations only. No URL/header/body/token is ever serialized.

RequestDirector covers yt-dlp's selected backend (not only http.client).
Only real 3xx response status + Location yields a redirect observation.
A downloader redirect_loop flag is deliberately not consulted.
"""
import collections
import contextlib
import http.client
import json
import re
import sys
from urllib.parse import urljoin, urlsplit
from protocol_trace import ProtocolTrace
from audio_fallback import AudioFallback, is_audio_invocation
from video_fallback import VideoFallback, is_video_invocation

STAGES={'wrapper_setup','downloader','extraction','provider_availability','provider_invocation','download','completed','unknown'}
network=collections.deque(maxlen=6)
redirects=collections.deque(maxlen=2)
refusals=[]

def host(value):
    try:h=urlsplit(value).hostname if '://' in value else value
    except (ValueError,TypeError):return 'other_host'
    if not isinstance(h,str):return 'other_host'
    h=h.lower()
    if h in {'www.google.com','google.com','www.youtube.com','youtube.com','youtubei.googleapis.com'}:return h
    for family in ('googlevideo.com','ytimg.com','youtube.com','google.com'):
        if h==family or h.endswith('.'+family):return family
    return 'other_host'

def family(value):
    try:
        u=urlsplit(value);p=u.path
    except (ValueError,TypeError):return 'other'
    if p=='/sorry' or p.startswith('/sorry/'):return 'anti_bot'
    if u.hostname=='consent.google.com':return 'consent'
    if p=='/youtubei/v1/player':return 'player_api'
    if p=='/watch':return 'webpage'
    if p=='/videoplayback':return 'media'
    if p.startswith('/s/player/'):return 'player_js'
    return 'other'

def stage():
    module=sys.modules.get('download_diagnostics')
    value=getattr(module,'stage','unknown')
    return value if value in STAGES else 'unknown'

def record(event,url,code=0,source='yt_dlp',target=None,category=None):
    data={'event':event,'host':host(url),'class':family(url),'stage':stage(),'source':source}
    if type(code) is int and 100<=code<=599:data['code']=code
    if target is not None:data.update(target=host(target),**{'class':family(target)})
    if category in {'proxy_error','tls_error','transport_error'}:data['category']=category
    network.append(data)
    if event=='redirect':redirects.append(data)
    if code in (401,403,407,429) and len(refusals)<2:refusals.append(data)

@contextlib.contextmanager
def observe():
    from yt_dlp.networking.common import RequestDirector
    from yt_dlp.networking import exceptions as net
    originals=[]
    protocol=ProtocolTrace()
    audio=AudioFallback(enabled=is_audio_invocation(sys.argv[1:]))
    video=VideoFallback(enabled=is_video_invocation(sys.argv[1:]))
    network.clear();redirects.clear();refusals.clear()
    def replace(cls,name,fn):originals.append((cls,name,getattr(cls,name)));setattr(cls,name,fn)
    send=RequestDirector.send
    def wrapped_send(self,request):
        protocol.media_request(request.url)
        record('request',request.url)
        try:result=send(self,request)
        except net.HTTPError as error:
            response=error.response
            record('response',response.url,error.status)
            raise
        except net.ProxyError:
            record('transport_error',request.url,category='proxy_error');raise
        except (net.CertificateVerifyError,net.SSLError):
            record('transport_error',request.url,category='tls_error');raise
        except net.TransportError:
            record('transport_error',request.url,category='transport_error');raise
        record('response',result.url,result.status)
        audio.guard_response(request.url,result)
        video.guard_response(request.url,result)
        return result
    replace(RequestDirector,'send',wrapped_send)
    putrequest=http.client.HTTPConnection.putrequest
    getresponse=http.client.HTTPConnection.getresponse
    tunnel=http.client.HTTPConnection._tunnel
    def wrapped_request(conn,method,target,*args,**kwargs):
        # Kept transiently for resolving relative Location; never output.
        conn._tarjama_observed_target=target
        return putrequest(conn,method,target,*args,**kwargs)
    def wrapped_response(conn,*args,**kwargs):
        response=getresponse(conn,*args,**kwargs)
        hostname=getattr(conn,'_tunnel_host',None) or conn.host
        path=getattr(conn,'_tarjama_observed_target','/')
        url=path if '://' in path else 'https://'+hostname+path
        record('response',url,response.status,source='http_client')
        location=response.getheader('Location')
        if type(location) is str and 300<=response.status<400:
            try:record('redirect',url,response.status,source='http_client',target=urljoin(url,location))
            except ValueError:pass
        return response
    def wrapped_tunnel(conn):
        url=getattr(conn,'_tunnel_host',None) or conn.host
        try:result=tunnel(conn)
        except OSError as error:
            # This exact string is produced by CPython's CONNECT parser. Only
            # its numeric code is retained; no arbitrary message is serialized.
            match=re.fullmatch(r'Tunnel connection failed: ([1-5][0-9]{2})(?: .*|)',str(error))
            record('connect',url,int(match[1]) if match else 0,source='http_client');raise
        record('connect',url,200,source='http_client');return result
    replace(http.client.HTTPConnection,'putrequest',wrapped_request)
    replace(http.client.HTTPConnection,'getresponse',wrapped_response)
    replace(http.client.HTTPConnection,'_tunnel',wrapped_tunnel)
    try:
        with protocol.observe(), audio.observe(), video.observe():
            yield
    finally:
        for cls,name,original in reversed(originals):setattr(cls,name,original)
        trace={'network':list(network),'redirects':list(redirects),'refusals':list(refusals),'protocol':protocol.facts}
        if audio.enabled:
            trace.update(audio_attempts=audio.attempts,audio_media_bytes=audio.bytes)
        if video.enabled:
            trace.update(video_attempts=video.attempts,video_media_bytes=video.bytes)
        print('TARJAMA_HTTP_TRACE='+json.dumps(trace,separators=(',',':')),file=sys.stderr)
