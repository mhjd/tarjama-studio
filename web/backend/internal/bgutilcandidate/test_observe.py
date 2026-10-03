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

VALID_SHAPE = {'canonicality':'canonical','authority_exact':True,'prefix_expected':True,'suffix_js':True,
               'segment_count':'three','variable_length':'1_64','variable_charset':'allowed','rejection_reason':'none'}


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
 interpreterUrl:{privateDoNotAccessOrElseTrustedResourceUrlWrappedValue:'//www.google.com/js/bg/SYNTHETIC_SECRET.js'}};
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
        self.assertIn(b'"host":"www.google.com"', child.stderr)
        self.assertIn(b'"path_class":"interpreter_script_candidate"', child.stderr)
        self.assertIn(b'"grammar_id":"google_bg_js_v1"', child.stderr)
        runner.interpreter_observations.clear()
        runner.observe_stderr(child.stderr)
        self.assertEqual(len(runner.interpreter_observations),1)
        self.assertFalse(runner.interpreter_observations[0]['query_present'])

    def test_th_compiled_challenge_stops_before_interpreter_request(self):
        script = '''import {observeChallenge} from '/app/bgutil/server/observe-host.mjs';
let calls=0;
const challenge={program:'SYNTHETIC_SECRET',globalName:'synthetic',interpreterHash:'synthetic',
 interpreterUrl:{privateDoNotAccessOrElseTrustedResourceUrlWrappedValue:'//www.google.com/js/th/SYNTHETIC_SECRET.js'}};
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
        self.assertIn(b'"host":"www.google.com"', child.stderr)
        self.assertIn(b'"path_class":"other"', child.stderr)
        self.assertIn(b'"grammar_id":"google_bg_js_v1"', child.stderr)
        self.assertIn(b'"prefix_family":"google_js_th"', child.stderr)
        runner.interpreter_observations.clear()
        runner.observe_stderr(child.stderr)
        self.assertEqual(len(runner.interpreter_observations),1)
        self.assertFalse(runner.interpreter_observations[0]['query_present'])

    def test_real_compiled_normal_provider_observation_is_esm_compatible(self):
        script = '''import {SessionManager} from '/app/bgutil/server/build/session_manager.js';
let calls=0;
const challenge={program:'SYNTHETIC_SECRET',globalName:'synthetic',interpreterHash:'synthetic',
 interpreterUrl:{privateDoNotAccessOrElseTrustedResourceUrlWrappedValue:'//example.invalid/script?SYNTHETIC_SECRET'}};
