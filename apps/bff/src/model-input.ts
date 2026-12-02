// Persisted API objects also carry replay receipts, proposals and hashes. Build
// each provider payload explicitly so adding a storage field cannot send it to
// a model. Original source text is used only by its explicit analysis action.
const question = (q:any) => ({id:q.id,groupId:q.groupId,text:q.text,stage:q.stage,kind:q.kind,answered:q.answered,evidenceIds:q.evidenceIds});
const turn = (t:any) => ({id:t.id,questionId:t.questionId,groupId:t.groupId,intent:t.intent,text:t.text,assisted:t.assisted});
const plan = (p:any) => p && ({version:p.version,rubricVersion:p.rubricVersion,templateVersion:p.templateVersion,slots:(p.slots??[]).map((s:any)=>({id:s.id,stage:s.stage,target:s.target,weight:s.weight && {numerator:s.weight.numerator,denominator:s.weight.denominator}})),stageWeights:p.stageWeights,rubricDimensions:p.rubricDimensions,codingEnabled:p.codingEnabled,followUpLimit:p.followUpLimit});

export function confirmedSources(context:any){
 const resume=context.resume,job=context.job;
 return {
  ...(resume?{resume:{id:resume.id,name:resume.name,version:resume.version,claims:(resume.claims??[]).filter((c:any)=>c.confirmed===true).map((c:any)=>({id:c.id,text:c.text,anchor:c.anchor,confirmed:true}))}}:{}),
  ...(job?{job:{id:job.id,title:job.title,company:job.company,version:job.version,requirements:job.requirementsConfirmed===true?(job.requirements??[]).map((r:any)=>({id:r.id,text:r.text,quote:r.quote,category:r.category})):[]}}:{}),
 };
}
export function modelEvidenceIds(context:any):string[]{
 const blocked=new Set<string>((context.resume?.claims??[]).filter((c:any)=>c.confirmed!==true).map((c:any)=>c.id));
 if(context.job?.requirementsConfirmed!==true)for(const r of context.job?.requirements??[])blocked.add(r.id);
 return (context.allowedEvidenceIds??[]).filter((id:string)=>!blocked.has(id));
}
export function resumeAnalysisInput(context:any){
 const r=context.resume;
 return {resume:{id:r.id,name:r.name,version:r.version,text:r.text}};
}
// Public evidence is already scoped and revalidated by Go. Never pass the
// persisted dependency receipts, hashes, scores or permission administration.
export function retrievalEvidence(context:any){
 const p=context.retrievalEvidence;
 if(p?.purpose!=='MODEL'||!Array.isArray(p.items))return {purpose:'MODEL',items:[]};
 return {purpose:'MODEL',role:p.role,strategy:p.strategy,vectorAvailable:p.vectorAvailable===true,items:p.items.slice(0,6).map((e:any)=>({id:e.id,versionId:e.versionId,documentId:e.documentId,sourceId:e.sourceId,sourceVersion:e.sourceVersion,version:e.version,title:e.title,contentType:e.contentType,text:e.text,ordinal:e.ordinal,originalUrl:e.originalUrl}))};
}
export function confirmedPreferences(context:any){
 return (Array.isArray(context.preferences)?context.preferences:[]).filter((p:any)=>p.state==='ACTIVE'&&p.confirmedAt!=null).slice(0,20).map((p:any)=>({category:p.category,content:p.content}));
}
export function planInput(context:any){
 const i=context.interview;
 return {interview:{id:i.id,version:i.version,direction:i.direction,targetLevel:i.targetLevel,difficulty:i.difficulty,topics:i.topics,mode:i.mode,questionCount:i.questionCount,codingEnabled:i.codingEnabled,plan:plan(i.plan)},...confirmedSources(context),preferences:confirmedPreferences(context),retrievalEvidence:retrievalEvidence(context),allowedEvidenceIds:modelEvidenceIds(context)};
}
export function trainingInput(context:any){
 const i=context.interview,q=context.question;
 return {...planInput(context),interview:{...planInput(context).interview,assisted:i.assisted,turns:(i.turns??[]).filter((t:any)=>t.groupId===q.groupId).map(turn)},question:question(q)};
}
export function reviewInput(context:any){
 const i=context.interview,s=context.selectedSubmission,a=context.selectedAttempt;
 return {
  retrievalEvidence:retrievalEvidence(context),
  interview:{id:i.id,version:i.version,mode:i.mode,originalMode:i.originalMode,assisted:i.assisted,rubricVersion:i.rubricVersion,templateVersion:i.templateVersion,plan:plan(i.plan),questions:(i.questions??[]).map(question),turns:(i.turns??[]).map(turn),assistance:(i.assistance??[]).map((v:any)=>({questionId:v.questionId,kind:v.kind,text:v.text,evidenceIds:v.evidenceIds})),codingEnabled:i.codingEnabled,codingSkipped:i.codingSkipped,complexity:i.complexity && {time:i.complexity.time,space:i.complexity.space,explanation:i.complexity.explanation}},
  groupEvidence:Object.fromEntries(Object.entries(context.groupEvidence??{}).map(([id,v]:[string,any])=>[id,{assigned:v.assigned,answered:v.answered,skippedWithoutAnswer:v.skippedWithoutAnswer,allowedEvidence:v.allowedEvidence}])),
  selectedSubmission:s?{id:s.id,problemId:s.problemId,problemVersion:s.problemVersion,language:s.language,code:s.code}:null,
  selectedAttempt:a?{id:a.id,status:a.status,errorCode:a.errorCode,runtimeVersion:a.runtimeVersion,testSetVersion:a.testSetVersion,comparatorVersion:a.comparatorVersion,summary:a.summary?{passedCount:a.summary.passedCount,totalCount:a.summary.totalCount,timeMs:a.summary.timeMs,memoryKiB:a.summary.memoryKiB}:null}:null,
 };
}
