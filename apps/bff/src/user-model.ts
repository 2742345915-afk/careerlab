import {AsyncLocalStorage} from 'node:async_hooks';

export type UserModelCredential=Readonly<{provider:string;apiKey:string;baseURL:string;model:string;version:number}>;
const credentials=new AsyncLocalStorage<{value:UserModelCredential;validate:()=>Promise<void>}>();

// Credentials belong to one authenticated request. Never mutate process.env or
// use a platform API key as a fallback: concurrent accounts must stay isolated.
export function withUserModelCredential<T>(value:UserModelCredential,validate:()=>Promise<void>,invoke:()=>Promise<T>):Promise<T>{
 if(!value.apiKey||!value.baseURL||!value.model||!Number.isSafeInteger(value.version)||value.version<1)throw new Error('MODEL_KEY_REQUIRED');
 return credentials.run({value:Object.freeze({...value}),validate},invoke);
}
export function userModelSettings():UserModelCredential{
 const value=credentials.getStore()?.value;
 if(!value)throw new Error('MODEL_KEY_REQUIRED');
 return value;
}
export async function checkUserModelCredential(){
 const scoped=credentials.getStore();
 if(!scoped)throw new Error('MODEL_KEY_REQUIRED');
 await scoped.validate();
}