const manager=new SessionManager(false,{});
try { await manager.getDescrambledChallenge({fetch:async (url)=> {
 calls++;
 return {text:async()=>calls===1 ? 'ytcfg.set({"EVENT_ID":"synthetic"}); window.ytAtN('+JSON.stringify({R:{bgChallenge:challenge}})+');' : 'globalThis.SYNTHETIC_EXECUTION=true'};
},globalObj:globalThis}); } catch {}
if(globalThis.SYNTHETIC_EXECUTION) throw new Error('Interpreter evaluated');
console.log(JSON.stringify({calls}));'''
        child = subprocess.run(['/usr/local/bin/node', '--input-type=module', '-e', script],
                               capture_output=True, timeout=10, env=runner.environment())
        self.assertEqual(child.returncode, 0)
        self.assertEqual(json.loads(child.stdout), {'calls': 1 if Path('/app/bgutil/server/interpreter-client.cjs').exists() else 2})
        self.assertIn(b'"host":"example.invalid"', child.stderr)
        self.assertNotIn(b'SYNTHETIC_SECRET', child.stdout + child.stderr)

    def test_observation_artifact_and_missing_host_failure(self):
        output=Path('/outputs/observation.json')
        def fake_child(*args, **kwargs):
            self.assertEqual(args[0][:5],['/usr/bin/prlimit','--fsize=1073741824','--cpu=14400','--nofile=128','--'])
            runner.interpreter_hosts.append('example.invalid')
            runner.interpreter_observations.append({'stage':'interpreter_host','schema_version':4,'host':'example.invalid',
                'path_class':'other','grammar_id':'google_bg_js_v1','query_present':False,'fragment_present':False,
                'prefix_family':'noncanonical', 'path_shape':dict(VALID_SHAPE,canonicality='authority_mismatch',authority_exact=False,prefix_expected=False,
                                  suffix_js=False,segment_count='unavailable',variable_length='unavailable',variable_charset='unavailable',rejection_reason='noncanonical')})
            return b''
        try:
            with patch.object(sys,'argv',['observe']):
                with patch.object(observe,'run_child',side_effect=fake_child):
                    self.assertEqual(observe.main(),0)
            data=json.loads(output.read_text())
            self.assertEqual(data['outcome'],'observed')
            self.assertEqual(data['interpreter_host'],'example.invalid')
            self.assertEqual(data['diagnostic_version'],4)
            self.assertEqual(data['path_shape']['canonicality'],'authority_mismatch')
            self.assertEqual(data['path_class'],'other')
            self.assertEqual(data['grammar_id'],'google_bg_js_v1')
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

    def test_raw_path_classification_matrix(self):
        cases=[
            ('https://www.google.com/js/bg/a.js','interpreter_script_candidate',False,False),
            ('https://www.google.com/js/bg/'+'a'*256+'.js','interpreter_script_candidate',False,False),
            ('https://www.google.com/js/bg/'+'a'*257+'.js','other',False,False),
            ('https://www.google.com/js/bg/_.js','interpreter_script_candidate',False,False),
            ('https://www.google.com/js/bg/.js','other',False,False),
            ('https://www.google.com/js/bg/a.js/more','other',False,False),
            ('https://www.google.com/sorry','anti_bot',False,False),
            ('https://www.google.com/sorry/index','anti_bot',False,False),
            ('https://www.google.com/sorryish','other',False,False),
            ('https://www.google.com/js/bg/a.js?','other',True,False),
            ('https://www.google.com/js/bg/a.js#','other',False,True),
            ('https://www.google.com/js/bg/a.js?SYNTHETIC_SECRET#SYNTHETIC_SECRET','other',True,True),
            ('https://www.google.com/js/bg/a.js#?SYNTHETIC_SECRET','other',False,True),
        ]
        invalid=[
            'http://www.google.com/js/bg/a.js','https://WWW.google.com/js/bg/a.js',
            'https://www.google.com.evil.invalid/js/bg/a.js','https://evil.invalid/js/bg/a.js',
            'https://user@www.google.com/js/bg/a.js','https://www.google.com:443/js/bg/a.js',
            'https://127.0.0.1/js/bg/a.js','https://[::1]/js/bg/a.js',
            'https://www.google.com//js/bg/a.js','https://www.google.com/js//bg/a.js',
            'https://www.google.com/js/bg/../bg/a.js','https://www.google.com/js/bg/./a.js',
            'https://www.google.com/js/bg/%61.js','https://www.google.com/js/bg/%2561.js',
            'https://www.google.com/js/bg/a\\.js','https://www.google.com/js/bg/é.js',
            'https://www.google.com/js/bg/a.js\n','https://www.google.com/js/bg/a .js',
            ' https://www.google.com/js/bg/a.js',
        ]
        cases.extend((url,'other',False,False) for url in invalid)
        script="const p=require('/app/bgutil/server/interpreter-host.cjs');const cases="+json.dumps(cases)+";console.log(JSON.stringify(cases.map(([url])=>p.interpreterPathClass(url))));"
        raw=runner.run_child(['/usr/local/bin/node','-e',script])
        results=json.loads(raw)
        for (_,expected,query,fragment),result in zip(cases,results):
            self.assertEqual(result,{'path_class':expected,'grammar_id':'google_bg_js_v1','query_present':query,'fragment_present':fragment})
        self.assertNotIn(b'SYNTHETIC_SECRET',raw)

    def test_schema_parser_rejects_extra_wrong_and_duplicate_fields(self):
        base={'stage':'interpreter_host','schema_version':4,'host':'www.google.com','path_class':'interpreter_script_candidate',
              'grammar_id':'google_bg_js_v1','query_present':False,'fragment_present':False,'prefix_family':'google_js_bg','path_shape':VALID_SHAPE}
        invalid=[dict(base,path='SYNTHETIC_SECRET'),dict(base,schema_version=True),dict(base,grammar_id='SYNTHETIC_SECRET'),
                 dict(base,path_class='SYNTHETIC_SECRET'),dict(base,query_present='false'),dict(base,fragment_present=0),
                 dict(base,query_present=True),dict(base,host='example.invalid'),
                 dict(base,path_shape=dict(VALID_SHAPE,rejection_reason='variable_charset'))]
        runner.interpreter_observations.clear()
        for record in invalid:
            runner.observe_stderr(b'TARJAMA_INTERPRETER_HOST='+json.dumps(record).encode())
        raw=json.dumps(base).encode()
        runner.observe_stderr(b'TARJAMA_INTERPRETER_HOST='+raw[:-1]+b',"host":"www.google.com"}')
        self.assertEqual(runner.interpreter_observations,[])
        runner.observe_stderr(b'TARJAMA_INTERPRETER_HOST='+raw)
        self.assertEqual(runner.interpreter_observations,[base])

    def test_structural_reasons_without_variable_path(self):
        cases=[
            ('https://www.google.com/js/bg/SYNTHETIC_SECRET.js','none','canonical','three','1_64','allowed'),
            ('https://www.google.com/other/SYNTHETIC_SECRET.js','prefix_mismatch','canonical','two','unavailable','unavailable'),
            ('https://www.google.com/js/bg/SYNTHETIC_SECRET','suffix_mismatch','canonical','three','1_64','allowed'),
            ('https://www.google.com/js/bg/a.b.js','variable_charset','canonical','three','1_64','disallowed'),
            ('https://www.google.com/js/bg/'+'a'*257+'.js','variable_too_long','canonical','three','257_1024','allowed'),
            ('https://www.google.com/js/bg/'+'a'*1025+'.js','variable_too_long','canonical','three','over_1024','allowed'),
            ('https://www.google.com/js/bg/.js','variable_empty','canonical','three','empty','empty'),
            ('https://www.google.com/js/bg/a/more.js','segment_count','canonical','four','unavailable','unavailable'),
            ('https://www.google.com/js/bg/a/b/c.js','segment_count','canonical','five_or_more','unavailable','unavailable'),
            ('https://www.google.com/js/bg/../bg/a.js','noncanonical','dot_segment','five_or_more','unavailable','unavailable'),
            ('https://www.google.com/js//bg/a.js','noncanonical','repeated_slash','three','unavailable','unavailable'),
            ('https://www.google.com/js/bg/%61.js','noncanonical','encoded','three','1_64','disallowed'),
            ('https://www.google.com/js/bg/a.js?','noncanonical','query_or_fragment','three','1_64','allowed'),
            ('https://www.google.com/js/bg/a.js#','noncanonical','query_or_fragment','three','1_64','allowed'),
            ('https://www.google.com/js/bg/a\\.js','noncanonical','backslash','three','1_64','disallowed'),
            ('https://www.google.com/js/bg/a\n.js','noncanonical','non_ascii_or_space','three','1_64','disallowed'),
            ('https://www.google.com:443/js/bg/a.js','noncanonical','authority_mismatch','unavailable','unavailable','unavailable'),
            ('https://www.google.com/sorry/index','anti_bot','canonical','two','unavailable','unavailable'),
        ]
        script="const p=require('/app/bgutil/server/interpreter-host.cjs');const cases="+json.dumps(cases)+";console.log(JSON.stringify(cases.map(([url])=>p.describePath(url))));"
        raw=runner.run_child(['/usr/local/bin/node','-e',script])
        from path_shape import valid_path_shape
        for (_,reason,canonicality,count,length,charset),result in zip(cases,json.loads(raw)):
            self.assertTrue(valid_path_shape(result))
            self.assertEqual((result['rejection_reason'],result['canonicality'],result['segment_count'],result['variable_length'],result['variable_charset']),
                             (reason,canonicality,count,length,charset))
        self.assertNotIn(b'SYNTHETIC_SECRET',raw)

    def test_shape_schema_refuses_free_values_and_nested_fields(self):
        from path_shape import valid_path_shape
        self.assertTrue(valid_path_shape(VALID_SHAPE))
        for invalid in (dict(VALID_SHAPE,path='SYNTHETIC_SECRET'),dict(VALID_SHAPE,canonicality='SYNTHETIC_SECRET'),
                        dict(VALID_SHAPE,variable_length=100),dict(VALID_SHAPE,suffix_js='true'),dict(VALID_SHAPE,segment_count=['three'])):
            self.assertFalse(valid_path_shape(invalid))


    def test_v4_family_and_shape_matrix(self):
        cases=[
            ('/js/th/SYNTHETIC_SECRET.js','google_js_th','1_64','allowed'),
            ('/js/th/a.js','google_js_th','1_64','allowed'),
            ('/js/th/'+'a'*256+'.js','google_js_th','65_256','allowed'),
            ('/js/th/'+'a'*257+'.js','google_js_th','257_1024','allowed'),
            ('/js/th/.js','google_js_th','empty','empty'),
            ('/js/th/a.b.js','google_js_th','1_64','disallowed'),
            ('/js/th/a/more.js','google_js_th','unavailable','unavailable'),
            ('/js/th/','google_js_th','empty','empty'),
            ('/js/bg/a.js','google_js_bg','1_64','allowed'),
            ('/js/threat/a.js','other','unavailable','unavailable'),
            ('/js/th','other','unavailable','unavailable'),
            ('/js/other/a.js','other','unavailable','unavailable'),
            ('/sorry/index','anti_bot','unavailable','unavailable'),
            ('/js/th/a.js?','noncanonical','1_64','allowed'),
            ('/js/th/a.js#','noncanonical','1_64','allowed'),
            ('/js/th/%61.js','noncanonical','1_64','disallowed'),
            ('/js/th/../a.js','noncanonical','unavailable','unavailable'),
            ('/js//th/a.js','noncanonical','unavailable','unavailable'),
            ('/js/th/é.js','noncanonical','1_64','disallowed'),
        ]
        urls=['https://www.google.com'+case[0] for case in cases]
        script="const p=require('/app/bgutil/server/interpreter-host.cjs');const urls="+json.dumps(urls)+";for(const url of urls)p.observeInterpreterHost(url);"
        raw=runner.run_child(['/usr/local/bin/node','-e',script])
        self.assertEqual(raw,b'')
        # Re-run captured events without the runner's four-record cap.
        child=subprocess.run(['/usr/local/bin/node','-e',script],capture_output=True,timeout=10,env=runner.environment())
        self.assertEqual(child.returncode,0)
        from path_shape import valid_observation_shape
        lines=child.stderr.splitlines()
        self.assertEqual(len(lines),len(cases))
        for case,line in zip(cases,lines):
            obj=json.loads(line.split(b'=',1)[1])
            self.assertEqual(obj['schema_version'],4)
            self.assertEqual(obj['prefix_family'],case[1])
            self.assertEqual(obj['path_shape']['variable_length'],case[2])
            self.assertEqual(obj['path_shape']['variable_charset'],case[3])
            self.assertTrue(valid_observation_shape(obj),case[0])
            if case[1]=='google_js_th':
                self.assertEqual(obj['path_class'],'other')
                self.assertEqual(obj['path_shape']['rejection_reason'],'prefix_mismatch')
                self.assertFalse(obj['path_shape']['prefix_expected'])
        self.assertNotIn(b'SYNTHETIC_SECRET',child.stdout+child.stderr)

    def test_v4_raw_authority_and_canonicality(self):
        urls=[
            'https://www.google.com:443/js/th/a.js',
            'https://WWW.google.com/js/th/a.js',
            'https://www.google.com.invalid/js/th/a.js',
            'https://user@www.google.com/js/th/a.js',
            'http://www.google.com/js/th/a.js',
            'https://www.google.com/js/th/a\\.js',
            'https://www.google.com/js/th/a .js',
            'https://www.google.com/js/th/a.js\n',
        ]
        script="const p=require('/app/bgutil/server/interpreter-host.cjs');const urls="+json.dumps(urls)+";console.log(JSON.stringify(urls.map(url=>({family:p.prefixFamily(url),shape:p.describePath(url),...p.interpreterPathClass(url)}))));"
        raw=runner.run_child(['/usr/local/bin/node','-e',script])
        for result in json.loads(raw):
            self.assertEqual(result['family'],'noncanonical')
            self.assertEqual(result['path_class'],'other')
            self.assertNotEqual(result['shape']['canonicality'],'canonical')
            self.assertEqual(result['shape']['rejection_reason'],'noncanonical')

    def test_v4_parser_rejects_family_inconsistencies(self):
        base={'stage':'interpreter_host','schema_version':4,'host':'www.google.com','path_class':'other',
              'grammar_id':'google_bg_js_v1','query_present':False,'fragment_present':False,'prefix_family':'google_js_th',
              'path_shape':dict(VALID_SHAPE,prefix_expected=False,rejection_reason='prefix_mismatch')}
        invalid=[dict(base,prefix_family='SYNTHETIC_SECRET'),dict(base,prefix_family=True),dict(base,schema_version=3),
                 dict(base,prefix_family='google_js_bg'),dict(base,prefix_family='anti_bot'),dict(base,prefix_family='noncanonical'),
                 dict(base,query_present=True),dict(base,fragment_present=True),dict(base,host='example.invalid'),
                 dict(base,path_shape=dict(base['path_shape'],prefix_expected=True)),
                 dict(base,path_shape=dict(base['path_shape'],rejection_reason='none')),
                 dict(base,path_shape=dict(base['path_shape'],segment_count='four')),
                 dict(base,path_shape=dict(base['path_shape'],variable_length='unavailable')),
                 dict(base,path_shape=dict(base['path_shape'],canonicality='encoded')),
                 dict(base,path_shape=dict(base['path_shape'],path='SYNTHETIC_SECRET'))]
        runner.interpreter_observations.clear()
        for obj in invalid:
            runner.observe_stderr(b'TARJAMA_INTERPRETER_HOST='+json.dumps(obj).encode())
        raw=json.dumps(base).encode()
        runner.observe_stderr(b'TARJAMA_INTERPRETER_HOST='+raw[:-1]+b',"prefix_family":"google_js_th"}')
        nested=raw.replace(b'"prefix_expected": false',b'"prefix_expected": false, "prefix_expected": false')
        self.assertNotEqual(raw,nested)
        runner.observe_stderr(b'TARJAMA_INTERPRETER_HOST='+nested)
        self.assertEqual(runner.interpreter_observations,[])
        runner.observe_stderr(b'TARJAMA_INTERPRETER_HOST='+raw)
        self.assertEqual(runner.interpreter_observations,[base])


if __name__ == '__main__':
    unittest.main()
