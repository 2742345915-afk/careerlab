import React from 'react';
import {useMutation,useQuery,useQueryClient} from '@tanstack/react-query';
import {ApiError,date,request} from '@careerlab/api-client';
import {Button,ErrorNotice,Loading,Notice} from '@careerlab/ui-web';

export type OriginalFileMetadata={id:string;resumeVersionId:string;filename:string;mediaType:string;sha256:string;resumeTextHash:string;bytes:number;status:string;createdAt:string};
export const originalFileKey=(id:string)=>['resumeOriginalFile',id] as const;
export default function ResumeOriginalFile({resumeId,onDeleted,disabled=false,onDeletePending}:{resumeId:string;onDeleted:(id:string)=>void;disabled?:boolean;onDeletePending?:(pending:boolean)=>void}){
 const client=useQueryClient(),path=`/resumes/${encodeURIComponent(resumeId)}/file`;
 const metadata=useQuery({queryKey:originalFileKey(resumeId),queryFn:async()=>{
  try{return await request<OriginalFileMetadata>(path)}
  catch(error){if(error instanceof ApiError&&error.status===404)return null;throw error}
 },retry:false});
 const remove=useMutation({mutationFn:()=>request<{status:string}>(path,{method:'DELETE'}),onMutate:()=>{onDeletePending?.(true);},onSuccess:()=>{client.setQueryData(originalFileKey(resumeId),null);onDeleted(resumeId);},onSettled:()=>{onDeletePending?.(false);}});
 const file=metadata.data;
 return <section aria-label="本版本原始文件"><h3>原始文件</h3><Notice>原文件与提取 / 人工修正文本分别保留。原件只供本人存储、下载，不随文本分析发送给模型。</Notice>{metadata.isLoading?<Loading text="正在读取原文件信息…"/>:metadata.error?<><ErrorNotice error={metadata.error}/><Button onClick={()=>{void metadata.refetch();}}>重试读取原件信息</Button></>:file?<><p><strong>{file.filename}</strong> · {(file.bytes/1024).toFixed(1)} KiB · {date(file.createdAt)}</p><small style={{display:'block',overflowWrap:'anywhere'}}>原文件 SHA-256：{file.sha256}</small><p><a href={`/api/v1${path}/content`} download>下载本版本原始文件</a></p><Button variant="danger" disabled={disabled} busy={remove.isPending} onClick={()=>{if(window.confirm('仅删除本版本原始文件，已保存文本和经历声明仍保留；本版本不可重新上传原件。确认删除？'))remove.mutate();}}>删除原件，保留文本</Button><ErrorNotice error={remove.error}/></>:<p>本版本未保留原件，或原件已删除。已保存的文本可继续核对。</p>}</section>;
}
