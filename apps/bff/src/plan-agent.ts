import { z } from 'zod';
import { runStructuredAgent } from './structured-agent.ts';
import {planInput} from './model-input.ts';
const Output=z.object({targets:z.array(z.object({slotId:z.string(),stage:z.enum(['FOUNDATION','EXPERIENCE']),target:z.string().min(1).max(1000),evidenceIds:z.array(z.string()).max(12)})).min(3).max(8)});
export async function createPlan(context:any,requestId:string,signal?:AbortSignal){
 const input=planInput(context);
 const reply=await runStructuredAgent('careerlab_interview_plan','interview-plan-v1',Output,'Tailor the targets of an existing technical interview plan to its authorized resume claims and confirmed JD requirements. Return exactly the same slots in order, with unchanged slotId and stage. Do not change stage weights, question count, modes, follow-up limit or scoring rules. Give concrete coverage goals, not actual questions, answers or scores. Use only allowedEvidenceIds. Do not infer missing experiences or quantified outcomes. With no confirmed resume claims, describe general technical/design practice and do not claim personal customization. Authorized EXPERIENCE retrievalEvidence provides coverage inspiration only, never personal experience or scoring truth. Cite its exact IDs when used. Go validates and freezes the plan; the user must confirm it before starting.',input,signal);
 const allowed=new Set(input.allowedEvidenceIds);if(reply.result.targets.some(t=>t.evidenceIds.some(e=>!allowed.has(e))))throw new Error('INVALID_EVIDENCE');
 return {requestId,expectedVersion:context.interview.version,inputPlanHash:context.interview.plan.hash,...reply.metadata,targets:reply.result.targets};
}
