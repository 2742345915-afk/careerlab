import {fork} from 'node:child_process';
import type {extractDocument as Extract} from './document-extractor.ts';
import type {ParsePolicy} from './document-types.ts';
export class DocumentError extends Error{code:string;constructor(code:string,message:string){super(message);this.code=code}}
let active=0;
// Parsing uses a separate memory-limited process and a bounded wall-clock budget.
// Files are not written to the working directory. External OCR/VLM processing
// follows the fixed server pipeline; provider config is narrowly scoped.
export async function extractDocument(filename:string,base64:string,policy:ParsePolicy='LOCAL_ONLY'):Promise<Awaited<ReturnType<typeof Extract>>>{
 if(base64.length>Math.ceil(10*1024*1024/3)*4+4)throw new DocumentError('FILE_TOO_LARGE','文件最多10 MiB。');
 if(active>=2)throw new DocumentError('PARSER_BUSY','文件解析正在忙，请稍后重试。');
 active++;
 return new Promise((resolve,reject)=>{
  const source=import.meta.url.endsWith('.ts');
  const providerEnv=Object.fromEntries(Object.entries(process.env).filter(([key])=>/^RAG_(MINERU|VLM)_/.test(key)));
  const worker=fork(new URL(source?'./document-worker.ts':'./document-worker.js',import.meta.url),[],{execArgv:[...(source?['--experimental-strip-types']:[]),'--max-old-space-size=256','--max-semi-space-size=16'],windowsHide:true,stdio:['ignore','ignore','ignore','ipc'],env:{PATH:process.env.PATH,SystemRoot:process.env.SystemRoot,TEMP:process.env.TEMP,TMP:process.env.TMP,...providerEnv}});
  let settled=false;
  const finish=(error:Error|null,value?:Awaited<ReturnType<typeof Extract>>)=>{if(settled)return;settled=true;active--;clearTimeout(timer);worker.kill();if(error)reject(error);else resolve(value!)};
  const timer=setTimeout(()=>finish(new DocumentError('PARSER_TIMEOUT','解析超时，请拆分文件后重试。')),/\.(pdf|png|jpe?g)$/i.test(filename)?120000:15000);timer.unref();
  worker.once('message',(data)=>{const message=data as {ok:boolean;result:Awaited<ReturnType<typeof Extract>>;code:string;message:string};if(message.ok)finish(null,message.result);else finish(new DocumentError(message.code,message.message))});
  worker.once('error',()=>finish(new DocumentError('PARSER_RESOURCE_LIMIT','文件解析失败或资源超限，没有保存空白结果。')));
  worker.once('exit',()=>{if(!settled)finish(new DocumentError('PARSER_FAILED','文件解析意外停止，请重试。'))});
  worker.send({filename,base64,policy},error=>{if(error)finish(new DocumentError('PARSER_FAILED','资料未能送达解析进程。'))});
 });
}
