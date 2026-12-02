import {test} from 'node:test';
import assert from 'node:assert/strict';
import {createServer} from 'node:http';
import {once} from 'node:events';
import {z} from 'zod';
import {withUserModelCredential,userModelSettings} from './user-model.ts';
import {runStructuredAgent} from './structured-agent.ts';

test('全局环境密钥不能代替用户密钥，离开账号作用域后拒绝AI',async()=>{
 const previous=process.env.MODEL_API_KEY;
 process.env.MODEL_API_KEY='global-key-must-never-be-used';
 try {
  assert.throws(()=>userModelSettings(),/MODEL_KEY_REQUIRED/);
  await assert.rejects(runStructuredAgent('no_user_key','test',z.object({value:z.number()}),'Return a number.',{text:'test'}),/MODEL_KEY_REQUIRED/);
  await withUserModelCredential({provider:'OPENAI',model:'scoped-model',apiKey:'user-only-key',baseURL:'https://api.openai.com/v1',version:1},async()=>{},async()=>assert.equal(userModelSettings().apiKey,'user-only-key'));
  assert.throws(()=>userModelSettings(),/MODEL_KEY_REQUIRED/);
 } finally { if(previous===undefined)delete process.env.MODEL_API_KEY;else process.env.MODEL_API_KEY=previous; }
});

test('两个账号并发时实际provider请求各用本人key和model，不串账号凭据',async()=>{
 const received:string[]=[],errors:unknown[]=[];
 let both!:()=>void;const gate=new Promise<void>(resolve=>{both=resolve});
 const server=createServer(async(req,res)=>{
  try {
   let raw='';for await(const part of req)raw+=part;
   const body=JSON.parse(raw),input=JSON.parse(body.messages.find((message:any)=>message.role==='user').content);
   assert.equal(req.headers.authorization,`Bearer fixture-key-${input.account}`);
   assert.equal(body.model,`fixture-model-${input.account}`);
   assert.ok(!raw.includes(`fixture-key-${input.account}`),'key must not be included in model prompts');
   received.push(input.account);if(received.length===2)both();await gate;
   res.writeHead(200,{'content-type':'application/json'}).end(JSON.stringify({id:'isolated-fixture',object:'chat.completion',created:1,model:body.model,choices:[{index:0,message:{role:'assistant',content:JSON.stringify({account:input.account})},finish_reason:'stop'}]}));
  }catch(error){errors.push(error);both();res.writeHead(500).end();}
 });
 try {
  server.listen(0,'127.0.0.1');await once(server,'listening');const address=server.address();assert.ok(address&&typeof address!=='string');
  const replies=await Promise.all(['a','b'].map(account=>withUserModelCredential({provider:'OPENAI',apiKey:`fixture-key-${account}`,model:`fixture-model-${account}`,baseURL:`http://127.0.0.1:${address.port}/v1`,version:1},async()=>{},()=>runStructuredAgent('isolated_credential','test',z.object({account:z.string()}),'Return the requested account.',{account},AbortSignal.timeout(15000)))));
  assert.deepEqual(replies.map(reply=>reply.result.account),['a','b']);assert.deepEqual(received.sort(),['a','b']);assert.deepEqual(errors,[]);
 } finally { both();server.closeAllConnections();await new Promise<void>(done=>server.close(()=>done())); }
});

test('OpenAI兼容的三家供应商都使用用户选择的地址、Bearer key和模型',async()=>{
 const requests:{path:string;authorization:string;model:string}[]=[];
 const server=createServer(async(req,res)=>{
  let raw='';for await(const part of req)raw+=part;
  const body=JSON.parse(raw);
  requests.push({path:req.url??'',authorization:String(req.headers.authorization??''),model:String(body.model??'')});
  res.writeHead(200,{'content-type':'application/json'}).end(JSON.stringify({id:'provider-fixture',object:'chat.completion',created:1,model:body.model,choices:[{index:0,message:{role:'assistant',content:'{"value":1}'},finish_reason:'stop'}]}));
 });
 try {
  server.listen(0,'127.0.0.1');await once(server,'listening');const address=server.address();assert.ok(address&&typeof address!=='string');
  const providers=[['OPENAI','openai-key','openai-model'],['DEEPSEEK','deepseek-key','deepseek-model'],['DASHSCOPE','dashscope-key','qwen-plus'] ] as const;
  for(const [provider,apiKey,model] of providers){
    const generated:{result:{value:number}}=await withUserModelCredential({provider,apiKey,model,baseURL:`http://127.0.0.1:${address.port}/v1`,version:1},async()=>{},()=>runStructuredAgent(`provider_${provider}`,'test',z.object({value:z.number()}),'Return a number.',{provider},AbortSignal.timeout(15000)));
    assert.equal(generated.result.value,1);
  }
  assert.deepEqual(requests.map(item=>item.path),['/v1/chat/completions','/v1/chat/completions','/v1/chat/completions']);
  assert.deepEqual(requests.map(item=>item.authorization),providers.map(([,key])=>`Bearer ${key}`));
  assert.deepEqual(requests.map(item=>item.model),providers.map(([, ,model])=>model));
 } finally { server.closeAllConnections();await new Promise<void>(done=>server.close(()=>done())); }
});

test('用户密钥在首次调用后撤销，schema修正前再次校验且不会第二次送模',async()=>{
 let calls=0,checks=0;
 const server=createServer(async(req,res)=>{
  for await(const _ of req){}calls++;
  res.writeHead(200,{'content-type':'application/json'}).end(JSON.stringify({id:'revoked-fixture',object:'chat.completion',created:1,model:'fixture',choices:[{index:0,message:{role:'assistant',content:'{"value":"invalid"}'},finish_reason:'stop'}]}));
 });
 try {
  server.listen(0,'127.0.0.1');await once(server,'listening');const address=server.address();assert.ok(address&&typeof address!=='string');
  await assert.rejects(withUserModelCredential({provider:'OPENAI',apiKey:'fixture-revoked',model:'fixture',baseURL:`http://127.0.0.1:${address.port}/v1`,version:1},async()=>{if(++checks>1)throw new Error('MODEL_CREDENTIAL_CHANGED');},()=>runStructuredAgent('revoked_credential','test',z.object({value:z.number()}),'Return a number.',{text:'fixture'})),/MODEL_CREDENTIAL_CHANGED/);
  assert.equal(calls,1);assert.equal(checks,2);
 } finally { server.closeAllConnections();await new Promise<void>(done=>server.close(()=>done())); }
});
