export interface StreamEvent {
  event: 'meta' | 'stage' | 'delta' | 'citation' | 'question' | 'done' | 'error';
  schemaVersion: 1;
  interviewId: string;
  runId: string;
  sequence: number;
  text?: string;
  stage?: string;
  persisted?: boolean;
  interview?: unknown;
  code?: string;
  message?: string;
  [key: string]: unknown;
}
export interface SSEMessage { event: string; data: string; id?: string }
/** Streaming UTF-8 decoding belongs outside the line parser. CRLF can cross chunks. */
export class SSEParser {
  private buffer = '';
  private fields: string[] = [];
  private readonly emit: (message: SSEMessage) => void;
  constructor(emit: (message: SSEMessage) => void) { this.emit = emit; }
  push(text: string, final = false) {
    this.buffer += text;
    while (true) {
      const n = this.buffer.search(/[\r\n]/);
      if (n === -1 || (!final && n === this.buffer.length - 1 && this.buffer[n] === '\r')) break;
      const char = this.buffer[n];
      const line = this.buffer.slice(0, n);
      this.buffer = this.buffer.slice(n + (char === '\r' && this.buffer[n + 1] === '\n' ? 2 : 1));
      this.line(line);
    }
    if (final && this.buffer) { this.line(this.buffer); this.buffer = ''; }
    // An unterminated final event is not dispatched: SSE requires a blank line.
  }
  private line(line: string) {
    if (!line) {
      let event = 'message'; let id: string | undefined; const data: string[] = [];
      for (const field of this.fields) {
        if (field.startsWith(':')) continue;
        const colon = field.indexOf(':');
        const key = colon < 0 ? field : field.slice(0, colon);
        let value = colon < 0 ? '' : field.slice(colon + 1);
        if (value.startsWith(' ')) value = value.slice(1);
        if (key === 'event') event = value;
        if (key === 'data') data.push(value);
        if (key === 'id' && !value.includes('\0')) id = value;
      }
      this.fields = [];
      if (data.length) this.emit({ event, data: data.join('\n'), id });
    } else this.fields.push(line);
  }
}
export async function consumeSSE(stream: ReadableStream<Uint8Array>, onEvent: (event: StreamEvent) => void): Promise<void> {
  const reader = stream.getReader(); const decoder = new TextDecoder('utf-8', { fatal: true });
  let sequence = -1;
  let identity:string|undefined;
  const parser = new SSEParser(message => {
    const v: unknown = JSON.parse(message.data);
    if (!v || typeof v !== 'object') throw new Error('无效的事件对象');
    const e = v as StreamEvent;
    if (e.schemaVersion !== 1 || typeof e.event !== 'string' || !['meta','stage','delta','citation','question','done','error'].includes(e.event)
      || typeof e.interviewId !== 'string' || typeof e.runId !== 'string' || !Number.isSafeInteger(e.sequence) || e.sequence<0) throw new Error('事件协议不兼容');
    if (e.event !== message.event || e.sequence <= sequence) throw new Error('事件顺序或类型错误');
    const current=JSON.stringify([e.interviewId,e.runId]);
    if(identity!==undefined&&current!==identity)throw new Error('事件所属任务变化');
    identity=current;
    if(e.event==='delta'&&(typeof e.text!=='string'||e.text.length>4000||e.reset!==undefined&&typeof e.reset!=='boolean'))throw new Error('无效的增量事件');
    if(e.event==='citation'&&(!Array.isArray(e.evidenceIds)||e.evidenceIds.length>12||e.evidenceIds.some(id=>typeof id!=='string')))throw new Error('无效的引用事件');
    if(e.event==='done'&&e.persisted!==true)throw new Error('完成事件缺少持久化确认');
    if(e.event==='error'&&(typeof e.code!=='string'||typeof e.message!=='string'))throw new Error('无效的错误事件');
    sequence = e.sequence; onEvent(e);
  });
  try {
    while (true) { const { value, done } = await reader.read(); if (done) break; parser.push(decoder.decode(value, { stream: true })); }
    parser.push(decoder.decode(), true);
  } finally { await reader.cancel().catch(() => {}); reader.releaseLock(); }
}
