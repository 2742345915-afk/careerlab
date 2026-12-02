import {withUserModelCredential} from './user-model.ts';
import {test} from 'node:test';
import assert from 'node:assert/strict';
import {createServer} from 'node:http';
import {once} from 'node:events';
import {z} from 'zod';
import {runStructuredAgent} from './structured-agent.ts';
import {withModelInputGuard} from './model-input-guard.ts';

test('资料在首次模型请求后撤回，schema修正前重新检查并拒绝第二次发送',async()=>{
 let calls=0,checks=0;
 const server=createServer(async(req,res)=>{
  for await(const _ of req){}
  calls++;
  res.writeHead(200,{'content-type':'application/json'}).end(JSON.stringify({id:'guard-fixture',object:'chat.completion',created:1,model:'local-guard-fixture',choices:[{index:0,message:{role:'assistant',content:JSON.stringify({value:'invalid-schema'})},finish_reason:'stop'}]}));
 });
 const previous={MODEL_API_KEY:process.env.MODEL_API_KEY,MODEL_BASE_URL:process.env.MODEL_BASE_URL,MODEL_NAME:process.env.MODEL_NAME};
 try{
  server.listen(0,'127.0.0.1');await once(server,'listening');const address=server.address();assert.ok(address&&typeof address!=='string');
  await withUserModelCredential({provider:'OPENAI',apiKey:'local-guard-fixture-only',baseURL:`http://127.0.0.1:${address.port}/v1`,model:'local-guard-fixture',version:1},async()=>{},async()=>{
  await assert.rejects(withModelInputGuard(async()=>{if(++checks>1)throw new Error('SOURCE_UNAVAILABLE');},()=>runStructuredAgent('guard_fixture','guard-fixture-v1',z.object({value:z.number()}),'Return the requested structure.',{text:'explicit test fixture'})),/SOURCE_UNAVAILABLE/);
  assert.equal(checks,2);assert.equal(calls,1);
 });
 }finally{
  for(const [key,value] of Object.entries(previous)){if(value===undefined)delete process.env[key];else process.env[key]=value;}
  server.closeAllConnections();await new Promise<void>(done=>server.close(()=>done()));
 }
});

test('SDK结构错误仅允许一次修正，持续失败后无第三次provider调用',async()=>{
 let calls=0,validAfterRepair=true;
 const server=createServer(async(req,res)=>{
  for await(const _ of req){}
  const value=validAfterRepair&&++calls===2?7:'invalid';
  if(!validAfterRepair)calls++;
  res.writeHead(200,{'content-type':'application/json'}).end(JSON.stringify({id:'bounded-fixture',object:'chat.completion',created:1,model:'local-guard-fixture',choices:[{index:0,message:{role:'assistant',content:JSON.stringify({value})},finish_reason:'stop'}]}));
 });
 const previous={MODEL_API_KEY:process.env.MODEL_API_KEY,MODEL_BASE_URL:process.env.MODEL_BASE_URL,MODEL_NAME:process.env.MODEL_NAME};
 try{
  server.listen(0,'127.0.0.1');await once(server,'listening');const address=server.address();assert.ok(address&&typeof address!=='string');
  await withUserModelCredential({provider:'OPENAI',apiKey:'local-guard-fixture-only',baseURL:`http://127.0.0.1:${address.port}/v1`,model:'local-guard-fixture',version:1},async()=>{},async()=>{
  const invoke=()=>runStructuredAgent('bounded_fixture','bounded-fixture-v1',z.object({value:z.number()}),'Return the requested structure.',{text:'explicit test fixture'});
  const repaired=await invoke();assert.equal(repaired.result.value,7);assert.equal(calls,2);
  validAfterRepair=false;calls=0;await assert.rejects(invoke(),/INVALID_MODEL_OUTPUT/);assert.equal(calls,2);
 });
 }finally{
  for(const [key,value] of Object.entries(previous)){if(value===undefined)delete process.env[key];else process.env[key]=value;}
  server.closeAllConnections();await new Promise<void>(done=>server.close(()=>done()));
 }
});
