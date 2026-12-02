import React,{useEffect,useRef,useState} from 'react';
import {useMutation,useQueryClient} from '@tanstack/react-query';
import {userModelConfig,userModelConfigQuery,type ModelProviderID} from '@careerlab/api-client';
import {Badge,Button,ErrorNotice,Field,Loading,Notice,Panel} from '@careerlab/ui-web';
import useModelConfig from '../useModelConfig';
import s from '../workspace.module.css';

export default function ModelSettings(){
    const client=useQueryClient(),config=useModelConfig();
    const initialized=useRef(false);
    const [provider,setProvider]=useState<ModelProviderID|''>('');
    const [model,setModel]=useState(''),[apiKey,setApiKey]=useState(''),[saved,setSaved]=useState('');
    useEffect(()=>{
        if(!config.data||initialized.current)return;
        initialized.current=true;
        const next=config.data.providers.find(p=>p.id===config.data.provider)??config.data.providers[0];
        setProvider(next?.id??'');setModel(config.data.model||next?.defaultModel||'');
    },[config.data]);
    const save=useMutation({mutationFn:()=>userModelConfig.save({provider:provider as ModelProviderID,model:model.trim(),apiKey:apiKey.trim()}),onSuccess:result=>{
        setApiKey('');setSaved('AI 配置已保存。后续 AI 调用将使用你的 API Key；保存配置不代表已验证密钥余额、权限或模型质量。');
        client.setQueryData(userModelConfigQuery.queryKey,result);
    }});
    const remove=useMutation({mutationFn:userModelConfig.remove,onSuccess:result=>{
        setApiKey('');setSaved('已删除你的 API Key，AI 功能现已停用。已保存记录和手工功能仍可使用。');
        client.setQueryData(userModelConfigQuery.queryKey,result);
    }});
    const busy=save.isPending||remove.isPending;
    const destination=config.data?.providers.find(p=>p.id===provider);
    return <div id="ai-model" className={s.full}><Panel title="我的 AI 服务与 API Key">
        <p className={s.text}>CareerLab 的 AI 功能仅使用你在这里配置的个人 API Key，费用由所选服务商向你的账户计收。简历分析、岗位提取、面试生成与复盘会按你确认的范围发送给所选服务商。</p>
        <Notice>未配置个人 API Key 时，AI 功能不可用。密钥只用于服务端调用，不写入浏览器本地存储；页面仅显示脱敏提示，保存后输入框清空。</Notice>
        {config.isLoading?<Loading text="正在读取你的 AI 配置…"/>:config.error?<><ErrorNotice error={config.error}/><Button onClick={()=>void config.refetch()}>重试读取配置</Button><Button variant="danger" busy={remove.isPending} onClick={()=>{if(window.confirm('确认删除服务端为你保存的 API Key？已保存记录保留，AI 功能将停用。'))remove.mutate();}}>删除服务端保存的 API Key</Button></>:<>
            <p><Badge tone={config.data?.configured?'success':'warning'}>{config.data?.configured?'已配置个人 API Key':'尚未配置个人 API Key'}</Badge>{config.data?.configured&&<> · {config.data.providers.find(p=>p.id===config.data.provider)?.label??config.data.provider} · {config.data.model} · {config.data.keyHint}</>}</p>
            <form autoComplete="off" onSubmit={event=>{event.preventDefault();if(!busy&&provider&&model.trim()&&apiKey.trim())save.mutate();}}>
                <fieldset disabled={busy} style={{border:0,padding:0,margin:0,minWidth:0}}>
                    <Field label="服务商"><select value={provider} required onChange={event=>{const next=config.data?.providers.find(p=>p.id===event.target.value);setProvider(next?.id??'');setModel(next?.defaultModel??'');setApiKey('');setSaved('');save.reset();remove.reset();}}>{config.data?.providers.map(p=><option key={p.id} value={p.id}>{p.label}</option>)}</select></Field>
                    {destination&&<p className={s.compact}>调用地址：{destination.baseURL}</p>}
                    <Field label="模型名称" help="请填写你在该服务商账户中有权调用的模型。每次修改配置都须重新输入 API Key。"><input required maxLength={200} autoComplete="off" value={model} onChange={event=>{setModel(event.target.value);setSaved('');}} placeholder={destination?.defaultModel}/></Field>
                    <Field label="API Key" help="不会回显已保存密钥。更换服务商、模型或密钥时，请重新输入完整 API Key。"><input type="password" required autoComplete="new-password" spellCheck={false} maxLength={4096} value={apiKey} onChange={event=>{setApiKey(event.target.value);setSaved('');}} placeholder={config.data?.configured?'输入新的完整 API Key 以保存配置':'输入你的完整 API Key'}/></Field>
                    <Button type="submit" variant="primary" busy={save.isPending} disabled={!provider||!model.trim()||!apiKey.trim()}>保存我的 AI 配置</Button>
                </fieldset>
            </form>
            {config.data?.configured&&<div className={s.topspace}><Button variant="danger" busy={remove.isPending} disabled={busy} onClick={()=>{if(window.confirm('删除个人 API Key 后，AI 功能将停用，已保存记录保留。确认删除？'))remove.mutate();}}>删除 API Key 并停用 AI</Button></div>}
        </>}
        {saved&&<Notice>{saved}</Notice>}<ErrorNotice error={save.error||remove.error}/>
    </Panel></div>;
}
