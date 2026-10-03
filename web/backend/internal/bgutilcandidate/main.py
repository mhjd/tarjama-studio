"""Qualification only. Fixed arguments, no raw yt-dlp or Node output."""
import contextlib
import json
import os
import re
import shutil
import signal
import sys

sys.path.insert(0, "/app/bgutil-candidate")
from runner import CACHE, PROXY, ProviderFailure, environment, interpreter_hosts, interpreter_fetches

CATEGORIES = {"cache_invalid", "provider_start_failed", "provider_timeout",
              "provider_output_limit", "provider_failed", "proxy_invalid",
              "transport_invalid", "provider_context_invalid", "binding_missing",
              "provider_input_limit", "provider_invalid_response", "arguments_invalid",
              "provider_required"}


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
    def cancel(signum, frame):
        raise KeyboardInterrupt()

    signal.signal(signal.SIGTERM, cancel)
    report = {"category": "candidate_failed"}
    state = None
    original = None
    code = 1
    try:
        interpreter_hosts.clear()
        interpreter_fetches.clear()
        args = arguments(sys.argv[1:])
        # No inherited secrets or proxy/TLS overrides in the Python/Node process.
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
        original = YoutubeIE._fetch_po_token

        def require_token(self, client, **kwargs):
            # mweb requires GVS tokens; don't ask our provider for optional contexts.
            if kwargs.get("context") != "gvs":
                return None
            token = original(self, client, **kwargs)
            if not token or not state["provider_invoked"]:
                raise ProviderFailure("provider_required")
            state["token_supplied"] = True
            return token

        YoutubeIE._fetch_po_token = require_token
        with contextlib.redirect_stdout(Discard()), contextlib.redirect_stderr(Discard()):
            try:
                yt_dlp.main(args)
                code = 0
            except SystemExit as error:
                code = 0 if error.code is None else int(error.code)
        if not state["token_supplied"]:
            code = 1
            report["category"] = "provider_required"
        else:
            report["category"] = "success" if code == 0 else "candidate_failed"
    except ProviderFailure as error:
        report["category"] = error.args[0] if error.args and error.args[0] in CATEGORIES else "candidate_failed"
    except BaseException:
        report["category"] = "candidate_failed"
    finally:
        if original is not None:
            YoutubeIE._fetch_po_token = original
        if state is not None:
            report.update(state)
        if interpreter_hosts:
            report["interpreter_hosts"] = list(interpreter_hosts)
        if interpreter_fetches:
            report['interpreter_fetches'] = list(interpreter_fetches)
        # Cache is operation-local and is not exported, even after failure.
        shutil.rmtree(CACHE, ignore_errors=True)
        print("TARJAMA_BGUTIL_TRACE=" + json.dumps(report, separators=(",", ":")), file=sys.stderr)
    return code


if __name__ == "__main__":
    sys.exit(main())
