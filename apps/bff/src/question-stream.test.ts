import {withUserModelCredential} from './user-model.ts';
import {test} from 'node:test';
import assert from 'node:assert/strict';
import {createServer} from 'node:http';
import {once} from 'node:events';
import {planNextQuestion,type InterviewContext} from './agent.ts';
import {questionPrefix,QuestionStream} from './question-stream.ts';

test('只预览顶层question，跨转义与unicode片段无损且不暴露其他JSON字段',()=>{
 const decision={reasoning:{question:'NEVER_SHOW'},question:'中文 "引号"\n🙂',evidenceIds:['PRIVATE_METADATA']};
 const raw=JSON.stringify(decision).replace('🙂','\\ud83d\\ude42');
 const pieces:string[]=[];const stream=new QuestionStream(text=>pieces.push(text));
 for(const char of raw)stream.push({tool_call_chunks:[{index:0,args:char}]});
 stream.verify(decision.question);assert.equal(pieces.join(''),decision.question);
 assert.equal(questionPrefix('{"other":"question: false"'),'');
 assert.throws(()=>stream.push({tool_call_chunks:[{index:1,args:'{}'}]}),/INVALID/);
 const wrong=new QuestionStream(()=>{});wrong.push({tool_call_chunks:[{args:'{"question":"draft'}]});
 assert.throws(()=>wrong.verify('different'),/INVALID/);
});

test('真实HTTP上游SSE在模型结束前传出题干delta，最终仍经结构校验',async()=>{
 let release!:()=>void,seen!:()=>void;
 const gate=new Promise<void>(resolve=>{release=resolve}),preview=new Promise<void>(resolve=>{seen=resolve});
 const errors:unknown[]=[],pieces:string[]=[];
 const server=createServer(async(req,res)=>{
  try{
   let raw='';for await(const part of req)raw+=part;
   const input=JSON.parse(raw);assert.equal(input.stream,true);
   const name=input.tools?.[0]?.function.name??input.response_format?.json_schema?.name,useTools=Boolean(input.tools?.length);
   assert.equal(name,'careerlab_interview_decision');
   res.writeHead(200,{'content-type':'text/event-stream'});
   const send=(delta:any,finish_reason:string|null=null)=>res.write('data: '+JSON.stringify({id:'stream-fixture',object:'chat.completion.chunk',created:1,model:'local-stream-fixture',choices:[{index:0,delta,finish_reason}]})+'\n\n');
   send(useTools?{tool_calls:[{index:0,id:'call',type:'function',function:{name,arguments:'{"question":"中文'}}]}:{content:'{"question":"中文'});
   await gate;
   const tail='题干🙂","stage":"FOUNDATION","kind":"MAIN","evidenceIds":[]}';
   send(useTools?{tool_calls:[{index:0,function:{arguments:tail}}]}:{content:tail});
   send({},useTools?'tool_calls':'stop');res.end('data: [DONE]\n\n');
  }catch(error){errors.push(error);if(!res.headersSent)res.writeHead(500);res.end();}
 });
 const previous={MODEL_API_KEY:process.env.MODEL_API_KEY,MODEL_BASE_URL:process.env.MODEL_BASE_URL,MODEL_NAME:process.env.MODEL_NAME};
 try{
  server.listen(0,'127.0.0.1');await once(server,'listening');const address=server.address();assert.ok(address&&typeof address!=='string');
  await withUserModelCredential({provider:'OPENAI',apiKey:'local-stream-fixture-only',baseURL:`http://127.0.0.1:${address.port}/v1`,model:'local-stream-fixture',version:1},async()=>{},async()=>{
  const context:InterviewContext={interview:{id:'i',mode:'FORMAL',version:1,stage:'FOUNDATION',questionCount:3,questions:[],turns:[],runs:{}},allowedEvidenceIds:[]};
  let complete=false;
  const result=planNextQuestion(context,AbortSignal.timeout(15000),(text)=>{pieces.push(text);seen();}).finally(()=>{complete=true});
  await Promise.race([preview,result.then(()=>{throw new Error('No question delta before completion')})]);
  assert.equal(complete,false);assert.equal(pieces.join(''),'中文');
  release();const question=await result;assert.equal(question.question,'中文题干🙂');assert.equal(pieces.join(''),question.question);assert.deepEqual(errors,[]);
 });
 }finally{
  release();for(const [key,value] of Object.entries(previous)){if(value===undefined)delete process.env[key];else process.env[key]=value;}
  server.closeAllConnections();await new Promise<void>(done=>server.close(()=>done()));
 }
});
