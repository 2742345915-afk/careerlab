import test from 'node:test';
import assert from 'node:assert/strict';
import { consumeSSE } from '@careerlab/stream-client';
import { encodeEvent } from './events.ts';

test('BFF frames can be decoded by the browser protocol client', async () => {
  const base = { schemaVersion: 1 as const, interviewId: 'session-1', runId: 'run-1' };
  const frames = encodeEvent('meta', { ...base, sequence: 0 })
    + ': heartbeat\n\n'
    + encodeEvent('question', { ...base, sequence: 1, question: { text: '如何处理取消？' } })
    + encodeEvent('done', { ...base, sequence: 2, persisted: true });
  const bytes = new TextEncoder().encode(frames);
  const received: string[] = [];
  await consumeSSE(new ReadableStream({start(c) {
    for (const byte of bytes) c.enqueue(Uint8Array.of(byte));
    c.close();
  }}), event => received.push(event.event));
  assert.deepEqual(received, ['meta', 'question', 'done']);
});
