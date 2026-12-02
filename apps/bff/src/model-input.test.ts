import {withUserModelCredential} from './user-model.ts';
import {test} from 'node:test';
import assert from 'node:assert/strict';
import {createServer} from 'node:http';
import {once} from 'node:events';
import {analyzeResume} from './resume-agent.ts';
import {createPlan} from './plan-agent.ts';
import {planNextQuestion} from './agent.ts';
import {assistTraining} from './training-agent.ts';
import {assessInterview} from './report-agent.ts';

test('实际 provider 请求不包含未确认资料、内部哈希、回放记录或未选定判题输出',async()=>{
 const forbidden='DO_NOT_SEND';
 const slots=[0,1,2].map(n=>({id:`slot-${n}`,stage:'FOUNDATION',target:'事务练习',weight:{numerator:1,denominator:3}}));
 const context:any={
  interview:{id:'interview',version:7,mode:'TRAINING',stage:'FOUNDATION',questionCount:3,codingEnabled:true,rubricVersion:'rubric-v1',assisted:true,plan:{slots,hash:`${forbidden}_PLAN_HASH`,version:'plan-v1'},questions:[],turns:[{id:'turn',questionId:'question',groupId:'slot-0',intent:'ANSWER',text:'已保存回答'}],requests:{private:`${forbidden}_REPLAY`},runs:{private:`${forbidden}_RUN`},planProposal:{text:`${forbidden}_PRIOR_PLAN`}},
  resume:{id:'resume',name:'选定简历',version:1,text:'UNCONFIRMED_RESUME_FULLTEXT',hash:`${forbidden}_SOURCE_HASH`,ownerId:`${forbidden}_OWNER`,analysis:{claims:[{text:`${forbidden}_PROPOSAL`}]},claims:[{id:'confirmed-claim',text:'用户确认的经历',anchor:'段落1',confirmed:true},{id:`${forbidden}_UNCONFIRMED_CLAIM`,text:`${forbidden}_UNCONFIRMED_CLAIM_TEXT`,confirmed:false}]},
  job:{id:'job',title:'后端岗位',company:'示例公司',jd:'UNCONFIRMED_JD_FULLTEXT',requirementsConfirmed:false,requirements:[{id:`${forbidden}_UNCONFIRMED_REQUIREMENT`,text:`${forbidden}_UNCONFIRMED_REQUIREMENT_TEXT`}],analysis:{text:`${forbidden}_JD_PROPOSAL`},sourceUrl:`${forbidden}_SOURCE_URL`},
  question:{id:'question',groupId:'slot-0',text:'事务如何提交？',stage:'FOUNDATION',kind:'MAIN'},
  preferences:[{category:'GOAL',content:'已确认的练习目标',state:'ACTIVE',confirmedAt:'2026-01-01',ownerId:`${forbidden}_PREFERENCE_OWNER`,sources:[{id:`${forbidden}_PREFERENCE_SOURCE`}]},{category:'GOAL',content:`${forbidden}_UNCONFIRMED_MEMORY`,state:'PROPOSED',confirmedAt:null}],
  allowedEvidenceIds:['resume','job','confirmed-claim','turn',`${forbidden}_UNCONFIRMED_CLAIM`,`${forbidden}_UNCONFIRMED_REQUIREMENT`],
  retrievalEvidence:{purpose:'MODEL',role:'QUESTION',strategy:'MYSQL_FULLTEXT_NGRAM_SPARSE_VECTOR_RRF',vectorAvailable:true,items:[{id:'public-chunk',versionId:'public-version',documentId:'public-document',sourceId:'public-source',sourceVersion:2,version:1,title:'授权技术材料',contentType:'TECHNICAL',text:'AUTHORIZED_PUBLIC_REFERENCE',ordinal:0,originalUrl:'https://example.test/reference',hash:`${forbidden}_RETRIEVAL_HASH`,licenseEvidence:`${forbidden}_LICENSE`,score:7,fusionScore:0.03,rankSources:['FULLTEXT','KEYWORD','SPARSE_VECTOR']}]},
  retrievalValidation:{packageHash:`${forbidden}_PACKAGE_HASH`,scope:`${forbidden}_PACKAGE_SCOPE`},
  groupEvidence:{'slot-0':{assigned:true,answered:true,skippedWithoutAnswer:false,allowedEvidence:{turn:true}}},
  selectedSubmission:{id:'selected-submission',language:'GO',code:'SELECTED_CODE',hash:`${forbidden}_CODE_HASH`,attempts:[{message:`${forbidden}_OTHER_ATTEMPT_OUTPUT`}]},
  selectedAttempt:{id:'selected-attempt',status:'PASSED',resultHash:`${forbidden}_RESULT_HASH`,message:`${forbidden}_JUDGE_MESSAGE`,summary:{passedCount:3,totalCount:3,timeMs:1,memoryKiB:100,stdout:`${forbidden}_HIDDEN_OUTPUT`},runtimeVersion:'go-fixture',testSetVersion:'formal-v1',comparatorVersion:'integer-v1'},
  evidenceHash:`${forbidden}_EVIDENCE_HASH`,planHash:`${forbidden}_PLAN_BINDING`,savedReport:{text:`${forbidden}_OLD_REPORT`},
 };
 const seen:string[]=[],violations:Error[]=[];
 const server=createServer(async(req,res)=>{
  try{
   let raw='';for await(const chunk of req)raw+=chunk;
   const body=JSON.parse(raw),role=body.tools?.[0]?.function?.name??body.response_format?.json_schema?.name;
   const input=body.messages.find((m:any)=>m.role==='user').content as string;
   seen.push(role);
   assert.ok(!input.includes(forbidden),`${role} leaked an internal/proposed field`);
   if(role!=='careerlab_resume_analysis'){
    assert.ok(!input.includes('UNCONFIRMED_RESUME_FULLTEXT'),`${role} leaked unconfirmed resume text`);
    assert.ok(!input.includes('UNCONFIRMED_JD_FULLTEXT'),`${role} leaked unconfirmed JD text`);
    assert.ok(input.includes('AUTHORIZED_PUBLIC_REFERENCE'),`${role} omitted authorized public evidence`);
   }
   let decision:any;
   if(role==='careerlab_resume_analysis'){
    const c=JSON.parse(input);assert.equal(c.resume.text,context.resume.text);assert.equal(c.resume.hash,undefined);decision={claims:[]};
   }else if(role==='careerlab_interview_plan'){
    const c=JSON.parse(input);assert.equal(c.resume.claims[0].text,'用户确认的经历');assert.deepEqual(c.job.requirements,[]);assert.equal(c.preferences[0].content,'已确认的练习目标');decision={targets:slots.map(s=>({slotId:s.id,stage:s.stage,target:s.target,evidenceIds:['confirmed-claim']}))};
   }else if(role==='careerlab_interview_decision'){
    assert.ok(input.includes('用户确认的经历'));assert.ok(input.includes('已确认的练习目标'));decision={question:'说明事务边界',stage:'FOUNDATION',kind:'MAIN',evidenceIds:['confirmed-claim']};
   }else if(role==='careerlab_training_assistance'){
    const c=JSON.parse(input);assert.equal(c.interview.turns[0].text,'已保存回答');decision={text:'先明确保存边界。',evidenceIds:['turn']};
   }else if(role==='careerlab_review'){
    const c=JSON.parse(input);assert.equal(c.selectedSubmission.code,'SELECTED_CODE');assert.equal(c.selectedAttempt.id,'selected-attempt');assert.deepEqual(c.selectedAttempt.summary,{passedCount:3,totalCount:3,timeMs:1,memoryKiB:100});assert.ok(!input.includes('已确认的练习目标'));decision={groups:[],coding:null};
   }else throw new Error(`unexpected provider role ${role}`);
   const message=body.tools?.length?{role:'assistant',content:null,tool_calls:[{id:'fixture-call',type:'function',function:{name:role,arguments:JSON.stringify(decision)}}]}:{role:'assistant',content:JSON.stringify(decision)};
   res.writeHead(200,{'content-type':'application/json'}).end(JSON.stringify({id:'fixture',object:'chat.completion',created:1,model:'local-privacy-fixture',choices:[{index:0,message,finish_reason:body.tools?.length?'tool_calls':'stop'}],usage:{prompt_tokens:20,completion_tokens:10,total_tokens:30}}));
  }catch(error){violations.push(error as Error);res.writeHead(500).end('privacy fixture rejected input')}
 });
 const previous={MODEL_API_KEY:process.env.MODEL_API_KEY,MODEL_BASE_URL:process.env.MODEL_BASE_URL,MODEL_NAME:process.env.MODEL_NAME};
 try{
  server.listen(0,'127.0.0.1');await once(server,'listening');const address=server.address();assert.ok(address&&typeof address!=='string');
  await withUserModelCredential({provider:'OPENAI',apiKey:'local-fixture-only',baseURL:`http://127.0.0.1:${address.port}/v1`,model:'local-privacy-fixture',version:1},async()=>{},async()=>{
  const analyzed=await analyzeResume(context,'privacy-resume');assert.equal(analyzed.sourceHash,context.resume.hash);
  const proposed=await createPlan(context,'privacy-plan');assert.equal(proposed.inputPlanHash,context.interview.plan.hash);
  await planNextQuestion(context);await assistTraining(context,'privacy-training','FEEDBACK');
  const reviewed=await assessInterview(context,'privacy-review');assert.equal(reviewed.evidenceHash,context.evidenceHash);assert.equal(reviewed.planHash,context.planHash);
  assert.deepEqual(violations,[]);assert.equal(new Set(seen).size,5);
 });
 }finally{
  for(const [key,value] of Object.entries(previous)){if(value===undefined)delete process.env[key];else process.env[key]=value}
  server.closeAllConnections();await new Promise<void>(done=>server.close(()=>done()));
 }
});
