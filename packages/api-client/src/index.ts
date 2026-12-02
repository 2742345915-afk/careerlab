export type { components, operations, paths, webhooks } from './generated/public-api';

export interface User {
    id: string;
    email: string;
    name: string;
}
export interface AuthOptions {
    emailVerificationEnabled: boolean;
    emailPasswordRecoveryEnabled: boolean;
    registrationInviteRequired: boolean;
}
interface CareerLabRuntime { apiBaseURL?: string; platform?: string; version?: string; }
declare global { interface Window { __CAREERLAB_RUNTIME__?: CareerLabRuntime; } }
let configuredApiBaseURL = '';
export function configureApiBaseURL(value: string) {
    configuredApiBaseURL = value.replace(/\/$/, '');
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
    problemSelectionFallback?: '' | 'TOPIC_RELAXED' | 'RECENT_REUSED' | 'TOPIC_AND_RECENT_RELAXED';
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
export interface DashboardOverview {
    resumeCount: number;
    completedInterviewCount: number;
    openTaskCount: number;
    activeInterviewCount: number;
    activeInterviews: Interview[];
}
export interface Problem {
    id: string;
    version: string;
    title: string;
    topics?: string[];
    difficulty?: 'BASIC' | 'STANDARD' | 'ADVANCED';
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
    const headers = new Headers(init.headers);
    if (init.body != null && !headers.has('Content-Type')) headers.set('Content-Type', 'application/json');
    const baseURL = configuredApiBaseURL || (typeof window !== 'undefined' ? (window.__CAREERLAB_RUNTIME__?.apiBaseURL ?? '') : '');
    const response = await fetch(`${baseURL}/api/v1${path}`, { ...init, credentials: 'include', headers });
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
export type ModelProviderID='OPENAI'|'DEEPSEEK'|'DASHSCOPE';
export interface ModelProvider { id:ModelProviderID;label:string;baseURL:string;defaultModel:string; }
export interface UserModelConfig { configured:boolean;provider:ModelProviderID|'';model:string;keyHint:string;version:number;updatedAt?:string;providers:ModelProvider[]; }
export const userModelConfig={
    get:()=>request<UserModelConfig>('/me/model-config'),
    save:(body:{provider:ModelProviderID;model:string;apiKey:string})=>request<UserModelConfig>('/me/model-config',{method:'PUT',body:JSON.stringify(body)}),
    remove:()=>request<UserModelConfig>('/me/model-config',{method:'DELETE'})
};
export const userModelConfigQuery={queryKey:['model-config'] as const,queryFn:userModelConfig.get,retry:false as const};
export const newRequestId = () => globalThis.crypto?.randomUUID?.() ?? `req-${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}-${Math.random().toString(36).slice(2)}`;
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
    const items: T[] = [];
    const paginate = ['/resumes', '/jobs', '/tasks', '/interviews', '/reports'].includes(path);
    let cursor = '';
    do {
        const separator = path.includes('?') ? '&' : '?';
        const suffix = paginate ? `${separator}limit=50${cursor ? `&cursor=${encodeURIComponent(cursor)}` : ''}` : '';
        const body = await request<{ items: T[]; nextCursor?: string }>(`${path}${suffix}`);
        if (!body || !Array.isArray(body.items))
            throw new ApiError('INVALID_RESPONSE', '服务返回的列表格式不完整，请重试。', 502);
        items.push(...body.items);
        cursor = paginate ? body.nextCursor ?? '' : '';
        if (cursor && items.length > 10000) throw new ApiError('INVALID_RESPONSE', '服务返回的列表分页异常，请重试。', 502);
    } while (cursor);
    return items;
};
export interface Page<T> { items: T[]; nextCursor: string; }
export const pagedList = <T>(path: string, cursor = '', limit = 50) => {
    const query = new URLSearchParams({ limit: String(limit) });
    if (cursor) query.set('cursor', cursor);
    return request<Page<T>>(`${path}?${query.toString()}`);
};
export const api = { authOptions: () => request<AuthOptions>('/auth/options'), me: async () => (await request<{
        user: User;
    }>('/me')).user, login: (email: string, password: string) => post<{
        user: User;
    }>('/auth/login', { email, password }), register: (email: string, password: string, name: string, inviteCode = '') => post<{
        user?: User;
        status?: string;
        emailVerificationRequired?: boolean;
    }>('/auth/register', { email, password, name, inviteCode }), requestEmailVerification: (email: string) => post<{ status: string }>('/auth/email-verification/request', { email }), confirmEmailVerification: (token: string) => post<{ status: string }>('/auth/email-verification/confirm', { token }), requestPasswordReset: (email: string) => post<{ status: string }>('/auth/password-reset/request', { email }), resetPasswordWithEmail: (token: string, password: string) => post<{ status: string; sessionsRevoked?: boolean }>('/auth/password-reset/confirm', { token, password }), recover: (email: string, code: string, password: string) => post<{ status: string; sessionsRevoked: boolean }>('/auth/recover', { email, code, password }), issueRecoveryCode: (password: string) => post<{ recoveryCode: string }>('/account/recovery-code', { password }), logout: () => post('/auth/logout'), health: () => request<Record<string, unknown>>('/health'), dashboard: () => request<DashboardOverview>('/dashboard'), resumes: () => list<Resume>('/resumes'), resume: (id: string) => request<Resume>(`/resumes/${encodeURIComponent(id)}`), jobs: () => list<Job>('/jobs'), job: (id: string) => request<Job>(`/jobs/${encodeURIComponent(id)}`), interviews: () => list<Interview>('/interviews'), reports: () => list<Report>('/reports'), resumePage: (cursor = '', limit = 50) => pagedList<Resume>('/resumes', cursor, limit), jobPage: (cursor = '', limit = 50) => pagedList<Job>('/jobs', cursor, limit), taskPage: (cursor = '', limit = 50) => pagedList<Task>('/tasks', cursor, limit), interviewPage: (cursor = '', limit = 50) => pagedList<Interview>('/interviews', cursor, limit), reportPage: (cursor = '', limit = 50) => pagedList<Report>('/reports', cursor, limit), tasks: () => list<Task>('/tasks'), interview: (id: string) => request<Interview>(`/interviews/${id}`), submissions: (id: string) => list<Submission>(`/interviews/${id}/submissions`), problem: (id: string, version?: string) => request<Problem>(`/problems/${id}${version ? `?version=${encodeURIComponent(version)}` : ''}`) };
export function statusLabel(status: string) { return ({ DRAFT: '草稿', PREPARING: '准备中', PREP_FAILED: '准备失败', IN_PROGRESS: '进行中', PAUSED: '已暂停', COMPLETED: '已结束', PENDING_CONFIRMATION: '待确认', PENDING_CONFIRM: '待确认', READY: '已就绪', CONFIRMED: '已确认', PENDING_EVIDENCE: '等待证据', NOT_GENERATED: '未生成', FAILED: '失败', SYSTEM_ERROR: '执行设施异常', QUEUED: '排队中', RUNNING: '运行中', PASSED: '通过', SAMPLE: '样例执行', FORMAL: '正式提交', DELETED: '已删除', TRAINING: '训练模式', FOUNDATION: '基础知识', EXPERIENCE: '经历深挖', CODING: '现场编程', WRAP_UP: '结束与复盘' } as Record<string, string>)[status] ?? status; }
export function date(value: string) { return new Intl.DateTimeFormat('zh-CN', { timeZone: 'Asia/Shanghai', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' }).format(new Date(value)); }
