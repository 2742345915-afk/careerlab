import {z} from 'zod';
import {runStructuredAgent} from './structured-agent.ts';
const Output=z.object({requirements:z.array(z.object({text:z.string().min(1).max(1000),quote:z.string().min(1).max(1000),category:z.enum(['SKILL','RESPONSIBILITY','QUALIFICATION','UNCLASSIFIED'])})).max(50)});
export async function analyzeJob(context:any,requestId:string,signal?:AbortSignal){
 const reply=await runStructuredAgent('careerlab_job_requirements','job-requirements-v1',Output,'Extract explicit requirements from the supplied JD. Every quote must be an exact substring of that JD. Categorize skill, responsibility or qualification; use UNCLASSIFIED when uncertain. Preserve seniority, conditions and uncertainty. Do not infer company reputation, deadlines, experience requirements or outcomes. These are proposals requiring the user to review and confirm; never modify the original JD.',{jd:context.job.jd,title:context.job.title},signal);
 if(reply.result.requirements.some(v=>!context.job.jd.includes(v.quote)))throw new Error('INVALID_SOURCE_QUOTE');
 return {requestId,expectedStateVersion:context.job.stateVersion,inputHash:context.inputHash,...reply.metadata,requirements:reply.result.requirements};
}
