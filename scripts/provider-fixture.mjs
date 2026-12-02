// Explicit local test fixture, never imported by a production application.
export function fixtureAccount(request,credentials){
 const account=credentials.get(request.headers.authorization);
 if(account===undefined)throw new Error('Provider fixture requires a recognized per-user credential; global credentials are not accepted.');
 return account;
}
export function structuredFixture(response,input,role,decision,model='local-contract-fixture'){
 const useTools=Boolean(input.tools?.length),id='fixture-'+Date.now();
 if(!input.stream){
  const message=useTools?{role:'assistant',content:null,tool_calls:[{id,type:'function',function:{name:role,arguments:JSON.stringify(decision)}}]}:{role:'assistant',content:JSON.stringify(decision)};
  response.writeHead(200,{'content-type':'application/json'}).end(JSON.stringify({id,object:'chat.completion',created:1,model,choices:[{index:0,message,finish_reason:useTools?'tool_calls':'stop'}],usage:{prompt_tokens:10,completion_tokens:10,total_tokens:20}}));
  return;
 }
 response.writeHead(200,{'content-type':'text/event-stream'});
 const send=(delta,finish_reason=null,usage)=>response.write('data: '+JSON.stringify({id,object:'chat.completion.chunk',created:1,model,choices:[{index:0,delta,finish_reason}],...(usage?{usage}:{})})+'\n\n');
 const raw=JSON.stringify(decision);
 for(let n=0;n<raw.length;n+=7)send(useTools?{tool_calls:[{index:0,...(n===0?{id,type:'function'}:{}),function:{...(n===0?{name:role}:{}),arguments:raw.slice(n,n+7)}}]}:{content:raw.slice(n,n+7)});
 send({},useTools?'tool_calls':'stop',{prompt_tokens:10,completion_tokens:10,total_tokens:20});
 response.end('data: [DONE]\n\n');
}
