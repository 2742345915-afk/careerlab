import React, { useState } from 'react';
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { Link } from 'react-router-dom';
import { api, request } from '@careerlab/api-client';
import { PageHeader, Panel, Notice, Badge, ErrorNotice, Field, Button } from '@careerlab/ui-web';
import s from '../workspace.module.css';
import ModelSettings from './ModelSettings';

function RecoveryCodeSettings() {
  const [password, setPassword] = useState('');
  const [confirmRotate, setConfirmRotate] = useState(false);
  const [code, setCode] = useState('');
  const issue = useMutation({ mutationFn: async () => { const issued = await api.issueRecoveryCode(password); setCode(issued.recoveryCode); }, onSuccess: () => { setPassword(''); setConfirmRotate(false); } });
  return <Panel title="账号恢复码">
    <p className={s.text}>恢复码由你自行保存，有效期 30 天。系统只保留其摘要，不通过邮件发送；忘记密码时需使用邮箱、恢复码和新密码。</p>
    <Notice tone="warning">生成新码会立即使上一个恢复码失效。恢复码仅在生成后显示一次，请保存到安全位置；如果没有保存且仍可登录，可重新生成。</Notice>
    <form onSubmit={event => { event.preventDefault(); issue.mutate(); }}>
      <Field label="当前密码"><input type="password" autoComplete="current-password" required maxLength={256} value={password} onChange={event => setPassword(event.target.value)}/></Field>
      <label className={s.text}><input type="checkbox" checked={confirmRotate} onChange={event => setConfirmRotate(event.target.checked)}/> 我理解这会替换当前恢复码。</label>
      <div className={s.topspace}><Button type="submit" variant="primary" busy={issue.isPending} disabled={!password || !confirmRotate || issue.isPending}>生成或替换恢复码</Button></div>
      <ErrorNotice error={issue.error}/>
    </form>
    {code && <><Field label="本次恢复码"><textarea rows={3} readOnly value={code} onFocus={event => event.currentTarget.select()}/></Field><Notice>此明文只在当前设置页面内存中显示。离开页面后无法再次读取。</Notice><Button onClick={() => setCode('')}>我已保存，隐藏恢复码</Button></>}
  </Panel>;
}

function DeleteAccount() {
  const client=useQueryClient();
  const [password,setPassword]=useState('');
  const [confirmation,setConfirmation]=useState('');
  const remove=useMutation({mutationFn:()=>request('/account',{method:'DELETE',body:JSON.stringify({password,confirmation})}),onSuccess:async()=>{
    setPassword('');
    await client.cancelQueries();
    client.clear();
    try{for(let index=sessionStorage.length-1;index>=0;index--){const key=sessionStorage.key(index);if(key?.startsWith('careerlab-'))sessionStorage.removeItem(key);}}catch{/* Browser storage may be unavailable. */}
    window.location.assign('/');
  }});
  return <Panel title="永久删除账号"><p className={s.text}>删除账号会撤销全部登录和共享，清除私人资料、岗位记录、面试题答、代码、报告、Memory、关联待办及个人共练内容。已发布的公共资料按登记授权处理，保留必要的匿名审核记录。</p><Notice tone="warning">此操作不可撤销。已发送给外部模型、其他人或用户设备的副本无法远程追回。</Notice><form onSubmit={event=>{event.preventDefault();remove.mutate();}}><Field label="当前密码"><input type="password" autoComplete="current-password" required maxLength={256} value={password} onChange={event=>setPassword(event.target.value)}/></Field><Field label="输入 DELETE 确认永久删除"><input autoComplete="off" spellCheck={false} required value={confirmation} onChange={event=>setConfirmation(event.target.value)}/></Field><Button type="submit" variant="danger" busy={remove.isPending} disabled={!password||confirmation!=='DELETE'||remove.isPending}>永久删除我的账号与私人内容</Button><ErrorNotice error={remove.error}/></form></Panel>;
}

export default function Preferences() {
  const user=useQuery({queryKey:['me'],queryFn:api.me});
  return <><PageHeader title="设置与隐私" description="明确本次处理范围，保留撤回、删除与选择的权利。"/><div className={s.grid}>
    <ModelSettings/>
    <Panel title="我的账号"><p className={s.text}><strong>{user.data?.name??'—'}</strong><br/>{user.data?.email??'—'}</p><Badge>本机受控开发环境</Badge><ErrorNotice error={user.error}/><Notice tone="warning">邮箱验证尚未配置。密码恢复使用上方的自持恢复码；恢复码遗失后无法自助找回。请勿使用学校统一认证密码，也不要将此开发环境作为公开账号服务。</Notice></Panel>
    <RecoveryCodeSettings/>
    <Panel title="资料与处理授权"><p className={s.text}>每次配置面试时，都会重新选择资料版本和处理用途。原始资料默认仅本人可见。</p><Link className={s.link} to="/resumes">管理资料版本与删除 →</Link><Notice>删除资料会立即阻断新的读取。已经发送给模型或展示给他人的内容，不能承诺远程追回。</Notice></Panel>
    <Panel title="长期偏好 Memory"><p className={s.text}>查看待确认建议，明确确认目标或练习偏好。本人可以修改、忽略或删除；来源撤回后不再用于模型上下文。</p><Link className={s.link} to="/settings/memory">管理长期目标与 Memory →</Link></Panel>
    <Panel title="本次交付的处理边界"><p className={s.text}>本地开发版本不上传录音，不采集学校密码，不自动投递，不连接未经授权的面经抓取器。</p><p className={s.text}>模型和判题设施未配置时，会返回明确错误并保留你已保存的记录。</p></Panel>
    <DeleteAccount/>
  </div></>;
}
