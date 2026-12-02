import React from 'react';
import s from './ui.module.css';
export type IconName = 'home' | 'file' | 'target' | 'play' | 'history' | 'users' | 'settings' | 'arrow' | 'check' | 'alert' | 'code' | 'plus' | 'logout' | 'bell' | 'chevron' | 'lock' | 'grid';
const paths: Record<IconName, React.ReactNode> = { home: <><path d="m3 10 9-7 9 7v10H3Z"/><path d="M9 20v-7h6v7"/></>, file: <><path d="M6 3h8l4 4v14H6Z"/><path d="M14 3v5h5M9 12h6M9 16h6"/></>, target: <><circle cx="12" cy="12" r="8"/><circle cx="12" cy="12" r="4"/><path d="m12 12 8-8M17 3v4h4"/></>, play: <path d="m8 4 12 8-12 8Z"/>, history: <><path d="M3 10a9 9 0 1 1 2 8M3 4v6h6"/><path d="M12 7v6l4 2"/></>, users: <><circle cx="9" cy="8" r="3"/><path d="M3 21v-3c0-5 12-5 12 0v3M17 5c4 0 4 6 0 6M19 15c3 0 3 4 3 6"/></>, settings: <><path d="m9 3-1 3-3 1v4l-2 2 2 3 3 1 1 4h6l1-4 3-1 2-3-2-2V7l-3-1-1-3Z"/><circle cx="12" cy="12" r="3"/></>, arrow: <path d="M4 12h16m-6-6 6 6-6 6"/>, check: <path d="m5 12 4 4L19 6"/>, alert: <><path d="m12 3 10 18H2Z"/><path d="M12 9v5m0 3v1"/></>, code: <><path d="m7 7-5 5 5 5M17 7l5 5-5 5M14 3l-4 18"/></>, plus: <path d="M12 4v16M4 12h16"/>, logout: <><path d="M10 3H4v18h6M9 12h12m-5-5 5 5-5 5"/></>, bell: <><path d="M5 17h14l-2-3V9a5 5 0 0 0-10 0v5ZM9 21h6"/></>, chevron: <path d="m9 5 7 7-7 7"/>, lock: <><rect x="5" y="10" width="14" height="11" rx="2"/><path d="M8 10V7a4 4 0 0 1 8 0v3M12 14v3"/></>, grid: <><rect x="3" y="3" width="7" height="7" rx="1"/><rect x="14" y="3" width="7" height="7" rx="1"/><rect x="3" y="14" width="7" height="7" rx="1"/><rect x="14" y="14" width="7" height="7" rx="1"/></> };
export function Icon({ name, size = 20 }: {
    name: IconName;
    size?: number;
}) { return <svg className={s.icon} width={size} height={size} style={{ width: size, height: size }} viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">{paths[name]}</svg>; }
export function Button({ variant = 'default', busy = false, children, className = '', type, ...props }: React.ButtonHTMLAttributes<HTMLButtonElement> & {
    variant?: 'default' | 'primary' | 'danger' | 'quiet';
    busy?: boolean;
}) { return <button {...props} type={type ?? (props.onClick ? 'button' : 'submit')} disabled={props.disabled || busy} aria-busy={busy || undefined} className={`${s.button} ${variant === 'default' ? '' : s[variant]} ${className}`}>{busy && <span className={s.spinner}/>} {children}</button>; }
export function Panel({ children, title, className = '' }: {
    children: React.ReactNode;
    title?: string;
    className?: string;
}) { return <section className={`${s.panel} ${className}`}>{title && <h2>{title}</h2>}{children}</section>; }
export function PageHeader({ title, description, eyebrow = '', actions }: {
    title: string;
    description: string;
    eyebrow?: string;
    actions?: React.ReactNode;
}) { return <header className={s.pageHeader}><div>{eyebrow && <div className={s.eyebrow}>{eyebrow}</div>}<h1>{title}</h1><p>{description}</p></div>{actions && <div className={s.actions}>{actions}</div>}</header>; }
export function Field({ label, help, children }: {
    label: string;
    help?: string;
    children: React.ReactNode;
}) { return <label className={s.field}><span>{label}</span>{children}{help && <small>{help}</small>}</label>; }
export function Notice({ children, tone = 'info' }: {
    children: React.ReactNode;
    tone?: 'info' | 'warning' | 'error';
}) { return <div role={tone === 'error' ? 'alert' : 'status'} className={`${s.notice} ${tone === 'warning' ? s.warning : tone === 'error' ? s.error : ''}`}><Icon name={tone === 'error' ? 'alert' : tone === 'warning' ? 'alert' : 'lock'} size={16}/><div>{children}</div></div>; }
export function Empty({ title, children, action }: {
    title: string;
    children?: React.ReactNode;
    action?: React.ReactNode;
}) { return <div className={s.empty}><Icon name="file" size={28}/><strong>{title}</strong>{children && <p>{children}</p>}{action}</div>; }
export function Badge({ children, tone = 'neutral' }: {
    children: React.ReactNode;
    tone?: 'neutral' | 'success' | 'warning' | 'danger';
}) { return <span className={s.badge} data-tone={tone}>{children}</span>; }
export function Loading({ text = '正在读取已保存的记录…' }: {
    text?: string;
}) { return <div className={s.loading} role="status"><span className={s.spinner}/>{text}</div>; }
export function Checkbox({ children, ...props }: React.InputHTMLAttributes<HTMLInputElement>) { return <label className={s.check}><input type="checkbox" {...props}/><span>{children}</span></label>; }
export function ErrorNotice({ error }: {
    error: unknown;
}) { return error ? <Notice tone="error">{error instanceof Error ? error.message : typeof error === 'string' ? error : '请求失败，请重试。'}</Notice> : null; }
export function AIConfigNotice({configured,loading,error,onRetry}:{configured:boolean;loading?:boolean;error?:unknown;onRetry?:()=>void}) {
    if(error)return <Notice tone="error">暂时无法读取你的 AI 配置，AI 操作暂不可用。{onRetry&&<Button type="button" onClick={onRetry}>重试读取配置</Button>} <a href="/settings#ai-model">前往 AI 设置</a></Notice>;
    if(loading)return <Notice>正在确认你的 AI 配置…</Notice>;
    return configured?null:<Notice tone="warning">AI 功能使用你自己的 API Key。请先<a href="/settings#ai-model">前往设置配置服务商、模型与 API Key</a>；手工录入、确认和查看记录仍可使用。</Notice>;
}
