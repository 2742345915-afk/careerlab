import { test } from 'node:test';
import assert from 'node:assert/strict';
import { consumeSSE, SSEParser } from './index.ts';
test('T21 中文按任意字节分片且CRLF分片均无损', async () => {
  const text = 'event: delta\r\ndata: '+JSON.stringify({event:'delta',schemaVersion:1,interviewId:'i',runId:'r',sequence:1,text:'中文追问🙂'})+'\r\n\r\n';
  const bytes = new TextEncoder().encode(text);
  for(let split = 1; split <= bytes.length; split++) {
    const events: unknown[] = [];
    const stream = new ReadableStream<Uint8Array>({start(c){for(let i=0;i<bytes.length;i+=split)c.enqueue(bytes.slice(i,i+split));c.close();}});
    await consumeSSE(stream,e=>events.push(e));
    assert.equal(events.length,1); assert.equal((events[0] as {text:string}).text,'中文追问🙂');
  }
});
test('多行data，注释心跳不充当模型正文', () => {
  const messages: unknown[]=[];const parser=new SSEParser(m=>messages.push(m));
  parser.push(': heartbeat\n\nevent: stage\ndata: first\ndata: second\n\n');
  assert.deepEqual(messages,[{event:'stage',data:'first\nsecond',id:undefined}]);
});
test('重复事件序号拒绝', async()=>{
  const event={event:'delta',schemaVersion:1,interviewId:'i',runId:'r',sequence:1,text:'a'};
  const text=`event: delta\ndata: ${JSON.stringify(event)}\n\n`.repeat(2);
  const stream=new ReadableStream<Uint8Array>({start(c){c.enqueue(new TextEncoder().encode(text));c.close();}});
  await assert.rejects(consumeSSE(stream,()=>{}),/顺序/);
});
