import {fork} from 'node:child_process';
import type {extractDocument as Extract} from './document-extractor.ts';
export class DocumentError extends Error{code:string;constructor(code:string,message:string){super(message);this.code=code}}
let active=0;
// Parsing uses a separate memory-limited process and a bounded wall-clock budget.
// Files are never written to the app's working directory or sent to the model.
export async function extractDocument(filename:string,base64:string):Promise<Awaited<ReturnType<typeof Extract>>>{
 if(base64.length>Math.ceil(10*1024*1024/3)*4+4)throw new DocumentError('FILE_TOO_LARGE','文件最多10 MiB。');
 if(active>=2)throw new DocumentError('PARSER_BUSY','文件解析正在忙，请稍后重试。');
 active++;
 return new Promise((resolve,reject)=>{
  const source=import.meta.url.endsWith('.ts');
  const worker=fork(new URL(source?'./document-worker.ts':'./document-worker.js',import.meta.url),[],{execArgv:[...(source?['--experimental-strip-types']:[]),'--max-old-space-size=128','--max-semi-space-size=16'],windowsHide:true,stdio:['ignore','ignore','ignore','ipc'],env:{PATH:process.env.PATH,SystemRoot:process.env.SystemRoot,TEMP:process.env.TEMP,TMP:process.env.TMP}});
  let settled=false;
  const finish=(error:Error|null,value?:Awaited<ReturnType<typeof Extract>>)=>{if(settled)return;settled=true;active--;clearTimeout(timer);worker.kill();if(error)reject(error);else resolve(value!)};
  const timer=setTimeout(()=>finish(new DocumentError('PARSER_TIMEOUT','解析超过15秒，请拆分文件后重试。')),15000);timer.unref();
  worker.once('message',(data)=>{const message=data as {ok:boolean;result:Awaited<ReturnType<typeof Extract>>;code:string;message:string};if(message.ok)finish(null,message.result);else finish(new DocumentError(message.code,message.message))});
  worker.once('error',()=>finish(new DocumentError('PARSER_RESOURCE_LIMIT','文件解析失败或资源超限，没有保存空白结果。')));
  worker.once('exit',()=>{if(!settled)finish(new DocumentError('PARSER_FAILED','文件解析意外停止，请重试。'))});
  worker.send({filename,base64},error=>{if(error)finish(new DocumentError('PARSER_FAILED','资料未能送达解析进程。'))});
 });
}
