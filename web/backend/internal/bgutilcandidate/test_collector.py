import contextlib,io,json,tempfile,unittest
from pathlib import Path
import collector
import os,signal,subprocess,sys,time
from unittest.mock import patch

class CollectorTests(unittest.TestCase):
    def trace(self,**overrides):
        d={'category':'success',**{k:True for k in collector.BOOLS},'yt_dlp_exit_code':0,'terminal_stage':'completed','http_status':'unknown','host_family':'unknown','redirection':'unknown'};d.update(overrides)
        return collector.PREFIX+json.dumps(d).encode()
    def test_success_and_bounded_artifact(self):
        with tempfile.TemporaryDirectory() as d:
            p=Path(d)/'diagnostic.json'
            (Path(d)/'media').write_bytes(b'synthetic media')
            self.assertEqual(collector.finish(0,b'SECRET_TOKEN\n'+self.trace(),p),0)
            self.assertNotIn('SECRET',p.read_text());self.assertLess(p.stat().st_size,1024)
    def test_failure_preserves_failure_without_raw_text(self):
        s=io.StringIO()
        with contextlib.redirect_stderr(s):
            self.assertEqual(collector.finish(1,self.trace(category='provider_failed')+b'\nSECRET_URL',None),1)
        self.assertNotIn('SECRET',s.getvalue());self.assertIn('provider_failed',s.getvalue())
    def test_success_without_token_fails(self):
        with contextlib.redirect_stderr(io.StringIO()):
            self.assertEqual(collector.finish(0,self.trace(token_supplied=False),None),1)
    def test_spoofed_schema_and_missing_or_duplicate_trace_rejected(self):
        for raw in [b'SECRET',self.trace()+b'\n'+self.trace(),self.trace(provider_invoked='SECRET'),
                    self.trace(token='SECRET'),self.trace(category='SECRET'),b'x'*65537]:
            s=io.StringIO()
            with contextlib.redirect_stderr(s):self.assertEqual(collector.finish(0,raw,None),1)
            self.assertNotIn('SECRET',s.getvalue());self.assertIn('diagnostic_invalid',s.getvalue())
    def test_symlink_output_not_followed(self):
        with tempfile.TemporaryDirectory() as d:
            (Path(d)/'media').write_bytes(b'synthetic media')
            target=Path(d)/'target';target.write_text('unchanged');p=Path(d)/'diagnostic.json';p.symlink_to(target)
            with self.assertRaises(OSError):collector.finish(0,self.trace(),p)
            self.assertEqual(target.read_text(),'unchanged')

    def test_host_schema_and_duplicate_fields(self):
        report = collector.sanitize(self.trace(interpreter_hosts=['example.invalid']))
        self.assertEqual(report['interpreter_hosts'], ['example.invalid'])
        for hosts in ([], ['localhost'], ['127.0.0.1'], ['https://example.invalid/SECRET'], ['example.invalid:443'], ['a.invalid']*5):
            with self.assertRaises(ValueError):
                collector.sanitize(self.trace(interpreter_hosts=hosts))
        with self.assertRaises(ValueError):
            collector.sanitize(collector.PREFIX+b'{"category":"success","category":"candidate_failed"}')

    def test_real_wrapper_to_collector_success_and_failure(self):
        from test_candidate import CandidateTest
        args=CandidateTest().valid_args()
        # Actual embedded wrapper and actual subprocess capture, with only the
        # downloader replaced by a local synthetic implementation. No network.
        script = '''import sys,os
sys.path.insert(0, '/app/bgutil-candidate')
import main as wrapper, yt_dlp
from unittest.mock import patch
from yt_dlp.plugins import load_all_plugins
from yt_dlp.extractor.youtube import YoutubeIE
load_all_plugins()
from yt_dlp_plugins.extractor.getpot_tarjama import state
def fake(args):
    state.update(provider_availability_checked=True,provider_available=True,provider_invoked=True,token_nonempty=True)
    assert YoutubeIE._fetch_po_token(None,'mweb',context='gvs') == 'SYNTHETIC_SECRET'
    print('SYNTHETIC_SECRET')
    print('https://example.invalid/?SYNTHETIC_SECRET',file=sys.stderr)
    open(os.environ.get('UNUSED','/tmp/synthetic-media'),'wb').write(b'synthetic media')
with patch.object(YoutubeIE,'_fetch_po_token',return_value='SYNTHETIC_SECRET'):
    with patch.object(yt_dlp,'main',side_effect=fake):
        sys.exit(wrapper.main())
'''
        code,raw=collector.collect([sys.executable,'-c',script,*args],timeout=10)
        self.assertEqual(code,0)
        self.assertNotIn(b'SYNTHETIC_SECRET',raw)
        with tempfile.TemporaryDirectory() as d:
            (Path(d)/'media').write_bytes(Path('/tmp/synthetic-media').read_bytes())
            p=Path(d)/'diagnostic.json'
            self.assertEqual(collector.finish(code,raw,p),0)
            self.assertEqual(json.loads(p.read_text())['outcome'],'success')
        Path('/tmp/synthetic-media').unlink()
        code,raw=collector.collect([sys.executable,'/app/download-diagnostic/main.py','--verbose','SYNTHETIC_SECRET'],timeout=10)
        self.assertNotEqual(code,0)
        output=io.StringIO()
        with contextlib.redirect_stderr(output):
            self.assertEqual(collector.finish(code,raw,None),1)
        self.assertIn('arguments_invalid',output.getvalue()) # malformed arguments cannot succeed
        self.assertNotIn('SYNTHETIC_SECRET',output.getvalue())

    def test_collector_limit_timeout_and_nested_cancellation(self):
        with self.assertRaises(ValueError):
            collector.collect([sys.executable,'-c',"print('SECRET'*20000)"],timeout=2)
        with self.assertRaises(TimeoutError):
            collector.collect([sys.executable,'-c','import time;time.sleep(10)'],timeout=.2)
        with tempfile.TemporaryDirectory() as d:
            pidfile=str(Path(d)/'pid')
            childcode="import os,time,pathlib;pathlib.Path("+repr(pidfile)+").write_text(str(os.getpid()));time.sleep(30)"
            wrapper="import sys,signal;sys.path.insert(0,'/app/bgutil-candidate');import runner;signal.signal(signal.SIGTERM,lambda *_:(_ for _ in ()).throw(KeyboardInterrupt()));runner.run_child([sys.executable,'-c',"+repr(childcode)+"])"
            parentcode="import sys,signal;sys.path.insert(0,'/app/bgutil-candidate');import collector;signal.signal(signal.SIGTERM,lambda *_:(_ for _ in ()).throw(KeyboardInterrupt()));collector.collect([sys.executable,'-c',"+repr(wrapper)+"])"
            parent=subprocess.Popen([sys.executable,'-c',parentcode],stdout=subprocess.DEVNULL,stderr=subprocess.DEVNULL)
            try:
                for _ in range(100):
                    if Path(pidfile).exists(): break
                    time.sleep(.02)
                self.assertTrue(Path(pidfile).exists())
                pid=int(Path(pidfile).read_text())
                parent.send_signal(signal.SIGTERM);parent.wait(timeout=4)
                for _ in range(100):
                    p=Path(f'/proc/{pid}/stat')
                    if not p.exists() or p.read_text().split()[2]=='Z': break
                    time.sleep(.01)
                else: self.fail('nested Node-equivalent process still active')
            finally:
                if parent.poll() is None: parent.kill();parent.wait()

if __name__=='__main__':unittest.main()
