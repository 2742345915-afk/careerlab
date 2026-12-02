import React, { useEffect, useRef, useState } from 'react';
import { useInfiniteQuery, useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { Link, useSearchParams } from 'react-router-dom';
import { api, post, request, Report, Task, newRequestId, date, statusLabel } from '@careerlab/api-client';
import { PageHeader, Panel, Button, Field, Notice, Empty, Badge, ErrorNotice, Loading, AIConfigNotice } from '@careerlab/ui-web';
import { DetailedReport, ReportArchives, reportReason, weight } from './report-view';
import s from '../workspace.module.css';
import useModelConfig from '../useModelConfig';

export default function History() {
  const client=useQueryClient();
  const modelConfig=useModelConfig();
  const [search,setSearch]=useSearchParams();
  const id=search.get('interviewId')??'';
  const [chosenReport,setChosenReport]=useState('');
  const [note,setNote]=useState('');
  const [edits,setEdits]=useState<Record<string,string>>({});
  const reviewRequest=useRef<{interviewId:string;requestId:string}|null>(null);
  const q=useInfiniteQuery({queryKey:['interviews','pages'],queryFn:({pageParam})=>api.interviewPage(pageParam),initialPageParam:'',getNextPageParam:page=>page.nextCursor||undefined});
  const reports=useInfiniteQuery({queryKey:['reports','pages'],queryFn:({pageParam})=>api.reportPage(pageParam),initialPageParam:'',getNextPageParam:page=>page.nextCursor||undefined});
  const detail=useQuery({queryKey:['interview',id],queryFn:()=>api.interview(id),enabled:!!id});
  const interviews=q.data?.pages.flatMap(page=>page.items)??[];
  const allReports=reports.data?.pages.flatMap(page=>page.items)??[];
  const versions=allReports.filter(r=>r.interviewId===id).sort((a,b)=>b.version-a.version);
  const summary=versions.find(r=>r.id===chosenReport)??versions[0];
  const report=useQuery({queryKey:['report',summary?.id],queryFn:()=>request<DetailedReport>(`/reports/${summary!.id}`),enabled:!!summary?.id});
  useEffect(()=>{setChosenReport('');setNote('');setEdits({});reviewRequest.current=null;},[id]);
  async function savedReport(created:Report){setChosenReport(created.id);await Promise.all([client.invalidateQueries({queryKey:['reports']}),client.invalidateQueries({queryKey:['report',created.id]})]);}
  const inspect=useMutation({mutationFn:()=>post<Report>(`/interviews/${id}/report`),onSuccess:savedReport});
  const review=useMutation({mutationFn:async(fresh:boolean)=>{
    if(!modelConfig.ready)throw new Error('请先在设置中配置你自己的 API Key，再生成 AI 复盘。');
    if(fresh||reviewRequest.current?.interviewId!==id)reviewRequest.current={interviewId:id,requestId:newRequestId()};
    const evaluation=await post<{id?:string;assessment?:{id:string}}>(`/interviews/${id}/review`,{requestId:reviewRequest.current!.requestId});
    const assessmentId=evaluation.assessment?.id??evaluation.id;
    if(!assessmentId)throw new Error('评价服务未返回已保存的评价标识，报告未生成。');
    return post<Report>(`/interviews/${id}/report`,{assessmentId});
  },onSuccess:savedReport});
  const decide=useMutation({mutationFn:({reportId,suggestionId,action,text}:{reportId:string;suggestionId:string;action:'ACCEPT'|'IGNORE';text?:string})=>post(`/reports/${reportId}/suggestions/${suggestionId}`,{action,text}),onSuccess:async(_result,variables)=>{await Promise.all([client.invalidateQueries({queryKey:['report',variables.reportId]}),client.invalidateQueries({queryKey:['tasks']})]);}});
  const add=useMutation({mutationFn:()=>post<Task>('/tasks',{text:note,interviewId:id}),onSuccess:()=>{setNote('');void client.invalidateQueries({queryKey:['tasks']});}});
  const remove=useMutation({mutationFn:({interviewId,expectedVersion}:{interviewId:string;expectedVersion:number})=>request<{status:'DELETED'}>(`/interviews/${interviewId}`,{method:'DELETE',body:JSON.stringify({confirm:true,expectedVersion})}),onSuccess:async(_result,variables)=>{
    try{sessionStorage.removeItem(`careerlab-code-${variables.interviewId}`);}catch{/* The server has already cleared its private records. */}
    await client.cancelQueries({queryKey:['interview',variables.interviewId]});
    client.removeQueries({queryKey:['interview',variables.interviewId]});
    client.removeQueries({queryKey:['submissions',variables.interviewId]});
    for(const item of versions)client.removeQueries({queryKey:['report',item.id]});
    setSearch({});setChosenReport('');reviewRequest.current=null;
    await Promise.all([client.invalidateQueries({queryKey:['interviews']}),client.invalidateQueries({queryKey:['reports']}),client.invalidateQueries({queryKey:['tasks']}),client.invalidateQueries({queryKey:['memory']})]);
  }});
  const completed=detail.data?.status==='COMPLETED';
  const current=report.data;
  const generating=inspect.isPending||review.isPending||remove.isPending;
  function select(interviewId:string){if(generating)return;setSearch({interviewId});}
  function exportReport(){if(!current)return;const url=URL.createObjectURL(new Blob([JSON.stringify(current,null,2)],{type:'application/json;charset=utf-8'}));const a=document.createElement('a');a.href=url;a.download=`careerlab-report-v${current.version}-${current.id}.json`;a.click();setTimeout(()=>URL.revokeObjectURL(url),1000);}
  return <><PageHeader title="历史复盘" description="查看原题、原始回答、封存代码和逐项证据。完整总分只在所有必要阶段均可评估时发布。"/>
    <div className={s.grid}>
      <Panel title="我的练习记录">{q.isLoading?<Loading/>:interviews.length?<div className={s.list}>{interviews.map(i=><div className={s.row} key={i.id}><div><strong>{i.mode==='FORMAL'?'正式模式':'训练模式'} · {i.duration} 分钟</strong><small>{date(i.createdAt)} · 规则 {i.rubricVersion} · {i.turns?.length??0} 条记录</small></div><div className={s.rowActions}><Badge>{statusLabel(i.status)}</Badge><Button disabled={generating} aria-pressed={id===i.id} onClick={()=>select(i.id)}>{id===i.id?'正在查看':'逐题查看'}</Button></div></div>)}</div>:<Empty title="还没有练习记录">完成一次面试后，在这里回看原始回答和参考评价。</Empty>}{q.hasNextPage&&<div className={s.topspace}><Button busy={q.isFetchingNextPage} disabled={q.isFetchingNextPage} onClick={()=>void q.fetchNextPage()}>加载更多练习</Button></div>}<ErrorNotice error={q.error}/></Panel>
      <Panel title="本次练习参考报告">{!id?<Empty title="选择一场练习">报告保留每个必要题组的权重；缺失证据不会由其他题组代替。</Empty>:<>
        {versions.length>0&&<Field label="报告版本"><select disabled={generating} value={summary?.id??''} onChange={e=>setChosenReport(e.target.value)}>{versions.map(r=><option key={r.id} value={r.id}>v{r.version} · {date(r.createdAt)} · {statusLabel(r.status)}</option>)}</select></Field>}
        {reports.hasNextPage&&<div className={s.topspace}><Button busy={reports.isFetchingNextPage} disabled={reports.isFetchingNextPage} onClick={()=>void reports.fetchNextPage()}>加载更多报告</Button></div>}
        {report.isLoading?<Loading text="正在读取报告归档…"/>:current?<><div className={s.reportScore}>{current.totalScore??'—'}<small>/ 100 · 本次练习参考分</small></div><div className={s.tags}><Badge tone={current.status==='READY'?'success':'warning'}>{statusLabel(current.status)}</Badge><Badge>{current.mode==='MIXED'?'混合模式':current.mode==='FORMAL'?'正式模式':'训练模式'}</Badge>{current.assisted&&<Badge tone="warning">有辅助</Badge>}</div>{current.reason&&<Notice tone="warning">{reportReason(current.reason)}</Notice>}
          <div className={s.meta}>已评估必要题组 {current.aggregate.evaluatedGroups} / {current.aggregate.requiredGroups} · 覆盖率 {current.aggregate.coverage}% · 报告 v{current.version}</div>
          <div className={s.tableWrap}><table className={s.table}><thead><tr><th>阶段</th><th>固定权重</th><th>参考分</th><th>证据状态</th></tr></thead><tbody>{current.aggregate.stages.map(stage=><tr key={stage.stage}><td>{statusLabel(stage.stage)}</td><td>{weight(stage.weight)}</td><td>{stage.score??'—'} / 100</td><td>{stage.complete?'完整':'等待证据'}</td></tr>)}</tbody></table></div>
          <p className={s.text}>{current.disclaimer}</p>{current.sourceRedacted&&<Notice tone="warning">来源资料已删除。报告保留原始作答与版本标识，相关派生内容已遮蔽。</Notice>}
          <details className={s.text}><summary>查看评价来源与版本指纹</summary><p>规则 {current.rubricVersion}<br/>模型 {current.metadata?.model??'尚无模型评价'}<br/>提示词 {current.metadata?.promptVersion??'—'}<br/>参数指纹 {current.metadata?.parameterHash??'—'}<br/>计划指纹 {current.planHash}<br/>证据指纹 {current.evidenceHash}<br/>评价标识 {current.assessmentId||'—'}</p></details>
          <Button onClick={exportReport}>导出本版报告 JSON</Button>
        </>:<Notice>尚未保存报告。先完成面试，再检查证据或请求 AI 复盘。</Notice>}
        <AIConfigNotice configured={modelConfig.ready} loading={modelConfig.isLoading} error={modelConfig.error} onRetry={()=>void modelConfig.refetch()}/><div className={`${s.rowActions} ${s.topspace}`}><Button disabled={!completed||generating} busy={inspect.isPending} onClick={()=>inspect.mutate()}>检查已有证据</Button><Button variant="primary" disabled={!modelConfig.ready||!completed||generating||current?.sourceRedacted} busy={review.isPending} onClick={()=>review.mutate(false)}>{review.error?'重试本次 AI 复盘':'生成 AI 复盘'}</Button>{current?.assessmentId&&<Button disabled={!modelConfig.ready||!completed||generating||current.sourceRedacted} onClick={()=>review.mutate(true)}>重新评价并保留旧版</Button>}</div>
        {review.isPending&&<Notice>正在根据封存证据生成参考评价。返回并保存后才会显示；同一请求重试会查询已保存结果。</Notice>}
        {!completed&&detail.data&&<Notice>本场尚未结束。请先完成面试与编程封存。</Notice>}
        <ErrorNotice error={reports.error||detail.error||report.error||inspect.error||review.error}/>
      </>}</Panel>
      {id&&<div className={`${s.full} ${s.stack}`}>
        {current?<ReportArchives report={current}/>:<Panel title="已保存的原始记录">{detail.isLoading?<Loading/>:detail.data?.questions?.length?detail.data.questions.map(question=><article className={s.archive} key={question.id}><div className={s.meta}><Badge>{statusLabel(question.stage)}</Badge><span>{question.kind==='FOLLOW_UP'?'追问':'主问题'} · {question.groupId}</span></div><h3>{question.text}</h3>{detail.data.turns.filter(turn=>turn.questionId===question.id).map(turn=><p key={turn.id}><strong>你的原始回答 · {turn.intent==='SKIP'?'主动跳过':'已保存'}</strong><br/>{turn.text||'（未提交文字）'}</p>)}</article>):<Empty title="尚无已保存题目"/>}<ErrorNotice error={detail.error}/></Panel>}
        <Link className={s.link} to={`/interviews/${id}`}>回到面试与代码提交记录 →</Link>
        {!!current?.suggestions.length&&<Panel title="逐项确认改进建议"><Notice>建议先作为草稿保留。只有点击确认，才会生成关联本报告与题组的复习待办。</Notice>{current.suggestions.map(suggestion=><div className={s.archive} key={suggestion.id}><div className={s.meta}><Badge>{suggestion.status==='DRAFT'?'待确认':suggestion.status==='ACCEPTED'?'已加入待办':'已忽略'}</Badge><span>来源题组 {suggestion.groupId}</span></div>{suggestion.status==='DRAFT'?<><Field label="改进动作（可编辑后确认）"><textarea maxLength={500} value={edits[suggestion.id]??suggestion.text} onChange={e=>setEdits({...edits,[suggestion.id]:e.target.value})}/></Field><div className={s.rowActions}><Button variant="primary" disabled={decide.isPending||!(edits[suggestion.id]??suggestion.text).trim()} onClick={()=>decide.mutate({reportId:current.id,suggestionId:suggestion.id,action:'ACCEPT',text:edits[suggestion.id]??suggestion.text})}>确认加入待办</Button><Button disabled={decide.isPending} onClick={()=>decide.mutate({reportId:current.id,suggestionId:suggestion.id,action:'IGNORE'})}>忽略</Button></div></>:<p>{suggestion.text}</p>}</div>)}<ErrorNotice error={decide.error}/></Panel>}
        <Panel title="记录我自己的改进动作"><form onSubmit={e=>{e.preventDefault();add.mutate();}}><Field label="下一次要改进的具体动作" help="由你主动确认，关联本次练习。"><input required value={note} onChange={e=>setNote(e.target.value)} maxLength={500} placeholder="例如：补充重复消费测试，并说明事务边界"/></Field><Button type="submit" variant="primary" busy={add.isPending} disabled={!note.trim()}>确认加入复习待办</Button><ErrorNotice error={add.error}/></form></Panel>
        <Panel title="删除本次面试"><p className={s.text}>删除后将清除本场题目和回答、辅助内容、代码与执行结果、报告、摘要、建议及关联复习待办。原始简历保留。此操作不可撤销。</p><Button variant="danger" disabled={generating||!detail.data||decide.isPending||add.isPending} busy={remove.isPending} onClick={()=>{if(detail.data&&window.confirm('确认永久删除本次面试及关联题答、代码、报告、摘要和待办？原始简历将保留。'))remove.mutate({interviewId:id,expectedVersion:detail.data.version});}}>删除本次面试及关联记录</Button><ErrorNotice error={remove.error}/></Panel>
      </div>}
    </div>
  </>;
}

