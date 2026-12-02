import React, { Suspense, lazy, useEffect, useState } from 'react';
import { NavLink, useLocation, Link } from 'react-router-dom';
import { useQuery, useMutation, useQueryClient } from '@tanstack/react-query';
import { api, ApiError, User } from '@careerlab/api-client';
import { collaboration, notificationLabel } from '@careerlab/api-client/practice';
import { Button, Field, Notice, Checkbox, ErrorNotice, Loading, Icon, IconName } from '@careerlab/ui-web';
import s from './shell.module.css';
const Workspace = lazy(() => import('workspace/App'));
const Interview = lazy(() => import('interview/App'));
const navigation: [
    string,
    string,
    IconName
][] = [['/', '工作台', 'home'], ['/resumes', '简历与经历', 'file'], ['/jobs', '目标岗位', 'target'], ['/interviews', 'AI 模拟面试', 'play'], ['/history', '历史复盘', 'history'], ['/practice', '共练预约', 'users'], ['/settings', '设置', 'settings']];
class RemoteBoundary extends React.Component<{
    children: React.ReactNode;
    name: string;
}, {
    failed: boolean;
}> {
    state = { failed: false };
    static getDerivedStateFromError() { return { failed: true }; }
    render() { return this.state.failed ? <div className={s.failed} role="alert"><h2>{this.props.name}暂时未能加载</h2><p>当前模块的服务或版本可能不可用。导航和另一模块仍可使用，已保存的资料不会因此丢失。</p><Button onClick={() => window.location.reload()}>重新载入</Button></div> : this.props.children; }
}
function Brand() { return <Link to="/" className={s.brand}><span className={s.mark}/>CareerLab</Link>; }
function Notifications({close}:{close:()=>void}) {
    const client=useQueryClient(); const q=useQuery({queryKey:['notifications'],queryFn:collaboration.notifications});
    const mark=useMutation({mutationFn:(id:string)=>collaboration.readNotification(id),onSuccess:()=>client.invalidateQueries({queryKey:['notifications']})});
    const all=useMutation({mutationFn:collaboration.readAllNotifications,onSuccess:()=>client.invalidateQueries({queryKey:['notifications']})});
    return <div className={s.notification} role="region" aria-label="站内消息"><div className={s.notificationHeading}><strong>站内消息</strong><Button variant="quiet" onClick={close}>关闭</Button></div><p>处理结果以业务页当前状态为准，消息可能稍后到达。</p><div className={s.notificationActions}><Button busy={all.isPending} disabled={!q.data?.some(n=>!n.readAt)} onClick={()=>all.mutate()}>全部标为已读</Button><Button busy={q.isFetching} onClick={()=>void q.refetch()}>刷新消息</Button></div>{q.isLoading?<Loading/>:q.data?.length?q.data.map(n=><div className={s.notificationItem} key={n.id}><strong>{notificationLabel(n.kind)}</strong><small>{new Date(n.createdAt).toLocaleString('zh-CN',{timeZone:'Asia/Shanghai'})} · {n.readAt?'已读':'未读'}</small><div className={s.notificationActions}><Link to={`/practice?session=${encodeURIComponent(n.aggregateId)}`} onClick={close}>查看共练当前状态</Link>{!n.readAt&&<Button busy={mark.isPending} onClick={()=>mark.mutate(n.id)}>标为已读</Button>}</div></div>):<p>暂无已保存的站内消息。</p>}<ErrorNotice error={q.error||mark.error||all.error}/></div>;
}
function Login() {
    const client = useQueryClient();
    const location = useLocation();
    const params = new URLSearchParams(location.search);
    const initialToken = params.get('token') ?? '';
    const initialFlow = location.pathname.startsWith('/verify-email') ? initialToken ? 'verify-email' : 'invalid-link' : location.pathname.startsWith('/reset-password') ? initialToken ? 'email-reset' : 'invalid-link' : 'normal';
    const options = useQuery({ queryKey: ['auth-options'], queryFn: api.authOptions, staleTime: 60_000, retry: false });
    const [mode, setMode] = useState<'login' | 'register'>('login');
    const [flow, setFlow] = useState<'normal' | 'recovery-code' | 'request-reset' | 'request-verification' | 'email-reset' | 'verify-email' | 'invalid-link'>(initialFlow);
    const [recoverySuccess, setRecoverySuccess] = useState(false);
    const [registrationPending, setRegistrationPending] = useState(false);
    const [emailSuccess, setEmailSuccess] = useState('');
    const [email, setEmail] = useState('');
    const [password, setPassword] = useState('');
    const [name, setName] = useState('');
    const [inviteCode, setInviteCode] = useState('');
    const [ack, setAck] = useState(false);
    const [recoveryCode, setRecoveryCode] = useState('');
    const [newPassword, setNewPassword] = useState('');
    const [token] = useState(initialToken);
    const auth = useMutation({
        mutationFn: async (): Promise<{ user?: User; status?: string; emailVerificationRequired?: boolean }> => mode === 'login' ? api.login(email, password) : api.register(email, password, name, inviteCode),
        onSuccess: (result) => {
            if (!result.user) {
                setEmailSuccess('如果该邮箱可用于注册，验证邮件已发送。请检查收件箱并完成验证后再登录。');
                setRegistrationPending(true);
                setMode('login');
                setFlow('normal');
                return;
            }
            client.removeQueries({ predicate: query => query.queryKey[0] !== 'me' });
            client.setQueryData(['me'], result.user);
        }
    });
    const reset = useMutation({
        mutationFn: () => api.recover(email, recoveryCode, newPassword),
        onSuccess: () => { setPassword(''); setNewPassword(''); setRecoveryCode(''); setFlow('normal'); setMode('login'); setRecoverySuccess(true); }
    });
    const verifyEmail = useMutation({ mutationFn: () => api.confirmEmailVerification(token), onSuccess: () => { setEmailSuccess('邮箱验证完成，现在可以使用密码登录。'); setFlow('normal'); setMode('login'); } });
    const requestVerification = useMutation({ mutationFn: () => api.requestEmailVerification(email), onSuccess: () => setEmailSuccess('如果该邮箱对应待验证账号，验证链接已发送，请检查收件箱。') });
    const requestReset = useMutation({ mutationFn: () => api.requestPasswordReset(email), onSuccess: () => setEmailSuccess('如果该邮箱已完成验证，重设链接已发送，请检查收件箱。') });
    const emailReset = useMutation({ mutationFn: () => api.resetPasswordWithEmail(token, newPassword), onSuccess: () => { setEmailSuccess('密码已更新，所有原有会话均已退出。现在可以使用新密码登录。'); setNewPassword(''); setFlow('normal'); setMode('login'); } });
    const showingRecovery = flow === 'recovery-code';
    const showingEmailReset = flow === 'email-reset';
    const showingRequestReset = flow === 'request-reset';
    const showingRequestVerification = flow === 'request-verification';
    const heading = flow === 'verify-email' ? '验证邮箱' : flow === 'invalid-link' ? '链接不可用' : showingEmailReset ? '设置新密码' : showingRequestReset ? '邮件重设密码' : showingRequestVerification ? '重新发送验证邮件' : showingRecovery ? '重设账号密码' : mode === 'login' ? '欢迎回来' : '建立你的练习档案';
    const subheading = flow === 'verify-email' ? '确认邮箱所有权后即可登录。' : flow === 'invalid-link' ? '链接缺少有效令牌，请重新申请邮件或返回登录。' : showingEmailReset ? '请输入新密码完成重设。' : showingRequestReset ? '我们会向已验证邮箱发送一次性链接。' : showingRequestVerification ? '输入注册时使用的邮箱，我们会发送新的验证链接。' : showingRecovery ? '使用邮箱和已保存的一次性恢复码。' : '登录你的练习空间，继续上一次的准备。';
    const goNormal = () => { setFlow('normal'); setEmailSuccess(''); setRecoverySuccess(false); reset.reset(); auth.reset(); verifyEmail.reset(); requestVerification.reset(); requestReset.reset(); emailReset.reset(); };
    useEffect(() => { if (initialToken) window.history.replaceState(window.history.state, '', location.pathname); }, []);
    return <div className={s.login}><aside className={s.loginAside}><Brand /><div className={s.loginStatement}><span className={s.loginEyebrow}>CAREERLAB / 个人面试练习空间</span><h1>把做过的事，<br />讲得更有分量。</h1><p>简历决定从哪里问，岗位决定覆盖什么。<br />每一次回答，都是下一次进步的起点。</p><div className={s.specimen} aria-hidden="true"><div className={s.specimenTop}><span>练习手记</span><span>01 / 项目经历</span></div><p>“这个方案是如何确定的？<br />试着从当时的取舍讲起。”</p><div className={s.specimenBottom}>从真实细节，找到自己的表达</div></div></div><div className={s.loginFoot}>学生个人作品 · 非学校官方系统<br />Evidence over impressions.</div></aside><main className={s.loginContent}><div className={s.loginForm}><div className={s.loginMobileBrand}><Brand /></div>
        <h2>{heading}</h2><p>{subheading}</p>
        {emailSuccess && <Notice>{emailSuccess}</Notice>}
        {registrationPending && mode === 'login' && options.data?.emailVerificationEnabled && <button className={s.recovery} onClick={() => { setEmailSuccess(''); setFlow('request-verification'); requestVerification.reset(); }}>重新发送验证邮件</button>}
        {recoverySuccess && flow === 'normal' && <Notice>密码已更新，所有原有会话均已退出。现在可以使用新密码登录。</Notice>}
        {flow === 'verify-email' ? <><Button variant="primary" className={s.loginSubmit} busy={verifyEmail.isPending} disabled={verifyEmail.isSuccess} onClick={() => verifyEmail.mutate()}>确认邮箱</Button><ErrorNotice error={verifyEmail.error}/>{verifyEmail.isSuccess && <Button className={s.loginSubmit} onClick={goNormal}>返回登录</Button>}</> : flow === 'invalid-link' ? <><Notice tone="warning">验证或重设链接可能已过期、已使用，或链接不完整。</Notice><Button variant="primary" className={s.loginSubmit} onClick={goNormal}>返回登录</Button></> : showingEmailReset ? <><form onSubmit={event => { event.preventDefault(); emailReset.mutate(); }}><Field label="新密码" help="至少 12 个字符。"><input type="password" autoComplete="new-password" required minLength={12} maxLength={256} value={newPassword} onChange={event => setNewPassword(event.target.value)}/></Field><ErrorNotice error={emailReset.error}/><Button type="submit" variant="primary" className={s.loginSubmit} busy={emailReset.isPending}>更新密码</Button></form><button className={s.recovery} onClick={goNormal}>返回登录</button></> : showingRequestReset ? <><form onSubmit={event => { event.preventDefault(); requestReset.mutate(); }}><Field label="个人邮箱"><input type="email" required autoComplete="email" value={email} onChange={event => setEmail(event.target.value)}/></Field><ErrorNotice error={requestReset.error}/><Button type="submit" variant="primary" className={s.loginSubmit} busy={requestReset.isPending}>发送重设链接</Button></form><button className={s.recovery} onClick={goNormal}>返回登录</button></> : showingRequestVerification ? <><form onSubmit={event => { event.preventDefault(); requestVerification.mutate(); }}><Field label="个人邮箱"><input type="email" required autoComplete="email" value={email} onChange={event => setEmail(event.target.value)}/></Field><ErrorNotice error={requestVerification.error}/><Button type="submit" variant="primary" className={s.loginSubmit} busy={requestVerification.isPending}>发送验证链接</Button></form><button className={s.recovery} onClick={goNormal}>返回登录</button></> : showingRecovery ? <>
            <form onSubmit={event => { event.preventDefault(); reset.mutate(); }}><Field label="个人邮箱"><input type="email" required autoComplete="email" value={email} onChange={event => setEmail(event.target.value)}/></Field><Field label="一次性恢复码"><input autoComplete="off" spellCheck={false} required minLength={32} maxLength={128} value={recoveryCode} onChange={event => setRecoveryCode(event.target.value)}/></Field><Field label="新密码" help="至少 12 个字符。"><input type="password" autoComplete="new-password" required minLength={12} maxLength={256} value={newPassword} onChange={event => setNewPassword(event.target.value)}/></Field><ErrorNotice error={reset.error}/><Button type="submit" variant="primary" className={s.loginSubmit} busy={reset.isPending}>更新密码</Button></form><Notice tone="warning">恢复码由登录后的「设置」生成，仅显示一次，有效期 30 天；系统不会发送邮件。未保存恢复码时无法自行重设密码。</Notice><button className={s.recovery} onClick={goNormal}>返回登录</button>
        </> : <>
            <div className={s.tabs} role="tablist"><button role="tab" aria-selected={mode === 'login'} onClick={() => { setMode('login'); setRecoverySuccess(false); auth.reset(); }}>登录账号</button><button role="tab" aria-selected={mode === 'register'} onClick={() => { setMode('register'); setRecoverySuccess(false); setEmailSuccess(''); setRegistrationPending(false); auth.reset(); }}>创建账号</button></div>
            <form onSubmit={event => { event.preventDefault(); auth.mutate(); }}>{mode === 'register' && <Field label="昵称"><input autoComplete="nickname" required value={name} onChange={event => setName(event.target.value)} maxLength={80}/></Field>}{mode === 'register' && options.data?.registrationInviteRequired && <Field label="邀请码" help="邀请码仅用于受控试用。"><input autoComplete="one-time-code" required value={inviteCode} onChange={event => setInviteCode(event.target.value)} maxLength={128}/></Field>}<Field label="个人邮箱"><input type="email" required autoComplete="email" value={email} onChange={event => setEmail(event.target.value)}/></Field><Field label="密码" help={mode === 'register' ? '至少 12 个字符，不要使用校园统一认证密码。' : undefined}><input type="password" autoComplete={mode === 'login' ? 'current-password' : 'new-password'} required minLength={mode === 'register' ? 12 : 1} value={password} onChange={event => setPassword(event.target.value)}/></Field>{mode === 'register' && <Checkbox required checked={ack} onChange={event => setAck(event.target.checked)}>我理解这是受控开发版本，所创建的账号只用于本机练习；上传其他人的资料前须取得其同意。</Checkbox>}<ErrorNotice error={auth.error}/><Button type="submit" variant="primary" className={s.loginSubmit} busy={auth.isPending}>{mode === 'login' ? '登录' : '创建并继续'}</Button></form>
            {mode === 'login' && <div className={s.notificationActions}><button className={s.recovery} onClick={() => { setFlow('recovery-code'); setEmailSuccess(''); setRecoverySuccess(false); reset.reset(); }}>使用恢复码重设密码</button>{options.data?.emailPasswordRecoveryEnabled && <button className={s.recovery} onClick={() => { setFlow('request-reset'); setEmailSuccess(''); setRecoverySuccess(false); requestReset.reset(); }}>通过邮件重设密码</button>}</div>}
        </>}
        <div className={s.loginDivider}/><p className={s.legal}>资料默认仅本人可见。模型处理会在单次面试中重新确认范围；拒绝处理仍可查看个人岗位和历史记录。</p></div></main></div>;
}
export default function App() {
    const location = useLocation();
    const isAccountAction = location.pathname.startsWith('/verify-email') || location.pathname.startsWith('/reset-password');
    const me = useQuery({ queryKey: ['me'], queryFn: api.me, retry: false, enabled: !isAccountAction });
    const client = useQueryClient();
    const [menu, setMenu] = useState(false);
    const [mobile, setMobile] = useState(() => window.matchMedia('(max-width: 760px)').matches);
    useEffect(() => {
        const media = window.matchMedia('(max-width: 760px)');
        const change = () => { setMobile(media.matches); if (!media.matches) setMenu(false); };
        media.addEventListener('change', change);
        return () => media.removeEventListener('change', change);
    }, []);
    useEffect(() => {
        if (!menu || !mobile) return;
        const previous = document.body.style.overflow;
        const previousFocus = document.activeElement as HTMLElement | null;
        document.querySelector<HTMLElement>('#primary-navigation a')?.focus();
        document.body.style.overflow = 'hidden';
        const close = (event: KeyboardEvent) => { if (event.key === 'Escape') setMenu(false); };
        document.addEventListener('keydown', close);
        return () => { document.body.style.overflow = previous; document.removeEventListener('keydown', close); previousFocus?.focus(); };
    }, [menu, mobile]);
    const [notifications, setNotifications] = useState(false);
    const isInterview = location.pathname.startsWith('/interviews');
    const logout = useMutation({ mutationFn: api.logout, onSuccess: () => { client.clear(); window.location.assign('/'); } });
    if (isAccountAction)
        return <Login />;
    if (me.isLoading)
        return <div className={s.loadingShell}><Loading text="正在确认账号会话…"/></div>;
    if (me.error) {
        if (me.error instanceof ApiError && me.error.status === 401)
            return <Login />;
        return <div className={s.loginContent}><div className={s.loginForm}><Brand /><Notice tone="error">无法连接业务服务。请确认 Go API 与 BFF 已启动。</Notice><ErrorNotice error={me.error}/><Button onClick={() => me.refetch()}>重新连接</Button></div></div>;
    }
    const title = navigation.find(([path]) => path === '/' ? location.pathname === '/' : location.pathname.startsWith(path))?.[1] ?? '工作台';
    return <div className={s.shell}>{menu && <button className={s.mobileBackdrop} aria-label="关闭导航" onClick={() => setMenu(false)} />}<aside id="primary-navigation" className={s.sidebar} data-open={menu} inert={mobile && !menu}><Brand /><div className={s.navCaption}>我的工作空间</div><nav className={s.nav} aria-label="主要导航">{navigation.map(([to, label, icon]) => <NavLink to={to} end={to === '/'} key={to} onClick={() => setMenu(false)}><Icon name={icon} size={18}/>{label}</NavLink>)}</nav><div className={s.footer}><div className={s.dev}><Icon name="lock" size={14}/>个人资料 · 默认仅自己可见</div>CareerLab · 开发预览<br />个人练习参考，非录取评价</div></aside><main className={s.main} inert={mobile && menu}><header className={s.topbar}><div className={s.crumb}><button aria-label="切换导航" aria-expanded={menu} aria-controls="primary-navigation" className={s.menu} onClick={() => setMenu(!menu)}>☰</button><span>CareerLab</span><span>/</span>{title}</div><div className={s.topactions}><button className={s.logout} aria-label="站内消息" onClick={() => setNotifications(!notifications)}><Icon name="bell" size={18}/></button><div className={s.account}><span>{me.data?.name}</span><div className={s.avatar}>{me.data?.name?.slice(0, 1) ?? 'C'}</div></div><button className={s.logout} aria-label="退出登录" onClick={() => logout.mutate()} disabled={logout.isPending}><Icon name="logout" size={16}/></button></div></header>{notifications && <Notifications close={()=>setNotifications(false)}/>}<div className={s.content}><RemoteBoundary key={isInterview ? 'interview' : 'workspace'} name={isInterview ? '面试模块' : '工作空间模块'}><Suspense fallback={<Loading text="正在载入独立应用模块…"/>}>{isInterview ? <Interview /> : <Workspace />}</Suspense></RemoteBoundary></div></main></div>;
}
