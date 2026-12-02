export class DocumentError extends Error {
  code:string;
  constructor(code:string,message:string){super(message);this.code=code}
}
// Internal policy is derived by the BFF from the authenticated source. It is
// never accepted as a client-selected parsing mode.
export type ParsePolicy='LOCAL_ONLY'|'KNOWLEDGE';
export type DocumentBlock={page:number;type:'text'|'table'|'chart'|'image';text:string;method:string;quality:'GOOD'|'SUSPECT'|'MANUAL_REVIEW';bbox?:number[];reason?:string};
export function cleanText(text:string){
 return text.replace(/\r\n?/g,'\n').replace(/[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f\ufeff]/g,'').split('\n').map(line=>line.trimEnd()).join('\n').replace(/\n{4,}/g,'\n\n\n').trim();
}
export function suspectText(text:string){
 const chars=[...text];return !text.trim()||chars.filter(c=>c==='�').length/Math.max(1,chars.length)>.02;
}
