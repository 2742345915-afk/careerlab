import React,{useRef}from'react';
import{useMutation,useQueryClient}from'@tanstack/react-query';
import{post,type Interview}from'@careerlab/api-client';
import{Panel,Button,Notice,ErrorNotice}from'@careerlab/ui-web';
import useModelConfig from '../useModelConfig';
type Item={requestId:string;questionId:string;kind:string;text:string};
export default function TrainingAssistance({interview}:{interview:Interview&{assistance?:Item[]}}){
 const modelConfig=useModelConfig();
 const client=useQueryClient(),pending=useRef<{requestId:string;kind:string}|null>(null);
 const mutation=useMutation({mutationFn:(kind:string)=>{if(!pending.current||pending.current.kind!==kind)pending.current={requestId:crypto.randomUUID(),kind};return post<{interview:Interview}>(`/interviews/${interview.id}/assistance`,pending.current)},onSuccess:r=>{pending.current=null;client.setQueryData(['interview',interview.id],r.interview)}});
 if(interview.status!=='IN_PROGRESS'||interview.stage==='CODING'||!interview.questions.length)return null;
 const question=interview.questions.at(-1)!;
 const kinds:Record<string,string>=interview.mode==='TRAINING'?{CLARIFY:'澄清题意',HINT:'一点提示',REFERENCE:'参考结构',FEEDBACK:'已保存回答反馈'}:{CLARIFY:'澄清题意'};
 const clarifications=(interview.assistance??[]).filter(a=>a.questionId===question.id&&a.kind==='CLARIFY').length;
 return <Panel title={interview.mode==='TRAINING'?'题意与训练辅助':'澄清题意'}><Notice>澄清只解释题意，每题最多3次，不代替回答。{interview.mode==='TRAINING'?'提示、参考和反馈会保留训练辅助标记，原始回答单独保存。':'正式模式需要解题提示时，请明确转为训练模式。'}</Notice><div style={{display:'flex',gap:8,flexWrap:'wrap',marginTop:12}}>{Object.entries(kinds).map(([kind,label])=><Button key={kind} disabled={!modelConfig.ready||mutation.isPending||(kind==='FEEDBACK'&&!question.answered)||(kind==='CLARIFY'&&clarifications>=3)} onClick={()=>mutation.mutate(kind)}>{label}</Button>)}</div><ErrorNotice error={mutation.error}/>{(interview.assistance??[]).filter(a=>a.questionId===question.id).map(a=><div key={a.requestId}><strong>{({CLARIFY:'题意澄清',HINT:'提示',REFERENCE:'参考结构',FEEDBACK:'练习反馈'} as Record<string,string>)[a.kind]}</strong><p style={{whiteSpace:'pre-wrap'}}>{a.text}</p></div>)}</Panel>;
}
