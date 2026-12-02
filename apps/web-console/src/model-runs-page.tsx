import React from 'react';
import { useInfiniteQuery, useQuery } from '@tanstack/react-query';
import { api } from '@careerlab/api-client';
import { Panel, Notice, ErrorNotice, Loading, Empty, Badge, Button } from '@careerlab/ui-web';
import { getPage } from './console-api';
import type { Can } from './App';
import s from './console.module.css';
interface ModelRun { id: string; ownerRef: string; requestId: string; role: string; model: string; promptVersion: string; parameterHash: string; inputTokens: number | null; outputTokens: number | null; durationMs: number; errorCode: string; cost: string | null; currency: string; createdAt: string }
export function ModelRunsPage({ can }: { can: Can }) {
  const health = useQuery({ queryKey: ['admin', 'health'], queryFn: api.health, retry: false });
  const runs = useInfiniteQuery({ queryKey: ['admin', 'model-runs'], queryFn: ({ pageParam }) => getPage<ModelRun>('model-runs', pageParam), initialPageParam: '', getNextPageParam: page => page.nextCursor || undefined, enabled: can('audit.read'), refetchInterval: 15000 });
  const items = runs.data?.pages.flatMap(page => page.items) ?? [];
  return <><Panel title="服务运行状态"><ErrorNotice error={health.error} />{health.isLoading ? <Loading /> : <dl className={s.detail}>{Object.entries(health.data ?? {}).map(([key, value]) => <React.Fragment key={key}><dt>{key}</dt><dd>{typeof value === 'object' ? JSON.stringify(value) : String(value)}</dd></React.Fragment>)}</dl>}<Notice>模型地址、凭证和配额在服务端环境配置中管理。本页不读取或显示密钥。</Notice></Panel><div className={s.topspace}><Panel title="模型调用元数据">{!can('audit.read') ? <Notice tone="warning">当前账号缺少 audit.read 权限。</Notice> : <><ErrorNotice error={runs.error} /><Notice>只展示调用元数据与账号匿名标识。令牌用量、费用或币种未知时保持未知，不推算成功或费用。</Notice><div className={s.tableWrap}><table className={s.table}><thead><tr><th>时间 / 角色</th><th>模型 / 提示词版本</th><th>请求与参数摘要</th><th>用量 / 耗时</th><th>结果 / 费用</th></tr></thead><tbody>{items.map(run => <tr key={run.id}><td>{new Date(run.createdAt).toLocaleString('zh-CN')}<small>{run.role} · 账号 {run.ownerRef}</small></td><td>{run.model}<small>{run.promptVersion}</small></td><td><small className={s.mono}>{run.requestId}<br />{run.parameterHash}</small></td><td>输入 {run.inputTokens ?? '未知'} / 输出 {run.outputTokens ?? '未知'}<small>{run.durationMs} ms</small></td><td><Badge tone={run.errorCode ? 'danger' : 'success'}>{run.errorCode || '调用返回'}</Badge><small>{run.cost === null ? '费用未知' : `${run.cost} ${run.currency}`}</small></td></tr>)}</tbody></table></div>{runs.isLoading && <Loading />}{items.length === 0 && <Empty title="尚无已保存调用记录">配置真实模型服务并完成调用后，可信 BFF 上报元数据。此处不会生成示例成功记录。</Empty>}{runs.hasNextPage && <Button busy={runs.isFetchingNextPage} onClick={() => void runs.fetchNextPage()}>加载更多运行记录</Button>}</>}</Panel></div></>;
}
