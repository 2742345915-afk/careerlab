import { useEffect, useRef, useState } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { post, request, Interview, Transition } from '@careerlab/api-client';
import { consumeSSE, StreamEvent } from '@careerlab/stream-client';
interface PendingRequest {
    requestId: string;
    controller: AbortController;
}
/** A request is locked before saving an answer; cancellation keeps its original id. */
export function useGeneration(id: string) {
    const client = useQueryClient();
    const [busy, setBusy] = useState(false);
    const [stopping, setStopping] = useState(false);
    const [error, setError] = useState('');
    const [streamText, setStreamText] = useState('');
    const [stage, setStage] = useState('');
    const active = useRef<PendingRequest | null>(null);
    const mounted = useRef(true);
    const scope = useRef({ id });
    if (scope.current.id !== id) scope.current = { id };
    const currentScope = scope.current;
    const isCurrentScope = () => mounted.current && scope.current === currentScope;
    useEffect(() => {
        mounted.current = true;
        setBusy(false);setStopping(false);setError('');setStreamText('');setStage('');
        return () => {
            mounted.current = false;
            const pending = active.current;
            if (pending) {
                void post(`/interviews/${id}/control`, { action: 'CANCEL', requestId: pending.requestId })
                    .catch(() => { })
                    .finally(() => pending.controller.abort());
                active.current = null;
            }
        };
    }, [id]);
    async function refresh() {
        await client.invalidateQueries({ queryKey: ['interview', id] });
        await client.invalidateQueries({ queryKey: ['interviews'] });
    }
    function begin(requestId: string, initialStage: string): PendingRequest {
        if (active.current)
            throw new Error('本页已有任务，请等待或停止。');
        const pending = { requestId, controller: new AbortController() };
        active.current = pending;
        setBusy(true);
        setError('');
        setStreamText('');
        setStage(initialStage);
        return pending;
    }
    async function finish(pending: PendingRequest) {
        if (active.current === pending) {
            active.current = null;
            if (isCurrentScope())
                setBusy(false);
        }
        await refresh();
    }
    function captureError(e: unknown, pending: PendingRequest) {
        if (isCurrentScope() && active.current === pending && !pending.controller.signal.aborted){
            setStreamText('');
            setError(e instanceof Error ? e.message : '请求中断，请检查服务器保存状态。');
        }
    }
    async function stream(pending: PendingRequest, expectedVersion: number, runId?: string) {
        if (pending.controller.signal.aborted || !isCurrentScope() || active.current !== pending)
            return;
        setStage('正在生成');
        let terminal = false;
        const response = await fetch(`/api/v1/interviews/${encodeURIComponent(id)}/generate`, {
            method: 'POST', credentials: 'include', headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ requestId: pending.requestId, expectedVersion, ...(runId ? { runId } : {}) }),
            signal: pending.controller.signal
        });
        if (!response.ok) {
            let message = '生成服务请求失败';
            try {
                const body = await response.json();
                message = body?.error?.message ?? message;
            }
            catch { }
            throw new Error(message);
        }
        if (!response.body)
            throw new Error('生成服务没有返回事件流');
        let draft='',batch:ReturnType<typeof setTimeout>|undefined;
        const clearBatch=()=>{if(batch)clearTimeout(batch);batch=undefined;};
        const flush=()=>{clearBatch();if(draft&&isCurrentScope()&&active.current===pending){const text=draft;setStreamText(current=>current+text);}draft='';};
        try{
        await consumeSSE(response.body, (event: StreamEvent) => {
            if (!isCurrentScope() || active.current !== pending)
                return;
            if (event.interviewId !== id)
                throw new Error('生成事件与当前面试不匹配');
            if (runId && event.runId !== runId)
                throw new Error('生成事件与当前任务不匹配');
            if (event.event === 'stage')
                setStage(event.stage ?? '处理中');
            if (event.event === 'delta'){
                if(event.reset===true){clearBatch();draft='';setStreamText('');}
                if(event.text){draft+=event.text;if(!batch)batch=setTimeout(flush,33);}
            }
            if(event.event==='question')flush();
            if (event.event === 'done') {
                flush();
                terminal = true;
                setStage(event.persisted ? '已保存' : '完成');
            }
            if (event.event === 'error') {
                clearBatch();draft='';setStreamText('');
                terminal = true;
                setError(event.message ?? '生成失败');
            }
        });
        }finally{clearBatch();draft='';}
        if (!terminal && !pending.controller.signal.aborted)
            throw new Error('事件流中断，请刷新查看服务器已保存的稳定状态。');
    }
    async function generate({ requestId, expectedVersion, runId }: {
        requestId: string;
        expectedVersion: number;
        runId?: string;
    }) {
        const pending = begin(requestId, '正在连接');
        try {
            await stream(pending, expectedVersion, runId);
        }
        catch (e) {
            captureError(e, pending);
        }
        finally {
            await finish(pending);
        }
    }
    async function stop(restoredRequestId?: string) {
        const pending = active.current;
        const requestId = pending?.requestId ?? restoredRequestId;
        if (!requestId || stopping)
            return;
        setStopping(true);
        try {
            const saved = await post<Interview>(`/interviews/${id}/control`, { action: 'CANCEL', requestId });
            client.setQueryData(['interview', id], saved);
            if (pending) {
                pending.controller.abort();
                if (active.current === pending)
                    active.current = null;
            }
            if (isCurrentScope() && !active.current) {
                setBusy(false);
                setStage('已停止');
                setStreamText('');
            }
        }
        catch (e) {
            if (isCurrentScope())
                setError(e instanceof Error ? e.message : '取消未获确认，任务可能仍在运行。');
        }
        finally {
            if (isCurrentScope())
                setStopping(false);
            await refresh();
        }
    }
    async function start(expectedVersion: number) {
        await generate({ requestId: crypto.randomUUID(), expectedVersion });
    }
    async function answer(intent: 'ANSWER' | 'SKIP', text: string, expectedVersion: number, allowGeneration = true) {
        const pending = begin(crypto.randomUUID(), '正在保存回答');
        let persisted = false;
        try {
            const transition = await request<Transition>(`/interviews/${encodeURIComponent(id)}/turns`, {
                method: 'POST', body: JSON.stringify({ requestId: pending.requestId, expectedVersion, intent, text }),
                signal: pending.controller.signal
            });
            persisted = true;
            client.setQueryData(['interview', id], transition.interview);
            if (transition.generationError && isCurrentScope() && active.current === pending)
                setError(transition.generationError.message);
            if (transition.run) {
                if (allowGeneration) await stream(pending, transition.interview.version, transition.run.id);
                else {
                    const saved=await post<Interview>(`/interviews/${id}/control`,{action:'CANCEL',requestId:pending.requestId});
                    client.setQueryData(['interview',id],saved);
                    if(isCurrentScope()&&active.current===pending){
                        setStage('回答已保存');setError('回答已保存，尚未调用 AI。请在设置中配置你自己的 API Key，再手动生成下一题。');
                    }
                }
            }
        }
        catch (e) {
            captureError(e, pending);
            if (!persisted && !pending.controller.signal.aborted)
                throw e;
        }
        finally {
            await finish(pending);
        }
        return persisted;
    }
    return { busy, stopping, error, streamText, stage, generate, start, answer, stop, setError };
}
