const origin='http://127.0.0.1:18100', fixture='http://127.0.0.1:18101';
const check=(x,msg)=>{if(!x)throw new Error(msg)};
async function req(url,opts={}){return fetch(url,{redirect:'manual',...opts});}
function cookie(res,name){const raw=res.headers.getSetCookie(); const v=raw.find(s=>s.startsWith(name+'='));check(v,'cookie absent: '+name);return v.split(';')[0]}
async function login(subject,signup=false){
 await req(fixture+'/fixture/subject?value='+subject);
 let r=await req(origin+(signup?'/sign-up':'/sign-in'));check(r.status===302,'login redirect');let loginCookie=cookie(r,'tarjama_login');let loc=r.headers.get('location');
 let a=new URL(loc);check(a.searchParams.get('code_challenge_method')==='S256'&&a.searchParams.get('nonce'),'PKCE/nonce');if(signup)check(a.pathname.endsWith('/registrations'),'registration endpoint');
 r=await req(loc);check(r.status===302,'fixture authorization');let callback=r.headers.get('location');
 let invalid=new URL(callback);invalid.searchParams.set('state','invalid');let bad=await req(invalid,{headers:{cookie:loginCookie}});check(bad.status===400,'state accepted');
 r=await req(callback,{headers:{cookie:loginCookie}});check(r.status===303,'valid callback');let session=cookie(r,'tarjama_session');
 let replay=await req(callback,{headers:{cookie:loginCookie}});check(replay.status===400,'replay accepted');
 r=await req(origin+'/api/session',{headers:{cookie:session}});check(r.status===200,'session');return {session,csrf:(await r.json()).csrf};
}
async function main(){
 let ready=false;for(let i=0;i<150;i++){try{if((await req(origin+'/readyz')).status===204){ready=true;break}}catch{}await new Promise(z=>setTimeout(z,200));}check(ready,'readyz unavailable');
 const a=await login('alice',true), h={cookie:a.session,origin,'x-csrf-token':a.csrf,'content-type':'application/json'};
 let old=await req(origin+'/api/projects/bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb',{headers:{cookie:a.session}});check(old.status===200,'existing project unavailable');let oldDoc=await old.json();check(oldDoc.project.title==='Projet existant synthetique' && oldDoc.project.segments[0].french==='texte conserve','existing project changed');
 let r=await req(origin+'/api/projects',{method:'POST',headers:h,body:JSON.stringify({title:'Qualification synthétique',url:'https://www.youtube.com/watch?v=b1MKJ5gHig0'})});check(r.status===200,'project create');let project=await r.json();check(!!project.id,'project id');
 let seen=false;for(let i=0;i<100;i++){let s=await (await req(fixture+'/fixture/media-count')).json();if(s.count>0){seen=true;break}await new Promise(z=>setTimeout(z,200));}check(seen,'worker did not call isolated media');
 let waiting=false;for(let i=0;i<100;i++){r=await req(origin+'/api/projects/'+project.id,{headers:{cookie:a.session}});check(r.status===200,'project read');let doc=await r.json();if(doc.jobs?.some(j=>j.kind==='download'&&j.state==='waiting_provider')){waiting=true;break}await new Promise(z=>setTimeout(z,200));}check(waiting,'download did not reach waiting_provider');
 const b=await login('bob');r=await req(origin+'/api/projects',{headers:{cookie:b.session}});check(r.status===200&&(await r.json()).length===0,'workspace isolation');
 r=await req(origin+'/api/projects/'+project.id,{headers:{cookie:b.session}});check(r.status===404,'cross-account access');
 r=await req(origin+'/api/logout',{method:'POST',headers:h});check(r.status===200||r.status===204,'logout');r=await req(origin+'/api/session',{headers:{cookie:a.session}});check(r.status===401,'session not revoked');
 console.log('PASS_OLD_IMAGES_MIGRATED_COPY_SYNTHETIC_WORKER');
}
main().catch(e=>{console.error('FAIL',e.message);process.exit(1)});
