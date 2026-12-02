import React from 'react';
import { Link, useNavigate } from 'react-router-dom';
import { useInfiniteQuery, useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { api, post, date, statusLabel, Task } from '@careerlab/api-client';
import { PageHeader, Panel, Button, Icon, Badge, Empty, ErrorNotice, Loading } from '@careerlab/ui-web';
import s from '../workspace.module.css';

const steps = [
  { to: '/resumes', number: '01', title: '整理你的经历', detail: '添加简历，确认值得展开的项目细节。', icon: 'file' as const },
  { to: '/jobs', number: '02', title: '明确目标岗位', detail: '保存 JD，让练习围绕岗位要求展开。', icon: 'target' as const },
  { to: '/history', number: '03', title: '把复盘变成行动', detail: '回看回答，留下下一次想做好的事。', icon: 'history' as const },
];

export default function Dashboard() {
  const navigate = useNavigate();
  const client = useQueryClient();
  const overview = useQuery({ queryKey: ['dashboard'], queryFn: api.dashboard });
  const tasks = useInfiniteQuery({ queryKey: ['tasks', 'dashboard-pages'], queryFn: ({ pageParam }) => api.taskPage(pageParam), initialPageParam: '', getNextPageParam: page => page.nextCursor || undefined });
  const taskItems = tasks.data?.pages.flatMap(page => page.items) ?? [];
  const update = useMutation({
    mutationFn: ({ id, done }: { id: string; done: boolean }) => post<Task>(`/tasks/${id}`, { done }),
    onSuccess: () => { client.invalidateQueries({ queryKey: ['tasks'] }); client.invalidateQueries({ queryKey: ['dashboard'] }); },
  });
  const active = overview.data?.activeInterviews ?? [];
  const openTasks = taskItems.filter(x => !x.done);
  const stats = [
    { label: '资料版本', value: overview.data?.resumeCount, note: '属于你的经历与证据', icon: 'file' as const },
    { label: '完成练习', value: overview.data?.completedInterviewCount, note: '每次练习，都留有记录', icon: 'check' as const },
    { label: '复习待办', value: overview.data?.openTaskCount, note: '从复盘走向下一次行动', icon: 'target' as const },
  ];
  return <>
    <PageHeader eyebrow="OVERVIEW / 练习概览" title="让下一次面试，更从容。" description="整理经历，专注练习。在每一次真实回答里，找到进步的线索。" actions={<Button variant="primary" onClick={() => navigate('/interviews')}><Icon name="plus" size={16} />新建面试</Button>} />
    <ErrorNotice error={overview.error || tasks.error} />
    <section className={s.overviewStats} aria-label="个人练习统计">
      {stats.map(stat => <div className={s.overviewStat} key={stat.label}><div className={s.statTop}><span>{stat.label}</span><Icon name={stat.icon} size={17} /></div><div className={s.number}>{stat.value ?? '—'}</div><div className={s.statBottom}>{stat.note}</div></div>)}
    </section>
    <section className={s.practiceBanner}>
      <div><span className={s.bannerLabel}>留一点时间，给下一次机会</span><h2>从你熟悉的经历开始。</h2><p>选择一份简历、一个目标岗位，让练习更有方向。</p><Button onClick={() => navigate('/interviews')}>开始准备<Icon name="arrow" size={16} /></Button></div>
      <div className={s.bannerAside} aria-hidden="true"><span>PREPARE WITH PURPOSE</span><div className={s.bannerPath}><i /><i /><i /></div><small>整理 · 练习 · 复盘</small></div>
    </section>
    <div className={s.dashboardColumns}>
      <section><div className={s.section}><h2>进行中的练习 <span>{overview.data?.activeInterviewCount ?? '—'}</span></h2><Link to="/history">全部记录 <Icon name="arrow" size={14} /></Link></div><Panel>
        {overview.isLoading ? <Loading /> : active.length ? <div className={s.list}>{active.map(x => <div className={s.row} key={x.id}><div><strong>{statusLabel(x.mode)} · {x.duration} 分钟</strong><small>{date(x.createdAt)} · {statusLabel(x.stage)} · {x.turns?.length ?? 0} 条回答</small></div><div className={s.rowActions}><Badge tone={x.status === 'PREP_FAILED' ? 'warning' : 'neutral'}>{statusLabel(x.status)}</Badge><Button onClick={() => navigate(`/interviews/${x.id}`)}>继续练习</Button></div></div>)}</div> : <Empty title="留给下一次练习的位置" action={<Button onClick={() => navigate('/interviews')}>创建第一场面试</Button>}>可以从基础知识开始，也可以带上自己的简历。</Empty>}
      </Panel></section>
      <section><div className={s.section}><h2>复习待办 <span>{openTasks.length}</span></h2><Link to="/history">去复盘 <Icon name="arrow" size={14} /></Link></div><Panel>
        {tasks.isLoading ? <Loading /> : taskItems.length ? taskItems.map(t => <label className={s.taskRow} key={t.id}><input type="checkbox" checked={t.done} disabled={update.isPending} onChange={e => update.mutate({ id: t.id, done: e.target.checked })} /><span style={{ textDecoration: t.done ? 'line-through' : 'none' }}>{t.text}</span></label>) : <Empty title="把值得改进的事，记在这里" action={<Link className={s.link} to="/history">查看练习记录 →</Link>}>完成练习后，在复盘中确认你的下一步。</Empty>}
        {tasks.hasNextPage && <Button busy={tasks.isFetchingNextPage} disabled={tasks.isFetchingNextPage} onClick={() => void tasks.fetchNextPage()}>加载更多待办</Button>}
        <ErrorNotice error={update.error} />
      </Panel></section>
    </div>
    <section className={s.quickSection} aria-label="准备路径"><div className={s.section}><h2>准备，从这三件小事开始</h2><span className={s.compact}>按自己的节奏</span></div><div className={s.quickLinks}>{steps.map(step => <Link to={step.to} key={step.to} className={s.quickLink}><div className={s.quickTop}><span>{step.number}</span><Icon name={step.icon} size={19} /></div><strong>{step.title}<Icon name="arrow" size={15} /></strong><p>{step.detail}</p></Link>)}</div></section>
  </>;
}
