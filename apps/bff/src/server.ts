import Fastify, { type FastifyRequest } from 'fastify';
import cors from '@fastify/cors';
import { randomUUID } from 'node:crypto';
import { requestTraceparent } from './trace-context.ts';
import { planNextQuestion, type InterviewContext } from './agent.ts';
import { encodeEvent } from './events.ts';
import { analyzeResume } from './resume-agent.ts';
import { assessInterview } from './report-agent.ts';
import { createPlan } from './plan-agent.ts';
import {assistTraining} from './training-agent.ts';
import {analyzeJob} from './job-agent.ts';
import {withModelRun,type ModelRun} from './model-run.ts';
import { extractDocument, DocumentError } from './document-parser.ts';
import {IntentRequestSchema,ruleIntentDecision,classifyIntent,type IntentDecision} from './intent.ts';
import {withModelInputGuard} from './model-input-guard.ts';
import {withUserModelCredential,checkUserModelCredential,type UserModelCredential} from './user-model.ts';
import type { StreamEvent } from '@careerlab/stream-client';

const app=Fastify({logger:{redact:['req.headers.authorization','req.headers.cookie','req.body.apiKey','apiKey','*.apiKey']},bodyLimit:14*1024*1024,requestTimeout:130000});
const port=Number(process.env.BFF_PORT||3000), host=process.env.BFF_HOST||'127.0.0.1', goBase=(process.env.GO_API_URL||'http://127.0.0.1:8080').replace(/\/$/,''), serviceToken=process.env.SERVICE_TOKEN||'';
const allowed=new Set((process.env.ALLOWED_ORIGINS||'http://localhost:3001,http://127.0.0.1:3001,http://localhost:3004,http://127.0.0.1:3004').split(',').map(s=>s.trim()).filter(Boolean));
const isAllowedOrigin=(origin:string)=>allowed.has(origin);
await app.register(cors,{origin:(origin,cb)=>{if(!origin){cb(null,false);return}cb(null,isAllowedOrigin(origin))},credentials:true,methods:['GET','POST','PUT','PATCH','DELETE','OPTIONS'],allowedHeaders:['content-type','x-requested-with','traceparent']});
const requestTraceparents = new WeakMap<FastifyRequest,string>();
const responseTraceIds = new WeakMap<FastifyRequest,string>();
app.addHook('onRequest',async(req,reply)=>{requestTraceparents.set(req,requestTraceparent(typeof req.headers.traceparent==='string'?req.headers.traceparent:undefined));if(['POST','PUT','PATCH','DELETE'].includes(req.method)){const origin=req.headers.origin;if(origin&&!isAllowedOrigin(origin)){return reply.code(403).send({error:{code:'ORIGIN_DENIED',message:'请求来源未获准'}})}if(!origin&&req.headers['sec-fetch-site']==='cross-site')return reply.code(403).send({error:{code:'ORIGIN_REQUIRED',message:'缺少可信来源'}})}});
app.addHook('onSend',async(req,reply,payload)=>{const traceId=responseTraceIds.get(req);if(traceId&&!reply.hasHeader('x-trace-id'))reply.header('x-trace-id',traceId);return payload});
const goRequest=async(req:FastifyRequest,path:string,init:RequestInit={})=>{
  const headers=new Headers(init.headers);const cookie=req.headers.cookie;if(cookie)headers.set('cookie',cookie);headers.set('accept','application/json');headers.set('traceparent',requestTraceparents.get(req)??requestTraceparent());
  const response=await fetch(`${goBase}/api/v1${path}`,{...init,headers,signal:AbortSignal.timeout(125000)});const traceId=response.headers.get('x-trace-id');if(traceId)responseTraceIds.set(req,traceId);return response;
};
const forward=async(req:FastifyRequest,reply:any,path:string,init:RequestInit={})=>{
  const upstream=await goRequest(req,path,init);const body=await upstream.arrayBuffer();const contentType=upstream.headers.get('content-type');if(contentType)reply.header('content-type',contentType);
  reply.header('cache-control','no-store');
  for(const name of ['content-disposition','x-content-type-options','content-security-policy','x-trace-id']){const value=upstream.headers.get(name);if(value)reply.header(name,value);}
  const setCookie=upstream.headers.getSetCookie?.()??[];for(const c of setCookie)reply.header('set-cookie',setCookie);
  return reply.code(upstream.status).send(Buffer.from(body));
};
async function authorizedModelContext(req:FastifyRequest,path:string){
  if(!serviceToken)throw new Error('SERVICE_NOT_CONFIGURED');
  const response=await goRequest(req,path,{headers:{'x-service-token':serviceToken}});
  if(!response.ok){const value=await response.json().catch(()=>({error:{code:'CONTEXT_UNAVAILABLE'}})) as any;throw new Error(value.error?.code||'CONTEXT_UNAVAILABLE')}
  return response.json() as Promise<any>;
}
async function userCredential(req:FastifyRequest,expectedVersion?:number):Promise<UserModelCredential>{
 const value=await authorizedModelContext(req,`/internal/me/model-credential${expectedVersion===undefined?'':`?expectedVersion=${expectedVersion}`}`);
 if(typeof value.apiKey!=='string'||!value.apiKey||typeof value.model!=='string'||!value.model||typeof value.baseURL!=='string'||!value.baseURL||!Number.isSafeInteger(value.version)||value.version<1)throw new Error('MODEL_CREDENTIAL_UNAVAILABLE');
 return {provider:value.provider,apiKey:value.apiKey,model:value.model,baseURL:value.baseURL,version:value.version};
}
async function sharedModelQuota(req:FastifyRequest){
  if(process.env.ENFORCE_SHARED_MODEL_QUOTA!=='true')return;
  const quota=await goRequest(req,'/internal/quotas/model',{method:'POST',headers:{'x-service-token':serviceToken,'content-type':'application/json'},body:'{}'});
  if(!quota.ok){const denied=await quota.json().catch(()=>({error:{code:'QUOTA_UNAVAILABLE'}})) as any;throw new Error(denied.error?.code||'QUOTA_UNAVAILABLE')}
}
async function saveModelRun(req:FastifyRequest,run:ModelRun){
 const response=await goRequest(req,'/internal/model-runs',{method:'POST',headers:{'content-type':'application/json','x-service-token':serviceToken},body:JSON.stringify(run)});
 if(!response.ok)throw new Error('MODEL_RUN_SAVE_FAILED');
}
async function executeModel<T>(req:FastifyRequest,reply:any,role:string,requestId:string,prompt:string,invoke:(signal:AbortSignal)=>Promise<T>,external?:AbortSignal){
 const token=randomUUID(),abort=new AbortController();
 const close=()=>{if(!reply.raw.writableEnded)abort.abort(new Error('CLIENT_DISCONNECTED'))};
 reply.raw.once('close',close);const timer=setTimeout(()=>abort.abort(new Error('GENERATION_TIMEOUT')),120000);timer.unref();
 const signal=external?AbortSignal.any([external,abort.signal]):abort.signal;
 let acquired=false;
 try{
  const credential=await userCredential(req);
  const lease=await goRequest(req,'/internal/model-lease',{method:'POST',headers:{'content-type':'application/json','x-service-token':serviceToken},body:JSON.stringify({action:'ACQUIRE',token})});
  if(!lease.ok){const b=await lease.json() as any;throw new Error(b.error?.code||'QUOTA_UNAVAILABLE')};acquired=true;
  await sharedModelQuota(req);
  return await withUserModelCredential(credential,async()=>{
   const latest=await userCredential(req,credential.version);
   if(latest.provider!==credential.provider||latest.model!==credential.model||latest.baseURL!==credential.baseURL||latest.apiKey!==credential.apiKey)throw new Error('MODEL_CREDENTIAL_CHANGED');
  },()=>withModelRun(role,`${requestId.slice(0,80)}:${token}`,prompt,async()=>{
   const result=await invoke(signal);
   await checkUserModelCredential();
   return result;
  },run=>saveModelRun(req,run)));
 }finally{
  clearTimeout(timer);reply.raw.off('close',close);
  if(acquired)await goRequest(req,'/internal/model-lease',{method:'POST',headers:{'content-type':'application/json','x-service-token':serviceToken},body:JSON.stringify({action:'RELEASE',token})}).catch(()=>{});
 }
}
async function modelPreferences(req:FastifyRequest,id:string){
 const response=await goRequest(req,`/internal/model-context?interviewId=${encodeURIComponent(id)}`,{headers:{'x-service-token':serviceToken}});
 if(!response.ok)throw new Error('CONTEXT_UNAVAILABLE');
 return (await response.json() as any).items;
}
async function validateRetrieval(req:FastifyRequest,id:string,context:any){
 const envelope=context.retrievalValidation;
 if(!envelope)return;
 const response=await goRequest(req,`/internal/interviews/${encodeURIComponent(id)}/retrieval/validate`,{method:'POST',headers:{'content-type':'application/json','x-service-token':serviceToken},body:JSON.stringify(envelope)});
 if(!response.ok){const value=await response.json().catch(()=>({error:{code:'RETRIEVAL_UNAVAILABLE'}})) as any;throw new Error(value.error?.code||'RETRIEVAL_UNAVAILABLE');}
}
async function validateSourceContext(req:FastifyRequest,path:string,original:any,role:'resume'|'job'|'clarify'){
 const latest=await authorizedModelContext(req,path);
 const same=role==='resume'?latest.resume.id===original.resume.id&&latest.resume.hash===original.resume.hash:
  role==='job'?latest.inputHash===original.inputHash&&latest.job.stateVersion===original.job.stateVersion:
  latest.interview.version===original.interview.version&&latest.question.id===original.question.id&&latest.question.text===original.question.text;
 if(!same)throw new Error('VERSION_CONFLICT');
}
function modelError(reply:any,error:unknown){
  const raw=error instanceof Error?error.message:'';
  const code=['MODEL_KEY_REQUIRED','MODEL_CREDENTIAL_CHANGED','MODEL_CREDENTIAL_UNAVAILABLE','MODEL_CREDENTIAL_STORAGE_UNAVAILABLE','MODEL_CONFIG_UNAVAILABLE','MODEL_NOT_CONFIGURED','INVALID_MODEL_OUTPUT','INVALID_SOURCE_QUOTE','INVALID_EVIDENCE','CONSENT_REQUIRED','SOURCE_UNAVAILABLE','NOT_FOUND','UNAUTHENTICATED','INTERVIEW_NOT_COMPLETED','QUOTA_UNAVAILABLE','MODEL_BUDGET_EXHAUSTED','SERVICE_NOT_CONFIGURED','RUN_IN_PROGRESS','PLAN_FROZEN','FORMAL_MODE_RESTRICTION','INVALID_STATE','JOB_VERSION_FROZEN','VERSION_CONFLICT','RETRIEVAL_SCOPE_CHANGED','RETRIEVAL_EVIDENCE_CHANGED','RETRIEVAL_UNAVAILABLE'].includes(raw)?raw:'MODEL_OPERATION_FAILED';
  const status=code==='UNAUTHENTICATED'?401:code==='NOT_FOUND'?404:['CONSENT_REQUIRED','SOURCE_UNAVAILABLE','FORMAL_MODE_RESTRICTION'].includes(code)?403:['MODEL_CREDENTIAL_CHANGED','INTERVIEW_NOT_COMPLETED','RUN_IN_PROGRESS','PLAN_FROZEN','INVALID_STATE','JOB_VERSION_FROZEN','VERSION_CONFLICT','RETRIEVAL_SCOPE_CHANGED','RETRIEVAL_EVIDENCE_CHANGED'].includes(code)?409:code==='MODEL_BUDGET_EXHAUSTED'?429:['INVALID_MODEL_OUTPUT','INVALID_SOURCE_QUOTE','INVALID_EVIDENCE'].includes(code)?422:503;
  return reply.code(status).send({error:{code,message:code==='MODEL_KEY_REQUIRED'?'请先在设置中配置你自己的 API 密钥，才能使用 AI 功能。':code==='MODEL_CREDENTIAL_CHANGED'?'API 密钥配置已变化，请核对设置后重试。':code==='MODEL_NOT_CONFIGURED'?'模型服务尚未配置，本次没有生成分析。':'本次分析未能完成，已保存的原文和记录仍保留。'}});
}
app.post<{Body:{filename?:string;base64?:string;sourceId?:string}}>('/api/v1/files/extract',async(req,reply)=>{
  const who=await goRequest(req,'/me');if(!who.ok)return reply.code(who.status).send(await who.json());
  if(typeof req.body?.filename!=='string'||typeof req.body.base64!=='string')return reply.code(400).send({error:{code:'INVALID_FILE',message:'需要文件名和文件内容'}});
  if(req.body.sourceId!==undefined&&(typeof req.body.sourceId!=='string'||!req.body.sourceId||req.body.sourceId.length>128))return reply.code(400).send({error:{code:'INVALID_SOURCE',message:'来源标识无效。'}});
  try{
   let source:{version:number;allowModel:boolean}|undefined;
   const sourcePath=req.body.sourceId?`/admin/sources/${encodeURIComponent(req.body.sourceId)}/parse-context`:undefined;
   if(sourcePath){const response=await goRequest(req,sourcePath);if(!response.ok)return reply.code(response.status).send(await response.json());source=await response.json() as typeof source}
   const result=await extractDocument(req.body.filename,req.body.base64,source?.allowModel?'KNOWLEDGE':'LOCAL_ONLY');
   if(sourcePath){const response=await goRequest(req,sourcePath);if(!response.ok)return reply.code(response.status).send(await response.json());const latest=await response.json() as typeof source;if(latest?.version!==source?.version)return reply.code(409).send({error:{code:'SOURCE_CHANGED',message:'解析期间来源已变化，请重新上传。'}})}
   return result;
  }catch(error){const e=error instanceof DocumentError?error:new DocumentError('PARSE_FAILED','资料解析失败，没有保存结果。');return reply.code(e.code==='FILE_TOO_LARGE'?413:422).send({error:{code:e.code,message:e.message}})}
});
app.post<{Params:{id:string};Body:{requestId?:string}}>('/api/v1/resumes/:id/analyze',async(req,reply)=>{
  const requestId=req.body?.requestId;if(!requestId||requestId.length<8||requestId.length>128)return reply.code(400).send({error:{code:'INVALID_REQUEST_ID',message:'需要8至128字符requestId'}});
  try{
    const context=await authorizedModelContext(req,`/internal/resumes/${encodeURIComponent(req.params.id)}/analysis-context`);
    if(context.resume.analysis?.requestId===requestId)return reply.send({resume:context.resume,persisted:true,replayed:true});
    const result=await executeModel(req,reply,'RESUME',requestId,'resume-analysis-v1',signal=>withModelInputGuard(()=>validateSourceContext(req,`/internal/resumes/${encodeURIComponent(req.params.id)}/analysis-context`,context,'resume'),()=>analyzeResume(context,requestId,signal)));
    return forward(req,reply,`/internal/resumes/${encodeURIComponent(req.params.id)}/analysis`,{method:'POST',headers:{'content-type':'application/json','x-service-token':serviceToken},body:JSON.stringify(result)});
  }catch(error){return modelError(reply,error)}
});
app.post<{Params:{id:string};Body:{requestId?:string;allowModel?:boolean}}>('/api/v1/jobs/:id/analyze',async(req,reply)=>{
 const requestId=req.body?.requestId;
 if(!requestId||requestId.length<8||requestId.length>128)return reply.code(400).send({error:{code:'INVALID_REQUEST_ID',message:'需要8至128字符requestId'}});
 if(req.body.allowModel!==true)return reply.code(403).send({error:{code:'CONSENT_REQUIRED',message:'请明确授权本次将JD发送给配置的模型服务'}});
 try{
  const context=await authorizedModelContext(req,`/internal/jobs/${encodeURIComponent(req.params.id)}/analysis-context`);
  if(context.job.analysis?.requestId===requestId)return reply.send({job:context.job,persisted:true,replayed:true});
  const result=await executeModel(req,reply,'JOB',requestId,'job-requirements-v1',signal=>withModelInputGuard(()=>validateSourceContext(req,`/internal/jobs/${encodeURIComponent(req.params.id)}/analysis-context`,context,'job'),()=>analyzeJob(context,requestId,signal)));
  return forward(req,reply,`/internal/jobs/${encodeURIComponent(req.params.id)}/analysis`,{method:'POST',headers:{'content-type':'application/json','x-service-token':serviceToken},body:JSON.stringify(result)});
 }catch(error){return modelError(reply,error)}
});
app.post<{Params:{id:string};Body:{requestId?:string}}>('/api/v1/interviews/:id/plan/generate',async(req,reply)=>{
 const requestId=req.body?.requestId;if(!requestId||requestId.length<8||requestId.length>128)return reply.code(400).send({error:{code:'INVALID_REQUEST_ID',message:'需要8至128字符requestId'}});
 try{
  const context=await authorizedModelContext(req,`/internal/interviews/${encodeURIComponent(req.params.id)}/plan-context`);
  if(context.interview.planProposal?.requestId===requestId)return reply.send({interview:context.interview,persisted:true,replayed:true});
  context.preferences=await modelPreferences(req,req.params.id);const result=await executeModel(req,reply,'PLAN',requestId,'interview-plan-v1',signal=>withModelInputGuard(()=>validateRetrieval(req,req.params.id,context),()=>createPlan(context,requestId,signal)));
  return forward(req,reply,`/internal/interviews/${encodeURIComponent(req.params.id)}/plan`,{method:'POST',headers:{'content-type':'application/json','x-service-token':serviceToken},body:JSON.stringify(result)});
 }catch(error){return modelError(reply,error)}
});
app.post<{Params:{id:string};Body:{requestId?:string;kind?:string}}>('/api/v1/interviews/:id/assistance',async(req,reply)=>{
 const requestId=req.body?.requestId,kind=req.body?.kind;
 if(!requestId||requestId.length<8||requestId.length>128||!['HINT','REFERENCE','FEEDBACK','CLARIFY'].includes(kind??''))return reply.code(400).send({error:{code:'INVALID_ASSISTANCE',message:'需要有效请求标识和辅助类型'}});
 try{
  const context=await authorizedModelContext(req,`/internal/interviews/${encodeURIComponent(req.params.id)}/assistance-context?kind=${encodeURIComponent(kind!)}`);
  const saved=context.interview.assistance?.find((a:any)=>a.requestId===requestId);if(saved){if(saved.kind!==kind)return reply.code(409).send({error:{code:'IDEMPOTENCY_CONFLICT',message:'同一请求标识不能更改辅助类型'}});const current=await goRequest(req,`/interviews/${encodeURIComponent(req.params.id)}`);if(!current.ok)return reply.code(current.status).send(await current.json());return reply.send({interview:await current.json(),assistance:saved,persisted:true,replayed:true})};
  const result=await executeModel(req,reply,'QUESTION',requestId,kind==='CLARIFY'?'question-clarification-v1':'training-assistance-v1',signal=>withModelInputGuard(()=>kind==='CLARIFY'?validateSourceContext(req,`/internal/interviews/${encodeURIComponent(req.params.id)}/assistance-context?kind=CLARIFY`,context,'clarify'):validateRetrieval(req,req.params.id,context),()=>assistTraining(context,requestId,kind!,signal)));
  return forward(req,reply,`/internal/interviews/${encodeURIComponent(req.params.id)}/assistance`,{method:'POST',headers:{'content-type':'application/json','x-service-token':serviceToken},body:JSON.stringify(result)});
 }catch(error){return modelError(reply,error)}
});
app.post<{Params:{id:string};Body:{requestId?:string}}>('/api/v1/interviews/:id/review',async(req,reply)=>{
  const requestId=req.body?.requestId;if(!requestId||requestId.length<8||requestId.length>128)return reply.code(400).send({error:{code:'INVALID_REQUEST_ID',message:'需要8至128字符requestId'}});
  try{
    const context=await authorizedModelContext(req,`/internal/interviews/${encodeURIComponent(req.params.id)}/assessment-context?requestId=${encodeURIComponent(requestId)}`);
    if(context.savedAssessment)return reply.send({assessment:context.savedAssessment,persisted:true,replayed:true});
    const result=await executeModel(req,reply,'ASSESSMENT',requestId,'review-agent-v1',signal=>withModelInputGuard(()=>validateRetrieval(req,req.params.id,context),()=>assessInterview(context,requestId,signal)));
    return forward(req,reply,`/internal/interviews/${encodeURIComponent(req.params.id)}/assessments`,{method:'POST',headers:{'content-type':'application/json','x-service-token':serviceToken},body:JSON.stringify(result)});
  }catch(error){return modelError(reply,error)}
});
app.post<{Params:{id:string}}>('/api/v1/interviews/:id/intent',async(req,reply)=>{
 const parsed=IntentRequestSchema.safeParse(req.body);
 if(!parsed.success)return reply.code(400).send({error:{code:'INVALID_INPUT',message:'请提供当前版本、请求标识及1至8000字符输入'}});
 const input=parsed.data,path=`/interviews/${encodeURIComponent(req.params.id)}`;
 async function current(){
  const response=await goRequest(req,path);
  if(!response.ok){reply.code(response.status).send(await response.json());return null;}
  const i=await response.json() as any;
  if(i.version!==input.expectedVersion){reply.code(409).send({error:{code:'VERSION_CONFLICT',message:'场次状态已变化，输入仍保留，请核对后重试'}});return null;}
  if(!['IN_PROGRESS','PAUSED'].includes(i.status)||['CODING','WRAP_UP'].includes(i.stage)||Object.values(i.runs??{}).some((r:any)=>r.status==='RUNNING')){
   reply.code(409).send({error:{code:'INVALID_STATE',message:'当前状态不能处理问答输入，请先查看已保存记录'}});return null;
  }
  return i;
 }
 const initial=await current();if(!initial)return;
 const modeAllowed=(i:any,d:IntentDecision)=>{
  if(i.mode==='FORMAL'&&['HINT','REFERENCE','FEEDBACK'].includes(d.intent)){
   reply.code(403).send({error:{code:'FORMAL_MODE_RESTRICTION',message:'正式模拟不能请求提示、参考或实时反馈。原文未保存为回答。'}});return false;
  }
  if(i.status==='PAUSED'&&d.intent!=='RESUME'){
   reply.code(409).send({error:{code:'INVALID_STATE',message:'面试已暂停，请先明确恢复。原文仍保留。'}});return false;
  }
  return true;
 };
 try{
  let decision=ruleIntentDecision(input);
  if(decision&&!modeAllowed(initial,decision))return;
  if(!decision)decision=await executeModel(req,reply,'QUESTION',input.requestId,'input-intent-v1',signal=>classifyIntent(input,signal));
  const latest=await current();if(!latest||!modeAllowed(latest,decision))return;
  return reply.send({...decision,expectedVersion:input.expectedVersion,persisted:false});
 }catch(error){return modelError(reply,error)}
});
app.all('/api/v1/*',async(req,reply)=>{
  if(req.url.includes('/generate')) return reply.code(404).send({error:{code:'NOT_FOUND',message:'生成入口未找到'}});
  const path=req.url.slice('/api/v1'.length);const method=req.method;const body=['GET','HEAD'].includes(method)?undefined:JSON.stringify(req.body??{});
  return forward(req,reply,path,{method,body,headers:body?{'content-type':'application/json'}:undefined});
});
function sse(reply:any){reply.hijack();reply.raw.writeHead(200,{'content-type':'text/event-stream; charset=utf-8','cache-control':'no-cache, no-transform','connection':'keep-alive','x-accel-buffering':'no'});reply.raw.flushHeaders?.()}
function event(reply:any,name:StreamEvent['event'],data:Omit<StreamEvent,'event'>){reply.raw.write(encodeEvent(name,data))}
async function failRun(req:FastifyRequest,id:string,runId:string,code:string,message:string){
  await goRequest(req,`/interviews/${encodeURIComponent(id)}/runs/${encodeURIComponent(runId)}/failure`,{method:'POST',headers:{'content-type':'application/json','x-service-token':serviceToken},body:JSON.stringify({code,message})}).catch(()=>{});
}
app.post<{Params:{id:string};Body:{requestId?:string;expectedVersion?:number;runId?:string}}>('/api/v1/interviews/:id/generate',async(req,reply)=>{
  const id=req.params.id, requestId=req.body?.requestId||randomUUID();
  if(!serviceToken)return reply.code(503).send({error:{code:'SERVICE_NOT_CONFIGURED',message:'BFF 内部服务身份未配置'}});
  const who=await goRequest(req,'/me');if(!who.ok)return reply.code(who.status).send(await who.json().catch(()=>({error:{code:'UNAUTHENTICATED',message:'请先登录'}})));
  try{await userCredential(req)}catch(error){
   if(typeof req.body?.runId==='string'&&req.body.runId)await failRun(req,id,req.body.runId,'MODEL_KEY_REQUIRED','请在设置中配置自己的 API 密钥，已保存的回答仍保留。');
   return modelError(reply,error);
  }
  let runId=req.body?.runId;let interview:any;
  if(!runId){
    if(!Number.isInteger(req.body?.expectedVersion))return reply.code(400).send({error:{code:'EXPECTED_VERSION_REQUIRED',message:'需要当前面试版本'}});
    const start=await goRequest(req,`/interviews/${encodeURIComponent(id)}/start`,{method:'POST',headers:{'content-type':'application/json'},body:JSON.stringify({requestId,expectedVersion:req.body!.expectedVersion})});
    if(!start.ok)return reply.code(start.status).send(await start.json().catch(()=>({error:{code:'START_FAILED',message:'无法开始生成'}})));
    const value=await start.json() as any;runId=value.run?.id;interview=value.interview;
  }
  if(typeof runId!=='string'||!runId)return reply.code(400).send({error:{code:'RUN_REQUIRED',message:'没有可继续的有效生成任务'}});
  const contextResponse=await goRequest(req,`/internal/interviews/${encodeURIComponent(id)}/context`,{headers:{'x-service-token':serviceToken}});
  if(!contextResponse.ok){if(interview)await failRun(req,id,runId,'CONTEXT_UNAVAILABLE','面试上下文不可用');return reply.code(contextResponse.status).send(await contextResponse.json().catch(()=>({error:{code:'CONTEXT_UNAVAILABLE',message:'面试上下文不可用'}})))}
  const context=await contextResponse.json() as InterviewContext;
  const current=context.interview.runs?.[runId];if(!current||current.status!=='RUNNING'||current.requestId!==requestId){return reply.code(409).send({error:{code:'RUN_NOT_ACTIVE',message:'生成任务已结束或不可用'}})}
  // The Go/Redis model lease is the distributed authority. An in-process
  // run set would only make one BFF replica stricter than another and would
  // disappear on restart.
  sse(reply);let seq=0;let closed=false;const abort=new AbortController();
  const timeout=setTimeout(()=>abort.abort(new Error('GENERATION_TIMEOUT')),120000);timeout.unref();
  const heartbeat=setInterval(()=>{if(!closed&&!reply.raw.writableEnded)reply.raw.write(': heartbeat\n\n')},15000);heartbeat.unref();
  reply.raw.on('close',()=>{if(!reply.raw.writableEnded){closed=true;abort.abort();void goRequest(req,`/interviews/${encodeURIComponent(id)}/control`,{method:'POST',headers:{'content-type':'application/json'},body:JSON.stringify({action:'CANCEL',requestId})}).catch(()=>{})}});
  const base={schemaVersion:1 as const,interviewId:id,runId,sequence:0};
  event(reply,'meta',{...base,sequence:seq++});event(reply,'stage',{...base,sequence:seq++,stage:'planning',status:'running'});
  try{
    context.preferences=await modelPreferences(req,id);
    const decision=await executeModel(req,reply,'QUESTION',runId,'dynamic-interviewer-v1',signal=>withModelInputGuard(()=>validateRetrieval(req,id,context),()=>planNextQuestion(context,signal,(text,reset)=>{
     if(!closed&&!abort.signal.aborted)event(reply,'delta',{...base,sequence:seq++,text,reset:reset===true,tentative:true});
    })),abort.signal);
    if(closed||abort.signal.aborted)return;
    const commit=await goRequest(req,`/interviews/${encodeURIComponent(id)}/runs/${encodeURIComponent(runId)}/result`,{method:'POST',headers:{'content-type':'application/json','x-service-token':serviceToken},body:JSON.stringify(decision)});
    if(!commit.ok){const error=await commit.json().catch(()=>({error:{code:'SAVE_FAILED',message:'问题未能保存'}}));throw new Error(error.error?.code||'SAVE_FAILED')}
    const saved=await commit.json() as any;const payload={...base,sequence:seq++,question:saved.question,interview:saved.interview};event(reply,'question',payload);
    if(saved.question?.evidenceIds?.length)event(reply,'citation',{...base,sequence:seq++,evidenceIds:saved.question.evidenceIds,persisted:true});
    event(reply,'done',{...base,sequence:seq++,persisted:true,nextState:'waiting_for_answer'});
  }catch(error){
    const rawCode=error instanceof Error?error.message:'GENERATION_FAILED';
    const code=['MODEL_KEY_REQUIRED','MODEL_CREDENTIAL_CHANGED','MODEL_CREDENTIAL_UNAVAILABLE','MODEL_CREDENTIAL_STORAGE_UNAVAILABLE','MODEL_CONFIG_UNAVAILABLE','MODEL_NOT_CONFIGURED','INVALID_EVIDENCE','INVALID_FOLLOW_UP','INVALID_MODEL_OUTPUT','SAVE_FAILED','RUN_NOT_ACTIVE','RUN_IN_PROGRESS','QUOTA_UNAVAILABLE','MODEL_BUDGET_EXHAUSTED','RETRIEVAL_SCOPE_CHANGED','RETRIEVAL_EVIDENCE_CHANGED','RETRIEVAL_UNAVAILABLE'].includes(rawCode)?rawCode:'GENERATION_FAILED';const message=code==='MODEL_KEY_REQUIRED'?'请先在设置中配置你自己的 API 密钥。已保存的回答仍保留。':code==='MODEL_CREDENTIAL_CHANGED'?'API 密钥配置已变化，本次未保存新问题。':code==='MODEL_NOT_CONFIGURED'?'模型服务尚未配置，本次没有生成问题。已保存的回答仍保留。':code==='RUN_IN_PROGRESS'?'同一账号已有模型生成正在执行，请等待当前任务结束后查询保存结果。':code==='INVALID_EVIDENCE'?'模型输出引用了本次授权范围外的资料，本次没有保存问题。':['QUOTA_UNAVAILABLE','MODEL_BUDGET_EXHAUSTED'].includes(code)?'共享模型额度不可用或今日额度已用完。已保存的回答仍保留。':'问题生成或保存失败，本次没有生成成功结果。';
    if(!closed){if(code!=='RUN_IN_PROGRESS')await failRun(req,id,runId,code,message);event(reply,'error',{...base,sequence:seq++,code,message,persisted:false})}
  }finally{clearTimeout(timeout);clearInterval(heartbeat);if(!reply.raw.writableEnded)reply.raw.end()}
});
app.get('/health',async()=>({status:'ok',modelConfigured:false,aiCredentialMode:'USER_API_KEY',userKeyRequired:true}));
const close=async()=>{await app.close();process.exit(0)};process.on('SIGINT',close);process.on('SIGTERM',close);
await app.listen({host,port});
