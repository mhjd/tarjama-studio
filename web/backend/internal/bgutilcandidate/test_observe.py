import contextlib
import io
import json
from pathlib import Path
import subprocess
import sys
import unittest
from unittest.mock import patch

import observe
import runner


class ObservationTest(unittest.TestCase):
    def test_observation_transport_scope_with_synthetic_adapter(self):
        script = '''import axios from '/app/bgutil/server/node_modules/axios/index.js';
import {fetchChallenge} from '/app/bgutil/server/observe-host.mjs';
let calls=0;
axios.defaults.adapter=async config=> {
 calls++;
 if(config.proxy!==false || config.maxRedirects!==0 || config.timeout!==8000 ||
 config.maxContentLength!==2097152 || config.maxBodyLength!==65536 ||
 await config.httpsAgent.getProxyForUrl(config.url)!=='http://127.0.0.1:18080') throw new Error('Bad transport');
 return {data:'{}',status:200,headers:{},config};
};
await fetchChallenge('https://www.youtube.com');
await fetchChallenge('https://www.youtube.com/youtubei/v1/att/get?prettyPrint=false',{method:'POST',body:'{}'});
for(const url of ['https://www.google.com/sorry','https://jnn-pa.googleapis.com','https://example.invalid/script','https://www.youtube.com/watch?v=synthetic','http://www.youtube.com','https://127.0.0.1']) {
 let rejected=false;
 try {await fetchChallenge(url);} catch {rejected=true;}
 if(!rejected) throw new Error('Unexpected request accepted');
}
if(calls!==2) throw new Error('Extra transport invocation');
console.log(JSON.stringify({calls}));'''
        child=subprocess.run(['/usr/local/bin/node','--input-type=module','-e',script],capture_output=True,timeout=10,env=runner.environment())
        self.assertEqual(child.returncode,0)
        self.assertEqual(json.loads(child.stdout),{'calls':2})
        self.assertEqual(child.stderr,b'')

    def test_real_compiled_challenge_stops_before_interpreter_request(self):
        script = '''import {observeChallenge} from '/app/bgutil/server/observe-host.mjs';
let calls=0;
const challenge={program:'SYNTHETIC_SECRET',globalName:'synthetic',interpreterHash:'synthetic',
 interpreterUrl:{privateDoNotAccessOrElseTrustedResourceUrlWrappedValue:'//EXAMPLE.invalid/script?SYNTHETIC_SECRET'}};
await observeChallenge(async (url) => {
 calls++;
 if(url!=='https://www.youtube.com') throw new Error('Unexpected request');
 return {text:async()=> 'ytcfg.set({"EVENT_ID":"SYNTHETIC_SECRET"}); window.ytAtN('+JSON.stringify({R:{bgChallenge:challenge}})+');'};
});
console.log(JSON.stringify({calls}));'''
        child = subprocess.run(['/usr/local/bin/node', '--input-type=module', '-e', script],
                               capture_output=True, timeout=10, env=runner.environment())
        self.assertEqual(child.returncode, 0)
        self.assertEqual(json.loads(child.stdout), {'calls': 1})
        self.assertNotIn(b'SYNTHETIC_SECRET', child.stdout + child.stderr)
        self.assertEqual(child.stderr.count(b'TARJAMA_INTERPRETER_HOST='), 1)
        self.assertIn(b'"host":"example.invalid"', child.stderr)

    def test_real_compiled_normal_provider_observation_is_esm_compatible(self):
        script = '''import {SessionManager} from '/app/bgutil/server/build/session_manager.js';
let calls=0;
const challenge={program:'SYNTHETIC_SECRET',globalName:'synthetic',interpreterHash:'synthetic',
 interpreterUrl:{privateDoNotAccessOrElseTrustedResourceUrlWrappedValue:'//example.invalid/script?SYNTHETIC_SECRET'}};
const manager=new SessionManager(false,{});
await manager.getDescrambledChallenge({fetch:async (url)=> {
 calls++;
 return {text:async()=>calls===1 ? 'ytcfg.set({"EVENT_ID":"synthetic"}); window.ytAtN('+JSON.stringify({R:{bgChallenge:challenge}})+');' : 'globalThis.SYNTHETIC_EXECUTION=true'};
},globalObj:globalThis});
if(globalThis.SYNTHETIC_EXECUTION) throw new Error('Interpreter evaluated');
console.log(JSON.stringify({calls}));'''
        child = subprocess.run(['/usr/local/bin/node', '--input-type=module', '-e', script],
                               capture_output=True, timeout=10, env=runner.environment())
        self.assertEqual(child.returncode, 0)
        self.assertEqual(json.loads(child.stdout), {'calls': 2})
        self.assertIn(b'"host":"example.invalid"', child.stderr)
        self.assertNotIn(b'SYNTHETIC_SECRET', child.stdout + child.stderr)

    def test_observation_artifact_and_missing_host_failure(self):
        output=Path('/outputs/observation.json')
        def fake_child(*args, **kwargs):
            self.assertEqual(args[0][:5],['/usr/bin/prlimit','--fsize=1073741824','--cpu=14400','--nofile=128','--'])
            runner.interpreter_hosts.append('example.invalid')
            return b''
        try:
            with patch.object(sys,'argv',['observe']):
                with patch.object(observe,'run_child',side_effect=fake_child):
                    self.assertEqual(observe.main(),0)
            data=json.loads(output.read_text())
            self.assertEqual(data['outcome'],'observed')
            self.assertEqual(data['interpreter_host'],'example.invalid')
            self.assertEqual(output.stat().st_mode & 0o777,0o600)
            self.assertLess(output.stat().st_size,4096)
            output.unlink()
            error=io.StringIO()
            with patch.object(sys,'argv',['observe']),patch.object(observe,'run_child',return_value=b'SYNTHETIC_SECRET'),contextlib.redirect_stderr(error):
                self.assertEqual(observe.main(),1)
            self.assertNotIn('SYNTHETIC_SECRET',error.getvalue())
            self.assertFalse(output.exists())
            self.assertFalse(Path(runner.CACHE).exists())
        finally:
            output.unlink(missing_ok=True)

    def test_observation_refuses_free_arguments_before_child(self):
        error=io.StringIO()
        with patch.object(sys,'argv',['observe','--proxy','SYNTHETIC_SECRET']),patch.object(observe,'run_child') as child,contextlib.redirect_stderr(error):
            self.assertEqual(observe.main(),1)
        child.assert_not_called()
        self.assertNotIn('SYNTHETIC_SECRET',error.getvalue())


if __name__ == '__main__':
    unittest.main()
