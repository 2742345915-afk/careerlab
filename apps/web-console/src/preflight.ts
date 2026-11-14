export interface ImportRow {
    line: number;
    title: string;
    sourceId: string;
    status: 'valid' | 'invalid' | 'duplicate';
    reason: string;
    body: Record<string, unknown>;
}
export function preflight(text: string): ImportRow[] {
    const seen = new Set<string>();
    return text.split(/\r?\n/).map((line, index) => ({ line, index })).filter(x => x.line.trim()).map(({ line, index }) => {
        let body: Record<string, unknown>;
        try {
            const value: unknown = JSON.parse(line);
            if (!value || typeof value !== 'object' || Array.isArray(value))
                throw new Error();
            body = value as Record<string, unknown>;
        }
        catch {
            return { line: index + 1, title: '无法解析', sourceId: '—', status: 'invalid', reason: '必须为一个 JSON 对象', body: {} };
        }
        const required = ['sourceId', 'title', 'rightsStatement', 'modelProcessingAllowed', 'displayScope', 'direction', 'text'];
        const missing = required.filter(key => body[key] === undefined || body[key] === null || body[key] === '');
        const title = String(body.title ?? '未填写标题');
        const sourceId = String(body.sourceId ?? '—');
        if (missing.length)
            return { line: index + 1, title, sourceId, status: 'invalid', reason: `缺少字段：${missing.join(', ')}`, body };
        const invalidTextFields = required.filter(key => key !== 'modelProcessingAllowed' && (typeof body[key] !== 'string' || !(body[key] as string).trim()));
        if (invalidTextFields.length)
            return { line: index + 1, title, sourceId, status: 'invalid', reason: `字段必须为非空文本：${invalidTextFields.join(', ')}`, body };
        if (typeof body.text !== 'string' || [...body.text].length > 50000)
            return { line: index + 1, title, sourceId, status: 'invalid', reason: '正文必须为最多 50,000 字符的文本', body };
        if (typeof body.modelProcessingAllowed !== 'boolean')
            return { line: index + 1, title, sourceId, status: 'invalid', reason: 'modelProcessingAllowed 必须为布尔值', body };
        const key = `${sourceId}\u0000${String(body.text)}`;
        if (seen.has(key))
            return { line: index + 1, title, sourceId, status: 'duplicate', reason: '本次批次中有相同来源与正文', body };
        seen.add(key);
        return { line: index + 1, title, sourceId, status: 'valid', reason: '前端预检通过，尚未导入或批准', body };
    });
}
