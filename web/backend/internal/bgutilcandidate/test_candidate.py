import contextlib
import importlib.util
import io
import json
import os
from pathlib import Path
import signal
import subprocess
import sys
import tempfile
import time
import unittest
from types import SimpleNamespace
from unittest.mock import patch

import runner

spec = importlib.util.spec_from_file_location("candidate", Path(__file__).with_name("main.py"))
candidate = importlib.util.module_from_spec(spec)
spec.loader.exec_module(candidate)


def request(**changes):
    data = dict(request_proxy=runner.PROXY, request_verify_tls=True,
                request_source_address=None, internal_client_name="mweb",
                context=SimpleNamespace(value="gvs"), innertube_context={"client": {}},
                bypass_cache=False)
    data.update(changes)
    return SimpleNamespace(**data)


class CandidateTest(unittest.TestCase):
    def test_node_observer_and_capture_never_keep_url_or_body(self):
        runner.interpreter_hosts.clear()
        code = '''const observer=require('/app/bgutil/server/interpreter-host.cjs');
observer.observeInterpreterHost('https://EXAMPLE.invalid/path?SYNTHETIC_SECRET#SYNTHETIC_SECRET');
for(const value of ['https://user:SECRET@example.invalid/a','https://example.invalid:443/a','https://127.0.0.1/a','https://[::1]/a','http://example.invalid/a','https://localhost/a','https://é.invalid/a']) {
 if(observer.interpreterHost(value)!==null) process.exit(2);
}
console.error('SYNTHETIC_SECRET');process.exit(3);'''
        output=io.StringIO()
        with contextlib.redirect_stderr(output),contextlib.redirect_stdout(output):
            with self.assertRaises(runner.ProviderFailure):
                runner.run_child(['/usr/local/bin/node','-e',code])
        self.assertEqual(runner.interpreter_hosts,['example.invalid'])
        self.assertEqual(output.getvalue(),'')
        source=Path('/app/bgutil/server/build/session_manager.js').read_text()
        self.assertLess(source.index('observeInterpreterHost'),source.index('fetchInterpreter') if 'fetchInterpreter' in source else source.index('const interpreterJSResponse'))

    def test_observer_rejects_free_fields_and_malformed_hosts(self):
        runner.interpreter_hosts.clear()
        for obj in ({'stage':'interpreter_host','host':'example.invalid','token':'SECRET'},
                    {'stage':'SECRET','host':'example.invalid'},
                    {'stage':'interpreter_host','host':'https://example.invalid/?SECRET'}):
            runner.observe_stderr(b'TARJAMA_INTERPRETER_HOST='+json.dumps(obj).encode())
        self.assertEqual(runner.interpreter_hosts,[])

    def valid_args(self):
        return ["--ignore-config", "--no-playlist", "--no-cache-dir", "--no-progress",
                "--no-warnings", "--no-exec", "--socket-timeout", "20", "--retries", "2",
                "--fragment-retries", "2", "--max-filesize", "1G", "--match-filters",
                "duration <= 10800 & !is_live", "--proxy", runner.PROXY, "--js-runtimes", "node",
                "--downloader", "native", "--fixup", "never", "--ffmpeg-location", "/nonexistent",
                "--format", "bv*[height<=1080][protocol=https]/b[height<=1080][protocol=https]",
                "--output", "/outputs/media", "--", "https://www.youtube.com/watch?v=b1MKJ5gHig0"]

    def test_wrapper_requires_token_even_when_downloader_claims_success(self):
        import yt_dlp
        output = io.StringIO()
        with patch.object(sys, "argv", ["candidate", *self.valid_args()]):
            with patch.object(yt_dlp, "main", return_value=None) as download:
                with contextlib.redirect_stderr(output):
                    self.assertEqual(candidate.main(), 1)
        self.assertEqual(download.call_args.args[0][:2], ["--extractor-args", "youtube:player_client=mweb;fetch_pot=always"])
        self.assertIn('"category":"provider_required"', output.getvalue())
        self.assertFalse(Path(runner.CACHE).exists())

    def test_wrapper_discards_exception_stdout_stderr_and_free_category(self):
        import yt_dlp
        output = io.StringIO()
        def fail(args):
            print("synthetic-secret-token")
            print("https://example.invalid/?synthetic-secret", file=sys.stderr)
            raise runner.ProviderFailure("synthetic-secret")
        with patch.object(sys, "argv", ["candidate", *self.valid_args()]):
            with patch.object(yt_dlp, "main", side_effect=fail):
                with contextlib.redirect_stdout(output), contextlib.redirect_stderr(output):
                    self.assertEqual(candidate.main(), 1)
        self.assertNotIn("synthetic-secret", output.getvalue())
        self.assertIn('"category":"candidate_failed"', output.getvalue())

    def test_wrapper_supplies_synthetic_token_without_logging_it(self):
        import yt_dlp
        from yt_dlp.plugins import load_all_plugins
        from yt_dlp.extractor.youtube import YoutubeIE
        if "yt_dlp_plugins.extractor.getpot_tarjama" not in sys.modules:
            load_all_plugins()
        from yt_dlp_plugins.extractor.getpot_tarjama import state
        output = io.StringIO()
        def download(args):
            state.update(provider_availability_checked=True,provider_available=True, provider_invoked=True, token_nonempty=True)
            self.assertEqual(YoutubeIE._fetch_po_token(None, "mweb", context="gvs"), "synthetic-secret-token")
        with patch.object(sys, "argv", ["candidate", *self.valid_args()]):
            with patch.object(YoutubeIE, "_fetch_po_token", return_value="synthetic-secret-token"):
                with patch.object(yt_dlp, "main", side_effect=download):
                    with contextlib.redirect_stderr(output):
                        self.assertEqual(candidate.main(), 0)
        self.assertNotIn("synthetic-secret", output.getvalue())
        self.assertIn('"token_supplied":true', output.getvalue())
        self.assertIn('"category":"success"', output.getvalue())

    def test_transport_rejected_before_process_start(self):
        for changes in ({"request_proxy": None}, {"request_proxy": "http://other:80"},
                        {"request_verify_tls": False}, {"request_source_address": "127.0.0.1"},
                        {"internal_client_name": "web"}):
            with patch.object(runner, "run_child") as child:
                with self.assertRaises(runner.ProviderFailure):
                    runner.generate(request(**changes), "synthetic-binding")
                child.assert_not_called()

    def test_token_response_and_proxy_arguments_without_logs(self):
        output = io.StringIO()
        with contextlib.redirect_stdout(output), contextlib.redirect_stderr(output):
            with patch.object(runner, "run_child", return_value=b'{"poToken":"synthetic-secret-token"}') as child:
                self.assertEqual(runner.generate(request(), "synthetic-binding"), "synthetic-secret-token")
        argv = child.call_args.args[0]
        self.assertEqual(argv[:4], ["/usr/local/bin/node", runner.SCRIPT, "-p", runner.PROXY])
        self.assertNotIn("synthetic", output.getvalue())

    def test_invalid_response_never_echoed(self):
        for raw in (b'secret-url?token=synthetic-secret', b'{"poToken":""}', b'{"secret":"synthetic-secret"}'):
            with patch.object(runner, "run_child", return_value=raw):
                with self.assertRaises(runner.ProviderFailure) as failure:
                    runner.generate(request(), "synthetic-binding")
                self.assertEqual(str(failure.exception), "provider_invalid_response")

    def test_raw_child_errors_and_stream_limit_are_not_exposed(self):
        for code, expected in (("import sys;print('synthetic-secret');print('synthetic-secret',file=sys.stderr);sys.exit(3)", "provider_failed"),
                               ("print('synthetic-secret'*10000)", "provider_output_limit")):
            output = io.StringIO()
            with contextlib.redirect_stdout(output), contextlib.redirect_stderr(output):
                with self.assertRaises(runner.ProviderFailure) as failure:
                    runner.run_child([sys.executable, "-c", code], max_bytes=1024)
            self.assertEqual(str(failure.exception), expected)
            self.assertEqual(output.getvalue(), "")

    def test_environment_excludes_secrets_and_cache_permissions(self):
        with patch.dict(os.environ, {"API_KEY": "synthetic-secret", "NODE_TLS_REJECT_UNAUTHORIZED": "0"}):
            data = runner.run_child([sys.executable, "-c", "import os,json;print(json.dumps(dict(os.environ)))"])
        env = json.loads(data)
        self.assertNotIn("API_KEY", env)
        self.assertNotIn("NODE_TLS_REJECT_UNAUTHORIZED", env)
        self.assertEqual(env["XDG_CACHE_HOME"], runner.CACHE)
        self.assertEqual(os.stat(runner.CACHE).st_mode & 0o777, 0o700)

    def test_timeout_kills_descendant(self):
        with tempfile.TemporaryDirectory() as folder:
            pidfile = str(Path(folder)/"pid")
            code = "import subprocess,time,pathlib; p=subprocess.Popen(['"+sys.executable+"','-c','import time;time.sleep(30)']);pathlib.Path('"+pidfile+"').write_text(str(p.pid));time.sleep(30)"
            with self.assertRaises(runner.ProviderFailure) as failure:
                runner.run_child([sys.executable, "-c", code], timeout=0.5)
            self.assertEqual(str(failure.exception), "provider_timeout")
            pid = int(Path(pidfile).read_text())
            for _ in range(30):
                path = Path(f"/proc/{pid}/stat")
                if not path.exists() or path.read_text().split()[2] == "Z":
                    break
                time.sleep(0.01)
            else:
                self.fail("descendant still running")

    def test_cancel_kills_descendant(self):
        with tempfile.TemporaryDirectory() as folder:
            pidfile = str(Path(folder)/"pid")
            childcode = "import pathlib,os,time;pathlib.Path('"+pidfile+"').write_text(str(os.getpid()));time.sleep(30)"
            code = "import sys,signal;sys.path.insert(0,'/app/bgutil-candidate');import runner;signal.signal(signal.SIGTERM,lambda *_:(_ for _ in ()).throw(KeyboardInterrupt()));runner.run_child([sys.executable,'-c',"+repr(childcode)+"])"
            parent = subprocess.Popen([sys.executable, "-c", code], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
            try:
                for _ in range(100):
                    if Path(pidfile).exists():
                        break
                    time.sleep(0.02)
                self.assertTrue(Path(pidfile).exists())
                pid = int(Path(pidfile).read_text())
                parent.send_signal(signal.SIGTERM)
                parent.wait(timeout=3)
                for _ in range(30):
                    path = Path(f"/proc/{pid}/stat")
                    if not path.exists() or path.read_text().split()[2] == "Z":
                        break
                    time.sleep(0.01)
                else:
                    self.fail("descendant still running")
            finally:
                if parent.poll() is None:
                    parent.kill()
                    parent.wait()

    def test_actual_plugin_director_with_synthetic_token(self):
        import yt_dlp
        from yt_dlp.plugins import load_all_plugins
        from yt_dlp.extractor.youtube.pot.provider import PoTokenRequest, PoTokenContext
        if "yt_dlp_plugins.extractor.getpot_tarjama" not in sys.modules:
            load_all_plugins()
        from yt_dlp_plugins.extractor.getpot_tarjama import state
        with yt_dlp.YoutubeDL({"quiet": True, "proxy": runner.PROXY}) as ydl:
            ie = ydl.get_info_extractor("Youtube")
            from yt_dlp.extractor.youtube._video import initialize_pot_director
            ie._pot_director = initialize_pot_director(ie)
            req = PoTokenRequest(context=PoTokenContext.GVS, internal_client_name="mweb",
                                 innertube_context={"client": {"clientName": "MWEB"}}, video_id="b1MKJ5gHig0",
                                 _gvs_bind_to_video_id=True, request_proxy=runner.PROXY)
            def fake_child(argv, **kwargs):
                return b"2.0.0\n" if argv[-1] == "--version" else b'{"poToken":"c3ludGhldGljLXRva2Vu"}'
            with patch.object(runner, "run_child", side_effect=fake_child), patch("yt_dlp_plugins.extractor.getpot_tarjama.run_child", side_effect=fake_child):
                token = ie._pot_director.get_po_token(req)
            self.assertEqual(token, "c3ludGhldGljLXRva2Vu")
            self.assertTrue(state["provider_available"])
            self.assertTrue(state["provider_invoked"])

    def test_pinned_script_version_and_no_other_provider_files(self):
        self.assertEqual(runner.run_child(["/usr/local/bin/node", runner.SCRIPT, "--version"]).strip(), b"2.0.0")
        from yt_dlp_plugins.extractor import getpot_tarjama
        folder = Path(getpot_tarjama.__file__).parent
        self.assertEqual(sorted(p.name for p in folder.glob("getpot*.py")), ["getpot_bgutil.py", "getpot_tarjama.py"])

    def test_wrapper_failures_cleanup_cache_without_raw_output(self):
        output = io.StringIO()
        with patch.object(sys, "argv", ["candidate", "--verbose", "synthetic-secret"]):
            with contextlib.redirect_stderr(output):
                self.assertEqual(candidate.main(), 1)
        self.assertNotIn("synthetic-secret", output.getvalue())
        self.assertIn("arguments_invalid", output.getvalue())
        self.assertFalse(Path(runner.CACHE).exists())


if __name__ == "__main__":
    unittest.main()
