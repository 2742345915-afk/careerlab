import { request, post, list, pagedList } from '@careerlab/api-client';
export { request, post };
export const getItems = <T,>(path: string) => list<T>(`/admin/${path}`);
export const getPage = <T,>(path: string, cursor = '') => pagedList<T>(`/admin/${path}`, cursor, 50);
export const send = <T,>(path: string, value: unknown, method = 'POST') => request<T>(`/admin/${path}`, { method, body: JSON.stringify(value) });
export interface SourceInput { name: string; kind: string; rightsHolder: string; licenseEvidence: string; contact: string; sourceUrl: string; allowStorage: boolean; allowModel: boolean; allowDisplay: boolean; allowSummary: boolean; validFrom: string | null; validUntil: string | null }
export interface Source extends SourceInput { id: string; state: string; version: number }
export interface RowInput { sourceId: string; contentType: string; title: string; body: string; rightsStatement: string; originalUrl: string; allowModel: boolean; allowDisplay: boolean; jobDirection: string; reportedRound: string; reportedAt: string; applicableVersion: string; discussion: string; tags: string[] }
export interface ImportRow { rowNumber: number; status: string; errorCode?: string; errorMessage?: string; input?: RowInput; documentId?: string; versionId?: string }
export interface ImportTask { id: string; format: string; state: string; rows: ImportRow[]; createdAt?: string }
export interface Version extends RowInput { id: string; documentId: string; version: number; revision: number; reviewStatus: string; indexStatus: string; reviewNote: string; contentHash: string; currentVersion: number; documentState: string; warnings: string[] }
export interface Job { versionId: string; state: string; attempts: number; errorCode: string }
export interface Cleanup { sourceId: string; state: string; requestedAt: string; completedAt?: string; errorCode?: string }
export interface Audit { id: string; actorId: string; action: string; targetId: string; metadata: Record<string, unknown>; createdAt: string }
export interface Grant { userId: string; capability: string; grantedBy: string }
export interface Evidence { id: string; versionId: string; documentId: string; sourceId: string; title: string; text: string; version: number; ordinal: number; score: number; vectorScore: number; fusionScore: number; rankSources: string[] }
export interface SearchResult { items: Evidence[]; strategy: string; purpose: string; vectorAvailable: boolean;denseAvailable:boolean;reranked:boolean;degraded?:string[] }
export const capabilities = ['source.write', 'knowledge.read', 'knowledge.import', 'knowledge.review', 'knowledge.publish', 'audit.read', 'grant.write', 'catalog.write', 'catalog.publish'];
export const status = (value: string) => ({ ACTIVE: '有效', WITHDRAWN: '已撤回', DRAFT: '草稿', IN_REVIEW: '待审核', APPROVED: '已批准', REJECTED: '已退回', NOT_BUILT: '未构建', BUILDING: '构建中', READY: '已就绪', RUNNING: '执行中', FAILED: '失败', DONE: '已完成', VALID: '可导入', INVALID: '无效', DUPLICATE: '重复', IMPORTED: '已导入', PREFLIGHTED: '已预检', SUCCEEDED: '已成功', PARTIAL_FAILED: '部分失败' } as Record<string, string>)[value] ?? value;
