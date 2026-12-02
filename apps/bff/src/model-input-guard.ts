import {AsyncLocalStorage} from 'node:async_hooks';
import {checkUserModelCredential} from './user-model.ts';
const guard=new AsyncLocalStorage<()=>Promise<void>>();
// Recheck fixed source/version permissions before every provider attempt,
// including the single bounded schema repair. No database transaction spans
// the network call. Already accepted external requests cannot be recalled.
export function withModelInputGuard<T>(validate:()=>Promise<void>,invoke:()=>Promise<T>):Promise<T>{return guard.run(validate,invoke);}
export async function checkModelInput(){await checkUserModelCredential();await guard.getStore()?.();}
