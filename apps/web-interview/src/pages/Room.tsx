import React, { useEffect, useRef, useState } from 'react';
import { useParams, useNavigate, Link } from 'react-router-dom';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { api, post, Interview, Run, Submission, newRequestId, statusLabel } from '@careerlab/api-client';
import { PageHeader, Panel, Button, Field, Notice, Badge, ErrorNotice, Loading, Empty, Checkbox, Icon } from '@careerlab/ui-web';
import { useGeneration } from './useGeneration';
import s from '../interview.module.css';
import { PlannedInterview, percent } from '../plan';
import TrainingAssistance from './TrainingAssistance';
export default function Room() {
    const { id = '' } = useParams();
    const navigate = useNavigate();
    const client = useQueryClient();
    const q = useQuery({ queryKey: ['interview', id], queryFn: () => api.interview(id), refetchInterval: query => query.state.data?.runs && Object.values(query.state.data.runs).some(r => r.status === 'RUNNING') ? 2500 : false });
    const [answer, setAnswer] = useState('');
    const [tab, setTab] = useState<'question' | 'records'>('question');
    const [planAccepted,setPlanAccepted]=useState(false);
    const planRequest=useRef<string|null>(null);
    const { busy, stopping, error, streamText, stage, start, answer: send, stop, setError } = useGeneration(id);
    const planGeneration=useMutation({mutationFn:()=>{planRequest.current??=newRequestId();return post<{interview:PlannedInterview}>(`/interviews/${id}/plan/generate`,{requestId:planRequest.current});},onSuccess:result=>{client.setQueryData(['interview',id],result.interview);setPlanAccepted(false);}});
    const confirmPlan=useMutation({mutationFn:()=>post<PlannedInterview>(`/interviews/${id}/plan/confirm`,{expectedVersion:interview!.version,planHash:interview!.plan!.hash}),onSuccess:i=>client.setQueryData(['interview',id],i)});
    const control = useMutation({ mutationFn: (body: unknown) => post<Interview>(`/interviews/${id}/control`, body), onSuccess: i => {
            client.setQueryData(['interview', id], i);
            if (i.stage === 'CODING')
                navigate(`/interviews/${id}/code`);
        } });
    const interview = q.data as PlannedInterview|undefined;
    const active = interview?.questions?.at(-1);
    const currentRun = interview?.runs && Object.values(interview.runs).find(r => r.status === 'RUNNING');
    const locked = busy || !!currentRun || control.isPending || stopping || planGeneration.isPending || confirmPlan.isPending;
    const resume = useQuery({ queryKey: ['resumes'], queryFn: api.resumes, enabled: !!interview?.resumeVersionId });
    const jobs = useQuery({ queryKey: ['jobs'], queryFn: api.jobs, enabled: !!interview?.jobId });
    const selectedResume = resume.data?.find(r => r.id === interview?.resumeVersionId);
    const selectedJob = jobs.data?.find(j => j.id === interview?.jobId);
    useEffect(() => { setAnswer(''); }, [active?.id]);
    useEffect(()=>{setPlanAccepted(false)},[id,interview?.plan?.hash]);
    async function begin() {
        if (!interview?.plan?.confirmedAt && !planAccepted) {setError('请先核对并确认本场冻结计划。');return;}
        try {
            const confirmed=interview!.plan?.confirmedAt?interview!:await confirmPlan.mutateAsync();
            await start(confirmed.version);
        }
        catch (e) {
            setError(e instanceof Error ? e.message : '问题生成失败');
        }
    }
    function saveAnswer(intent: 'ANSWER' | 'SKIP') {
        if (intent === 'SKIP' && !window.confirm('确认跳过本题？跳过状态将保留在逐题档案。'))
            return;
        void send(intent, answer, interview!.version).then(persisted => { if (persisted) setAnswer(''); }).catch(e => setError(e instanceof Error ? e.message : '回答保存失败。'));
    }
    function doControl(action: 'PAUSE' | 'RESUME' | 'CODING' | 'FINISH' | 'CANCEL') {
        if (action === 'FINISH' && interview?.codingEnabled) {
            navigate(`/interviews/${id}/code`);
            return;
        }
        if (action === 'FINISH' && !window.confirm('结束面试后不可修改本场记录。确认结束？'))
            return;
        if (action === 'CANCEL') {
            void stop(currentRun?.requestId);
            return;
        }
        control.mutate({ action, expectedVersion: interview!.version });
    }
    function switchToTraining(){
        if(window.confirm('确认把本场切换为训练？本场将标记为有辅助 / 混合模式，不能作为独立正式表现比较。')) control.mutate({action:'SWITCH_TO_TRAINING',expectedVersion:interview!.version});
    }
    if (q.isLoading)
        return <Loading />;
    if (q.error)
        return <><PageHeader title="面试记录暂不可用" description="读取服务失败，不会以本地临时状态代替已保存的面试记录。"/><ErrorNotice error={q.error}/><Button onClick={() => q.refetch()}>重试读取</Button></>;
    if (!interview)
        return <Empty title="没有找到这场面试"/>;
    const canStart = ['DRAFT', 'PREP_FAILED'].includes(interview.status) && !active && !currentRun;
    const frozenPlan=interview.plan;
    const planPanel=frozenPlan&&<Panel title={frozenPlan.confirmedAt?'已确认的本场计划':'开始前核对计划'}><div className={s.counter}>必要题组与评分权重将在第一题前固定。追问归原题组，最多 {frozenPlan.followUpLimit} 次；正式模式不预览具体题目。</div><div className={s.inline}>{Object.entries(frozenPlan.stageWeights).map(([stage,weight])=><Badge key={stage}>{statusLabel(stage)} {percent(weight)}</Badge>)}</div><ol>{frozenPlan.slots.map(slot=><li className={s.row} key={slot.id}><strong>{statusLabel(slot.stage)} · 阶段内权重 {percent(slot.weight)}</strong><small>{slot.target}</small></li>)}</ol><small className={s.counter}>计划 {frozenPlan.version} · 模板 {frozenPlan.templateVersion} · 规则 {frozenPlan.rubricVersion} · 版本指纹 {frozenPlan.hash.slice(0,16)}…</small>{!frozenPlan.confirmedAt && interview.status === 'DRAFT' && <div className={s.actions}><Button disabled={locked} busy={planGeneration.isPending} onClick={() => planGeneration.mutate()}>{planGeneration.error ? '重试本次 AI 定制计划' : '根据本场资料定制题组目标'}</Button></div>}{!frozenPlan.confirmedAt&&<Checkbox checked={planAccepted} onChange={e=>setPlanAccepted(e.target.checked)}>我已核对以上必要题组、资料范围、模式与评分规则，确认开始这场练习。</Checkbox>}</Panel>;
    return <><PageHeader title={interview.status === 'COMPLETED' ? '本场面试已结束' : interview.stage === 'CODING' ? '现场编程' : '模拟面试进行中'} description={`${interview.mode === 'FORMAL' ? '正式模式' : '训练模式'} · ${interview.duration} 分钟 · ${interview.questionCount} 道主问题 · 简历 ${selectedResume ? `${selectedResume.name} v${selectedResume.version}` : '未使用'}`} actions={<>{(busy || currentRun) && <Button variant='danger' busy={stopping} onClick={() => { void stop(currentRun?.requestId); }}>停止生成</Button>}<Button onClick={() => navigate(`/interviews/${id}/code`)} disabled={!interview.codingEnabled || interview.status === 'COMPLETED'}><Icon name="code" size={16}/>现场编程</Button>{interview.status === 'IN_PROGRESS' && <Button disabled={locked} onClick={() => doControl('PAUSE')}>暂停</Button>}{interview.status === 'PAUSED' && <Button disabled={locked} onClick={() => doControl('RESUME')}>继续</Button>}<Button variant="danger" disabled={interview.status === 'COMPLETED' || locked} onClick={() => doControl('FINISH')}>结束面试</Button></>}/><ErrorNotice error={control.error || planGeneration.error || confirmPlan.error}/><ErrorNotice error={error}/>{interview.assisted && <Notice tone="warning">本场包含训练辅助，报告会保留训练 / 混合模式标记。</Notice>}{interview.status === 'COMPLETED' && <Panel><Link to={`/history?interviewId=${id}`}>查看逐题档案并生成复盘报告 →</Link></Panel>}{planPanel}<TrainingAssistance interview={interview}/><div className={s.grid}><div className={s.stack}><Panel><div className={s.chatHeader}><div><div className={s.rightBadge}><strong>面试官 · {statusLabel(interview.stage)}</strong><Badge tone={interview.status === 'IN_PROGRESS' ? 'success' : 'neutral'}>{statusLabel(interview.status)}</Badge></div><div className={s.counter}>主问题 {Math.min(interview.questions.filter(q => q.kind === 'MAIN').length, interview.questionCount)} / {interview.questionCount} · 追问最多 2 次 / 题</div></div><Button onClick={() => { setTab(tab === 'question' ? 'records' : 'question'); }} aria-pressed={tab === 'records'}>{tab === 'records' ? '当前问题' : '已保存记录'}</Button></div>{tab === 'question' ? <><div className={s.messages}>{interview.questions.map(q => <React.Fragment key={q.id}><div className={`${s.bubble} ${s.bubbleAI}`}><span className={s.speaker}>面试官 · {statusLabel(q.stage)}{q.kind === 'FOLLOW_UP' ? ' · 追问' : ''}</span>{q.text}{q.evidenceIds.length > 0 && <small className={s.speaker}>依据：本场已允许的证据</small>}</div>{interview.turns.filter(t => t.questionId === q.id).map(t => <div className={`${s.bubble} ${s.bubbleUser}`} key={t.id}><span className={s.speaker}>我的回答 · {t.intent === 'SKIP' ? '主动跳过' : t.assisted ? '训练辅助已记录' : '已保存'} </span>{t.text || '（未提交文字）'}</div>)}</React.Fragment>)}{!interview.questions.length && <div className={s.question}>开始后由生成服务根据当前已确认资料与岗位组织提问。题目只有成功保存到服务器后才会出现在记录中。</div>}{busy && <div className={s.bubble}><span className={s.speaker}>{stage || '正在生成'}</span>{streamText || '等待第一个事件…'}</div>}{currentRun && !busy && <div className={s.bubble}><span className={s.speaker}>生成任务仍在服务器运行</span>请求 {currentRun.requestId} · 页面重新载入后可恢复查询。</div>}</div><div className={s.composer}>{canStart ? <div className={s.actions}><Button variant="primary" busy={busy} disabled={locked || (!frozenPlan?.confirmedAt && !planAccepted)} onClick={begin}>确认计划并开始第一题</Button></div> : active && !active.answered && interview.status === 'IN_PROGRESS' ? <><label className="visuallyHidden" htmlFor="answer">输入对当前面试问题的回答</label><textarea id="answer" value={answer} onChange={e => setAnswer(e.target.value)} maxLength={8000} placeholder="围绕实际经历或问题作答…" disabled={locked} aria-describedby="answer-hint"/><div className={s.composerFooter}><span id="answer-hint" className={s.counter}>{[...answer].length.toLocaleString()} / 8,000 · 提交后保存到本场逐题档案</span><div className={s.actions}><Button disabled={locked} onClick={() => saveAnswer('SKIP')}>跳过</Button><Button variant="primary" disabled={locked || !answer.trim()} onClick={() => saveAnswer('ANSWER')}>提交回答</Button></div></div></> : <div className={s.actions}><Button variant="primary" disabled={locked || interview.status === 'COMPLETED' || interview.stage === 'CODING' || interview.questions.filter(q => q.kind === 'MAIN').length >= interview.questionCount} onClick={begin}>{busy ? '正在生成…' : '生成下一题 / 追问'}</Button></div>}{interview.status === 'PAUSED' && <Notice>本场已暂停。恢复后继续，已保存的轮次不会丢失。</Notice>}{interview.status === 'PREP_FAILED' && <Notice tone="error">问题生成失败。原始面试计划仍然保留；请检查模型配置后重试。</Notice>}{interview.mode === 'FORMAL' && <div className={s.counter}>正式模式不提供即时评分或参考答案。可结束后请求报告。{interview.status === 'IN_PROGRESS' && <Button onClick={switchToTraining} disabled={locked}>切换为训练模式</Button>}</div>}</div></> : <div className={s.messages}>{interview.questions.map(q => <div className={s.row} key={q.id}><strong>{q.text}</strong><small>{statusLabel(q.stage)} · {q.kind} · {interview.turns.filter(t => t.questionId === q.id).length} 条回答</small>{interview.turns.filter(t => t.questionId === q.id).map(t => <p className={s.preWrap} key={t.id}>{t.text || '主动跳过'}</p>)}</div>)}</div>}</Panel></div><aside className={s.stack}><Panel title="本场范围"><div className={s.metric}><span>目标岗位</span><strong>{selectedJob?.title ?? '通用方向'}</strong></div><div className={s.metric}><span>岗位版本</span><strong>{selectedJob ? `JD v${selectedJob.version}` : '无'}</strong></div><div className={s.metric}><span>资料状态</span><strong>{selectedResume ? selectedResume.name + ' · v' + selectedResume.version : '未使用'}</strong></div><div className={s.metric}><span>评分规则</span><strong>{interview.rubricVersion}</strong></div><div className={s.metric}><span>主题</span><strong>以生成后的问题为准</strong></div><Notice>本场资料范围已在开始前确认，后续调用仍检查当前授权。</Notice></Panel><Panel title="阶段"><div className={s.row}><Badge tone={interview.stage === 'FOUNDATION' ? 'success' : 'neutral'}>01</Badge> 基础知识</div>{frozenPlan?.slots.some(slot => slot.stage === 'EXPERIENCE') && <div className={s.row}><Badge tone={interview.stage === 'EXPERIENCE' ? 'success' : 'neutral'}>02</Badge> 经历深挖</div>}{interview.codingEnabled && <div className={s.row}><Badge tone={interview.stage === 'CODING' ? 'success' : 'neutral'}>03</Badge><Link to={`/interviews/${id}/code`}>现场编程 →</Link></div>}</Panel>{interview.status === 'IN_PROGRESS' && interview.questions.at(-1)?.answered && <Panel title="当前阶段"><Button variant="primary" onClick={() => doControl('CODING')} disabled={!interview.codingEnabled}>进入编程阶段</Button><p className={s.counter}>跳过当前题不会自动补造另一个问题。</p></Panel>}</aside></div></>;
}



