import { z } from 'zod';
import { randomUUID } from 'node:crypto';
import { runStructuredAgent } from './structured-agent.ts';
import {resumeAnalysisInput} from './model-input.ts';

const Proposal=z.object({quote:z.string().min(1).max(2000),anchor:z.string().min(1).max(120),project:z.string().max(300),skills:z.array(z.string().max(100)).max(30),responsibility:z.string().max(2000),outcomeQuote:z.string().max(1000).nullable(),followUpDirections:z.array(z.string().max(300)).max(12),uncertainty:z.string().max(1000)});
const Output=z.object({claims:z.array(Proposal).max(100)});
export type ResumeAnalysisContext={resume:{id:string;hash:string;text:string;version:number;name:string}};
export async function analyzeResume(context:ResumeAnalysisContext,requestId:string,signal?:AbortSignal){
  const reply=await runStructuredAgent('careerlab_resume_analysis','resume-analysis-v1',Output,'Analyze the selected resume/project into experience statements for user confirmation. Every statement requires an exact contiguous quote from the supplied original text and a paragraph/page anchor. Separate responsibilities, skills, outcomes, follow-up angles and uncertainty. An outcomeQuote must be exact source text; use null when the source provides no quantified evidence. Never add numbers, achievements, roles or employers. Do not grade resume authenticity or infer dishonesty, intelligence, weakness or personality.',resumeAnalysisInput(context),signal);
  const claims=reply.result.claims.map(claim=>{
    if(!context.resume.text.includes(claim.quote)||(claim.outcomeQuote!==null&&!context.resume.text.includes(claim.outcomeQuote)))throw new Error('INVALID_SOURCE_QUOTE');
    const {outcomeQuote,...fields}=claim;
    return {...fields,id:`proposal_${randomUUID()}`,outcome:outcomeQuote||'原文未提供量化依据'};
  });
  return {requestId,sourceHash:context.resume.hash,...reply.metadata,claims};
}
