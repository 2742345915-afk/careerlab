import React from 'react';
import type { Report } from '@careerlab/api-client';
import { Badge, Empty, Notice, Panel } from '@careerlab/ui-web';
import { statusLabel } from '@careerlab/api-client';
import s from '../workspace.module.css';

export interface Ratio {numerator:number;denominator:number}
export interface Rating {level:number|null;evidenceIds:string[];rationale:string}
export interface Evaluation {
  dimensions:Record<string,Rating>;reference:string;referenceKind?:string;referenceConditions?:string;
  alternatives:string[];gaps:string[];suggestions:string[];
}
export interface Archive {
  groupId:string;target:string;stage:string;
  questions:{id:string;text:string;kind:string;stage:string;evidenceIds:string[]}[];
  answers:{id:string;questionId:string;intent:string;text:string;assisted:boolean}[];
  evaluation?:Evaluation;
}
export interface Suggestion {id:string;groupId:string;text:string;status:'DRAFT'|'ACCEPTED'|'IGNORED';taskId?:string}
export type DetailedReport=Report&{
  assessmentId?:string;evidenceHash:string;planHash:string;selectedAttemptResultHash?:string;selectedCodeHash?:string;
  mode:string;assisted:boolean;disclaimer:string;sourceRedacted?:boolean;
  metadata?:{model:string;promptVersion:string;rubricVersion:string;parameterHash:string};
  aggregate:{groups:{groupId:string;stage:string;status:string;score:string|null;weight:Ratio}[];stages:{stage:string;complete:boolean;score:string|null;weight:Ratio}[];totalScore:number|null;detailedScore:string|null;requiredGroups:number;evaluatedGroups:number;coverage:string;complete:boolean};
  archives:Archive[];suggestions:Suggestion[];
  codingArchive?:{submissionId:string;attemptId:string;code:string;codeHash:string;language:string;problemVersion:string;runtimeVersion:string;testSetVersion:string;comparatorVersion:string;resultHash:string;status:string;userTimeComplexity:string;userSpaceComplexity:string;userExplanation:string;evaluation?:Evaluation};
};
const dimensionNames:Record<string,string>={technicalCorrectness:'技术正确性',completeness:'完整性',application:'应用与边界',expression:'表达清晰度',design:'方案设计',tradeoffs:'取舍与约束',responsibility:'实际责任',validation:'验证依据',algorithm:'算法思路',implementation:'实现质量',timeComplexity:'时间复杂度分析',spaceComplexity:'空间复杂度分析'};
export function reportReason(reason:string){return ({MODEL_ASSESSMENT_NOT_CONFIGURED:'尚未保存模型参考评价，可请求 AI 复盘。',REQUIRED_ASSESSMENTS_INCOMPLETE:'必要题组或编程评价仍不完整，保留分项信息并等待证据。',PLAN_NOT_FROZEN:'此历史记录缺少开始前冻结的计划，无法生成可靠总分。',SOURCE_DELETED:'来源资料已删除，相关派生评价已遮蔽。',REQUIRED_QUESTION_GROUPS_INCOMPLETE:'尚未完成所有必要题组，未重分配缺失题组权重。',JUDGE_EVIDENCE_UNAVAILABLE:'所选编程执行缺少可信结果，系统异常不记作代码错误。'} as Record<string,string>)[reason]??reason;}
export function weight(ratio:Ratio){return `${Number((ratio.numerator*100/ratio.denominator).toFixed(2))}%`;}
function Evidence({ids,anchors}:{ids:string[];anchors:Set<string>}){return <div className={s.meta}>{ids.map(id=>anchors.has(id)?<a className={s.link} href={`#evidence-${id}`} key={id}>证据 {id}</a>:<span key={id}>来源资料证据 {id}</span>)}</div>;}
export function EvaluationView({evaluation,anchors}:{evaluation:Evaluation;anchors:Set<string>}) {
 return <div className={s.topspace}><div className={s.tableWrap}><table className={s.table}><thead><tr><th>评分维度</th><th>等级</th><th>证据与理由</th></tr></thead><tbody>{Object.entries(evaluation.dimensions??{}).map(([key,rating])=><tr key={key}><td>{dimensionNames[key]??key}</td><td>{rating.level??'—'} / 4</td><td><p>{rating.rationale}</p><Evidence ids={rating.evidenceIds??[]} anchors={anchors}/></td></tr>)}</tbody></table></div>
   <h3>{evaluation.referenceKind==='ANSWER_STRUCTURE'?'回答组织建议':'技术参考答案'}</h3><p className={s.preview}>{evaluation.reference||'未生成参考内容'}</p>{evaluation.referenceConditions&&<Notice>适用条件：{evaluation.referenceConditions}</Notice>}
   {!!evaluation.alternatives?.length&&<><strong>可接受的替代方案</strong><ul className={s.text}>{evaluation.alternatives.map((text,n)=><li key={n}>{text}</li>)}</ul></>}
   {!!evaluation.gaps?.length&&<><strong>当前缺口</strong><ul className={s.text}>{evaluation.gaps.map((text,n)=><li key={n}>{text}</li>)}</ul></>}
 </div>;
}
export function ReportArchives({report}:{report:DetailedReport}) {
 const anchors=new Set(report.archives.flatMap(group=>[...group.questions.map(q=>q.id),...group.answers.map(a=>a.id)]));
 if(report.codingArchive){anchors.add(report.codingArchive.submissionId);anchors.add(report.codingArchive.attemptId);}
 return <div className={s.stack}><Panel title="逐题档案与参考评价">{report.archives.length?report.archives.map(group=>{const score=report.aggregate.groups.find(row=>row.groupId===group.groupId);return <article className={s.archive} key={group.groupId}>
   <div className={s.meta}><Badge>{statusLabel(group.stage)}</Badge><span>题组权重 {score?weight(score.weight):'—'} · 题组参考分 {score?.score??'—'} / 100</span><Badge>{score?statusLabel(score.status):'等待证据'}</Badge></div><p>{group.target}</p>
   {group.questions.map(question=><div key={question.id} id={`evidence-${question.id}`}><h3>{question.kind==='FOLLOW_UP'?'追问 · ':''}{question.text}</h3><small className={s.text}>题目证据 {question.id}</small>{group.answers.filter(answer=>answer.questionId===question.id).map(answer=><div key={answer.id} id={`evidence-${answer.id}`}><p><strong>你的原始记录 · {answer.intent==='SKIP'?'主动跳过':'已回答'}{answer.assisted?' · 有辅助':''}</strong><br/>{answer.text||'（未提交文字）'}</p><small className={s.text}>回答证据 {answer.id}</small></div>)}{!group.answers.some(answer=>answer.questionId===question.id)&&<p>尚未作答</p>}</div>)}
   {!group.questions.length&&<Notice>必要题组尚未出题，分数为空；权重保留。</Notice>}
   {group.evaluation?<EvaluationView evaluation={group.evaluation} anchors={anchors}/>:<Notice>{report.sourceRedacted?'来源已删除，派生参考评价已遮蔽。':'本题组尚无可展示的模型参考评价。'}</Notice>}
 </article>;}):<Empty title="没有可展示的逐题档案"/>}</Panel>
 {report.codingArchive&&<Panel title="本场选定的编程证据"><div id={`evidence-${report.codingArchive.submissionId}`}><Badge>{statusLabel(report.codingArchive.status)}</Badge><div className={s.meta}><span>{report.codingArchive.language} · 题目 {report.codingArchive.problemVersion}</span><span>运行时 {report.codingArchive.runtimeVersion}</span><span>测试集 {report.codingArchive.testSetVersion}</span><span>比较器 {report.codingArchive.comparatorVersion}</span></div><p className={s.text}>提交 {report.codingArchive.submissionId}</p><p className={s.text} id={`evidence-${report.codingArchive.attemptId}`}>执行 {report.codingArchive.attemptId}</p><details><summary>查看本场封存代码</summary><pre className={s.preview}>{report.codingArchive.code}</pre></details><p className={s.text}>代码指纹 {report.codingArchive.codeHash}<br/>结果指纹 {report.codingArchive.resultHash||'尚未取得'}</p><p className={s.text}><strong>你的复杂度说明</strong><br/>时间 {report.codingArchive.userTimeComplexity||'未填写'} · 空间 {report.codingArchive.userSpaceComplexity||'未填写'}</p><p className={s.preview}>{report.codingArchive.userExplanation||'尚未保存分析依据'}</p>{report.codingArchive.evaluation?<EvaluationView evaluation={report.codingArchive.evaluation} anchors={anchors}/>:<Notice>编程参考评价尚未收齐。</Notice>}</div></Panel>}
 </div>;
}
