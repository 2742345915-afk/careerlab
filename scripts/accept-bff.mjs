import assert from 'node:assert/strict';
import {spawn} from 'node:child_process';
import {once} from 'node:events';
import {createServer as createHTTPServer} from 'node:http';
import {createServer} from 'node:net';
import {mkdir,mkdtemp,writeFile} from 'node:fs/promises';
import {resolve} from 'node:path';
import {setTimeout as delay} from 'node:timers/promises';
import {randomUUID} from 'node:crypto';
import {consumeSSE} from '../packages/stream-client/src/index.ts';
import {acceptanceEnvironment,safeDiagnostic} from './acceptance-env.mjs';
import {fixtureAccount,structuredFixture} from './provider-fixture.mjs';

// Real Go+BFF HTTP, with an explicit local provider test double. This verifies
// contracts/persistence, not the quality or availability of a real model.
const root=resolve(import.meta.dirname,'..');
const args=new Map();for(let n=2;n<process.argv.length;n+=2)args.set(process.argv[n],process.argv[n+1]);
if(!args.get('--binary'))throw new Error('Usage: node --experimental-strip-types scripts/accept-bff.mjs --binary <Go API executable> --work-dir <scratch> [--output <json>]');
const scratch=resolve(args.get('--work-dir')||resolve(root,'.data/bff-acceptance'));await mkdir(scratch,{recursive:true});
const testDir=await mkdtemp(resolve(scratch,'run-'));
const serviceEnvironment=acceptanceEnvironment(),accountEmail=`bff-${randomUUID()}@acceptance.test`;
const serviceToken='local-bff-acceptance-service-token',origin='http://localhost:3001';
const primaryKey='contract-test-only',secondaryKey='contract-test-account-two',rotatedSecondaryKey='contract-test-account-two-rotated';
const fixtureCredentials=new Map([[`Bearer ${primaryKey}`,'primary'],[`Bearer ${secondaryKey}`,'secondary'],[`Bearer ${rotatedSecondaryKey}`,'secondary-rotated']]);
const credentialCalls={};
const generationTimings=[];
const checks=[];const children=[];let bff,base,goBase,cookie;let modelCalls=0;let questionCalls=0;const modelRoles={};let waitingForModel;
let releaseModel;let pendingModel=false;
const modelServer=createHTTPServer(async(req,res)=>{
  try {
  if(req.url!=='/v1/chat/completions'){res.writeHead(404).end();return}
  const account=fixtureAccount(req,fixtureCredentials);credentialCalls[account]=(credentialCalls[account]??0)+1;
  let raw='';for await(const chunk of req)raw+=chunk;const body=JSON.parse(raw);
  const useTools=Boolean(body.tools?.length);assert.ok(useTools||body.response_format?.type==='json_schema','structured output schema is required');modelCalls++;
  const role=body.tools?.[0]?.function?.name??body.response_format?.json_schema?.name;
  modelRoles[role]=(modelRoles[role]??0)+1;
  if(pendingModel){waitingForModel?.();await new Promise(done=>{releaseModel=done})}
  const contextText=body.messages?.find(m=>m.role==='user')?.content||'';
  let decision;
  if(role==='careerlab_interview_decision'){
    questionCalls++;
    const allowed=contextText.match(/ALLOWED EVIDENCE IDS: ([^\n]+)/)?.[1]?.split(', ')||[];
    const firstQuestion=contextText.includes('CURRENT QUESTION: (none)');
    decision={question:firstQuestion?'测试替身问题：如何保存稳定轮次？':'测试替身追问：事务失败后如何恢复？',kind:firstQuestion?'MAIN':'FOLLOW_UP',stage:'FOUNDATION',evidenceIds:firstQuestion?[]:allowed.filter(id=>id!=='(none)').slice(0,1)};
  }else{
    const context=JSON.parse(contextText);
    if(role==='careerlab_input_intent'){
      assert.deepEqual(Object.keys(context),['text']);
      decision={intent:'FINISH',confidence:context.text==='I am done with this interview now.'?0.99:0.4};
    }
    else if(role==='careerlab_resume_analysis')decision={claims:[{quote:context.resume.text,anchor:'段落1',project:'持久化练习',skills:['事务'],responsibility:'负责稳定轮次保存',outcomeQuote:null,followUpDirections:['事务提交失败如何恢复'],uncertainty:'明确的本地契约测试替身，非真实模型结论'}]};
    else if(role==='careerlab_job_requirements')decision={requirements:[{text:'核对JD明确技能',quote:context.jd,category:'SKILL'}]};
    else if(role==='careerlab_interview_plan')decision={targets:context.interview.plan.slots.map(slot=>({slotId:slot.id,stage:slot.stage,target:`本地测试替身覆盖目标：${slot.target}`,evidenceIds:context.allowedEvidenceIds.slice(0,1)}))};
    else if(role==='careerlab_question_clarification'){
      assert.deepEqual(Object.keys(context).sort(),['allowedEvidenceIds','question']);
      assert.deepEqual(Object.keys(context.question).sort(),['id','text']);
      assert.deepEqual(context.allowedEvidenceIds,[context.question.id]);
      decision={text:'题意仅要求说明稳定轮次的保存；题干没有指定额外的业务约束。',evidenceIds:[context.question.id]};
    }
    else if(role==='careerlab_training_assistance'){
      assert.equal(context.interview.mode,'TRAINING');
      decision={text:'明确的训练辅助测试替身：先说明保存成功的判定条件。',evidenceIds:[]};
    }
    else if(role==='careerlab_review')decision={groups:context.interview.plan.slots.filter(slot=>context.groupEvidence[slot.id]?.assigned&&context.groupEvidence[slot.id]?.answered&&!context.groupEvidence[slot.id]?.skippedWithoutAnswer).map(slot=>{const names=slot.stage==='FOUNDATION'?['technicalCorrectness','completeness','application','expression']:['design','tradeoffs','responsibility','validation'];const answer=context.interview.turns.find(turn=>turn.groupId===slot.id);return {groupId:slot.id,dimensions:Object.fromEntries(names.map(name=>[name,{level:3,evidenceIds:[answer.id],rationale:'明确的本地结构化契约测试评价，非真实能力结论'}])),reference:'契约测试参考：说明事务边界与恢复路径。',referenceKind:slot.stage==='FOUNDATION'?'TECHNICAL_REFERENCE':'ANSWER_STRUCTURE',referenceConditions:'仅用于该测试替身输入，不代表真实模型质量。',alternatives:['合理替代方案需要独立证据验证。'],gaps:['缺少失败分支验证依据'],suggestions:['下一次补充一个失败恢复测试']};}),coding:null};
    else throw new Error(`unexpected structured operation ${role}`);
  }
  if(res.destroyed)return;
  structuredFixture(res,body,role,decision);
  } catch(error) { res.writeHead(500,{'content-type':'application/json'}).end(JSON.stringify({error:{message:error.message}})); }
});
async function port(){const s=createServer();s.listen(0,'127.0.0.1');await once(s,'listening');const p=s.address().port;await new Promise(done=>s.close(done));return p}
async function launch(command,cmdArgs,env,ready){const child=spawn(command,cmdArgs,{cwd:root,env:{...process.env,...env},stdio:['ignore','pipe','pipe'],windowsHide:true});children.push(child);let logs='',spawnError;child.acceptanceLogs=()=>logs;for(const stream of [child.stdout,child.stderr]){stream.setEncoding('utf8');stream.on('data',text=>{logs=(logs+text).slice(-16000)})}child.on('error',e=>{spawnError=e});for(let n=0;n<600;n++){if(spawnError)throw new Error(safeDiagnostic(spawnError));if(child.exitCode!==null||child.signalCode!==null)throw new Error(safeDiagnostic(logs||'process exited'));try{const r=await fetch(ready,{signal:AbortSignal.timeout(500)});if(r.ok)return child}catch{}await delay(50)}throw new Error(safeDiagnostic(`server readiness failed: ${logs}`))}
async function stop(child){if(!child||child.exitCode!==null||child.signalCode!==null)return;const ended=once(child,'close');child.kill('SIGTERM');await Promise.race([ended,delay(3000)]);if(child.exitCode===null&&child.signalCode===null){child.kill('SIGKILL');await ended}}
async function request(method,path,body,status=200,extra={}){const r=await fetch(`${base}/api/v1${path}`,{method,headers:{...(body===undefined?{}:{'content-type':'application/json'}),Origin:origin,...(cookie?{cookie}:{}),...extra},body:body===undefined?undefined:JSON.stringify(body),signal:AbortSignal.timeout(10000)});const text=await r.text();assert.equal(r.status,status,`${method} ${path}: ${text}`);return {body:JSON.parse(text),response:r}}
async function generation(id,body){
 const started=Date.now(),timing={requestId:body.requestId,timeoutMs:30000,firstDeltaMs:null,totalMs:null,status:'running'};generationTimings.push(timing);
 const events=[];
 try{
  const r=await fetch(`${base}/api/v1/interviews/${id}/generate`,{method:'POST',headers:{'content-type':'application/json',Origin:origin,cookie},body:JSON.stringify(body),signal:AbortSignal.timeout(timing.timeoutMs)});
  assert.equal(r.status,200,await(r.ok?Promise.resolve(''):r.text()));assert.match(r.headers.get('content-type'),/text\/event-stream/);
  await consumeSSE(r.body,event=>{events.push(event);if(event.event==='delta'&&timing.firstDeltaMs===null)timing.firstDeltaMs=Date.now()-started});timing.status=events.at(-1)?.event??'empty';return events;
 }catch(error){timing.status='interrupted';throw new Error(`Generation fixture interrupted after events: ${events.map(event=>event.event).join(', ')}`,{cause:error})}
 finally{timing.totalMs=Date.now()-started}
}
async function internalCredential(session,status=200,expectedVersion,includeToken=true){
 const r=await fetch(`${goBase}/api/v1/internal/me/model-credential${expectedVersion===undefined?'':`?expectedVersion=${expectedVersion}`}`,{headers:{...(session?{cookie:session}:{}),...(includeToken?{'X-Service-Token':serviceToken}:{})},signal:AbortSignal.timeout(10000)});
 assert.equal(r.status,status,'internal credential response status');return {body:await r.json(),response:r};
}
async function startBFF(goUrl,modelUrl){const p=await port();base=`http://127.0.0.1:${p}`;bff=await launch(process.execPath,['apps/bff/dist/server.js'],{BFF_PORT:String(p),GO_API_URL:goUrl,SERVICE_TOKEN:serviceToken,ALLOWED_ORIGINS:origin,ENFORCE_SHARED_MODEL_QUOTA:'true',MODEL_API_KEY:'global-environment-key-must-be-ignored',MODEL_BASE_URL:modelUrl,MODEL_NAME:'global-environment-model-must-be-ignored'},`${base}/health`)}
let failure;
try{
 modelServer.listen(0,'127.0.0.1');await once(modelServer,'listening');
 const modelUrl=`http://127.0.0.1:${modelServer.address().port}/v1`,goPort=await port();goBase=`http://127.0.0.1:${goPort}`;
 await launch(resolve(args.get('--binary')),[],{...serviceEnvironment,GO_ADDR:`127.0.0.1:${goPort}`,SERVICE_TOKEN:serviceToken,ALLOWED_ORIGINS:origin,MODEL_CREDENTIAL_ENCRYPTION_KEY:Buffer.alloc(32,0x4b).toString('base64'),CAREERLAB_BYOK_HTTP_FIXTURE:'true',BYOK_FIXTURE_BASE_URL:modelUrl},`${goBase}/api/v1/health`);
 await startBFF(goBase,modelUrl);
 await request('POST','/interviews/no-session/generate',{requestId:'unauthenticated-request',expectedVersion:1},401);
 await request('GET','/me/model-config',undefined,401);
 const health=(await request('GET','/health')).body;assert.equal(health.storage,'mysql');assert.equal(health.redisAvailable,true);
 const registration=await request('POST','/auth/register',{email:accountEmail,password:'bff-contract-test-password-123',name:'BFF本地验收'},201);cookie=registration.response.headers.get('set-cookie').split(';')[0];assert.match(cookie,/careerlab_session=/);
 const me=(await request('GET','/me')).body;assert.equal(me.user.email,accountEmail);
 await request('POST','/jobs',{title:'跨站请求'},403,{Origin:'https://denied.example'});
 let interview=(await request('POST','/interviews',{consent:true,questionCount:3,codingEnabled:false,mode:'FORMAL'})).body;
 interview=(await request('POST',`/interviews/${interview.id}/plan/confirm`,{expectedVersion:interview.version,planHash:interview.plan.hash})).body;
 await request('GET',`/internal/interviews/${interview.id}/context`,undefined,403,{'X-Service-Token':serviceToken});
 checks.push({name:'BFF cookie forwarding, authentication, Origin and internal-service boundary',status:'passed'});
 const emptyConfig=(await request('GET','/me/model-config')).body;assert.equal(emptyConfig.configured,false);assert.ok(emptyConfig.providers.some(provider=>provider.id==='OPENAI'));assert.equal(Object.hasOwn(emptyConfig,'apiKey'),false);
 const missingKey=(await request('POST',`/interviews/${interview.id}/generate`,{requestId:'missing-model-request',expectedVersion:interview.version},503)).body;assert.equal(missingKey.error.code,'MODEL_KEY_REQUIRED');
 assert.equal((await internalCredential(cookie,503)).body.error.code,'MODEL_KEY_REQUIRED');
 await internalCredential(cookie,403,undefined,false);await internalCredential(undefined,401);
 interview=(await request('GET',`/interviews/${interview.id}`)).body;assert.equal(interview.questions.length,0);assert.equal(Object.keys(interview.runs).length,0);assert.equal(modelCalls,0);
 checks.push({name:'User credential required before a run is created; configured global environment key cannot enable AI and internal credentials require both session and service identity',status:'passed'});
 await request('PUT','/me/model-config',{provider:'OPENAI',model:'local-fixture',apiKey:primaryKey});
 const primaryConfig=(await request('GET','/me/model-config')).body;assert.equal(primaryConfig.configured,true);assert.equal(primaryConfig.provider,'OPENAI');assert.equal(primaryConfig.model,'local-fixture');assert.ok(primaryConfig.version>0);assert.equal(Object.hasOwn(primaryConfig,'apiKey'),false);assert.equal(JSON.stringify(primaryConfig).includes(primaryKey),false);
 const primaryCredential=(await internalCredential(cookie,200,primaryConfig.version)).body;assert.equal(primaryCredential.apiKey,primaryKey);assert.equal(primaryCredential.baseURL,modelUrl);assert.equal(primaryCredential.model,'local-fixture');
 await request('GET','/internal/me/model-credential',undefined,403,{'X-Service-Token':serviceToken});
 const primaryCookie=cookie;
 const secondaryRegistration=await request('POST','/auth/register',{email:`byok-two-${randomUUID()}@acceptance.test`,password:'bff-contract-test-password-123',name:'第二BYOK验收账号'},201);cookie=secondaryRegistration.response.headers.get('set-cookie').split(';')[0];
 assert.equal((await request('GET','/me/model-config')).body.configured,false);assert.equal((await internalCredential(cookie,503)).body.error.code,'MODEL_KEY_REQUIRED');
 await request('PUT','/me/model-config',{provider:'OPENAI',model:'local-fixture',apiKey:secondaryKey});
 const secondaryConfig=(await request('GET','/me/model-config')).body;assert.equal(secondaryConfig.configured,true);assert.equal(JSON.stringify(secondaryConfig).includes(secondaryKey),false);assert.equal((await internalCredential(cookie,200,secondaryConfig.version)).body.apiKey,secondaryKey);
 const secondaryResume=(await request('POST','/resumes',{name:'第二账号专用资料',text:'第二账号验证自己的API Key，不能使用第一个账号的配置。',consent:true})).body;
 await request('POST',`/resumes/${secondaryResume.id}/analyze`,{requestId:'secondary-own-key-analysis'});assert.equal(credentialCalls.secondary,1);
 await request('PUT','/me/model-config',{provider:'OPENAI',model:'local-fixture',apiKey:rotatedSecondaryKey});
 assert.equal((await internalCredential(cookie,409,secondaryConfig.version)).body.error.code,'MODEL_CREDENTIAL_CHANGED');
 const rotatedConfig=(await request('GET','/me/model-config')).body;assert.ok(rotatedConfig.version>secondaryConfig.version);assert.equal((await internalCredential(cookie,200,rotatedConfig.version)).body.apiKey,rotatedSecondaryKey);
 await request('DELETE','/me/model-config');assert.equal((await request('GET','/me/model-config')).body.configured,false);
 const afterDeleteCalls=modelCalls;assert.equal((await request('POST',`/resumes/${secondaryResume.id}/analyze`,{requestId:'secondary-after-key-delete'},503)).body.error.code,'MODEL_KEY_REQUIRED');assert.equal(modelCalls,afterDeleteCalls);assert.equal((await internalCredential(cookie,503)).body.error.code,'MODEL_KEY_REQUIRED');
 cookie=primaryCookie;assert.equal((await request('GET','/me/model-config')).body.configured,true);assert.equal((await internalCredential(cookie,200,primaryConfig.version)).body.apiKey,primaryKey);
 checks.push({name:'Per-user BYOK configuration exposes redacted metadata only; two accounts use distinct credentials, rotation rejects stale versions, deletion blocks new AI, and the other account remains configured',status:'passed'});
 const resume=(await request('POST','/resumes',{name:'BFF替身资料',text:'我负责稳定轮次保存，并验证事务失败后的恢复。',consent:true})).body;
 const analyzed=(await request('POST',`/resumes/${resume.id}/analyze`,{requestId:'fixture-resume-analysis'})).body;
 assert.equal(analyzed.persisted,true);assert.equal(analyzed.resume.claims.length,0);assert.equal(analyzed.resume.analysis.claims[0].quote,resume.text);
 const analysisCalls=modelCalls;
 assert.equal((await request('POST',`/resumes/${resume.id}/analyze`,{requestId:'fixture-resume-analysis'})).body.replayed,true);assert.equal(modelCalls,analysisCalls);
 await request('POST',`/resumes/${resume.id}/confirm`,{claims:[{text:analyzed.resume.analysis.claims[0].responsibility,anchor:'段落1'}]});
 const job=(await request('POST','/jobs',{title:'本地契约测试岗位',jd:'熟悉MySQL事务与并发控制。'})).body;
 await request('POST',`/jobs/${job.id}/analyze`,{requestId:'fixture-job-analysis',allowModel:false},403);
 const jobDraft=(await request('POST',`/jobs/${job.id}/analyze`,{requestId:'fixture-job-analysis',allowModel:true})).body;
 assert.equal(jobDraft.persisted,true);assert.equal(jobDraft.job.analysis.requirements[0].quote,job.jd);assert.equal(jobDraft.job.requirementsConfirmed,false);assert.equal(jobDraft.job.requirements.length,0);
 const jobCalls=modelCalls;assert.equal((await request('POST',`/jobs/${job.id}/analyze`,{requestId:'fixture-job-analysis',allowModel:true})).body.replayed,true);assert.equal(modelCalls,jobCalls);
 await request('POST',`/jobs/${job.id}/requirements/confirm`,{expectedStateVersion:jobDraft.job.stateVersion,requirements:jobDraft.job.analysis.requirements});
 checks.push({name:'Explicit per-request JD consent, source-exact AI proposal, replay and separate human confirmation with real MySQL',status:'passed'});
 interview=(await request('POST','/interviews',{resumeVersionId:resume.id,consent:true,questionCount:3,codingEnabled:false,mode:'FORMAL'})).body;
 const frozenWeights=structuredClone(interview.plan.stageWeights);
 interview=(await request('POST',`/interviews/${interview.id}/plan/generate`,{requestId:'fixture-target-plan'})).body.interview;
 const planCalls=modelCalls;assert.equal((await request('POST',`/interviews/${interview.id}/plan/generate`,{requestId:'fixture-target-plan'})).body.replayed,true);assert.equal(modelCalls,planCalls);assert.deepEqual(interview.plan.stageWeights,frozenWeights);
 interview=(await request('POST',`/interviews/${interview.id}/plan/confirm`,{expectedVersion:interview.version,planHash:interview.plan.hash})).body;
 checks.push({name:'Explicit Resume and Plan Agent provider fixtures persist source-bound proposals, replay without another call and require user confirmation',status:'passed'});
 const firstBody={requestId:'fixture-first-question',expectedVersion:interview.version};
 const generated=await generation(interview.id,firstBody);assert.deepEqual(generated.filter(e=>e.event!=='delta').map(e=>e.event),['meta','stage','question','done']);assert.equal(generated.at(-1).persisted,true);
 assert.ok(generated.some(e=>e.event==='delta'&&e.tentative===true));
 assert.equal(generated.filter(e=>e.event==='delta').map(e=>e.text).join(''),generated.find(e=>e.event==='question').question.text);
 interview=(await request('GET',`/interviews/${interview.id}`)).body;assert.equal(interview.questions.length,1);assert.equal(interview.questions[0].text,'测试替身问题：如何保存稳定轮次？');assert.equal(questionCalls,1);
 const privateOriginal=Buffer.from('original file fixture; corrected resume text stays separate','utf8'),filePath=`/resumes/${resume.id}/file`;
 const uploadInput={requestId:'fixture-original-upload',filename:'original.txt',base64:privateOriginal.toString('base64')};
 const uploaded=(await request('POST',filePath,uploadInput,201)).body;
 assert.equal(uploaded.file.bytes,privateOriginal.length);assert.equal(uploaded.replayed,false);
 assert.equal((await request('POST',filePath,uploadInput)).body.replayed,true);
 assert.equal((await request('GET',filePath)).body.sha256,uploaded.file.sha256);
 const download=await fetch(base+'/api/v1'+filePath+'/content',{headers:{cookie,Origin:origin}});
 assert.equal(download.status,200);assert.match(download.headers.get('content-disposition'),/^attachment/);assert.equal(download.headers.get('cache-control'),'no-store');assert.equal(download.headers.get('x-content-type-options'),'nosniff');assert.match(download.headers.get('content-security-policy'),/sandbox/);
 assert.deepEqual(Buffer.from(await download.arrayBuffer()),privateOriginal);
 await request('DELETE',filePath);await request('GET',filePath,undefined,404);await request('POST',filePath,uploadInput,409);
 assert.equal((await request('GET',`/resumes/${resume.id}`)).body.text,resume.text);
 checks.push({name:'Private MySQL original attachment crosses BFF with idempotent upload, owner metadata and safe download headers; deletion tombstone blocks resurrection and preserves corrected text',status:'passed'});
 const questionTotal=modelCalls;await request('POST',`/interviews/${interview.id}/generate`,firstBody,409);assert.equal(modelCalls,questionTotal);
 const beforeIntent=structuredClone(interview),intentPath=`/interviews/${interview.id}/intent`;
 const ruled=(await request('POST',intentPath,{requestId:'intent-rule-repeat',expectedVersion:interview.version,text:'再说一次问题'})).body;
 assert.equal(ruled.intent,'REPEAT');assert.equal(ruled.source,'RULE');assert.equal(ruled.requiresConfirmation,true);assert.equal(ruled.persisted,false);assert.equal(modelCalls,questionTotal);
 await request('POST',intentPath,{requestId:'intent-rule-hint',expectedVersion:interview.version,text:'给我提示'},403);assert.equal(modelCalls,questionTotal);
 const explicit=(await request('POST',intentPath,{requestId:'intent-explicit-answer',expectedVersion:interview.version,text:'结束面试',explicitIntent:'ANSWER'})).body;assert.equal(explicit.intent,'ANSWER');assert.equal(explicit.source,'EXPLICIT');assert.equal(modelCalls,questionTotal);
 const uncertain=(await request('POST',intentPath,{requestId:'intent-model-ambiguous',expectedVersion:interview.version,text:'这段先保留，等会再考虑结束。'})).body;assert.equal(uncertain.intent,'AMBIGUOUS');assert.equal(uncertain.requiresConfirmation,true);
 const finishIntent=(await request('POST',intentPath,{requestId:'intent-model-finish',expectedVersion:interview.version,text:'I am done with this interview now.'})).body;assert.equal(finishIntent.intent,'FINISH');assert.equal(finishIntent.requiresConfirmation,true);
 await request('POST',intentPath,{requestId:'intent-stale-version',expectedVersion:interview.version-1,text:'再说一次问题'},409);
 assert.deepEqual((await request('GET',`/interviews/${interview.id}`)).body,beforeIntent);
 checks.push({name:'Input classification uses explicit/rule priority, minimal provider text, formal restrictions and version checks; uncertain and FINISH suggestions require confirmation and never mutate interview',status:'passed'});
 const beforeClarification=structuredClone(interview);
 const beforeForbiddenAssistance=modelCalls;await request('POST',`/interviews/${interview.id}/assistance`,{requestId:'fixture-formal-hint-denied',kind:'HINT'},403);assert.equal(modelCalls,beforeForbiddenAssistance);
 const clarificationBody={requestId:'fixture-formal-clarification',kind:'CLARIFY'};
 const clarified=(await request('POST',`/interviews/${interview.id}/assistance`,clarificationBody)).body;
 assert.equal(clarified.persisted,true);assert.equal(clarified.assistance.kind,'CLARIFY');assert.equal(clarified.assistance.promptVersion,'question-clarification-v1');assert.equal(clarified.interview.assisted,false);
 assert.deepEqual(clarified.interview.turns,beforeClarification.turns);assert.deepEqual(clarified.interview.questions,beforeClarification.questions);assert.equal(clarified.interview.stage,beforeClarification.stage);
 const clarificationCalls=modelCalls;
 const clarificationReplay=(await request('POST',`/interviews/${interview.id}/assistance`,clarificationBody)).body;
 assert.equal(clarificationReplay.replayed,true);assert.equal(modelCalls,clarificationCalls);assert.deepEqual(clarificationReplay.interview.questions,beforeClarification.questions);assert.deepEqual(clarificationReplay.assistance,clarified.assistance);
 interview=clarificationReplay.interview;
 checks.push({name:'Formal CLARIFY crosses real Go+BFF and isolated provider fixture with question-only input, preserves independent answers/flow, and replays a complete interview without another call; formal HINT denied',status:'passed'});
 const answered=(await request('POST',`/interviews/${interview.id}/turns`,{requestId:'fixture-saved-answer',expectedVersion:interview.version,intent:'ANSWER',text:'事务提交后才展示保存成功。'})).body;
 assert.equal(answered.interview.turns.length,1);
 const followUp=await generation(interview.id,{requestId:'fixture-saved-answer',expectedVersion:answered.interview.version,runId:answered.run.id});assert.equal(followUp.at(-1).persisted,true,JSON.stringify(followUp));
 interview=(await request('GET',`/interviews/${interview.id}`)).body;assert.equal(interview.questions.length,2);assert.equal(interview.questions[1].kind,'FOLLOW_UP');
 assert.ok(followUp.some(e=>e.event==='citation'&&e.persisted===true));
 checks.push({name:'Explicit upstream SSE provider fixture → tentative question deltas → LangGraph validation → Go commit → persisted citation/done; replay avoids duplicate model call',status:'passed'});
 const cancelId='fixture-cancel-request';const turn=(await request('POST',`/interviews/${interview.id}/turns`,{requestId:cancelId,expectedVersion:interview.version,intent:'ANSWER',text:'失败后读取稳定记录。'})).body;
 pendingModel=true;const entered=new Promise(done=>{waitingForModel=done});const pending=generation(interview.id,{requestId:cancelId,expectedVersion:turn.interview.version,runId:turn.run.id});
 await Promise.race([entered,delay(5000).then(()=>{throw new Error('provider fixture not reached')})]);
 await request('POST',`/interviews/${interview.id}/control`,{action:'CANCEL',requestId:cancelId});releaseModel();const cancelled=await pending;assert.equal(cancelled.at(-1).event,'error');
 interview=(await request('GET',`/interviews/${interview.id}`)).body;assert.equal(interview.questions.length,2);assert.equal(interview.turns.length,2);assert.equal(interview.runs[turn.run.id].status,'CANCELLED');
 checks.push({name:'Cancel during provider fixture blocks a stale question while retaining the saved answer',status:'passed'});
 pendingModel=false;
 interview=(await request('POST',`/interviews/${interview.id}/control`,{action:'FINISH',expectedVersion:interview.version})).body;
 const assessed=(await request('POST',`/interviews/${interview.id}/review`,{requestId:'fixture-reference-review'},201)).body;
 assert.ok(assessed.id);const reviewCalls=modelCalls;
 const replayed=(await request('POST',`/interviews/${interview.id}/review`,{requestId:'fixture-reference-review'})).body;assert.equal(replayed.replayed,true);assert.equal(replayed.assessment.id,assessed.id);assert.equal(modelCalls,reviewCalls);
 const report=(await request('POST',`/interviews/${interview.id}/report`,{assessmentId:assessed.id})).body;
 assert.equal(report.status,'PENDING_EVIDENCE');assert.equal(report.totalScore,null);assert.equal(report.archives[0].evaluation.dimensions.technicalCorrectness.level,3);assert.ok(report.suggestions.length);
 const suggestion=report.suggestions[0];
 const accepted=(await request('POST',`/reports/${report.id}/suggestions/${suggestion.id}`,{action:'ACCEPT',text:'用户编辑后确认的恢复测试'},201)).body;assert.ok(accepted.taskId);
 await request('POST',`/reports/${report.id}/suggestions/${suggestion.id}`,{action:'ACCEPT',text:'用户编辑后确认的恢复测试'});
 const tasks=(await request('GET','/tasks')).body.items;assert.equal(tasks.filter(task=>task.sourceSuggestionId===suggestion.id).length,1);
 checks.push({name:'Report Agent fixture persists cited dimensions, keeps missing groups null, replays the same assessment and creates exactly one explicitly accepted task',status:'passed'});
 let training=(await request('POST','/interviews',{consent:true,questionCount:3,codingEnabled:false,mode:'TRAINING'})).body;
 training=(await request('POST',`/interviews/${training.id}/plan/confirm`,{expectedVersion:training.version,planHash:training.plan.hash})).body;
 const trainingGeneration=await generation(training.id,{requestId:'fixture-training-question',expectedVersion:training.version});assert.equal(trainingGeneration.at(-1).persisted,true);
 training=(await request('GET',`/interviews/${training.id}`)).body;
 const trainingBefore=structuredClone(training),hintBody={requestId:'fixture-training-hint',kind:'HINT'};
 const hinted=(await request('POST',`/interviews/${training.id}/assistance`,hintBody)).body;
 assert.equal(hinted.persisted,true);assert.equal(hinted.interview.assisted,true);assert.equal(hinted.assistance.kind,'HINT');assert.equal(hinted.assistance.promptVersion,'training-assistance-v1');assert.deepEqual(hinted.interview.turns,trainingBefore.turns);assert.deepEqual(hinted.interview.questions,trainingBefore.questions);assert.equal(hinted.interview.stage,trainingBefore.stage);
 const hintCalls=modelCalls;
 const hintReplay=(await request('POST',`/interviews/${training.id}/assistance`,hintBody)).body;
 assert.equal(hintReplay.replayed,true);assert.equal(modelCalls,hintCalls);assert.deepEqual(hintReplay.assistance,hinted.assistance);assert.deepEqual(hintReplay.interview.questions,trainingBefore.questions);
 for(const kind of ['REFERENCE','CLARIFY']){await request('POST',`/interviews/${training.id}/assistance`,{...hintBody,kind},409);assert.equal(modelCalls,hintCalls)}
 checks.push({name:'Training HINT persists assistance provenance through real Go+BFF/provider fixture without answering/advancing; exact replay and changed-kind conflicts avoid another provider call',status:'passed'});
 const savedWithoutFutureKey=(await request('POST',`/interviews/${training.id}/turns`,{requestId:'answer-before-key-removal',expectedVersion:hintReplay.interview.version,intent:'ANSWER',text:'这个回答在移除模型Key后也应保留。'})).body;
 await request('DELETE','/me/model-config');
 const callsBeforeRemovedKey=modelCalls;
 const blockedAcceptedRun=(await request('POST',`/interviews/${training.id}/generate`,{requestId:'answer-before-key-removal',expectedVersion:savedWithoutFutureKey.interview.version,runId:savedWithoutFutureKey.run.id},503)).body;assert.equal(blockedAcceptedRun.error.code,'MODEL_KEY_REQUIRED');
 const preserved=(await request('GET',`/interviews/${training.id}`)).body;assert.equal(preserved.turns.length,1);assert.equal(preserved.turns[0].text,'这个回答在移除模型Key后也应保留。');assert.equal(preserved.runs[savedWithoutFutureKey.run.id].status,'FAILED');assert.equal(modelCalls,callsBeforeRemovedKey);
 const ruleWithoutKey=(await request('POST',`/interviews/${training.id}/intent`,{requestId:'rule-without-model-key',expectedVersion:preserved.version,text:'再说一次问题'})).body;assert.equal(ruleWithoutKey.intent,'REPEAT');assert.equal(ruleWithoutKey.source,'RULE');assert.equal(modelCalls,callsBeforeRemovedKey);
 const savedReviewWithoutKey=(await request('POST',`/interviews/${interview.id}/review`,{requestId:'fixture-reference-review'})).body;assert.equal(savedReviewWithoutKey.replayed,true);assert.equal(savedReviewWithoutKey.assessment.id,assessed.id);assert.equal(modelCalls,callsBeforeRemovedKey);
 checks.push({name:'Removing a key fails an already accepted generation run while retaining the answer; deterministic intent and replay of persisted review remain available without calling AI',status:'passed'});
}catch(error){failure=error}finally{releaseModel?.();for(const child of children.reverse())await stop(child);if(modelServer.listening){modelServer.closeAllConnections();await new Promise(done=>modelServer.close(done))}if(failure)await writeFile(resolve(testDir,'process-diagnostics.txt'),safeDiagnostic(children.map(c=>c.acceptanceLogs?.()??'').join('\n')));}
const result={status:failure?'failed':'passed',completedAt:new Date().toISOString(),storage:'mysql',redis:true,scope:'Real local Go+BFF HTTP with real MySQL and isolated Redis test database; per-user encrypted BYOK configuration, key isolation/rotation/deletion and eight explicit local Agent provider roles. Provider URL override exists only in the explicitly selected Go test binary. No external model, no Judge, no browser.',checks,modelFixtureCalls:modelCalls,fixtureRoles:modelRoles,fixtureCredentialAccounts:credentialCalls,generationTimings,processStopped:children.every(c=>c.exitCode!==null||c.signalCode!==null),...(failure?{error:safeDiagnostic(failure.stack??failure)}:{})};
if(args.get('--output'))await writeFile(resolve(args.get('--output')),JSON.stringify(result,null,2)+'\n');console.log(JSON.stringify(result,null,2));
if(failure)throw new Error(safeDiagnostic(failure.stack??failure));
