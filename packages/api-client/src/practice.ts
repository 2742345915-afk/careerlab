import { list, pagedList, post, request, type Page } from './index';

export interface Registration { id: string; sessionId: string; userId: string; status: string; queueOrder: number; autoPromote: boolean; version: number; createdAt: string; updatedAt: string }
export interface PracticeSession { id: string; organizerId: string; title: string; startsAt: string; endsAt: string; registrationDeadline: string; capacity: number; visibility: 'PRIVATE'|'PUBLIC'; participantRole: string; location: string; meetingUrl: string; status: string; version: number; createdAt: string; confirmedCount: number; registration?: Registration }
export interface PracticeInput { requestId: string; title: string; startsAt: string; endsAt: string; registrationDeadline: string; capacity: number; visibility: string; participantRole: string; location: string; meetingUrl: string }
export interface PracticeFeedback { id: string; sessionId: string; authorId: string; candidateId: string; strengths: string; suggestions: string; nextFocus: string; status: string; version: number; createdAt: string; updatedAt: string; submittedAt: string|null; withdrawnAt: string|null }
export interface PracticeShare { id: string; sessionId: string; ownerId: string; sourceKind: string; sourceId: string; status: string; version: number; createdAt: string; revokedAt: string|null; recipientIds: string[]|null }
export interface MemorySource { kind: 'INTERVIEW'|'RESUME_VERSION'|'PRACTICE_FEEDBACK'; id: string; version: number; turnId?: string }
export interface MemoryEntry { id: string; ownerId: string; category: 'GOAL'|'PREFERENCE'|'HISTORICAL_FEEDBACK'; content: string; state: string; version: number; confirmedAt: string|null; allowHistoryReuse: boolean; createdAt: string; updatedAt: string; sources: MemorySource[] }
export interface MemoryInput { requestId: string; category: MemoryEntry['category']; content: string; confirmed: boolean; allowHistoryReuse?: boolean; sources?: MemorySource[]; expectedVersion?: number }
export interface NotificationMessage { id: string; eventId: string; kind: string; aggregateId: string; aggregateVersion: number; readAt: string|null; createdAt: string }
const put = <T>(path: string, value: unknown) => request<T>(path, { method: 'PUT', body: JSON.stringify(value) });
export const collaboration = {
  practices: () => list<PracticeSession>('/practices'), practicePage: (cursor = '', limit = 50): Promise<Page<PracticeSession>> => pagedList<PracticeSession>('/practices', cursor, limit), practice: (id: string) => request<PracticeSession>(`/practices/${id}`),
  create: (input: PracticeInput) => post<PracticeSession>('/practices', input),
  update: (id: string, input: PracticeInput & {expectedVersion: number; confirmAffected: boolean}) => put<PracticeSession>(`/practices/${id}`, input),
  command: <T=PracticeSession>(id: string, action: string, input: Record<string, unknown>) => post<T>(`/practices/${id}/${action}`, input),
  participants: (id: string) => list<Registration>(`/practices/${id}/participants`), feedback: (id: string) => list<PracticeFeedback>(`/practices/${id}/feedback`),
  saveFeedback: (id: string, input: Record<string, unknown>) => put<PracticeFeedback>(`/practices/${id}/feedback`, input),
  feedbackCommand: (id: string, feedbackId: string, action: string, input: Record<string, unknown>) => post<PracticeFeedback>(`/practices/${id}/feedback/${feedbackId}/${action}`, input),
  shares: (id: string) => list<PracticeShare>(`/practices/${id}/shares`),
  share: (id: string, input: Record<string, unknown>) => post<PracticeShare>(`/practices/${id}/shares`, input),
  revokeShare: (id: string, shareId: string, input: Record<string, unknown>) => post<PracticeShare>(`/practices/${id}/shares/${shareId}/revoke`, input),
  sharedContent: (id: string, shareId: string) => request<{share: PracticeShare; content: {name?: string; version?: number; text?: string; claims?: {text: string; anchor: string}[]}}>(`/practices/${id}/shares/${shareId}/content`),
  memories: () => list<MemoryEntry>('/memory'), proposals: () => list<MemoryEntry>('/memory/proposals'),
  createMemory: (input: MemoryInput) => post<MemoryEntry>('/memory', input),
  editMemory: (id: string, input: MemoryInput) => put<MemoryEntry>(`/memory/${id}`, input),
  memoryCommand: (id: string, action: string, input: Record<string, unknown>) => post<MemoryEntry>(`/memory/${id}/${action}`, input),
  notifications: () => list<NotificationMessage>('/notifications'), readNotification: (id: string) => post(`/notifications/${id}/read`), readAllNotifications: () => post('/notifications/read-all'),
};
export const practiceLabel = (value: string) => ({DRAFT:'草稿',PUBLISHED:'已开放',IN_PROGRESS:'进行中',FINISHED:'已结束',CANCELLED:'已取消',CONFIRMED:'已确认',WAITLISTED:'候补中',ATTENDED:'已出席',NO_SHOW:'未出席',SUBMITTED:'已提交',WITHDRAWN:'已撤回',ACTIVE:'已生效',REVOKED:'已撤销',PROPOSED:'待确认',INVALIDATED:'来源已失效',DELETED:'已删除',REJECTED:'已忽略',GOAL:'目标方向',PREFERENCE:'练习偏好',HISTORICAL_FEEDBACK:'历史反馈',INTERVIEW:'模拟面试',RESUME_VERSION:'资料版本',PRACTICE_FEEDBACK:'共练反馈'} as Record<string,string>)[value] ?? value;
export const notificationLabel = (kind: string) => ({PRACTICE_CONFIRMED:'报名已确认',PRACTICE_WAITLISTED:'已加入候补',PRACTICE_PROMOTED:'候补已递补',PRACTICE_REGISTRATION_CANCELLED:'报名已取消',PRACTICE_CANCELLED:'共练场次已取消',PRACTICE_CHANGED:'共练安排已变更',PRACTICE_REOPENED:'共练已重新开放报名',PRACTICE_ATTENDANCE_RECORDED:'出席状态已登记',PRACTICE_FEEDBACK_SUBMITTED:'收到共练私人反馈'} as Record<string,string>)[kind] ?? '业务状态更新';
