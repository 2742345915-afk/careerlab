import React, { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { api, post, request, Resume, date, statusLabel } from '@careerlab/api-client';
import { PageHeader, Panel, Button, Field, Checkbox, Notice, Empty, Badge, Icon, ErrorNotice, Loading } from '@careerlab/ui-web';
import s from '../workspace.module.css';
type Proposal={id:string;quote:string;anchor:string;project:string;skills:string[];responsibility:string;outcome:string;followUpDirections:string[];uncertainty:string};
type AnalyzedResume=Resume&{type?:string;analysis?:{model:string;promptVersion:string;claims:Proposal[]}};
export default function Resumes() {
    const client = useQueryClient();
    const q = useQuery({ queryKey: ['resumes'], queryFn: api.resumes });
    const [name, setName] = useState('');
    const [text, setText] = useState('');
    const [documentId, setDocumentId] = useState('');
    const [consent, setConsent] = useState(false);
    const [type,setType]=useState('RESUME');
    const [parsing,setParsing]=useState(false);
    const [fileError, setFileError] = useState('');
    const [selected, setSelected] = useState<AnalyzedResume | null>(null);
    const [claimText, setClaimText] = useState('');
    const [claimAnchor, setClaimAnchor] = useState('');
    const [drafts,setDrafts]=useState<Array<{text:string;anchor:string}>>([]);
    const create = useMutation({ mutationFn: () => post<Resume>('/resumes', { name, text, type,documentId: documentId || undefined, consent }), onSuccess: r => { pick(r); setName(''); setText(''); setConsent(false); client.invalidateQueries({ queryKey: ['resumes'] }); } });
    const analyze=useMutation({mutationFn:()=>post<{resume:AnalyzedResume}>(`/resumes/${selected!.id}/analyze`,{requestId:crypto.randomUUID()}),onSuccess:result=>{setSelected(result.resume);client.invalidateQueries({queryKey:['resumes']})}});
    const confirm = useMutation({ mutationFn: () => post<Resume>(`/resumes/${selected!.id}/confirm`, { claims: [...drafts,...(claimText.trim()?[{text:claimText,anchor:claimAnchor}]:[])] }), onSuccess: r => { setSelected(r);setDrafts([]);setClaimText('');setClaimAnchor(''); client.invalidateQueries({ queryKey: ['resumes'] }); } });
    const authorize = useMutation({ mutationFn: (consent: boolean) => post<Resume>(`/resumes/${selected!.id}/consent`, { consent }), onSuccess: r => { setSelected(r); clearDerivedCache(); client.invalidateQueries({ queryKey: ['resumes'] }); } });
    const remove = useMutation({ mutationFn: (id: string) => request(`/resumes/${id}`, { method: 'DELETE' }), onSuccess: () => { setSelected(null); clearDerivedCache(); client.invalidateQueries({ queryKey: ['resumes'] }); } });
    function clearDerivedCache() {
        client.removeQueries({ predicate: query => ['interview', 'interviews', 'reports', 'resumeVersions','memory','practice'].includes(String(query.queryKey[0])) });
    }
    async function fileChanged(file?: File) {
        setFileError('');
        if (!file)
            return;
        if (file.size > 10 * 1024 * 1024) {
            setFileError('文件超过 10 MiB，请拆分后上传。');
            return;
        }
        if (!/\.(txt|md|pdf)$/i.test(file.name)) {
            setFileError('支持 TXT、Markdown 和带文本层PDF；扫描PDF不支持OCR。');
            return;
        }
        setParsing(true);
        try{
        const bytes=new Uint8Array(await file.arrayBuffer());let binary='';for(let i=0;i<bytes.length;i+=8192)binary+=String.fromCharCode(...bytes.subarray(i,i+8192));
        const extracted=await post<{text:string}>('/files/extract',{filename:file.name,base64:btoa(binary)});
        const content = extracted.text;
        if ([...content].length > 50000) {
            setFileError('提取后超过 50,000 字符，请拆分资料。');
            return;
        }
        setText(content);
        if (!name)
            setName(file.name);
        }catch(error){setFileError(error instanceof Error?error.message:'文件解析失败，请重试。')}finally{setParsing(false)}
    }
    function pick(r: Resume) { setSelected(r);analyze.reset();setDrafts((r.claims??[]).map(c=>({text:c.text,anchor:c.anchor}))); setClaimText(''); setClaimAnchor(''); }
    return <><PageHeader title="简历与经历" description="上传真实材料，核对原文与经历声明。内容变更会产生新版本，不覆盖历史练习。"/><div className={s.grid}><Panel title="添加资料版本"><form onSubmit={e => { e.preventDefault(); create.mutate(); }}><Field label="资料名称"><input required value={name} onChange={e => setName(e.target.value)} placeholder="例如：后端实习简历" maxLength={120}/></Field><Field label="资料类型"><select value={type} onChange={e=>setType(e.target.value)}><option value="RESUME">简历</option><option value="PROJECT">项目资料</option><option value="STUDY">学习资料</option></select></Field><Field label="所属资料"><select value={documentId} onChange={e => setDocumentId(e.target.value)}><option value="">创建一份新资料</option>{Array.from(new Map((q.data ?? []).map(r => [r.documentId, r])).values()).map(r => <option key={r.documentId} value={r.documentId}>{r.name}（创建新版本）</option>)}</select></Field><div className={s.upload}><Field label="选择资料文件" help="TXT / MD / 带文本层PDF · 10 MiB / 50页 / 50,000字符"><input type="file" accept=".txt,.md,.pdf" onChange={e => { void fileChanged(e.target.files?.[0]); }}/></Field></div>{parsing && <Loading text="正在解析并检查文件限制…"/>}{fileError && <Notice tone="error">{fileError}</Notice>}<Field label="资料原文" help={`${[...text].length.toLocaleString()} / 50,000 字符；未提供量化数据时不会补造。`}><textarea required rows={9} value={text} onChange={e => setText(e.target.value)} placeholder="粘贴你的简历或项目资料，按原文保留事实与段落。"/></Field><Checkbox checked={consent} onChange={e => setConsent(e.target.checked)}>我确认有权上传。允许本次选定版本用于后续面试分析；正式调用模型前还需确认面试用途。</Checkbox><ErrorNotice error={create.error}/><div className={s.topspace}><Button variant="primary" busy={create.isPending||parsing} type="submit">保存资料版本</Button></div></form></Panel><div className={s.stack}><Panel title="我的资料">{q.isLoading ? <Loading /> : q.data?.length ? <div className={s.list}>{q.data.map(r => <div className={s.row} key={r.id}><div className={s.docTitle}><span className={s.docIcon}><Icon name="file"/></span><div><strong>{r.name}</strong><small>v{r.version} · {date(r.createdAt)} · 默认仅本人</small></div></div><Button onClick={() => pick(r)}>核对</Button></div>)}</div> : <Empty title="还没有上传资料">没有简历也可以开始基础知识练习，但不会称为简历定制。</Empty>}<ErrorNotice error={q.error}/></Panel><Notice>保存后可请求AI分析，逐条引用原文并经人工确认；模型未配置时会明确报错。原文、AI建议与人工声明分别保留。</Notice></div>{selected && <div className={s.full}><Panel title={`${selected.name} · v${selected.version} 原文核对`}><div className={s.grid}><div><div className={s.meta}><Badge tone={selected.status === 'CONFIRMED' ? 'success' : 'warning'}>{statusLabel(selected.status)}</Badge><span>内容哈希 {selected.hash.slice(0, 12)}…</span></div><pre className={s.preview}>{selected.text}</pre><details><summary>对照本资料其他版本</summary>{q.data?.filter(r=>r.documentId===selected.documentId&&r.id!==selected.id).map(r=><div key={r.id}><strong>v{r.version} · {date(r.createdAt)}</strong><pre className={s.preview}>{r.text}</pre>{r.claims.map(c=><p key={c.id}>{c.text} · {c.anchor} · 人工确认</p>)}</div>)}</details><Button onClick={()=>{setDocumentId(selected.documentId);setName(selected.name);setType(selected.type??'RESUME');setText(selected.text);setConsent(false)}}>载入原文建立新版本</Button><div className={s.rowActions}><Badge tone={selected.consent ? 'success' : 'warning'}>{selected.consent ? '已允许模型处理' : '模型处理授权已撤销'}</Badge><Button busy={authorize.isPending} onClick={() => authorize.mutate(!selected.consent)}>{selected.consent ? '撤销处理授权' : '允许处理本版本'}</Button></div><ErrorNotice error={authorize.error}/><div className={s.divider}/><Button variant="danger" busy={remove.isPending} onClick={() => {
                if (window.confirm('删除后立即阻止新访问，并使相关派生内容失效。确认删除这份资料版本？'))
                    remove.mutate(selected.id);
            }}>删除本版本</Button><ErrorNotice error={remove.error}/></div><form onSubmit={e => { e.preventDefault(); confirm.mutate(); }}><Button type="button" disabled={!selected.consent} busy={analyze.isPending} onClick={()=>analyze.mutate()}>分析本版本经历</Button><ErrorNotice error={analyze.error}/>{selected.analysis?.claims.map(p=><div className={s.claim} key={p.id}><strong>{p.project||"经历建议"}</strong><blockquote>{p.quote}</blockquote><small>{p.anchor}</small><p>职责：{p.responsibility}</p><p>成果依据：{p.outcome}</p><p>技能：{p.skills.join("、")}</p><p>不确定性：{p.uncertainty||"未额外推断"}</p><Button type="button" onClick={()=>{setClaimText([p.responsibility,p.outcome,p.uncertainty].filter(Boolean).join("；"));setClaimAnchor(p.anchor)}}>载入并人工修正</Button></div>)}{drafts.map((c,n)=><div className={s.claim} key={n}><Field label={`已选声明${n+1}`}><textarea required maxLength={2000} value={c.text} onChange={e=>setDrafts(items=>items.map((x,i)=>i===n?{...x,text:e.target.value}:x))}/></Field><Field label="原文位置"><input required maxLength={200} value={c.anchor} onChange={e=>setDrafts(items=>items.map((x,i)=>i===n?{...x,anchor:e.target.value}:x))}/></Field><Button type="button" onClick={()=>setDrafts(items=>items.filter((_,i)=>i!==n))}>移除声明</Button></div>)}<Field label="经历声明（人工确认）" help="请保留职责、成果与不确定性。未提供量化依据时不要添加数值。"><textarea required={drafts.length===0} maxLength={2000} value={claimText} onChange={e => setClaimText(e.target.value)} placeholder="从左侧原文提取并核对一条项目经历"/></Field><Field label="原文位置" help="例如：第 2 段 / 项目经历第一条"><input required={Boolean(claimText.trim())} maxLength={200} value={claimAnchor} onChange={e => setClaimAnchor(e.target.value)}/></Field><Button type="button" disabled={!claimText.trim()||!claimAnchor.trim()} onClick={()=>{setDrafts(items=>[...items,{text:claimText,anchor:claimAnchor}]);setClaimText('');setClaimAnchor('')}}>加入声明列表</Button><Button variant="primary" busy={confirm.isPending}>确认全部声明与资料</Button><ErrorNotice error={confirm.error}/>{selected.claims?.map((c, i) => <div className={s.claim} key={c.id ?? i}><p>{c.text}</p><small>{c.anchor} · {c.source === 'USER_CONFIRMED' ? '人工确认' : c.source ?? '已确认'}</small></div>)}</form></div></Panel></div>}</div></>;
}
