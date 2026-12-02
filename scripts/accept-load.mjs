// Synthetic provider only: 20 authenticated model streams for >= five minutes.
// Requires a dedicated *_load_test MySQL schema and a nonzero Redis test DB.
import assert from 'node:assert/strict';
import {spawn} from 'node:child_process';
import {once} from 'node:events';
import {createServer as httpServer} from 'node:http';
import {createServer as tcpServer} from 'node:net';
import {writeFile} from 'node:fs/promises';
import {resolve} from 'node:path';
import {randomUUID} from 'node:crypto';
import {setTimeout as delay} from 'node:timers/promises';
import {consumeSSE} from '../packages/stream-client/src/index.ts';
import {acceptanceEnvironment,safeDiagnostic} from './acceptance-env.mjs';
import {fixtureAccount,structuredFixture} from './provider-fixture.mjs';
const root=resolve(import.meta.dirname,'..');
const args=new Map();for(let i=2;i<process.argv.length;i+=2)args.set(process.argv[i],process.argv[i+1]);
assert.ok(args.get('--binary'),'--binary required');
assert.match(process.env.MYSQL_TEST_DSN??'',/\/[^/?]*_load_test(?:\?|$)/,'use a dedicated *_load_test schema');
const env=acceptanceEnvironment(),children=[],origin='http://localhost:3001',token='synthetic-load-private-service-token';
const fixtureCredentials=new Map(),credentialCalls=new Map();
let base,goBase,active=0,peak=0,providerCalls=0,completed=0,failures=[],ordinary=[],streams=[],runId=randomUUID();
const start=Date.now();let sustainedStart,activeLoopDurationMs=null;
const provider=httpServer(async(req,res)=>{
 try{
  assert.equal(req.url,'/v1/chat/completions');
  const account=fixtureAccount(req,fixtureCredentials);credentialCalls.set(account,(credentialCalls.get(account)??0)+1);
  let raw='';for await(const part of req)raw+=part;const input=JSON.parse(raw);
  const role=input.tools?.[0]?.function?.name??input.response_format?.json_schema?.name;
  assert.equal(role,'careerlab_interview_decision');providerCalls++;active++;peak=Math.max(peak,active);
  await delay(10000);active--;
  const value={question:'并发负载测试替身：如何定义事务提交与重试边界？',stage:'FOUNDATION',kind:'MAIN',evidenceIds:[]};
  structuredFixture(res,input,role,value,'synthetic-load-fixture');
 }catch{res.writeHead(500).end()}
});
async function port(){const s=tcpServer();s.listen(0,'127.0.0.1');await once(s,'listening');const p=s.address().port;await new Promise(r=>s.close(r));return p}
async function launch(command,argv,extra,ready){
 const p=spawn(command,argv,{cwd:root,env:{...process.env,...extra},windowsHide:true,stdio:['ignore','pipe','pipe']});children.push(p);let logs='';for(const s of [p.stdout,p.stderr])s.on('data',b=>{logs=(logs+b).slice(-6000)});
 for(let i=0;i<600;i++){if(p.exitCode!==null)throw new Error(safeDiagnostic(logs));try{if((await fetch(ready,{signal:AbortSignal.timeout(500)})).ok)return p}catch{}await delay(50)}throw new Error('readiness timeout');
}
async function stop(p){if(p.exitCode!==null)return;const ended=once(p,'close');p.kill('SIGTERM');await Promise.race([ended,delay(3000)]);if(p.exitCode===null){p.kill('SIGKILL');await ended}}
async function request(cookie,method,path,body){
 const t=Date.now();const r=await fetch(base+'/api/v1'+path,{method,headers:{origin,'content-type':'application/json',...(cookie?{cookie}:{})},body:body===undefined?undefined:JSON.stringify(body),signal:AbortSignal.timeout(30000)});
 const b=await r.json();ordinary.push(Date.now()-t);assert.equal(r.status,path==='/auth/register'?201:200,`${method} ${path}: ${b.error?.code??r.status}`);return {body:b,response:r};
}
let error;
try{
 provider.listen(0,'127.0.0.1');await once(provider,'listening');const gp=await port(),bp=await port();goBase=`http://127.0.0.1:${gp}`;base=`http://127.0.0.1:${bp}`;
 const modelURL=`http://127.0.0.1:${provider.address().port}/v1`;
 await launch(resolve(args.get('--binary')),[],{...env,GO_ADDR:`127.0.0.1:${gp}`,SERVICE_TOKEN:token,ALLOWED_ORIGINS:origin,MODEL_CREDENTIAL_ENCRYPTION_KEY:Buffer.alloc(32,0x4b).toString('base64'),CAREERLAB_BYOK_HTTP_FIXTURE:'true',BYOK_FIXTURE_BASE_URL:modelURL},goBase+'/api/v1/health');
 await launch(process.execPath,['apps/bff/dist/server.js'],{...env,BFF_PORT:String(bp),GO_API_URL:goBase,SERVICE_TOKEN:token,ALLOWED_ORIGINS:origin,MODEL_BASE_URL:modelURL,MODEL_NAME:'global-environment-model-must-be-ignored',MODEL_API_KEY:'global-environment-key-must-be-ignored',ENFORCE_SHARED_MODEL_QUOTA:'true'},base+'/health');
 const cookies=[];
 for(let n=0;n<20;n++){
  const result=await request(null,'POST','/auth/register',{email:`load-${runId}-${n}@acceptance.test`,name:'明确模拟负载账号',password:'synthetic-load-account-password'});
  const cookie=result.response.headers.get('set-cookie').split(';')[0],apiKey=`synthetic-load-user-key-${n}`;
  fixtureCredentials.set(`Bearer ${apiKey}`,n);
  await request(cookie,'PUT','/me/model-config',{provider:'OPENAI',model:'synthetic-load-fixture',apiKey});
  const configured=(await request(cookie,'GET','/me/model-config')).body;assert.equal(configured.configured,true);assert.equal(Object.hasOwn(configured,'apiKey'),false);
  cookies.push(cookie);
 }
 sustainedStart=Date.now();const deadline=sustainedStart+300000;
 await Promise.all(cookies.map(async(cookie,n)=>{
  try{do{
   let i=(await request(cookie,'POST','/interviews',{mode:'FORMAL',questionCount:3,codingEnabled:false,consent:true})).body;
   i=(await request(cookie,'POST',`/interviews/${i.id}/plan/confirm`,{expectedVersion:i.version,planHash:i.plan.hash})).body;
   // The BFF allows up to 120 seconds for a model attempt; keep the harness
   // timeout above that budget so slow-but-valid fixture responses are observed.
   const t=Date.now(),r=await fetch(base+`/api/v1/interviews/${i.id}/generate`,{method:'POST',headers:{cookie,origin,'content-type':'application/json'},body:JSON.stringify({requestId:randomUUID(),expectedVersion:i.version}),signal:AbortSignal.timeout(150000)});
   assert.equal(r.status,200);const events=[];await consumeSSE(r.body,e=>events.push(e));streams.push(Date.now()-t);assert.equal(events.at(-1)?.event,'done',JSON.stringify(events.at(-1)));assert.equal(events.at(-1).persisted,true);
   i=(await request(cookie,'GET',`/interviews/${i.id}`)).body;assert.equal(i.questions.length,1);assert.ok(Object.values(i.runs).every(r=>r.status!=='RUNNING'));
   await request(cookie,'POST',`/interviews/${i.id}/control`,{action:'FINISH',expectedVersion:i.version});completed++;
  }while(Date.now()<deadline)}catch(e){failures.push({client:n,error:safeDiagnostic(e.message)});throw e}
 }));
 activeLoopDurationMs=Date.now()-sustainedStart;
 assert.equal(peak,20);assert.equal(active,0);assert.equal(credentialCalls.size,20);assert.ok(activeLoopDurationMs>=300000);
}catch(e){error=safeDiagnostic(e.message)}finally{
 for(const child of children.reverse())await stop(child);await new Promise(done=>provider.close(done));
 const percentile=(values,p)=>{const s=[...values].sort((a,b)=>a-b);return s[Math.max(0,Math.ceil(s.length*p)-1)]??null};
 const result={checkedAt:new Date().toISOString(),status:error?'failed':'passed',storage:'mysql',schema:'dedicated *_load_test',redis:true,model:'explicit synthetic provider; no external model',credentialMode:'BYOK; one encrypted user credential per authenticated account; global model key ignored',configuredUserKeys:fixtureCredentials.size,distinctProviderCredentialAccounts:credentialCalls.size,clients:20,syntheticProviderLatencyMs:10000,activeLoopDurationMs,sustainedMs:sustainedStart?Date.now()-sustainedStart:0,sustainedMsIncludesCleanup:true,totalElapsedMs:Date.now()-start,peakProviderConcurrency:peak,completedStreams:completed,providerCalls,remainingProviderRequests:active,ordinaryHttp:{count:ordinary.length,p95Ms:percentile(ordinary,.95),p99Ms:percentile(ordinary,.99)},generation:{count:streams.length,p95Ms:percentile(streams,.95),p99Ms:percentile(streams,.99)},failures,error,processesStopped:children.every(p=>p.exitCode!==null||p.signalCode!==null),limitations:['HTTP and synthetic structured completions; not real provider streaming latency or quality','Provider URL override belongs only to the explicitly selected Go fixture test binary; production provider URLs are fixed','No browser, Judge execution, deployment or multi-machine capacity claim','Single local development machine and transitional core transaction adapter']};
 await writeFile(resolve(args.get('--output')??resolve(root,'docs/load-acceptance-results.json')),JSON.stringify(result,null,2)+'\n');console.log(JSON.stringify(result,null,2));if(error)process.exitCode=1;
}
