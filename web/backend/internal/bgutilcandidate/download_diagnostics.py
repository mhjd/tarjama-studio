"""Bounded facts from typed exceptions only. Never stores messages or raw URLs."""
import socket
import ssl
from urllib.parse import urlsplit

STAGES = {'wrapper_setup', 'downloader', 'extraction', 'provider_availability', 'provider_invocation', 'download', 'completed', 'unknown'}
ERRORS = {'downloader_failed', 'http_error', 'transport_error', 'tls_error', 'timeout', 'dns_error',
          'extraction_error', 'download_error', 'io_error', 'unknown'}
HTTP_STATUSES = {'unknown', '401', '403', '404', '407', '410', '429', '500', '502', '503', '504', 'other_http'}
HOSTS = {'unknown', 'youtube', 'google_video', 'google', 'google_attestation', 'other'}
REDIRECTIONS = {'unknown', 'loop'}
stage = 'wrapper_setup'
failure = None


def reset():
    global stage, failure
    stage, failure = 'wrapper_setup', None


def enter(value):
    global stage
    old = stage
    stage = value if value in STAGES else 'unknown'
    return old


def note(category, details=None):
    global failure
    if failure is None:
        failure = {'category': category, 'terminal_stage': stage,
                   'http_status': 'unknown', 'host_family': 'unknown', 'redirection': 'unknown'}
        if details:
            failure.update(details)


def host_family(value):
    if not isinstance(value, str) or len(value) > 8192:
        return 'unknown'
    try:
        h = urlsplit(value).hostname
    except ValueError:
        return 'unknown'
    if not h:
        return 'unknown'
    if h in {'www.youtube.com', 'youtube.com', 'm.youtube.com'}: return 'youtube'
    if h == 'www.google.com': return 'google'
    if h == 'jnn-pa.googleapis.com': return 'google_attestation'
    if h == 'googlevideo.com' or h.endswith('.googlevideo.com'): return 'google_video'
    return 'other'


def typed_failure(error):
    from yt_dlp.networking import exceptions as net
    from yt_dlp.utils import DownloadError, ExtractorError
    seen = set()
    generic = 'unknown'
    for _ in range(8):
        if not isinstance(error, BaseException) or id(error) in seen: break
        seen.add(id(error))
        if isinstance(error, net.HTTPError):
            status = error.status
            value = ('unknown' if type(status) is not int or not 100 <= status <= 599 else
                     str(status) if str(status) in HTTP_STATUSES else 'other_http')
            return 'http_error', {'http_status': value, 'host_family': host_family(error.response.url),
                                  'redirection': 'loop' if error.redirect_loop is True else 'unknown'}
        if isinstance(error, (net.CertificateVerifyError, net.SSLError, ssl.SSLError)):
            return 'tls_error', {}
        if isinstance(error, (TimeoutError, socket.timeout)): return 'timeout', {}
        if isinstance(error, socket.gaierror): return 'dns_error', {}
        if isinstance(error, net.TransportError): generic = 'transport_error'
        elif isinstance(error, ExtractorError) and generic == 'unknown': generic = 'extraction_error'
        elif isinstance(error, DownloadError) and generic == 'unknown': generic = 'download_error'
        elif isinstance(error, OSError) and generic == 'unknown': generic = 'io_error'
        # These typed wrappers expose exception objects; never inspect message text.
        inner = getattr(error, 'cause', None)
        info = getattr(error, 'exc_info', None)
        if not isinstance(inner, BaseException) and isinstance(info, tuple) and len(info) == 3:
            inner = info[1]
        error = inner if isinstance(inner, BaseException) else error.__cause__ or error.__context__
    return generic, {}


def capture(error):
    category, details = typed_failure(error)
    note(category if category != 'unknown' else 'downloader_failed', details)
