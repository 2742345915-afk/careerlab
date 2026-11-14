export interface User {
    id: string;
    email: string;
    name: string;
}
export interface Claim {
    id?: string;
    text: string;
    anchor: string;
    source?: string;
    confirmed?: boolean;
}
export interface Resume {
    id: string;
    documentId: string;
    name: string;
    version: number;
    text: string;
    hash: string;
    status: string;
    consent: boolean;
    claims: Claim[];
    createdAt: string;
    deleted: boolean;
}
export interface Job {
    id: string;
    title: string;
    company: string;
    jd: string;
    sourceUrl: string;
    status: string;
    version: number;
    createdAt: string;
}
export interface Question {
    id: string;
    groupId: string;
    text: string;
    stage: string;
    kind: string;
    evidenceIds: string[];
    answered: boolean;
    createdAt: string;
}
export interface Turn {
    id: string;
    questionId: string;
    groupId: string;
    intent: string;
    text: string;
    assisted: boolean;
    createdAt: string;
}
export interface Run {
    id: string;
    requestId: string;
    status: string;
    errorCode?: string;
    expiresAt: string;
}
export interface Complexity {
    time: string;
    space: string;
    explanation: string;
}
export interface Interview {
    id: string;
    version: number;
    mode: 'TRAINING' | 'FORMAL';
    duration: number;
    questionCount: number;
    codingEnabled: boolean;
    resumeVersionId: string;
    jobId: string;
    rubricVersion: string;
    templateVersion: string;
    status: string;
    stage: string;
    consent: boolean;
    assisted: boolean;
    questions: Question[];
    turns: Turn[];
    runs: Record<string, Run>;
    problemId: string;
    problemVersion: string;
    selectedSubmissionId: string;
    selectedAttemptId: string;
    codingSkipped: boolean;
    complexity: Complexity;
    createdAt: string;
}
export interface Attempt {
    id: string;
    status: string;
    errorCode?: string;
    message?: string;
    runtimeVersion: string;
    testSetVersion: string;
    comparatorVersion: string;
    createdAt: string;
}
export interface Submission {
    id: string;
    interviewId: string;
    requestId: string;
    kind: string;
    problemId: string;
    problemVersion: string;
    language: string;
    code: string;
    hash: string;
    attempts: Attempt[];
    createdAt: string;
}
export interface Report {
    id: string;
    interviewId: string;
    version: number;
    status: string;
    reason: string;
    totalScore: number | null;
    rubricVersion: string;
    selectedSubmissionId: string;
    selectedAttemptId: string;
    createdAt: string;
}
export interface Task {
    id: string;
    text: string;
    interviewId?: string;
    done: boolean;
    createdAt: string;
}
export interface Problem {
    id: string;
    version: string;
    title: string;
    statement: string;
    description?: string;
    constraints?: string[];
    examples?: {
        input: unknown;
        output: unknown;
    }[];
    templates?: Record<string, string>;
    license?: string;
    runtimeVersions?: Record<string, string>;
}
export interface Transition {
    interview: Interview;
    run?: Run | null;
    replayed?: boolean;
    turnPersisted?: boolean;
    generationError?: { code: string; message: string };
}
export class ApiError extends Error {
    constructor(public code: string, message: string, public status: number) { super(message); this.name = 'ApiError'; }
}
export async function request<T>(path: string, init: RequestInit = {}): Promise<T> {
    const response = await fetch(`/api/v1${path}`, { ...init, credentials: 'include', headers: { 'Content-Type': 'application/json', ...init.headers } });
    let body: unknown;
    try {
        body = await response.json();
    }
    catch {
        body = null;
    }
    if (!response.ok) {
        const e = body as {
            error?: {
                code?: string;
                message?: string;
            };
        };
        throw new ApiError(e?.error?.code ?? 'REQUEST_FAILED', e?.error?.message ?? `服务请求失败（${response.status}）`, response.status);
    }
    return body as T;
}
export const post = <T>(path: string, body: unknown = {}) => request<T>(path, { method: 'POST', body: JSON.stringify(body) });
export const newRequestId = () => crypto.randomUUID();
export type InterviewIntent='ANSWER'|'REPEAT'|'CLARIFY'|'HINT'|'REFERENCE'|'FEEDBACK'|'SKIP'|'PAUSE'|'RESUME'|'FINISH';
export interface IntentDecision {
    intent: InterviewIntent|'OFF_TOPIC'|'AMBIGUOUS';
    confidence: number;
    source: 'EXPLICIT'|'RULE'|'MODEL';
    requiresConfirmation: boolean;
    message: string;
}
export function classifyInterviewInput(id:string,body:{requestId:string;expectedVersion:number;text:string;explicitIntent?:InterviewIntent},signal?:AbortSignal):Promise<IntentDecision>{
    return request<IntentDecision>(`/interviews/${encodeURIComponent(id)}/intent`,{method:'POST',body:JSON.stringify(body),signal});
}
export const list = async <T>(path: string): Promise<T[]> => {
    const body = await request<{ items: T[] }>(path);
    if (!body || !Array.isArray(body.items))
        throw new ApiError('INVALID_RESPONSE', '服务返回的列表格式不完整，请重试。', 502);
    return body.items;
};
export const api = { me: async () => (await request<{
        user: User;
    }>('/me')).user, login: (email: string, password: string) => post<{
        user: User;
    }>('/auth/login', { email, password }), register: (email: string, password: string, name: string) => post<{
        user: User;
    }>('/auth/register', { email, password, name }), logout: () => post('/auth/logout'), health: () => request<Record<string, unknown>>('/health'), resumes: () => list<Resume>('/resumes'), jobs: () => list<Job>('/jobs'), interviews: () => list<Interview>('/interviews'), reports: () => list<Report>('/reports'), tasks: () => list<Task>('/tasks'), interview: (id: string) => request<Interview>(`/interviews/${id}`), submissions: (id: string) => list<Submission>(`/interviews/${id}/submissions`), problem: (id: string, version?: string) => request<Problem>(`/problems/${id}${version ? `?version=${encodeURIComponent(version)}` : ''}`) };
export function statusLabel(status: string) { return ({ DRAFT: '草稿', PREPARING: '准备中', PREP_FAILED: '准备失败', IN_PROGRESS: '进行中', PAUSED: '已暂停', COMPLETED: '已结束', PENDING_CONFIRMATION: '待确认', PENDING_CONFIRM: '待确认', READY: '已就绪', CONFIRMED: '已确认', PENDING_EVIDENCE: '等待证据', NOT_GENERATED: '未生成', FAILED: '失败', SYSTEM_ERROR: '执行设施异常', QUEUED: '排队中', RUNNING: '运行中', PASSED: '通过', SAMPLE: '样例执行', FORMAL: '正式提交', DELETED: '已删除', TRAINING: '训练模式', FOUNDATION: '基础知识', EXPERIENCE: '经历深挖', CODING: '现场编程', WRAP_UP: '结束与复盘' } as Record<string, string>)[status] ?? status; }
export function date(value: string) { return new Intl.DateTimeFormat('zh-CN', { timeZone: 'Asia/Shanghai', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' }).format(new Date(value)); }
