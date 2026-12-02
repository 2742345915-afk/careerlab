import React, { useRef, useState } from 'react';
import { useInfiniteQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { api, post, request, Resume, date, statusLabel, ApiError } from '@careerlab/api-client';
import { PageHeader, Panel, Button, Field, Checkbox, Notice, Empty, Badge, Icon, ErrorNotice, Loading, AIConfigNotice } from '@careerlab/ui-web';
import s from '../workspace.module.css';
import useModelConfig from '../useModelConfig';
import ResumeOriginalFile,{originalFileKey,type OriginalFileMetadata} from './ResumeOriginalFile';
type Proposal={id:string;quote:string;anchor:string;project:string;skills:string[];responsibility:string;outcome:string;followUpDirections:string[];uncertainty:string};
type AnalyzedResume=Resume&{type?:string;analysis?:{model:string;promptVersion:string;claims:Proposal[]}};
type PendingOriginal={file:File;base64:string;requestId:string};
type AttachmentAttempt={resume:Resume;original:PendingOriginal;error?:string;blocked?:boolean};
type SelectionTarget={id:string;selection:number};
type ClaimDraft={text:string;anchor:string};
export default function Resumes() {
    const client = useQueryClient();
    const modelConfig=useModelConfig();
    const q = useInfiniteQuery({ queryKey: ['resumes', 'pages'], queryFn: ({ pageParam }) => api.resumePage(pageParam), initialPageParam: '', getNextPageParam: page => page.nextCursor || undefined });
    const resumeItems = q.data?.pages.flatMap(page => page.items) ?? [];
    const [name, setName] = useState('');
    const [text, setText] = useState('');
    const [documentId, setDocumentId] = useState('');
    const [consent, setConsent] = useState(false);
    const [type,setType]=useState('RESUME');
    const [parsing,setParsing]=useState(false);
    const [fileError, setFileError] = useState('');
    const [pendingOriginal,setPendingOriginal]=useState<PendingOriginal|null>(null);
    const [attachmentAttempt,setAttachmentAttempt]=useState<AttachmentAttempt|null>(null);
    const [fileSaveNotice,setFileSaveNotice]=useState('');
    const [originalDeletePending,setOriginalDeletePending]=useState(false);
    const parseSequence=useRef(0),fileInput=useRef<HTMLInputElement>(null);
    const deletedIds=useRef(new Set<string>());
    const [selected, setSelected] = useState<AnalyzedResume | null>(null);
    const selectedId=useRef<string|null>(null),selectionSequence=useRef(0);
    const [claimText, setClaimText] = useState('');
    const [claimAnchor, setClaimAnchor] = useState('');
    const [drafts,setDrafts]=useState<ClaimDraft[]>([]);
    const uploadOriginal=useMutation({mutationFn:(attempt:AttachmentAttempt)=>post<{file:OriginalFileMetadata;replayed:boolean}>(`/resumes/${encodeURIComponent(attempt.resume.id)}/file`,{requestId:attempt.original.requestId,filename:attempt.original.file.name,base64:attempt.original.base64}),onSuccess:(response,attempt)=>{
        if(deletedIds.current.has(attempt.resume.id))return;
        client.setQueryData(originalFileKey(attempt.resume.id),response.file);
        setAttachmentAttempt(current=>current?.resume.id===attempt.resume.id?null:current);
        setFileSaveNotice(`文本版本 v${attempt.resume.version} 与原文件“${response.file.filename}”均已保存。原件与人工修正文本相互独立。`);
    },onError:(error,attempt)=>{
        if(deletedIds.current.has(attempt.resume.id))return;
        const blocked=error instanceof ApiError&&['FILE_VERSION_DELETED','IMMUTABLE_FILE','NOT_FOUND'].includes(error.code);
        setAttachmentAttempt({...attempt,error:error instanceof Error?error.message:'原文件上传失败。',blocked});
        setFileSaveNotice('');
    }});
    const create = useMutation({ mutationFn: async () => {
        const original=pendingOriginal,selection=selectionSequence.current;
        const resume=await post<Resume>('/resumes', { name, text, type,documentId: documentId || undefined, consent });
        return {resume,original,selection};
    }, onSuccess: async ({resume:r,original,selection}) => {
        if(selectionSequence.current===selection)pick(r);
        setName('');setText('');setConsent(false);clearPendingOriginal();
        void client.invalidateQueries({queryKey:['resumes']});
        if(!original){setFileSaveNotice(`文本版本 v${r.version} 已保存，本次没有附带原文件。`);return;}
        const attempt={resume:r,original};setAttachmentAttempt(attempt);
        // Text creation already succeeded. Attachment errors must never retry
        // POST /resumes or turn this success into an apparent text failure.
        try{await uploadOriginal.mutateAsync(attempt)}catch{}
    }});
    const analyze=useMutation({mutationFn:(target:SelectionTarget)=>post<{resume:AnalyzedResume}>(`/resumes/${encodeURIComponent(target.id)}/analyze`,{requestId:crypto.randomUUID()}),onSuccess:(result,target)=>{
        if(isCurrentSelection(target)&&result.resume.id===target.id)setSelected(result.resume);
        void client.invalidateQueries({queryKey:['resumes']});
    }});
    const confirm = useMutation({ mutationFn: (target:SelectionTarget&{claims:ClaimDraft[]}) => post<Resume>(`/resumes/${encodeURIComponent(target.id)}/confirm`, { claims:target.claims }), onSuccess: (r,target) => {
        if(isCurrentSelection(target)&&r.id===target.id){setSelected(r);setDrafts([]);setClaimText('');setClaimAnchor('');}
        void client.invalidateQueries({ queryKey: ['resumes'] });
    } });
    const authorize = useMutation({ mutationFn: (target:SelectionTarget&{consent:boolean}) => post<Resume>(`/resumes/${encodeURIComponent(target.id)}/consent`, { consent:target.consent }), onSuccess: (r,target) => {
        if(isCurrentSelection(target)&&r.id===target.id)setSelected(r);
        clearDerivedCache();void client.invalidateQueries({ queryKey: ['resumes'] });
    } });
    const remove = useMutation({ mutationFn: (id: string) => request(`/resumes/${encodeURIComponent(id)}`, { method: 'DELETE' }), onMutate:id=>{
        deletedIds.current.add(id);if(selectedId.current===id)selectionSequence.current++;
    },onError:(_,id)=>{deletedIds.current.delete(id);},onSuccess: (_,id) => {
        if(selectedId.current===id){selectedId.current=null;selectionSequence.current++;setSelected(null);setDrafts([]);setClaimText('');setClaimAnchor('');}
        setAttachmentAttempt(current=>current?.resume.id===id?null:current);client.removeQueries({queryKey:originalFileKey(id)});clearDerivedCache();void client.invalidateQueries({queryKey:['resumes']});
    } });
    function isCurrentSelection(target:SelectionTarget|undefined){return !!target&&selectedId.current===target.id&&selectionSequence.current===target.selection&&!deletedIds.current.has(target.id);}
    function currentTarget():SelectionTarget|null{return selectedId.current&&!deletedIds.current.has(selectedId.current)?{id:selectedId.current,selection:selectionSequence.current}:null;}
    const analyzePending=analyze.isPending&&isCurrentSelection(analyze.variables),confirmPending=confirm.isPending&&isCurrentSelection(confirm.variables),authorizePending=authorize.isPending&&isCurrentSelection(authorize.variables);
    const selectedBusy=analyzePending||confirmPending||authorizePending||!!selected&&deletedIds.current.has(selected.id);
    function clearDerivedCache() {
        client.removeQueries({ predicate: query => ['interview', 'interviews', 'reports', 'resumeVersions','memory','practice'].includes(String(query.queryKey[0])) });
    }
    function clearPendingOriginal(){
        parseSequence.current++;setPendingOriginal(null);setFileError('');setParsing(false);
        if(fileInput.current)fileInput.current.value='';
    }
    async function fileChanged(file?: File) {
        const sequence=++parseSequence.current;
        setPendingOriginal(null);setFileError('');setParsing(false);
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
        if(sequence!==parseSequence.current)return;
        const content = extracted.text;
        if ([...content].length > 50000) {
            setFileError('提取后超过 50,000 字符，请拆分资料。');
            return;
        }
        if(sequence!==parseSequence.current)return;
        setText(content);setName(current=>current||file.name);
        setPendingOriginal({file,base64:btoa(binary),requestId:crypto.randomUUID()});
        }catch(error){if(sequence===parseSequence.current)setFileError(error instanceof Error?error.message:'文件解析失败，请重试。')}finally{if(sequence===parseSequence.current)setParsing(false)}
    }
    function pick(r: Resume) { if(deletedIds.current.has(r.id))return;selectedId.current=r.id;selectionSequence.current++;setSelected(r);setDrafts((r.claims??[]).map(c=>({text:c.text,anchor:c.anchor}))); setClaimText(''); setClaimAnchor(''); }
    function pickSavedAttempt(attempt:AttachmentAttempt){
        const current=client.getQueryData<{pages:{items:Resume[]}[]}>(['resumes','pages'])?.pages.flatMap(page=>page.items).find(r=>r.id===attempt.resume.id&&!r.deleted);
        if(current&&!deletedIds.current.has(current.id))pick(current);
    }
    return <><PageHeader title="简历与经历" description="上传真实材料，核对原文与经历声明。内容变更会产生新版本，不覆盖历史练习。"/><div className={s.grid}><Panel title="添加资料版本"><form onSubmit={e => { e.preventDefault();if(!parsing&&!attachmentAttempt&&!create.isPending&&!uploadOriginal.isPending&&!remove.isPending&&!originalDeletePending)create.mutate(); }}><fieldset disabled={create.isPending||uploadOriginal.isPending||remove.isPending||originalDeletePending} style={{border:0,padding:0,margin:0,minWidth:0}}><Field label="资料名称"><input required disabled={parsing} value={name} onChange={e => setName(e.target.value)} placeholder="例如：后端实习简历" maxLength={120}/></Field><Field label="资料类型"><select value={type} onChange={e=>setType(e.target.value)}><option value="RESUME">简历</option><option value="PROJECT">项目资料</option><option value="STUDY">学习资料</option></select></Field><Field label="所属资料"><select value={documentId} onChange={e => setDocumentId(e.target.value)}><option value="">创建一份新资料</option>{Array.from(new Map(resumeItems.map(r => [r.documentId, r])).values()).map(r => <option key={r.documentId} value={r.documentId}>{r.name}（创建新版本）</option>)}</select></Field><div className={s.upload}><Field label="选择资料文件" help="TXT / MD / 带文本层PDF · 10 MiB / 50页 / 50,000字符"><input ref={fileInput} type="file" accept=".txt,.md,.pdf" onChange={e => { void fileChanged(e.target.files?.[0]); }}/></Field></div>{parsing && <Loading text="正在解析并检查文件限制…"/>}{fileError && <Notice tone="error">{fileError} 本次没有待上传原件；编辑区已有文本仍可人工核对。</Notice>}{pendingOriginal&&<Notice>待保存原件：{pendingOriginal.file.name} · {(pendingOriginal.file.size/1024).toFixed(1)} KiB。保存资料后再上传原件；下方文本可独立修正，原始文件不会随修正改变。</Notice>}<Field label="提取 / 人工修正文本" help={`${[...text].length.toLocaleString()} / 50,000 字符；原文件独立保留，文本修正不会改写原件。未提供量化数据时不会补造。`}><textarea required disabled={parsing} rows={9} value={text} onChange={e => setText(e.target.value)} placeholder="粘贴你的简历或项目资料，按原文保留事实与段落。"/></Field><Checkbox checked={consent} onChange={e => setConsent(e.target.checked)}>我确认有权上传。允许本次选定版本用于后续面试分析；正式调用模型前还需确认面试用途。</Checkbox><ErrorNotice error={create.error}/><div className={s.topspace}><Button variant="primary" busy={create.isPending||parsing} disabled={Boolean(attachmentAttempt)||uploadOriginal.isPending} type="submit">{pendingOriginal?'保存文本版本并上传原件':'保存文本版本'}</Button></div></fieldset></form>{fileSaveNotice&&<Notice>{fileSaveNotice}</Notice>}{attachmentAttempt&&<Notice tone={attachmentAttempt.error?'error':'info'}>文本版本“{attachmentAttempt.resume.name}” v{attachmentAttempt.resume.version} 已保存。{uploadOriginal.isPending?'正在单独保存原文件…':'原件上传失败；下列重试只上传到此已建版本，不会重复创建资料。'}{attachmentAttempt.error&&<p>{attachmentAttempt.error}</p>}{attachmentAttempt.blocked&&<p>该版本不接受原件重传；如需保留原件，请明确建立新版本。</p>}<div className={s.rowActions}>{attachmentAttempt.error&&!attachmentAttempt.blocked&&<Button busy={uploadOriginal.isPending} disabled={remove.isPending||originalDeletePending||deletedIds.current.has(attachmentAttempt.resume.id)} onClick={()=>{if(!remove.isPending&&!originalDeletePending&&!deletedIds.current.has(attachmentAttempt.resume.id))uploadOriginal.mutate(attachmentAttempt);}}>只重试上传原件</Button>}<Button disabled={uploadOriginal.isPending||remove.isPending||!resumeItems.some(r=>r.id===attachmentAttempt.resume.id&&!r.deleted)||deletedIds.current.has(attachmentAttempt.resume.id)} onClick={()=>pickSavedAttempt(attachmentAttempt)}>核对已保存文本</Button><Button disabled={uploadOriginal.isPending} onClick={()=>{if(window.confirm('放弃浏览器中暂存的本次原件重试？服务器已保存的文本版本仍保留。'))setAttachmentAttempt(null);}}>放弃本次原件重试</Button></div><p>处理或明确放弃本次原件重试后，才可保存另一份文本版本。</p></Notice>}</Panel><div className={s.stack}><Panel title="我的资料">{q.isLoading ? <Loading /> : resumeItems.length ? <div className={s.list}>{resumeItems.map(r => <div className={s.row} key={r.id}><div className={s.docTitle}><span className={s.docIcon}><Icon name="file"/></span><div><strong>{r.name}</strong><small>v{r.version} · {date(r.createdAt)} · 默认仅本人</small></div></div><Button onClick={() => pick(r)}>核对</Button></div>)}</div> : <Empty title="还没有上传资料">没有简历也可以开始基础知识练习，但不会称为简历定制。</Empty>}{q.hasNextPage&&<Button busy={q.isFetchingNextPage} disabled={q.isFetchingNextPage} onClick={()=>void q.fetchNextPage()}>加载更多资料</Button>}<ErrorNotice error={q.error}/></Panel><Notice>保存后可请求AI分析，逐条引用原文并经人工确认；模型未配置时会明确报错。原文、AI建议与人工声明分别保留。</Notice></div>{selected && <div className={s.full}><Panel title={`${selected.name} · v${selected.version} 原文核对`}><div className={s.grid}><div><div className={s.meta}><Badge tone={selected.status === 'CONFIRMED' ? 'success' : 'warning'}>{statusLabel(selected.status)}</Badge><span>文本内容哈希 {selected.hash.slice(0, 12)}…</span></div><p><strong>已保存的提取 / 人工修正文本</strong></p><pre className={s.preview}>{selected.text}</pre><ResumeOriginalFile key={selected.id} resumeId={selected.id} disabled={uploadOriginal.isPending||create.isPending||remove.isPending||originalDeletePending} onDeletePending={setOriginalDeletePending} onDeleted={resumeId=>{setAttachmentAttempt(current=>current?.resume.id===resumeId?null:current);setFileSaveNotice('本版本原始文件已删除，提取 / 人工修正文本仍保留。');}}/><details><summary>对照本资料其他版本</summary>{resumeItems.filter(r=>r.documentId===selected.documentId&&r.id!==selected.id).map(r=><div key={r.id}><strong>v{r.version} · {date(r.createdAt)}</strong><pre className={s.preview}>{r.text}</pre>{r.claims.map(c=><p key={c.id}>{c.text} · {c.anchor} · 人工确认</p>)}</div>)}</details><Button disabled={create.isPending||uploadOriginal.isPending} onClick={()=>{clearPendingOriginal();setFileSaveNotice('');setDocumentId(selected.documentId);setName(selected.name);setType(selected.type??'RESUME');setText(selected.text);setConsent(false)}}>载入文本建立新版本</Button><div className={s.rowActions}><Badge tone={selected.consent ? 'success' : 'warning'}>{selected.consent ? '已允许模型处理' : '模型处理授权已撤销'}</Badge><Button disabled={selectedBusy} busy={authorizePending} onClick={() => {const target=currentTarget();if(target&&!selectedBusy)authorize.mutate({...target,consent:!selected.consent});}}>{selected.consent ? '撤销处理授权' : '允许处理本版本'}</Button></div><ErrorNotice error={isCurrentSelection(authorize.variables)?authorize.error:undefined}/><div className={s.divider}/><Button variant="danger" disabled={uploadOriginal.isPending||create.isPending||originalDeletePending} busy={remove.isPending} onClick={() => {
                if (window.confirm('删除后立即阻止新访问，并使相关派生内容失效。确认删除这份资料版本？'))
                    remove.mutate(selected.id);
            }}>删除本版本</Button><ErrorNotice error={remove.variables===selected.id?remove.error:undefined}/></div><form onSubmit={e => {e.preventDefault();const target=currentTarget();if(target&&!selectedBusy)confirm.mutate({...target,claims:[...drafts.map(c=>({...c})),...(claimText.trim()?[{text:claimText,anchor:claimAnchor}]:[])]});}}><fieldset disabled={selectedBusy} style={{border:0,padding:0,margin:0,minWidth:0}}><AIConfigNotice configured={modelConfig.ready} loading={modelConfig.isLoading} error={modelConfig.error} onRetry={()=>void modelConfig.refetch()}/><Button type="button" disabled={!selected.consent||!modelConfig.ready} busy={analyzePending} onClick={()=>{const target=currentTarget();if(target&&!selectedBusy&&modelConfig.ready)analyze.mutate(target);}}>分析本版本经历</Button><ErrorNotice error={isCurrentSelection(analyze.variables)?analyze.error:undefined}/>{selected.analysis?.claims.map(p=><div className={s.claim} key={p.id}><strong>{p.project||"经历建议"}</strong><blockquote>{p.quote}</blockquote><small>{p.anchor}</small><p>职责：{p.responsibility}</p><p>成果依据：{p.outcome}</p><p>技能：{p.skills.join("、")}</p><p>不确定性：{p.uncertainty||"未额外推断"}</p><Button type="button" onClick={()=>{setClaimText([p.responsibility,p.outcome,p.uncertainty].filter(Boolean).join("；"));setClaimAnchor(p.anchor)}}>载入并人工修正</Button></div>)}{drafts.map((c,n)=><div className={s.claim} key={n}><Field label={`已选声明${n+1}`}><textarea required maxLength={2000} value={c.text} onChange={e=>setDrafts(items=>items.map((x,i)=>i===n?{...x,text:e.target.value}:x))}/></Field><Field label="原文位置"><input required maxLength={200} value={c.anchor} onChange={e=>setDrafts(items=>items.map((x,i)=>i===n?{...x,anchor:e.target.value}:x))}/></Field><Button type="button" onClick={()=>setDrafts(items=>items.filter((_,i)=>i!==n))}>移除声明</Button></div>)}<Field label="经历声明（人工确认）" help="请保留职责、成果与不确定性。未提供量化依据时不要添加数值。"><textarea required={drafts.length===0} maxLength={2000} value={claimText} onChange={e => setClaimText(e.target.value)} placeholder="从左侧原文提取并核对一条项目经历"/></Field><Field label="原文位置" help="例如：第 2 段 / 项目经历第一条"><input required={Boolean(claimText.trim())} maxLength={200} value={claimAnchor} onChange={e => setClaimAnchor(e.target.value)}/></Field><Button type="button" disabled={!claimText.trim()||!claimAnchor.trim()} onClick={()=>{setDrafts(items=>[...items,{text:claimText,anchor:claimAnchor}]);setClaimText('');setClaimAnchor('')}}>加入声明列表</Button><Button variant="primary" busy={confirmPending}>确认全部声明与资料</Button><ErrorNotice error={isCurrentSelection(confirm.variables)?confirm.error:undefined}/>{selected.claims?.map((c, i) => <div className={s.claim} key={c.id ?? i}><p>{c.text}</p><small>{c.anchor} · {c.source === 'USER_CONFIRMED' ? '人工确认' : c.source ?? '已确认'}</small></div>)}</fieldset></form></div></Panel></div>}</div></>;
}
