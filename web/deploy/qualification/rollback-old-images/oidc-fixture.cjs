const http = require('http'), crypto = require('crypto');
const origin='http://127.0.0.1:18101', codes=new Map(); let subject='alice', media=0;
const {privateKey,publicKey}=crypto.generateKeyPairSync('rsa',{modulusLength:2048});
const jwk=publicKey.export({format:'jwk'}); Object.assign(jwk,{kid:'fixture',alg:'RS256',use:'sig'});
const b64 = v => Buffer.from(v).toString('base64url');
const json = (res,obj) => {res.writeHead(200,{'content-type':'application/json'});res.end(JSON.stringify(obj));};
http.createServer((req,res)=>{
 const u=new URL(req.url,origin);
 if(u.pathname==='/.well-known/openid-configuration') return json(res,{issuer:origin,authorization_endpoint:origin+'/protocol/openid-connect/auth',token_endpoint:origin+'/token',jwks_uri:origin+'/keys',end_session_endpoint:origin+'/protocol/openid-connect/logout',response_types_supported:['code'],subject_types_supported:['public'],id_token_signing_alg_values_supported:['RS256']});
 if(u.pathname==='/keys') return json(res,{keys:[jwk]});
 if(u.pathname==='/fixture/subject'){subject=u.searchParams.get('value');return json(res,{ok:true});}
 if(u.pathname==='/fixture/media-count') return json(res,{count:media});
 if(u.pathname==='/process' && req.method==='POST'){media++; req.resume();res.writeHead(503);return res.end();}
 if(u.pathname==='/protocol/openid-connect/auth' || u.pathname==='/protocol/openid-connect/registrations'){
  const q=u.searchParams; if(q.get('code_challenge_method')!=='S256'||!q.get('nonce')||!q.get('state')){res.writeHead(400);return res.end();}
  const code=crypto.randomBytes(16).toString('hex');codes.set(code,{nonce:q.get('nonce'),challenge:q.get('code_challenge'),subject});
  const back=new URL(q.get('redirect_uri'));back.searchParams.set('state',q.get('state'));back.searchParams.set('code',code);res.writeHead(302,{location:back.toString()});return res.end();
 }
 if(u.pathname==='/token' && req.method==='POST'){
  let body='';req.on('data',x=>body+=x);req.on('end',()=>{const form=new URLSearchParams(body), code=form.get('code'), entry=codes.get(code);codes.delete(code);
   const challenge=crypto.createHash('sha256').update(form.get('code_verifier')||'').digest('base64url');if(!entry || challenge!==entry.challenge){res.writeHead(400);return res.end();}
   const now=Math.floor(Date.now()/1000), header=b64(JSON.stringify({alg:'RS256',kid:'fixture',typ:'JWT'})), payload=b64(JSON.stringify({iss:origin,sub:entry.subject,aud:'tarjama',nonce:entry.nonce,sid:'sid-'+entry.subject,iat:now,exp:now+300}));
   const signature=crypto.sign('RSA-SHA256',Buffer.from(header+'.'+payload),privateKey).toString('base64url');json(res,{access_token:'synthetic',token_type:'Bearer',id_token:header+'.'+payload+'.'+signature,expires_in:300});});return;
 }
 res.writeHead(404);res.end();
}).listen(18101,'127.0.0.1');
