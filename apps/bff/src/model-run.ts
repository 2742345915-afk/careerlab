import {AsyncLocalStorage} from 'node:async_hooks';
import {createHash} from 'node:crypto';
import {userModelSettings} from './user-model.ts';
type Details={model:string;promptVersion:string;parameterHash:string;inputTokens:number|null;outputTokens:number|null};
export type ModelRun={requestId:string;role:string;durationMs:number;errorCode:string;cost:null;currency:''}&Details;
const context=new AsyncLocalStorage<{details:Details}>();
export function recordModelDetails(value:Details){const c=context.getStore();if(c)c.details=value}
export async function withModelRun<T>(role:string,requestId:string,promptVersion:string,invoke:()=>Promise<T>,save:(run:ModelRun)=>Promise<void>):Promise<T>{
 const state={details:{model:userModelSettings().model,promptVersion,parameterHash:createHash('sha256').update('unconfigured').digest('hex'),inputTokens:null,outputTokens:null} as Details},start=Date.now();
 return context.run(state,async()=>{
  let result:T;
  try{result=await invoke()}catch(e){
   const message=e instanceof Error?e.message:'';
   const errorCode=/^[A-Z][A-Z0-9_]{1,79}$/.test(message)?message:'MODEL_OPERATION_FAILED';
   await save({requestId,role,...state.details,durationMs:Date.now()-start,errorCode,cost:null,currency:''}).catch(()=>{});throw e;
  }
  await save({requestId,role,...state.details,durationMs:Date.now()-start,errorCode:'',cost:null,currency:''});
  return result;
 });
}
