import contextlib
import hashlib
import io
import json
from pathlib import Path
import socket
import subprocess
import sys
import time
import unittest

import collector
import runner

CLIENT = Path('/app/bgutil/server/interpreter-client.cjs')


@unittest.skipUnless(CLIENT.exists(), 'Separate interpreter-client image only')
class InterpreterClientTests(unittest.TestCase):
    def node(self, script):
        child = subprocess.run(['/usr/local/bin/node', '-e', script], capture_output=True, timeout=15, env=runner.environment())
        self.assertEqual(child.returncode, 0, 'Node synthetic test failed')
        self.assertNotIn(b'SYNTHETIC_SECRET', child.stdout + child.stderr)
        return child

    def test_injected_transport_matrix_and_absolute_deadline(self):
        self.node(r'''
const assert=require('node:assert/strict');
const {EventEmitter}=require('node:events');
const c=require('/app/bgutil/server/interpreter-client.cjs');
assert.equal(c.DEADLINE_MS,12000);
const scenarios=[
 ['ok',200,'application/javascript','/* SYNTHETIC_SECRET */','success'],
 ['denied',403,'application/json','{"error":"denied"}','denied'],
 ['quota',403,'application/json','{"error":"quota"}','quota'],
 ['channel',502,'application/json','{"error":"channel_unavailable"}','channel_unavailable'],
 ['bad_request',400,'application/json','{"error":"invalid_request"}','invalid_request'],
 ['wrong_error_status',400,'application/json','{"error":"quota"}','invalid_response'],
 ['redirect',302,'application/javascript','SYNTHETIC_SECRET','invalid_response'],
 ['status',503,'application/json','{"error":"timeout"}','invalid_response'],
 ['html',200,'text/html','SYNTHETIC_SECRET','mime_denied'],
 ['unknown_error',403,'application/json','{"error":"SYNTHETIC_SECRET"}','invalid_response'],
 ['error_extra',403,'application/json','{"error":"denied","url":"SYNTHETIC_SECRET"}','invalid_response'],
 ['error_duplicate',403,'application/json','{"error":"denied","error":"quota"}','invalid_response'],
 ['oversize',200,'application/javascript','x','too_large'],
 ['chunk_oversize',200,'application/javascript','SYNTHETIC_SECRET','too_large'],
 ['compression',200,'application/javascript','x','invalid_response'],
 ['chunked',200,'application/javascript','x','invalid_response'],
 ['duplicate_header',200,'application/javascript','x','invalid_response'],
 ['truncated',200,'application/javascript','x','invalid_response'],
 ['utf8',200,'application/javascript',Buffer.from([255]),'invalid_response'],
 ['empty',200,'application/javascript','','invalid_response'],
 ['reset',200,'application/javascript','x','transport_failed'],
 ['slow',200,'application/javascript','x','client_timeout'],
];
(async()=>{
 for(const [name,status,mime,text,expected] of scenarios){
  let calls=0,destroyed=false,interval;
  const body=Buffer.from(text);
  const transport=(options,callback)=>{
   calls++;
   assert.equal(options.hostname,'127.0.0.1');assert.equal(options.port,18080);
   assert.equal(options.path,'/interpreter');assert.equal(options.method,'POST');
   assert.equal(options.agent,false);assert.equal(options.maxHeaderSize,8192);
   assert.deepEqual(Object.keys(options.headers).sort(),['Connection','Content-Length','Content-Type','Host']);
   assert.equal(options.headers.Connection,'close');
   const req=new EventEmitter();
   req.destroy=()=>{destroyed=true;clearInterval(interval)};
   req.end=data=>{
    assert.equal(data.length,options.headers['Content-Length']);
    assert.deepEqual(Object.keys(JSON.parse(data)),['url']);
    queueMicrotask(()=>{
     const response=new EventEmitter();response.destroy=()=>{};
     response.statusCode=status;
     response.headers={'content-length':String(body.length),'content-type':mime};
     if(name==='oversize')response.headers['content-length']=String(c.LIMIT+1);
     if(name==='chunk_oversize')response.headers['content-length']='1';
     if(name==='truncated')response.headers['content-length']='2';
     if(name==='compression')response.headers['content-encoding']='gzip';
     if(name==='chunked')response.headers['transfer-encoding']='chunked';
     response.rawHeaders=['Content-Length',response.headers['content-length'],'Content-Type',mime];
     if(name==='duplicate_header')response.rawHeaders.push('Content-Type',mime);
     callback(response);
     if(name==='reset')response.emit('error',new Error('SYNTHETIC_SECRET'));
     else if(name==='slow')interval=setInterval(()=>response.emit('data',Buffer.alloc(0)),5);
     else {response.emit('data',body);response.emit('end')}
    });
   };return req;
  };
  const started=Date.now();
  try {const result=await c.fetchInterpreter('https://www.google.com/js/th/SYNTHETIC_SECRET.js',transport,40);
       assert.equal(expected,'success');assert.equal(result,text)}
  catch(e){assert.equal(e.message,'interpreter_'+expected)}
  assert.equal(calls,1);assert.equal(destroyed,true);
  if(name==='slow')assert(Date.now()-started<1000);
 }
 let calls=0;
 for(const url of ['https://www.google.com/sorry','https://www.google.com/js/bg/a.js',
 'https://www.google.com/js/th/a.js?','https://www.google.com/js/th/a.js#','https://www.google.com/js/th/%61.js',
 'https://www.google.com/js/th/../a.js','https://www.google.com:443/js/th/a.js',
 'https://www.google.com.invalid/js/th/a.js','https://user@www.google.com/js/th/a.js',
 'https://www.google.com/js/th/a/b.js','https://www.google.com/js/th/.js',
 'https://www.google.com/js/th/'+ 'a'.repeat(257)+'.js']){
  await assert.rejects(c.fetchInterpreter(url,()=>{calls++;throw new Error('SYNTHETIC_SECRET')}),/interpreter_denied/);
 }
 assert.equal(calls,0);
 assert(c.validUrl('https://www.google.com/js/th/a.js'));
 assert(c.validUrl('https://www.google.com/js/th/'+ 'a'.repeat(256)+'.js'));
 await assert.rejects(c.fetchInterpreter('https://www.google.com/js/th/a.js',()=>{throw new Error('SYNTHETIC_SECRET')}),/interpreter_transport_failed/);
})();
''')

    def test_admin_fixture_compiled_path_quota_and_no_fallback(self):
        fixture = '/app/bgutil-candidate/fixtures/services/interpreter-channel/client_fixture.py'
        server = subprocess.Popen([sys.executable, fixture], stdout=subprocess.PIPE, stderr=subprocess.PIPE,
                                  env=runner.environment(), start_new_session=True)
        try:
            for _ in range(100):
                try:
                    with socket.create_connection(('127.0.0.1', 18080), .05): break
                except OSError:
                    self.assertIsNone(server.poll());time.sleep(.025)
            else: self.fail('Fixture did not become ready')
            child=self.node(r'''
(async()=>{
 const assert=require('node:assert/strict');
 const {SessionManager}=await import('/app/bgutil/server/build/session_manager.js');
 const c=require('/app/bgutil/server/interpreter-client.cjs');
 const challenge={program:'SYNTHETIC_SECRET',globalName:'synthetic',interpreterHash:'synthetic',
 interpreterUrl:{privateDoNotAccessOrElseTrustedResourceUrlWrappedValue:'//www.google.com/js/th/SYNTHETIC.js'}};
 let calls=0;
 const manager=new SessionManager(false,{});
 const result=await manager.getDescrambledChallenge({globalObj:globalThis,fetch:async url=>{
  calls++;assert.equal(url,'https://www.youtube.com');
  return {text:async()=> 'ytcfg.set({"EVENT_ID":"synthetic"}); window.ytAtN('+JSON.stringify({R:{bgChallenge:challenge}})+');'};
 }});
 assert.equal(calls,1);
 assert.equal(result.interpreterJavascript.privateDoNotAccessOrElseSafeScriptWrappedValue,'/* synthetic interpreter fixture; no execution */');
 await c.fetchInterpreter('https://www.google.com/js/th/SYNTHETIC.js');
 await assert.rejects(c.fetchInterpreter('https://www.google.com/js/th/SYNTHETIC.js'),/interpreter_quota/);
 await assert.rejects(c.fetchInterpreter('https://www.google.com/sorry'),/interpreter_denied/);
 let denied=0;
 try {await manager.getDescrambledChallenge({globalObj:globalThis,fetch:async url=>{
  denied++;assert.equal(url,'https://www.youtube.com');
  const bad={...challenge,interpreterUrl:{privateDoNotAccessOrElseTrustedResourceUrlWrappedValue:'//www.google.com/sorry'}};
  return {text:async()=> 'ytcfg.set({"EVENT_ID":"synthetic"}); window.ytAtN('+JSON.stringify({R:{bgChallenge:bad}})+');'};
 }});assert.fail('Must reject');} catch(e){assert.notEqual(e.code,'ERR_ASSERTION');}
 assert.equal(denied,1);
})();
''')
            runner.interpreter_fetches.clear();runner.observe_stderr(child.stderr)
            self.assertEqual([x['category'] for x in runner.interpreter_fetches],['success','success','quota','denied'])
            # Real child capture -> wrapper -> collector on the fixture's quota failure.
            from test_candidate import CandidateTest
            script="""import sys
sys.path.insert(0,'/app/bgutil-candidate')
import main as wrapper,runner,yt_dlp
from unittest.mock import patch
from yt_dlp.plugins import load_all_plugins
load_all_plugins()
from yt_dlp_plugins.extractor.getpot_tarjama import state
def fake(args):
 state.update(provider_availability_checked=True,provider_available=True,provider_invoked=True)
 runner.run_child(['/usr/local/bin/node','-e',"require('/app/bgutil/server/interpreter-client.cjs').fetchInterpreter('https://www.google.com/js/th/SYNTHETIC.js').catch(()=>process.exitCode=1)"])
with patch.object(yt_dlp,'main',side_effect=fake):sys.exit(wrapper.main())
"""
            code,raw=collector.collect([sys.executable,'-c',script,*CandidateTest().valid_args()],timeout=15)
            output=io.StringIO()
            with contextlib.redirect_stderr(output):self.assertEqual(collector.finish(code,raw,None),1)
            report=json.loads(output.getvalue())
            self.assertEqual(report['category'],'provider_failed')
            self.assertEqual(report['diagnostic_version'],4)
            self.assertEqual(report['interpreter_fetches'],[{'outcome':'failed','category':'quota'}])
            self.assertNotIn('SYNTHETIC',output.getvalue())
            with socket.create_connection(('127.0.0.1',18080),1) as sock:
                sock.sendall(b'CONNECT www.google.com:443 HTTP/1.1\r\nHost: www.google.com:443\r\n\r\n')
                self.assertIn(b'403',sock.recv(2048))
        finally:
            server.terminate();out,err=server.communicate(timeout=3)
            self.assertNotIn(b'SYNTHETIC_SECRET',out+err)

    def test_patch_is_fail_closed_and_direct_fetch_removed(self):
        source=Path('/app/bgutil/server/build/session_manager.js').read_text()
        self.assertIn('fetchInterpreter',source)
        self.assertNotIn('interpreterJSResponse',source)
        self.assertLess(source.index('observeInterpreterHost'),source.index('fetchInterpreter'))
        # The replacement patch must reject a changed or already patched source.
        self.node(r'''
const fs=require('node:fs'),vm=require('node:vm'),assert=require('node:assert/strict');
const patch=fs.readFileSync('/app/bgutil-candidate/patch-interpreter-client.cjs','utf8');
for(const source of ['upstream changed',fs.readFileSync('/app/bgutil/server/build/session_manager.js','utf8')]){
 let written=false;
 const fakeFs={readFileSync:()=>source,writeFileSync:()=>{written=true}};
 assert.throws(()=>vm.runInNewContext(patch,{require:()=>fakeFs}),/Pinned interpreter fetch mismatch/);
 assert.equal(written,false);
}
''')

    def test_fetch_diagnostic_closed_schema_and_collector_failure(self):
        runner.interpreter_fetches.clear()
        for event in ({'outcome':'failed','category':'SYNTHETIC_SECRET'},
                      {'outcome':'success','category':'quota'}, {'outcome':'failed','category':'denied','url':'SYNTHETIC_SECRET'}):
            runner.observe_stderr(b'TARJAMA_INTERPRETER_FETCH='+json.dumps(event).encode())
        runner.observe_stderr(b'TARJAMA_INTERPRETER_FETCH={"outcome":"failed","category":"denied","category":"quota"}')
        self.assertEqual(runner.interpreter_fetches,[])
        event={'outcome':'failed','category':'channel_unavailable'}
        runner.observe_stderr(b'TARJAMA_INTERPRETER_FETCH='+json.dumps(event).encode())
        self.assertEqual(runner.interpreter_fetches,[event])
        trace=collector.PREFIX+json.dumps({'category':'provider_required',**{k:False for k in collector.BOOLS},
                                         'interpreter_fetches':[event],'yt_dlp_exit_code':None,'terminal_stage':'provider_invocation',
                                         'http_status':'unknown','host_family':'unknown','redirection':'unknown'}).encode()
        output=io.StringIO()
        with contextlib.redirect_stderr(output):self.assertEqual(collector.finish(1,trace,None),1)
        report=json.loads(output.getvalue())
        self.assertEqual(report['diagnostic_version'],4)
        self.assertEqual(report['interpreter_fetches'],[event])
        self.assertEqual(report['outcome'],'failed')
        with self.assertRaises(ValueError):collector.sanitize(trace.replace(b'channel_unavailable',b'SYNTHETIC_SECRET'))

    def test_fixture_provenance_hashes(self):
        root=Path('/app/bgutil-candidate/fixtures/services')
        expected={'interpreter-fetch/fetcher.py':'1bb71cf099880dff1ba27c0d07a04e89abe88eb177df1f2de3579285ff1f25f3',
                  'interpreter-channel/client_fixture.py':'676a45b29635923a03624b3c082a413024f9c64746d951bb435ab9c13d9d3522',
                  'interpreter-channel/facade.py':'48b97a5c74b6a6f2e5aa910359e6f2f2b8582cbf2dc627c0d9a920eb9358f718'}
        for name,digest in expected.items():self.assertEqual(hashlib.sha256((root/name).read_bytes()).hexdigest(),digest)
