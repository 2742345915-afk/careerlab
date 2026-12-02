import assert from 'node:assert/strict';
import test from 'node:test';
import { requestTraceparent } from './trace-context.ts';

test('preserves a valid W3C traceparent from the caller', () => {
  const value = '00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01';
  assert.equal(requestTraceparent(value), value);
});

test('replaces malformed and zero identifiers with valid trace context', () => {
  for (const incoming of [undefined, 'invalid', '00-00000000000000000000000000000000-00f067aa0ba902b7-01', '00-4bf92f3577b34da6a3ce929d0e0e4736-0000000000000000-01']) {
    const value = requestTraceparent(incoming);
    assert.match(value, /^00-[0-9a-f]{32}-[0-9a-f]{16}-0[01]$/);
    assert.notEqual(value.slice(3, 35), '00000000000000000000000000000000');
    assert.notEqual(value.slice(36, 52), '0000000000000000');
  }
});
