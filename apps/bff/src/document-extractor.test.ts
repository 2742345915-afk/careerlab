import test from 'node:test';
import assert from 'node:assert/strict';
import {createServer,type Server} from 'node:http';
import {extractDocument} from './document-extractor.ts';
import {extractDocument as isolatedExtract} from './document-parser.ts';

const encoded=(text:string)=>Buffer.from(text).toString('base64');
const png='iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jF3sAAAAASUVORK5CYII=';
async function listen(server:Server){await new Promise<void>(resolve=>server.listen(0,'127.0.0.1',resolve));const a=server.address();assert.ok(a&&typeof a==='object');return `http://127.0.0.1:${a.port}`}
async function close(server:Server){await new Promise<void>((resolve,reject)=>server.close(e=>e?reject(e):resolve()))}

test('cleaning preserves Markdown, code indentation and Unicode; page offsets match returned text',async()=>{
 const source='\ufeff# 标题\r\n\r\n```ts\r\n  const x = "🙂";  \r\n```\r\n';const result=await extractDocument('notes.md',encoded(source));
 assert.equal(result.text,'# 标题\n\n```ts\n  const x = "🙂";\n```');assert.equal(result.pages[0].end,[...result.text].length);assert.equal(result.status,'PENDING_CONFIRMATION');assert.equal(result.blocks[0].method,'UTF8');
 const isolated=await isolatedExtract('notes.txt',encoded('独立子进程解析🙂'));assert.equal(isolated.text,'独立子进程解析🙂');
});
test('invalid JSON, noncanonical base64 and disguised files fail without blank success',async()=>{
 await assert.rejects(extractDocument('a.json',encoded('{broken}')),/JSON/);await assert.rejects(extractDocument('a.txt','eA'),/base64/);await assert.rejects(extractDocument('a.pdf',encoded('not pdf')),/PDF/);await assert.rejects(extractDocument('a.jpg',encoded('not image')),/图片/);
});
test('image parsing follows the fixed local fallback policy',async()=>{
 const result=await extractDocument('a.png',png);assert.equal(result.status,'NEEDS_MANUAL_REVIEW');
});
test('fixed knowledge policy uses MinerU, preserves table source and reviews exact chart values',async()=>{
 const saved={...process.env};let visualCalls=0;let sawFile=false;
 const server=createServer(async(req,res)=>{let raw='';for await(const part of req)raw+=part;sawFile||=raw.includes('name="files"');res.setHeader('content-type','application/json');
  if(req.url==='/file_parse'){res.end(JSON.stringify({results:{fixture:{content_list:JSON.stringify([{type:'header',page_idx:0,text:'REPEATED HEADER'},{type:'text',page_idx:0,text:'正文🙂'},{type:'table',page_idx:0,table_body:'|列|数值|\n|--|--|\n|A|42|'},{type:'image',page_idx:0,image_caption:['趋势图']},{type:'footer',page_idx:0,text:'FOOTER'}])}}}));return}
  visualCalls++;res.end(JSON.stringify({choices:[{message:{content:JSON.stringify({type:'chart',text:'横轴时间，纵轴数量，整体上升。',confidence:.9,exactValues:true})}}]}));
 });const url=await listen(server);
 try{process.env.RAG_MINERU_URL=url;process.env.RAG_VLM_URL=url;process.env.RAG_VLM_MODEL='fixture-vlm';delete process.env.RAG_MINERU_RETRY_URL;
  const result=await extractDocument('a.png',png,'KNOWLEDGE');assert.ok(sawFile);assert.equal(visualCalls,1);assert.ok(result.text.includes('|A|42|'));assert.ok(!result.text.includes('HEADER'));assert.ok(!result.text.includes('FOOTER'));assert.equal(result.reviewQueue.length,1);assert.equal(result.reviewQueue[0].reason,'EXACT_VALUES_REQUIRE_SOURCE_DATA');assert.equal(result.status,'NEEDS_MANUAL_REVIEW');
 }finally{for(const key of Object.keys(process.env))if(!(key in saved))delete process.env[key];Object.assign(process.env,saved);await close(server)}
});
test('failed visual reread stays in the manual queue, never silently indexes missing regions',async()=>{
 const previous={url:process.env.RAG_MINERU_URL,vlm:process.env.RAG_VLM_URL,retry:process.env.RAG_MINERU_RETRY_URL};delete process.env.RAG_MINERU_URL;delete process.env.RAG_MINERU_RETRY_URL;delete process.env.RAG_VLM_URL;
 try{const result=await extractDocument('a.png',png,'KNOWLEDGE');assert.equal(result.status,'NEEDS_MANUAL_REVIEW');assert.equal(result.text,'');assert.equal(result.reviewQueue.length,1)}finally{for(const [key,value]of Object.entries({RAG_MINERU_URL:previous.url,RAG_VLM_URL:previous.vlm,RAG_MINERU_RETRY_URL:previous.retry})){if(value===undefined)delete process.env[key];else process.env[key]=value}}
});
