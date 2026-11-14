import React, { useState } from 'react';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { api, ApiError } from '@careerlab/api-client';
import { PageHeader, Panel, Button, Field, Notice, Badge, Empty, ErrorNotice, Loading } from '@careerlab/ui-web';
import { getItems, request, type Source } from './console-api';
import { Sources, Imports, Knowledge, IndexJobs, Retrieval, AuditAndGrants, CleanupJobs } from './content-pages';
import { CatalogPage } from './catalog-page';
import { ModelRunsPage } from './model-runs-page';
import s from './console.module.css';
const pages = ['概览', '来源与权限', '资料导入', '导入任务', '面经审核', '技术资料', '索引任务', '检索验证', '算法题库', '面试模板', '评分规则', '模型与运行', '角色与审计', '隐私清理'];
export type Can = (cap: string) => boolean;
export function NoAccess({ capability }: { capability: string }) { return <Notice tone="warning">当前账号缺少 {capability} 权限。请联系已有授权管理员；普通账号不会自动获得管理权限。</Notice>; }
function Login() {
  const qc = useQueryClient(); const [email, setEmail] = useState(''); const [password, setPassword] = useState(''); const [busy, setBusy] = useState(false); const [error, setError] = useState<unknown>();
  async function login(e: React.FormEvent) { e.preventDefault(); setBusy(true); setError(undefined); try { await api.login(email, password); await qc.invalidateQueries(); } catch (e) { setError(e); } finally { setBusy(false); } }
  return <div className={s.login}><Panel title="登录内容管理后台"><form onSubmit={login}><Field label="已有账号邮箱"><input type="email" autoComplete="username" required value={email} onChange={e => setEmail(e.target.value)} /></Field><Field label="密码"><input type="password" autoComplete="current-password" required value={password} onChange={e => setPassword(e.target.value)} /></Field><ErrorNotice error={error} /><Button type="submit" variant="primary" busy={busy}>登录</Button></form><p className={s.text}>账号与用户端一致。登录后仍需服务端管理权限校验。</p></Panel></div>;
}
export default function App() {
  const qc = useQueryClient(); const [page, setPage] = useState('概览'); const [logoutError, setLogoutError] = useState<unknown>();
  const user = useQuery({ queryKey: ['console-user'], queryFn: api.me, retry: false });
  const caps = useQuery({ queryKey: ['admin', 'capabilities', user.data?.id], queryFn: () => getItems<string>('capabilities'), enabled: !!user.data, retry: false });
  const can: Can = cap => !!caps.data?.includes(cap);
  if (user.isLoading) return <Loading text="正在校验账号…" />;
  if (!user.data) return <><ErrorNotice error={user.error instanceof ApiError && user.error.status === 401 ? undefined : user.error} /><Login /></>;
  async function logout() { try { await api.logout(); qc.clear(); await qc.invalidateQueries(); } catch (e) { setLogoutError(e); } }
  const content = page === '概览' ? <Overview can={can} /> : page === '来源与权限' ? <Sources can={can} /> : page === '资料导入' || page === '导入任务' ? <Imports can={can} tasks={page === '导入任务'} /> : page === '面经审核' || page === '技术资料' ? <Knowledge key={page} can={can} type={page === '面经审核' ? 'EXPERIENCE' : 'TECHNICAL'} /> : page === '索引任务' ? <IndexJobs can={can} /> : page === '检索验证' ? <Retrieval can={can} /> : page === '角色与审计' ? <AuditAndGrants can={can} /> : page === '隐私清理' ? <CleanupJobs can={can} /> : page === '模型与运行' ? <ModelRunsPage can={can} /> : <CatalogPage key={page} can={can} kind={page === '算法题库' ? 'PROBLEM' : page === '面试模板' ? 'TEMPLATE' : 'RUBRIC'} />;
  return <div className={s.layout}><aside className={s.side}><div className={s.brand}>CareerLab<small>CONTENT CONSOLE</small></div><nav className={s.nav} aria-label="管理后台导航">{pages.map(p => <button key={p} aria-current={p === page ? 'page' : undefined} onClick={() => setPage(p)}>{p}</button>)}</nav><div className={s.foot}>{user.data.name}<br />{user.data.email}<br /><Button variant="quiet" onClick={() => void logout()}>退出登录</Button></div></aside><main className={s.content}><PageHeader eyebrow="CONTENT GOVERNANCE" title={page} description="每次操作由服务端校验账号权限、来源许可和当前版本。" actions={<Button onClick={() => void qc.invalidateQueries({ queryKey: ['admin'] })}>刷新数据</Button>} /><ErrorNotice error={logoutError || caps.error} />{caps.isLoading ? <Loading /> : !caps.data?.length ? <Panel title="账号尚未获得管理权限"><NoAccess capability="管理后台" /><p className={s.text}>首次启用时，由部署人员在服务端设置 BOOTSTRAP_ADMIN_EMAIL 为已经注册的账号邮箱并重启服务。它只授权已有账号，不会创建账号。之后通过「角色与审计」分配最小权限。</p></Panel> : content}</main></div>;
}
function Overview({ can }: { can: Can }) {
  const overview = useQuery({ queryKey: ['admin', 'overview'], queryFn: () => request<Record<string, number>>('/admin/overview'), enabled: can('knowledge.read') });
  const sources = useQuery({ queryKey: ['admin', 'sources'], queryFn: () => getItems<Source>('sources'), enabled: can('knowledge.read') });
  if (!can('knowledge.read')) return <NoAccess capability="knowledge.read" />;
  return <><ErrorNotice error={overview.error || sources.error} /><div className={s.metrics}>{[['activeSources', '有效来源'], ['pendingReview', '待审版本'], ['readyVersions', '在线就绪版本'], ['failedIndexJobs', '索引失败任务']].map(([key, label]) => <Panel key={key} title={label}><div className={s.count}>{overview.data?.[key] ?? '—'}</div></Panel>)}</div><Panel title="来源治理"><p className={s.text}>来源须明确许可存储、模型处理、展示和摘要用途。导入成功的内容先进入草稿；审核批准且索引就绪后才可按许可用途检索。</p>{sources.isLoading ? <Loading /> : <div className={s.list}>{sources.data?.length ? sources.data.slice(0, 6).map(source => <div className={s.source} key={source.id}><span>{source.name} · 第 {source.version} 版</span><Badge tone={source.state === 'ACTIVE' ? 'success' : 'warning'}>{source.state === 'ACTIVE' ? '有效' : '已撤回'}</Badge></div>) : <Empty title="尚无正式来源">先登记原创、获授权投稿或许可数据来源，再执行服务端预检。</Empty>}</div>}</Panel></>;
}
