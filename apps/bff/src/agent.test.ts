import {test} from 'node:test';
import assert from 'node:assert/strict';
import {planNextQuestion,type InterviewContext} from './agent.ts';
test('未配置服务时拒绝真实生成，不返回固定问句',async()=>{
  const previous={key:process.env.MODEL_API_KEY,url:process.env.MODEL_BASE_URL,name:process.env.MODEL_NAME};
  delete process.env.MODEL_API_KEY;delete process.env.MODEL_BASE_URL;delete process.env.MODEL_NAME;
  try {
    const context:InterviewContext={interview:{id:'i',mode:'FORMAL',stage:'FOUNDATION',version:1,questionCount:3,questions:[],turns:[],runs:{}},allowedEvidenceIds:[]};
    await assert.rejects(planNextQuestion(context),/MODEL_NOT_CONFIGURED/);
  }finally{
    for(const [envKey,value] of Object.entries({MODEL_API_KEY:previous.key,MODEL_BASE_URL:previous.url,MODEL_NAME:previous.name})){if(value===undefined)delete process.env[envKey];else process.env[envKey]=value;}
  }
});
