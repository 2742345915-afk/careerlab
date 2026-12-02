import { randomBytes } from 'node:crypto';

const traceparentPattern = /^00-([0-9a-f]{32})-([0-9a-f]{16})-([0-9a-f]{2})$/;

export function requestTraceparent(incoming?: string): string {
  const match = incoming?.match(traceparentPattern);
  if (match && !/^0+$/.test(match[1]) && !/^0+$/.test(match[2])) return incoming!;

  const traceId = randomBytes(16).toString('hex');
  const spanId = randomBytes(8).toString('hex');
  const sampled = randomBytes(1)[0] < 26 ? '01' : '00';
  return `00-${traceId}-${spanId}-${sampled}`;
}
