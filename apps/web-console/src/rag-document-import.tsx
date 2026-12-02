import React,{useRef,useState} from 'react';
import {Panel,Field,Checkbox,Button,Notice,ErrorNotice} from '@careerlab/ui-web';
import {request,type Source,type RowInput} from './console-api';

type Extraction={text:string;status:string;pages:Array<{page:number;method:string}>;reviewQueue:Array<{page:number;type:string;method:string;reason?:string}>};
export function RagDocumentImport({sources,onPrepared}:{sources:Source[];onPrepared:(content:string)=>void}){
 const [sourceId,setSourceId]=useState(''),[rights,setRights]=useState(''),[direction,setDirection]=useState(''),[title,setTitle]=useState('');
 const [result,setResult]=useState<Extraction>(),[text,setText]=useState(''),[confirmed,setConfirmed]=useState(false),[busy,setBusy]=useState(false),[error,setError]=useState<unknown>();
 const sequence=useRef(0);
 async function parse(file?:File){
  const id=++sequence.current;setError(undefined);setResult(undefined);setText('');setConfirmed(false);setBusy(false);if(!file)return;
  setBusy(true);
  try{if(file.size>10*1024*1024)throw new Error('文件最多10 MiB。');const data=new Uint8Array(await file.arrayBuffer());let binary='';for(let n=0;n<data.length;n+=8192)binary+=String.fromCharCode(...data.subarray(n,n+8192));
   const value=await request<Extraction>('/files/extract',{method:'POST',body:JSON.stringify({filename:file.name,base64:btoa(binary),sourceId})});
   if(id!==sequence.current)return;setResult(value);setText(value.text);setTitle(file.name);
  }catch(e){if(id===sequence.current)setError(e)}finally{if(id===sequence.current)setBusy(false)}
 }
 function prepare(){const source=sources.find(s=>s.id===sourceId&&s.state==='ACTIVE');if(!source||!confirmed||!text.trim())return;
  const row:RowInput={sourceId,title,body:text,rightsStatement:rights,jobDirection:direction,contentType:'TECHNICAL',allowModel:source.allowModel,allowDisplay:source.allowDisplay,originalUrl:source.sourceUrl,reportedAt:'',reportedRound:'',applicableVersion:'',discussion:result?`文件解析方式：${result.pages.map(p=>`${p.page}:${p.method}`).join('；')}；人工核对通过。`:'',tags:[]};onPrepared(JSON.stringify(row));
 }
 return <Panel title="知识文件解析与人工核对">
  <Field label="正式来源"><select disabled={busy} value={sourceId} onChange={e=>setSourceId(e.target.value)}><option value="">选择已登记有效来源</option>{sources.filter(s=>s.state==='ACTIVE'&&s.allowStorage).map(s=><option value={s.id} key={s.id}>{s.name}</option>)}</select></Field>
  <Field label="选择文件" help="TXT / MD / JSON / DOCX / PDF / PNG / JPEG；10 MiB，PDF最多50页"><input type="file" disabled={busy||!sourceId} accept=".txt,.md,.json,.docx,.pdf,.png,.jpg,.jpeg" onChange={e=>void parse(e.target.files?.[0])}/></Field>
  <ErrorNotice error={error}/>{busy&&<Notice>正在解析版面与检查质量，请等待…</Notice>}
  {result&&<>
   {result.reviewQueue.length>0&&<Notice tone="warning">待人工复核 {result.reviewQueue.length} 个区域：{result.reviewQueue.map((r,i)=><p key={i}>第{r.page}页 · {r.type} · {r.method} · {r.reason||'核对文字与结构'}</p>)}请对照原件修正正文后再确认。本页未保存的解析结果关闭后会丢失。</Notice>}
   <Field label="标题"><input maxLength={300} value={title} onChange={e=>setTitle(e.target.value)}/></Field>
   <Field label="逐条权利说明"><textarea maxLength={8000} value={rights} onChange={e=>setRights(e.target.value)}/></Field>
   <Field label="岗位方向"><input maxLength={200} value={direction} onChange={e=>setDirection(e.target.value)}/></Field>
   <Field label="核对及修正正文"><textarea rows={12} value={text} onChange={e=>{setText(e.target.value);setConfirmed(false)}}/></Field>
   <Checkbox checked={confirmed} onChange={e=>setConfirmed(e.target.checked)}>已对照原件核对所有待复核区域及精确数值，确认正文和来源许可</Checkbox>
   <Button disabled={!confirmed||!text.trim()||!title.trim()||!rights.trim()||!direction.trim()||[...text].length>50000} onClick={prepare}>生成待预检JSONL</Button>
   <p>解析结果须继续执行批次预检、导入、审核，批准后才构建检索索引。</p>
  </>}
 </Panel>;
}
