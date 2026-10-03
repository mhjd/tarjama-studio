"""Qualification only. Fixed arguments, no raw yt-dlp or Node output."""
import contextlib
import json
import os
import re
import shutil
import signal
import sys

sys.path.insert(0, "/app/bgutil-candidate")
import download_diagnostics as diagnostics
from runner import CACHE, PROXY, ProviderFailure, environment, interpreter_hosts, interpreter_fetches

CATEGORIES = {"cache_invalid", "provider_start_failed", "provider_timeout",
              "provider_output_limit", "provider_failed", "proxy_invalid",
              "transport_invalid", "provider_context_invalid", "binding_missing",
              "provider_input_limit", "provider_invalid_response", "arguments_invalid",
              "provider_required", "provider_version_mismatch", *diagnostics.ERRORS}


class Discard:
    def write(self, value):
        return len(value)

    def flush(self):
        pass

    def isatty(self):
        return False


def arguments(argv):
    formats = ("bv*[height<=1080][protocol=https]/b[height<=1080][protocol=https]",
               "ba[protocol=https]/b[height<=1080][protocol=https]")
    prefix = ["--ignore-config", "--no-playlist", "--no-cache-dir", "--no-progress",
              "--no-warnings", "--no-exec", "--socket-timeout", "20", "--retries", "2",
              "--fragment-retries", "2", "--max-filesize", "1G", "--match-filters",
              "duration <= 10800 & !is_live", "--proxy", PROXY, "--js-runtimes", "node",
              "--downloader", "native", "--fixup", "never", "--ffmpeg-location", "/nonexistent",
              "--format"]
    if (len(argv) != len(prefix)+5 or argv[:len(prefix)] != prefix
            or argv[len(prefix)] not in formats
            or argv[len(prefix)+1:-1] != ["--output", "/outputs/media", "--"]
            or not re.fullmatch(r"https://www\.youtube\.com/watch\?v=[A-Za-z0-9_-]{11}", argv[-1])):
        raise ProviderFailure("arguments_invalid")
    return ["--extractor-args", "youtube:player_client=mweb;fetch_pot=always",
            *argv]


def main():
    signal.signal(signal.SIGTERM, lambda *_: (_ for _ in ()).throw(KeyboardInterrupt()))
    diagnostics.reset()
    report = {"category": "candidate_failed"}
    state = None
    originals = []
    code, download_code = 1, None
    try:
        interpreter_hosts.clear()
        interpreter_fetches.clear()
        args = arguments(sys.argv[1:])
        clean = environment()
        os.environ.clear()
        os.environ.update(clean)
        import yt_dlp
        from yt_dlp.plugins import load_all_plugins
        from yt_dlp.extractor.youtube import YoutubeIE
        if "yt_dlp_plugins.extractor.getpot_tarjama" not in sys.modules:
            load_all_plugins()
        from yt_dlp_plugins.extractor.getpot_tarjama import state
        state.update({key: False for key in state})
        def replace(cls, name, method):
            old = getattr(cls, name)
            originals.append((cls, name, old))
            setattr(cls, name, method(old))

        def require_token(original):
            def wrapped(self, client, **kwargs):
                if kwargs.get("context") != "gvs":
                    return None
                token = original(self, client, **kwargs)
                if not token or not state["provider_invoked"]:
                    diagnostics.note('provider_required')
                    raise ProviderFailure("provider_required")
                state["token_supplied"] = True
                return token
            return wrapped

        def extract(original):
            def wrapped(self, *args, **kwargs):
                diagnostics.enter('extraction')
                try:
                    return original(self, *args, **kwargs)
                except ProviderFailure:
                    raise
                except Exception as error:
                    diagnostics.capture(error)
                    raise
            return wrapped

        def process(original):
            def wrapped(self, *args, **kwargs):
                diagnostics.enter('download')
                return original(self, *args, **kwargs)
            return wrapped

        def trouble(original):
            def wrapped(self, *args, **kwargs):
                if kwargs.get('is_error', True):
                    error = sys.exc_info()[1]
                    if isinstance(error, ProviderFailure):
                        diagnostics.note(error.args[0] if error.args and error.args[0] in CATEGORIES else 'provider_failed')
                    else:
                        diagnostics.capture(error)
                return original(self, *args, **kwargs)
            return wrapped

        replace(YoutubeIE, '_fetch_po_token', require_token)
        replace(YoutubeIE, '_real_extract', extract)
        replace(yt_dlp.YoutubeDL, 'process_info', process)
        replace(yt_dlp.YoutubeDL, 'trouble', trouble)
        diagnostics.enter('downloader')
        with contextlib.redirect_stdout(Discard()), contextlib.redirect_stderr(Discard()):
            try:
                yt_dlp.main(args)
                download_code, code = 0, 0
            except SystemExit as error:
                if error.code is None:
                    download_code = 0
                elif type(error.code) is int and 0 <= error.code <= 255:
                    download_code = error.code
                code = 0 if download_code == 0 else 1
        if code != 0:
            diagnostics.note('downloader_failed')
        elif not state["token_supplied"]:
            # Keep the mandatory provider guard, without overwriting an earlier failure.
            diagnostics.note('provider_required')
            code = 1
        report["category"] = "success" if code == 0 else diagnostics.failure['category']
    except ProviderFailure as error:
        diagnostics.note(error.args[0] if error.args and error.args[0] in CATEGORIES else 'candidate_failed')
    except BaseException as error:
        diagnostics.capture(error)
    finally:
        for cls, name, original in reversed(originals):
            setattr(cls, name, original)
        if code != 0:
            failure = diagnostics.failure or {'category': 'candidate_failed', 'terminal_stage': diagnostics.stage,
                       'http_status': 'unknown', 'host_family': 'unknown', 'redirection': 'unknown'}
            report.update(failure)
        else:
            report.update(terminal_stage='completed', http_status='unknown', host_family='unknown', redirection='unknown')
        report['yt_dlp_exit_code'] = download_code
        if state is not None:
            report.update(state)
        else:
            report.update(provider_availability_checked=False, provider_available=False, provider_invoked=False,
                          token_nonempty=False, token_supplied=False)
        if interpreter_hosts:
            report["interpreter_hosts"] = list(interpreter_hosts)
        if interpreter_fetches:
            report['interpreter_fetches'] = list(interpreter_fetches)
        shutil.rmtree(CACHE, ignore_errors=True)
        print("TARJAMA_BGUTIL_TRACE=" + json.dumps(report, separators=(",", ":")), file=sys.stderr)
    return code


if __name__ == "__main__":
    sys.exit(main())
