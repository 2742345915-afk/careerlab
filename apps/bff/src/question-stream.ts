// Only the designated top-level question string is previewed. Tool arguments,
// reasoning, references and other JSON fields are never sent as visible tokens.
function stringAt(raw:string,start:number):{value:string;end:number;complete:boolean}{
 let value='';
 for(let n=start+1;n<raw.length;n++){
  const char=raw[n];
  if(char==='"')return {value,end:n+1,complete:true};
  if(char==='\\'){
   const next=raw[++n];if(next===undefined)break;
   if(next==='u'){
    const digits=raw.slice(n+1,n+5);if(digits.length<4)break;
    if(!/^[0-9a-f]{4}$/i.test(digits))throw new Error('INVALID_MODEL_OUTPUT');
    value+=String.fromCharCode(parseInt(digits,16));n+=4;
   }else{
    const escaped:Record<string,string>={'"':'"','\\':'\\','/':'/','b':'\b','f':'\f','n':'\n','r':'\r','t':'\t'};
    if(!(next in escaped))throw new Error('INVALID_MODEL_OUTPUT');
    value+=escaped[next];
   }
  }else{
   if(char<' ')throw new Error('INVALID_MODEL_OUTPUT');
   value+=char;
  }
 }
 // Hold a trailing high surrogate until the matching code unit arrives.
 if(/[\uD800-\uDBFF]$/.test(value))value=value.slice(0,-1);
 return {value,end:raw.length,complete:false};
}
export function questionPrefix(raw:string):string{
 let depth=0,keyExpected=false;
 for(let n=0;n<raw.length;n++){
  const char=raw[n];
  if(char==='"'){
   const part=stringAt(raw,n);
   if(depth===1&&keyExpected&&part.complete){
    let colon=part.end;while(/\s/.test(raw[colon]??'')&&colon<raw.length)colon++;
    if(raw[colon]!==':')return '';
    if(part.value==='question'){
     let start=colon+1;while(/\s/.test(raw[start]??'')&&start<raw.length)start++;
     return raw[start]==='"'?stringAt(raw,start).value:'';
    }
    keyExpected=false;
   }
   if(!part.complete)return '';
   n=part.end-1;
  }else if(char==='{'||char==='['){depth++;if(depth===1)keyExpected=char==='{';}
  else if(char==='}'||char===']')depth--;
  else if(char===','&&depth===1)keyExpected=true;
 }
 return '';
}
export type QuestionDelta=(text:string,reset?:boolean)=>void;
export class QuestionStream {
 private arguments='';private emitted='';private toolIndex:number|undefined;
 private mode:'tool'|'content'|undefined;
 private readonly emit:QuestionDelta;
 constructor(emit:QuestionDelta){this.emit=emit;}
 push(message:{tool_call_chunks?:Array<{index?:number;name?:string;args?:string}>;content?:unknown}){
  const chunks=message.tool_call_chunks??[];
  const content=typeof message.content==='string'?message.content:Array.isArray(message.content)?message.content.filter(v=>v.type==='text'&&typeof v.text==='string').map(v=>v.text).join(''):'';
  if(content&&chunks.length)throw new Error('INVALID_MODEL_OUTPUT');
  if(chunks.length){if(this.mode==='content')throw new Error('INVALID_MODEL_OUTPUT');this.mode='tool';}
  if(content){if(this.mode==='tool')throw new Error('INVALID_MODEL_OUTPUT');this.mode='content';}
  for(const chunk of chunks){
   const index=chunk.index??0;
   this.toolIndex??=index;
   if(index!==this.toolIndex||chunk.name&&chunk.name!=='careerlab_interview_decision')throw new Error('INVALID_MODEL_OUTPUT');
   this.append(chunk.args??'');
  }
  if(content)this.append(content);
 }
 private append(fragment:string){
   this.arguments+=fragment;
   if(this.arguments.length>131072)throw new Error('INVALID_MODEL_OUTPUT');
   const text=questionPrefix(this.arguments);
   if(text.length>4000||!text.startsWith(this.emitted))throw new Error('INVALID_MODEL_OUTPUT');
   const delta=text.slice(this.emitted.length);this.emitted=text;
   if(delta)this.emit(delta);
 }
 verify(question:string){if(!question.startsWith(this.emitted))throw new Error('INVALID_MODEL_OUTPUT');if(question.length>this.emitted.length)this.emit(question.slice(this.emitted.length));}
 reset(){if(this.emitted)this.emit('',true);this.arguments='';this.emitted='';this.toolIndex=undefined;this.mode=undefined;}
}
