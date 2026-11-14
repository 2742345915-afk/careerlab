import type { StreamEvent } from '@careerlab/stream-client';

/** The named SSE frame and its JSON object carry the same event discriminator. */
export function encodeEvent(name: StreamEvent['event'], data: Omit<StreamEvent, 'event'>): string {
  return `event: ${name}\ndata: ${JSON.stringify({ ...data, event: name })}\n\n`;
}
