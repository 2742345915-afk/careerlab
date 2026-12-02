import React, { useEffect, useRef, useState } from 'react';
import { useParams, useNavigate, Link } from 'react-router-dom';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, post, request, Interview, Submission, newRequestId, statusLabel } from '@careerlab/api-client';
import { PageHeader, Panel, Button, Field, Notice, Badge, ErrorNotice, Loading, Empty } from '@careerlab/ui-web';
import { ExecutionAttempt } from '../plan';
import s from '../interview.module.css';

type Draft = {language:'GO'|'JAVASCRIPT';code:string;time:string;space:string;explanation:string};
const fallbackLabel: Record<string, string> = {
    TOPIC_RELAXED: '主题候选不足，已放宽主题匹配',
    RECENT_REUSED: '近期候选不足，已按规则复用题目',
    TOPIC_AND_RECENT_RELAXED: '候选不足，已放宽主题并复用近期题目',
};
const difficultyLabel: Record<string, string> = { BASIC: '基础', STANDARD: '标准', ADVANCED: '进阶' };
function readDraft(id:string):Draft|undefined { try {const value=sessionStorage.getItem(`careerlab-code-${id}`);return value?JSON.parse(value) as Draft:undefined;}catch{return undefined;} }
type FrozenRequest={id:string;requestId:string;kind:'FORMAL'|'SAMPLE';language:string;code:string};
export default function Coding() {
    const { id = '' } = useParams();
    const navigate = useNavigate();
    const client = useQueryClient();
    const interview = useQuery({ queryKey: ['interview', id], queryFn: () => api.interview(id) });
    const problemId = interview.data?.problemId ?? '';
    const problem = useQuery({ queryKey: ['problem', problemId, interview.data?.problemVersion], queryFn: () => api.problem(problemId,interview.data?.problemVersion), enabled: !!problemId });
    const submissions = useQuery({ queryKey: ['submissions', id], queryFn: () => api.submissions(id), enabled: !!id, refetchInterval:q=>q.state.data?.some(sub=>sub.attempts.some(a=>['QUEUED','RUNNING'].includes(a.status)))?2000:false });
    const [draft] = useState(()=>readDraft(id));
    const [language, setLanguage] = useState<'GO'|'JAVASCRIPT'>(draft?.language??'GO');
    const [code, setCode] = useState(draft?.code??'');
    const [complexityTime, setComplexityTime] = useState(draft?.time??'');
    const [complexitySpace, setComplexitySpace] = useState(draft?.space??'');
    const [explanation, setExplanation] = useState(draft?.explanation??'');
    const [skip, setSkip] = useState(false);
    const [selected, setSelected] = useState('');
    const [selectedAttempt, setSelectedAttempt] = useState('');
    const pendingSave=useRef<FrozenRequest|null>(null);
    const pendingRetries=useRef<Record<string,string>>({});
    useEffect(() => {
        const saved = interview.data;
        if (!saved) return;
        if(!draft){setComplexityTime(saved.complexity?.time??'');setComplexitySpace(saved.complexity?.space??'');setExplanation(saved.complexity?.explanation??'');}
        setSelected(saved.selectedSubmissionId??'');setSelectedAttempt(saved.selectedAttemptId??'');setSkip(saved.codingSkipped??false);
    }, [interview.data?.id]);
    useEffect(() => { const template=problem.data?.templates?.[language];if(template&&!code.trim())setCode(template); }, [problem.data,language]);
    useEffect(()=>{try{if(interview.data?.status==='COMPLETED'){sessionStorage.removeItem(`careerlab-code-${id}`);return;}sessionStorage.setItem(`careerlab-code-${id}`,JSON.stringify({language,code,time:complexityTime,space:complexitySpace,explanation}));}catch{/* Storage may be disabled; server snapshots remain authoritative. */}},[id,language,code,complexityTime,complexitySpace,explanation,interview.data?.status]);
    async function refresh(){await Promise.all([client.invalidateQueries({queryKey:['submissions',id]}),client.invalidateQueries({queryKey:['interview',id]})]);}
    const save=useMutation({mutationFn:(kind:'FORMAL'|'SAMPLE')=>{
        let frozen=pendingSave.current;
        if(!frozen||frozen.kind!==kind||frozen.language!==language||frozen.code!==code){frozen={id:newRequestId(),requestId:newRequestId(),kind,language,code};pendingSave.current=frozen;}
        const {id:submissionId,...body}=frozen;
        return post<Submission>(`/interviews/${id}/submissions/${submissionId}`,{...body,expectedVersion:interview.data!.version});
    },onSuccess:async()=>{pendingSave.current=null;await refresh();}});
    const retry=useMutation({mutationFn:(sub:Submission)=>{const requestId=pendingRetries.current[sub.id]??newRequestId();pendingRetries.current[sub.id]=requestId;return post<Submission>(`/interviews/${id}/submissions/${sub.id}`,{requestId,kind:sub.kind,language:sub.language,code:sub.code,expectedVersion:interview.data!.version});},onSuccess:async(sub)=>{delete pendingRetries.current[sub.id];await refresh();}});
    const complexity=useMutation({mutationFn:()=>request<Interview>(`/interviews/${id}/complexity`,{method:'PUT',body:JSON.stringify({time:complexityTime,space:complexitySpace,explanation,expectedVersion:interview.data!.version})}),onSuccess:i=>client.setQueryData(['interview',id],i)});
    const control=useMutation({mutationFn:(body:unknown)=>post<Interview>(`/interviews/${id}/control`,body),onSuccess:i=>{client.setQueryData(['interview',id],i);if(i.status==='COMPLETED')navigate(`/history?interviewId=${id}`);}});
    if(interview.isLoading)return <Loading/>;
    if(interview.error)return <><PageHeader title="编程记录暂不可用" description="服务读取失败。"/><ErrorNotice error={interview.error}/></>;
    if(!interview.data)return <Empty title="面试记录不存在"/>;
    const i=interview.data;
    const writable=i.status==='IN_PROGRESS'&&i.stage==='CODING';
    const locked=save.isPending||retry.isPending||control.isPending;
    const runtime=problem.data?.runtimeVersions?.[language];
    const complexityDirty=complexityTime!==(i.complexity?.time??'')||complexitySpace!==(i.complexity?.space??'')||explanation!==(i.complexity?.explanation??'');
    function finish(){if(!window.confirm('确认结束并封存本场记录？代码、选定执行尝试与已保存复杂度将固定，之后不能修改。'))return;control.mutate({action:'FINISH',codingSkipped:skip,selectedSubmissionId:skip?'':selected,selectedAttemptId:skip?'':selectedAttempt,expectedVersion:i.version});}
    return <><PageHeader title="现场编程" description="代码快照与每次执行分别保存。样例执行不是正式交卷；系统故障不会记为代码错误。" actions={<><Button onClick={()=>save.mutate('SAMPLE')} disabled={!code.trim()||locked||!writable}>运行样例</Button><Button variant="primary" onClick={()=>save.mutate('FORMAL')} disabled={!code.trim()||locked||!writable}>提交代码快照</Button></>}/>
      <ErrorNotice error={problem.error||submissions.error||save.error||retry.error||complexity.error||control.error}/>
      {i.status==='COMPLETED'&&<Notice><Link to={`/history?interviewId=${id}`}>本场已封存，查看复盘报告 →</Link></Notice>}
      {i.codingEnabled&&i.stage!=='CODING'&&i.status!=='COMPLETED'&&<Notice tone="warning">进入编程阶段后才能提交代码。<Button busy={control.isPending} onClick={()=>control.mutate({action:'CODING',expectedVersion:i.version})}>进入编程阶段</Button></Notice>}
      {!i.codingEnabled?<Notice tone="warning">此面试模板未启用编程阶段。</Notice>:<div className={s.codingGrid}><div className={s.stack}>
        <Panel><div className={s.problem}>{problem.isLoading?<Loading text="正在读取已固定的题目版本…"/>:problem.data?<><div className={s.inline}><Badge>{problem.data.version}</Badge>{problem.data.difficulty&&<Badge>{difficultyLabel[problem.data.difficulty]??problem.data.difficulty}</Badge>}{problem.data.topics?.map(topic=><Badge key={topic}>{topic}</Badge>)}<Badge>{problem.data.license??'来源待核验'}</Badge></div>{i.problemSelectionFallback&&<Notice tone="warning">{fallbackLabel[i.problemSelectionFallback] ?? '题目候选不足，已按服务端规则降级选择'}。本场题目已固定。</Notice>}<h2>{problem.data.title}</h2><p>{problem.data.statement}</p>{problem.data.description&&<p>{problem.data.description}</p>}{!!problem.data.constraints?.length&&<><strong>约束</strong><ul>{problem.data.constraints.map(x=><li key={x}>{x}</li>)}</ul></>}{problem.data.examples?.map((x,n)=><pre key={n}>样例 {n+1}{'\n'}输入：{JSON.stringify(x.input)}{'\n'}输出：{JSON.stringify(x.output)}</pre>)}</>:<Notice tone="error">没有读取到本场固定题目，请重试读取。</Notice>}</div></Panel>
        <Panel title="提交快照与执行记录"><Button onClick={()=>submissions.refetch()}>刷新结果</Button>
          {submissions.isLoading?<Loading/>:submissions.data?.length?<div>{submissions.data.map(sub=><article className={s.row} key={sub.id}>
            <strong>{sub.kind==='SAMPLE'?'样例尝试':'正式提交'}</strong><small>{sub.language} · 代码 {sub.hash.slice(0,16)}… · {new Date(sub.createdAt).toLocaleString('zh-CN')}</small>
            {(sub.attempts as ExecutionAttempt[]).map(a=><div className={s.row} key={a.id}>
              <div className={s.rightBadge}><strong>执行 {a.id.slice(-12)}</strong><Badge tone={a.status==='SYSTEM_ERROR'?'warning':a.status==='PASSED'?'success':'neutral'}>{statusLabel(a.status)}</Badge>{sub.id===selected&&a.id===selectedAttempt&&<Badge tone="success">本场选定</Badge>}</div>
              <small>运行时 {a.runtimeVersion} · 测试集 {a.testSetVersion} · 比较器 {a.comparatorVersion}</small>
              {a.summary&&<p className={s.counter}>测试通过 {a.summary.passedCount} / {a.summary.totalCount} · {a.summary.timeMs} ms · {a.summary.memoryKiB} KiB</p>}
              {(a.errorCode||a.message)&&<Notice tone={a.status==='SYSTEM_ERROR'?'warning':'info'}>{a.errorCode}{a.message?` · ${a.message}`:''}</Notice>}
              {a.resultHash&&<small>结果指纹 {a.resultHash.slice(0,20)}…</small>}
              {sub.kind==='FORMAL'&&<Button disabled={!writable||locked} onClick={()=>{setSkip(false);setSelected(sub.id);setSelectedAttempt(a.id);}}>选定这次执行</Button>}
            </div>)}
            <div className={s.actions}><Button disabled={!writable||locked||sub.attempts.some(a=>['QUEUED','RUNNING'].includes(a.status))} busy={retry.isPending&&retry.variables?.id===sub.id} onClick={()=>retry.mutate(sub)}>以相同快照重新执行</Button></div>
            <details><summary>查看不可变代码快照</summary><pre className={s.preWrap}>{sub.code}</pre></details>
          </article>)}</div>:<Empty title="还没有提交">编写代码后可以运行样例或保存正式提交。</Empty>}
        </Panel>
      </div><aside className={s.stack}>
        <Panel title="语言与运行时"><Field label="编程语言"><select value={language} disabled={!writable||locked} onChange={e=>{const next=e.target.value as 'GO'|'JAVASCRIPT';if(code.trim()&&code!==problem.data?.templates?.[language]&&!window.confirm('切换语言会替换当前未提交草稿，是否继续？'))return;setLanguage(next);setCode(problem.data?.templates?.[next]??'');}}><option value="GO">Go</option><option value="JAVASCRIPT">JavaScript</option></select></Field><p className={s.counter}>固定运行时：{runtime??'读取中'}</p>{(!runtime||runtime==='unconfigured')&&<Notice tone="warning">执行设施尚未配置，代码可保存，执行会记录为系统异常。</Notice>}</Panel>
        <Panel title="代码编辑器"><div className={s.codebox}><div className={s.codehead}><label htmlFor="solution">{language==='GO'?'solution.go':'solution.js'} · 当前草稿</label></div><textarea id="solution" aria-label="编程解答" disabled={!writable||locked} spellCheck="false" value={code} maxLength={50000} onChange={e=>setCode(e.target.value)} placeholder="独立编写你的解答"/></div><div className={s.counter}>草稿临时保存在当前浏览器会话；只有提交成功的代码才进入服务器档案。</div></Panel>
        <Panel title="复杂度说明"><Field label="时间复杂度"><input disabled={!writable} maxLength={200} value={complexityTime} onChange={e=>setComplexityTime(e.target.value)} placeholder="例如：O(n)"/></Field><Field label="空间复杂度"><input disabled={!writable} maxLength={200} value={complexitySpace} onChange={e=>setComplexitySpace(e.target.value)} placeholder="例如：O(n)"/></Field><Field label="分析依据"><textarea disabled={!writable} maxLength={8000} rows={4} value={explanation} onChange={e=>setExplanation(e.target.value)} placeholder="说明输入规模、平均/最坏情况与递归栈等因素"/></Field><Button disabled={!complexityTime||!complexitySpace||!explanation||!writable||locked||!complexityDirty} busy={complexity.isPending} onClick={()=>complexity.mutate()}>保存复杂度说明</Button><div className={s.counter}>{complexityDirty?'存在尚未保存的说明。':'已保存内容与当前输入一致。'} 理论复杂度分析与实际耗时分别记录。</div></Panel>
        <Panel title="结束编程阶段"><div className={s.counter}>显式选定一个正式提交及其执行尝试，或确认跳过。执行未完成时，报告等待相应证据。</div><label><input type="checkbox" disabled={!writable} checked={skip} onChange={e=>setSkip(e.target.checked)}/> 我确认本场没有计分提交 / 主动跳过</label>{!skip&&selectedAttempt&&<p className={s.counter}>选定执行：{selectedAttempt}</p>}{complexityDirty&&<Notice tone="warning">先保存复杂度说明，再结束并封存。</Notice>}<div className={s.actions}><Button variant="primary" disabled={!writable||locked||complexity.isPending||(!skip&&complexityDirty)||(!skip&&(!selected||!selectedAttempt))} busy={control.isPending} onClick={finish}>结束并封存记录</Button></div></Panel>
      </aside></div>}
    </>;
}

