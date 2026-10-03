"""Bounded, silent child execution for the isolated qualification image only."""
import json
import re
import os
import selectors
import signal
import subprocess
import time
from pathlib import Path
from path_shape import valid_observation_shape

PROXY = "http://127.0.0.1:18080"
SCRIPT = "/app/bgutil/server/build/generate_once.js"
CACHE = "/tmp/bgutil-cache"
interpreter_hosts = []
interpreter_observations = []
interpreter_fetches = []
FETCH_CATEGORIES = {'success', 'client_timeout', 'denied', 'invalid_request', 'busy', 'quota', 'timeout',
                    'dns_failed', 'dns_denied', 'invalid_response', 'warp_failed', 'upstream_status',
                    'mime_denied', 'encoding_denied', 'framing_denied', 'too_large', 'tls_failed',
                    'transport_failed', 'request_denied', 'channel_unavailable'}


def valid_fetch_event(obj):
    return (isinstance(obj, dict) and set(obj) == {'outcome', 'category'}
            and isinstance(obj['category'], str) and obj['category'] in FETCH_CATEGORIES
            and obj['outcome'] == ('success' if obj['category'] == 'success' else 'failed'))



def unique_object(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError()
        result[key] = value
    return result


def safe_interpreter_host(value):
    if not isinstance(value, str) or len(value) > 253 or re.fullmatch(r"[0-9.]+", value):
        return None
    labels = value.split(".")
    if len(labels) < 2 or any(not re.fullmatch(r"[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?", label) for label in labels):
        return None
    return value


def observe_stderr(raw):
    for line in raw.splitlines():
        if line.startswith(b'TARJAMA_INTERPRETER_FETCH=') and len(line) <= 256:
            try:
                event = json.loads(line.split(b'=', 1)[1], object_pairs_hook=unique_object)
                if valid_fetch_event(event) and len(interpreter_fetches) < 4:
                    interpreter_fetches.append(event)
            except Exception:
                pass
            continue
        if not line.startswith(b"TARJAMA_INTERPRETER_HOST=") or len(line) > 2048:
            continue
        try:
            obj = json.loads(line.split(b"=", 1)[1], object_pairs_hook=unique_object)
            host = safe_interpreter_host(obj.get("host"))
            if (set(obj) == {"stage", "schema_version", "host", "path_class", "grammar_id", "query_present", "fragment_present", "prefix_family", "path_shape"}
                    and obj["stage"] == "interpreter_host" and type(obj["schema_version"]) is int and obj["schema_version"] == 4 and host
                    and obj["path_class"] in {"interpreter_script_candidate", "anti_bot", "other"}
                    and obj["grammar_id"] == "google_bg_js_v1"
                    and (obj["path_class"] == "other" or host == "www.google.com")
                    and type(obj["query_present"]) is bool and type(obj["fragment_present"]) is bool
                    and not (obj["path_class"] != "other" and (obj["query_present"] or obj["fragment_present"]))
                    and valid_observation_shape(obj)):
                if host not in interpreter_hosts and len(interpreter_hosts) < 4:
                    interpreter_hosts.append(host)
                if obj not in interpreter_observations and len(interpreter_observations) < 4:
                    interpreter_observations.append(obj)
        except Exception:
            pass


class ProviderFailure(Exception):
    pass


def environment():
    os.umask(0o077)
    Path(CACHE).mkdir(mode=0o700, exist_ok=True)
    if Path(CACHE).is_symlink():
        raise ProviderFailure("cache_invalid")
    os.chmod(CACHE, 0o700)
    return {"PATH": "/usr/local/bin:/usr/bin:/bin", "HOME": "/tmp",
            "LANG": "C.UTF-8", "XDG_CACHE_HOME": CACHE}


def run_child(argv, timeout=20, max_bytes=65536):
    # Neither exceptions nor raw child streams may escape into the broker logs.
    try:
        child = subprocess.Popen(argv, env=environment(), stdin=subprocess.DEVNULL,
                                 stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                 start_new_session=True)
    except Exception:
        raise ProviderFailure("provider_start_failed") from None
    data = bytearray()
    stderr = bytearray()
    total = 0
    deadline = time.monotonic() + timeout
    selector = selectors.DefaultSelector()
    selector.register(child.stdout, selectors.EVENT_READ)
    selector.register(child.stderr, selectors.EVENT_READ)
    try:
        while selector.get_map():
            if time.monotonic() >= deadline:
                raise ProviderFailure("provider_timeout")
            for key, _ in selector.select(min(0.1, max(0, deadline-time.monotonic()))):
                chunk = os.read(key.fileobj.fileno(), 4096)
                if not chunk:
                    selector.unregister(key.fileobj)
                    continue
                total += len(chunk)
                if total > max_bytes:
                    raise ProviderFailure("provider_output_limit")
                if key.fileobj is child.stdout:
                    data.extend(chunk)
                else:
                    stderr.extend(chunk)
        code = child.wait(timeout=max(0.01, deadline-time.monotonic()))
        if code:
            raise ProviderFailure("provider_failed")
        return bytes(data)
    except ProviderFailure:
        raise
    except BaseException as err:
        if isinstance(err, (KeyboardInterrupt, SystemExit)):
            raise
        raise ProviderFailure("provider_failed") from None
    finally:
        observe_stderr(stderr)
        # Also kill descendants after a nominal exit: no background Node workers.
        try:
            os.killpg(child.pid, signal.SIGKILL)
        except ProcessLookupError:
            pass
        child.wait()
        selector.close()
        child.stdout.close()
        child.stderr.close()


def generate(request, content_binding):
    if request.request_proxy != PROXY:
        raise ProviderFailure("proxy_invalid")
    if not request.request_verify_tls or request.request_source_address:
        raise ProviderFailure("transport_invalid")
    if request.internal_client_name != "mweb" or request.context.value != "gvs":
        raise ProviderFailure("provider_context_invalid")
    if not isinstance(content_binding, str) or not content_binding:
        raise ProviderFailure("binding_missing")
    context = json.dumps(request.innertube_context, separators=(",", ":"))
    if len(context) > 32768 or len(content_binding) > 4096:
        raise ProviderFailure("provider_input_limit")
    argv = ["/usr/local/bin/node", SCRIPT, "-p", PROXY, "-c", content_binding,
            "--innertube-context", context]
    if request.bypass_cache:
        argv.append("--bypass-cache")
    raw = run_child(argv)
    try:
        result = json.loads(raw.splitlines()[-1])
        token = result["poToken"]
        if not isinstance(token, str) or not token or len(token) > 32768:
            raise ValueError()
    except Exception:
        raise ProviderFailure("provider_invalid_response") from None
    return token
