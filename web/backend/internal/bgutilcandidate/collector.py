"""Admin qualification entrypoint; never installs or activates a profile.
Copy into a reviewed derivative image at build time, not a writable user mount.
"""
import json
import os
import selectors
import signal
import stat
import subprocess
import sys
import time
from pathlib import Path
sys.path.insert(0, '/app/bgutil-candidate')
from runner import safe_interpreter_host, valid_fetch_event
import download_diagnostics as diagnostics

BOOLS = ('provider_availability_checked', 'provider_available', 'provider_invoked', 'token_nonempty', 'token_supplied')
CATEGORIES = {'success', 'candidate_failed', 'cache_invalid', 'provider_start_failed',
              'provider_timeout', 'provider_output_limit', 'provider_failed', 'proxy_invalid',
              'transport_invalid', 'provider_context_invalid', 'binding_missing',
              'provider_input_limit', 'provider_invalid_response', 'arguments_invalid',
              'provider_required', 'provider_version_mismatch', *diagnostics.ERRORS}
PREFIX = b'TARJAMA_BGUTIL_TRACE='

def unique_object(pairs):
    result = {}
    for key, value in pairs:
        if key in result:
            raise ValueError('duplicate field')
        result[key] = value
    return result

def sanitize(raw):
    if len(raw) > 65536:
        raise ValueError('diagnostic limit')
    records = [line[len(PREFIX):] for line in raw.splitlines() if line.startswith(PREFIX)]
    if len(records) != 1 or len(records[0]) > 2048:
        raise ValueError('diagnostic count/size')
    obj = json.loads(records[0], object_pairs_hook=unique_object)
    if set(obj) - (set(BOOLS) | {'category', 'interpreter_hosts', 'interpreter_fetches', 'yt_dlp_exit_code', 'terminal_stage', 'http_status', 'host_family', 'redirection'}) or obj.get('category') not in CATEGORIES:
        raise ValueError('diagnostic schema')
    if any(type(obj.get(k)) is not bool for k in BOOLS):
        raise ValueError('diagnostic booleans')
    if obj['provider_available'] and not obj['provider_availability_checked']:
        raise ValueError('availability not checked')
    value = obj.get('yt_dlp_exit_code')
    if 'yt_dlp_exit_code' not in obj or not (value is None or type(value) is int and 0 <= value <= 255):
        raise ValueError('exit code schema')
    fields = {'terminal_stage': diagnostics.STAGES, 'http_status': diagnostics.HTTP_STATUSES,
              'host_family': diagnostics.HOSTS, 'redirection': diagnostics.REDIRECTIONS}
    if any(not isinstance(obj.get(k), str) or obj[k] not in allowed for k, allowed in fields.items()):
        raise ValueError('terminal schema')
    result = {'diagnostic_version': 4, 'category': obj['category'], **{k: obj[k] for k in BOOLS},
              'yt_dlp_exit_code': value, **{k: obj[k] for k in fields}}
    if 'interpreter_hosts' in obj:
        hosts = obj['interpreter_hosts']
        if not isinstance(hosts, list) or not 1 <= len(hosts) <= 4 or any(not safe_interpreter_host(h) for h in hosts):
            raise ValueError('diagnostic host schema')
        result['interpreter_hosts'] = hosts
    if 'interpreter_fetches' in obj:
        events = obj['interpreter_fetches']
        if not isinstance(events, list) or not 1 <= len(events) <= 4 or any(not valid_fetch_event(e) for e in events):
            raise ValueError('diagnostic fetch schema')
        result['interpreter_fetches'] = events
    return result

def collect(argv, timeout=1790):
    env = {'PATH': '/usr/local/bin:/usr/bin:/bin', 'HOME': '/tmp', 'LANG': 'C.UTF-8'}
    child = subprocess.Popen(argv, env=env, stdin=subprocess.DEVNULL,
                             stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                             start_new_session=True)
    selector = selectors.DefaultSelector()
    for f in (child.stdout, child.stderr): selector.register(f, selectors.EVENT_READ)
    raw = bytearray(); total = 0; deadline = time.monotonic() + timeout
    try:
        while selector.get_map():
            if time.monotonic() >= deadline: raise TimeoutError()
            for key, _ in selector.select(.1):
                b = os.read(key.fileobj.fileno(), 4096)
                if not b: selector.unregister(key.fileobj); continue
                total += len(b)
                if total > 65536: raise ValueError('output limit')
                if key.fileobj is child.stderr: raw.extend(b)
        return child.wait(timeout=max(.01, deadline-time.monotonic())), bytes(raw)
    finally:
        # Give the wrapper time to kill Node's separate process group before
        # killing its own group. SIGKILL alone would orphan the Node group.
        try:
            os.killpg(child.pid, signal.SIGTERM)
            child.wait(timeout=2)
        except (ProcessLookupError, subprocess.TimeoutExpired):
            pass
        try: os.killpg(child.pid, signal.SIGKILL)
        except ProcessLookupError: pass
        child.wait(); selector.close(); child.stdout.close(); child.stderr.close()

def finish(code, raw, output):
    try:
        report = sanitize(raw)
        valid = (code == 0 and report['category'] == 'success' and all(report[k] for k in BOOLS)
                 and report['yt_dlp_exit_code'] == 0 and report['terminal_stage'] == 'completed')
        report['outcome'] = 'success' if valid else 'failed'
    except Exception:
        valid = False
        report = {'diagnostic_version': 4, 'category': 'diagnostic_invalid', 'outcome': 'failed'}
    encoded = json.dumps(report, sort_keys=True)
    # Only normalized data crosses the collector boundary.
    if valid:
        info = (Path(output).parent / 'media').lstat()
        if not stat.S_ISREG(info.st_mode) or not 0 < info.st_size <= 1073741824:
            print('{"diagnostic_version":4,"category":"media_invalid","outcome":"failed"}', file=sys.stderr)
            return 1
        fd = os.open(output, os.O_WRONLY | os.O_CREAT | os.O_EXCL | os.O_NOFOLLOW, 0o600)
        with os.fdopen(fd, 'w') as f: f.write(encoded+'\n')
    else:
        print(encoded, file=sys.stderr)
    return 0 if valid else 1

def main():
    os.umask(0o077)
    signal.signal(signal.SIGTERM, lambda *_: (_ for _ in ()).throw(KeyboardInterrupt()))
    try:
        # Reject every free flag before starting the subprocess.
        import importlib.util
        spec = importlib.util.spec_from_file_location('candidate_arguments', '/app/download-diagnostic/main.py')
        wrapper = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(wrapper)
        wrapper.arguments(sys.argv[1:])
        command = ['/usr/bin/prlimit', '--fsize=1073741824', '--cpu=14400', '--nofile=128', '--',
                   '/usr/local/yt-dlp/bin/python3', '/app/download-diagnostic/main.py', *sys.argv[1:]]
        code, raw = collect(command)
        return finish(code, raw, '/outputs/diagnostic.json')
    except BaseException:
        print('{"diagnostic_version":4,"category":"collector_failed","outcome":"failed"}', file=sys.stderr)
        return 1

if __name__ == '__main__':
    sys.exit(main())
