import type { Interview, Attempt } from '@careerlab/api-client';

export interface Ratio { numerator:number; denominator:number }
export interface PlanSlot { id:string;stage:string;target:string;weight:Ratio }
export interface FrozenPlan {
  version:string;rubricVersion:string;templateVersion:string;hash:string;
  confirmedAt?:string;followUpLimit:number;codingEnabled:boolean;
  slots:PlanSlot[];stageWeights:Record<string,Ratio>;
}
export type PlannedInterview = Interview & { plan?:FrozenPlan;originalMode?:string };
export type ExecutionAttempt = Attempt & {
  completedAt?:string;resultHash?:string;
  summary?:{passedCount:number;totalCount:number;timeMs:number;memoryKiB:number};
};
export function percent(weight:Ratio) { return `${Number((100*weight.numerator/weight.denominator).toFixed(2))}%`; }
