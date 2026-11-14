import assert from 'node:assert/strict';
import { spawn } from 'node:child_process';
import { once } from 'node:events';
import { mkdir, mkdtemp, writeFile } from 'node:fs/promises';
import { createServer } from 'node:net';
import { dirname, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { setTimeout as delay } from 'node:timers/promises';
import { randomUUID } from 'node:crypto';
import { acceptanceEnvironment, safeDiagnostic } from './acceptance-env.mjs';

// Real HTTP/process acceptance, using explicit MySQL/Redis test services. The supplied
// executable must be built from server/cmd/api. No model or Judge is called.
const root = resolve(dirname(fileURLToPath(import.meta.url)), '..');
const args = new Map();
for (let i = 2; i < process.argv.length; i += 2) args.set(process.argv[i], process.argv[i + 1]);
if (!args.get('--binary')) throw new Error('Usage: node scripts/accept-api.mjs --binary <api executable> [--work-dir <scratch directory>] [--output <result.json>]');
const binary = resolve(args.get('--binary'));
const scratch = resolve(args.get('--work-dir') ?? resolve(root, '.data', 'acceptance'));
await mkdir(scratch, { recursive: true });
const runDirectory = await mkdtemp(resolve(scratch, 'run-'));
const serviceEnvironment=acceptanceEnvironment();
const runId=randomUUID();
const aliceEmail=`alice-${runId}@acceptance.test`,bobEmail=`bob-${runId}@acceptance.test`;
const token = 'acceptance-service-token-for-local-process';
const origin = 'http://localhost:3001';
const checks = [];
let child, baseUrl, stderr = '';
const startedPids = [], stoppedPids = [];

async function freePort() {
  const reservation = createServer();
  reservation.listen(0, '127.0.0.1');
  await once(reservation, 'listening');
  const port = reservation.address().port;
  await new Promise((done, reject) => reservation.close(error => error ? reject(error) : done()));
  return port;
}

async function start() {
  const port = await freePort();
  baseUrl = `http://127.0.0.1:${port}/api/v1`;
  stderr = '';
  child = spawn(binary, [], {
    cwd: resolve(root, 'server'),
    env: { ...process.env, ...serviceEnvironment, GO_ADDR: `127.0.0.1:${port}`, SERVICE_TOKEN: token, ALLOWED_ORIGINS: origin },
    stdio: ['ignore', 'ignore', 'pipe'], windowsHide: true,
  });
  child.stderr.setEncoding('utf8');
  if (child.pid) startedPids.push(child.pid);
  child.stderr.on('data', chunk => { stderr = (stderr + chunk).slice(-16000); });
  let spawnError;
  child.on('error', error => { spawnError = error; });
  const deadline = Date.now() + 10000;
  while (Date.now() < deadline) {
    if (spawnError) throw spawnError;
    if (child.exitCode !== null || child.signalCode !== null) throw new Error(safeDiagnostic(`API exited before ready: ${stderr}`));
    try {
      const response = await fetch(`${baseUrl}/health`, { signal: AbortSignal.timeout(1000) });
      if (response.ok) return;
    } catch { /* bounded readiness retry */ }
    await delay(50);
  }
  throw new Error(safeDiagnostic(`API readiness timed out: ${stderr}`));
}

async function stop() {
  const current = child;
  child = undefined;
  if (!current || current.exitCode !== null || current.signalCode !== null) return;
  const closed = once(current, 'close');
  current.kill('SIGTERM');
  await Promise.race([closed, delay(3000)]);
  if (current.exitCode === null && current.signalCode === null) {
    current.kill('SIGKILL');
    await Promise.race([closed, delay(3000)]);
  }
  assert.ok(current.exitCode !== null || current.signalCode !== null, 'acceptance API process did not exit');
  if (current.pid) stoppedPids.push(current.pid);
}

async function request(method, path, body, cookie, { status = 200, internal = false, requestOrigin = origin } = {}) {
  const headers = { 'Content-Type': 'application/json' };
  if (cookie) headers.Cookie = cookie;
  if (internal) headers['X-Service-Token'] = token;
  if (!['GET', 'HEAD'].includes(method)) headers.Origin = requestOrigin;
  const response = await fetch(`${baseUrl}${path}`, { method, headers, body: body === undefined ? undefined : JSON.stringify(body), signal: AbortSignal.timeout(5000) });
  const text = await response.text();
  let json;
  try { json = JSON.parse(text); } catch { throw new Error(`${method} ${path}: expected JSON, got ${text.slice(0, 160)}`); }
  assert.equal(response.status, status, `${method} ${path}: ${text}`);
  return { json, response };
}

async function register(email) {
  const { json, response } = await request('POST', '/auth/register', { email, password: 'acceptance-only-password-123', name: '本地验收账号' }, undefined, { status: 201 });
  const setCookie = response.headers.get('set-cookie');
  assert.match(setCookie, /HttpOnly/i);
  assert.match(setCookie, /SameSite=Lax/i);
  assert.equal(json.user.email, email);
  assert.equal(json.user.hash, undefined);
  return setCookie.split(';')[0];
}

function mark(name) { checks.push({ name, status: 'passed' }); process.stdout.write(`PASS ${name}\n`); }

let failure;
try {
  await start();
  const health = (await request('GET', '/health')).json;
  assert.equal(health.storage, 'mysql');
  assert.equal(health.databaseAvailable, true);
  assert.equal(health.redisAvailable, true);
  assert.equal(health.modelConfigured, false);
  assert.equal(health.judgeConfigured, false);
  const alice = await register(aliceEmail);
  const bob = await register(bobEmail);
  assert.equal((await request('GET', '/me', undefined, alice)).json.user.email, aliceEmail);
  mark('registration, protected cookies, session identity, honest health capabilities');

  const resume = (await request('POST', '/resumes', { name: '验收简历', text: '我负责订单事务与重复消费测试。', consent: true }, alice)).json;
  const analysisContext=(await request('GET',`/internal/resumes/${resume.id}/analysis-context`,undefined,alice,{internal:true})).json;
  assert.equal(analysisContext.resume.hash,resume.hash);
  const analysis={requestId:`analysis-${runId}`,sourceHash:resume.hash,model:'explicit-api-fixture',promptVersion:'resume-analysis-v1',parameterHash:'a'.repeat(64),claims:[{id:'fixture-claim-1',quote:resume.text,anchor:'段落1',project:'订单事务',skills:['事务','测试'],responsibility:'负责订单事务与重复消费测试',outcome:'原文未提供量化依据',followUpDirections:['如何验证重复消费'],uncertainty:'角色范围待用户补充'}]};
  await request('POST',`/internal/resumes/${resume.id}/analysis`,{...analysis,claims:[{...analysis.claims[0],quote:'原文没有的夸大成果'}]},alice,{status:400,internal:true});
  const analyzed=(await request('POST',`/internal/resumes/${resume.id}/analysis`,analysis,alice,{internal:true})).json;
  assert.equal(analyzed.requiresConfirmation,true);assert.equal(analyzed.resume.claims.length,0);assert.equal(analyzed.resume.text,resume.text);
  assert.equal((await request('POST',`/internal/resumes/${resume.id}/analysis`,analysis,alice,{internal:true})).json.replayed,true);
  await request('POST', `/resumes/${resume.id}/confirm`, { claims: [{ text: '负责订单事务与重复消费测试', anchor: '段落1' }] }, alice);
  let job = (await request('POST', '/jobs', { title: 'Go 后端开发', company: '用户自行填写', jd: '掌握事务与幂等\n能够编写回滚测试', status: 'INTERESTED',deadline:'2026-12-31' }, alice)).json;
  assert.equal(job.deadline,'2026-12-31');assert.equal(job.stateVersion,1);
  const proposed=(await request('POST',`/jobs/${job.id}/requirements/propose`,{},alice)).json;assert.equal(proposed.method,'LINE_EXTRACTION');assert.equal(proposed.requiresConfirmation,true);
  await request('POST',`/jobs/${job.id}/requirements/confirm`,{expectedStateVersion:job.stateVersion,requirements:[{text:'伪造要求',quote:'原文不存在',category:'SKILL'}]},alice,{status:400});
  job=(await request('POST',`/jobs/${job.id}/requirements/confirm`,{expectedStateVersion:job.stateVersion,requirements:proposed.requirements},alice)).json;
  const beforeStatus=job.stateVersion;
  job=(await request('PATCH',`/jobs/${job.id}/status`,{expectedStateVersion:beforeStatus,status:'PREPARING'},alice)).json;
  await request('PATCH',`/jobs/${job.id}/status`,{expectedStateVersion:beforeStatus,status:'APPLIED'},alice,{status:409});
  const secondJob=(await request('POST',`/jobs/${job.id}/versions`,{title:'Go 后端开发 v2',jd:'掌握事务、测试与可观测性',status:'INTERESTED',deadline:null},alice)).json;
  assert.equal(secondJob.documentId,job.documentId);assert.equal(secondJob.version,2);assert.equal((await request('GET',`/jobs/${job.id}`,undefined,alice)).json.jd,job.jd);
  let interview = (await request('POST', '/interviews', { resumeVersionId: resume.id, jobId: job.id, consent: true, codingEnabled: true, questionCount: 3 }, alice)).json;
  const path = `/interviews/${interview.id}`;
  await request('POST',`/jobs/${job.id}/requirements/confirm`,{expectedStateVersion:job.stateVersion,requirements:proposed.requirements},alice,{status:409});
  await request('GET', path, undefined, bob, { status: 404 });
  await request('GET', `${path}/submissions`, undefined, bob, { status: 404 });
  await request('GET', path, undefined, undefined, { status: 401 });
  await request('POST', '/jobs', { title: '拒绝跨站请求' }, alice, { status: 403, requestOrigin: 'https://unapproved.example' });
  assert.deepEqual((await request('GET', '/resumes', undefined, bob)).json.items, []);
  mark('exact-quote analysis proposals and replay, explicit claims, immutable JD versions and requirements, optimistic stage updates, private ownership and Origin rejection');

  await request('POST',`${path}/start`,{requestId:'unconfirmed-plan-start',expectedVersion:interview.version},alice,{status:409});
  const planContext=(await request('GET',`/internal/interviews/${interview.id}/plan-context`,undefined,alice,{internal:true})).json;
  const planInput={requestId:`plan-${runId}`,expectedVersion:interview.version,inputPlanHash:interview.plan.hash,model:'explicit-api-fixture',promptVersion:'plan-fixture-v1',parameterHash:'b'.repeat(64),targets:interview.plan.slots.map(slot=>({slotId:slot.id,stage:slot.stage,target:`验收目标：${slot.target}`,evidenceIds:[resume.id]}))};
  assert.ok(planContext.allowedEvidenceIds.includes(resume.id));
  await request('POST',`/internal/interviews/${interview.id}/plan`,{...planInput,targets:planInput.targets.map((t,n)=>n? t:{...t,evidenceIds:['unauthorized-evidence']})},alice,{status:400,internal:true});
  interview=(await request('POST',`/internal/interviews/${interview.id}/plan`,planInput,alice,{internal:true})).json.interview;
  assert.equal((await request('POST',`/internal/interviews/${interview.id}/plan`,planInput,alice,{internal:true})).json.replayed,true);
  assert.deepEqual(interview.plan.stageWeights,planContext.interview.plan.stageWeights);
  interview=(await request('POST',`${path}/plan/confirm`,{expectedVersion:interview.version,planHash:interview.plan.hash},alice)).json;
  assert.ok(interview.plan.confirmedAt);
  await request('POST',`/internal/interviews/${interview.id}/plan`,{...planInput,requestId:`plan-frozen-${runId}`,expectedVersion:interview.version,inputPlanHash:interview.plan.hash},alice,{status:409,internal:true});
  mark('unconfirmed plan blocks start, authorized target-only planning and replay, explicit plan confirmation freezes slots, weights and versions');

  const startInput = { requestId: 'acceptance-start-request-001', expectedVersion: interview.version };
  const started = (await request('POST', `${path}/start`, startInput, alice)).json;
  const replay = (await request('POST', `${path}/start`, startInput, alice)).json;
  assert.equal(replay.run.id, started.run.id);
  assert.equal(replay.replayed, true);
  const questionInput = { question: '事务中如何避免重复消费？', stage: 'FOUNDATION', kind: 'MAIN', evidenceIds: [resume.id] };
  await request('POST', `${path}/runs/${started.run.id}/result`, questionInput, alice, { status: 403 });
  const committed = (await request('POST', `${path}/runs/${started.run.id}/result`, questionInput, alice, { internal: true })).json;
  assert.equal(committed.persisted, true);
  interview = committed.interview;
  let blocker = (await request('POST', '/interviews', { consent: true, codingEnabled: false, questionCount: 3 }, alice)).json;
  blocker=(await request('POST',`/interviews/${blocker.id}/plan/confirm`,{expectedVersion:blocker.version,planHash:blocker.plan.hash},alice)).json;
  const blockingRun = (await request('POST', `/interviews/${blocker.id}/start`, { requestId: 'acceptance-blocking-start-001', expectedVersion: blocker.version }, alice)).json.run;
  const turnInput = { requestId: 'acceptance-answer-request-001', expectedVersion: interview.version, intent: 'ANSWER', text: '使用同一事务内的唯一约束保证幂等。' };
  const answered = (await request('POST', `${path}/turns`, turnInput, alice)).json;
  assert.equal(answered.turnPersisted, true);
  assert.equal(answered.run, null);
  assert.equal(answered.generationError.code, 'RUN_IN_PROGRESS');
  await request('POST', `${path}/turns`, turnInput, alice);
  await request('POST', `${path}/turns`, { ...turnInput, text: '更换内容' }, alice, { status: 409 });
  assert.equal((await request('GET', path, undefined, alice)).json.turns.length, 1);
  await request('POST', `/interviews/${blocker.id}/runs/${blockingRun.id}/failure`, { code: 'MODEL_NOT_CONFIGURED' }, alice, { internal: true });
  const recoveredRun = (await request('POST', `${path}/start`, { requestId: 'acceptance-recovery-request-001', expectedVersion: answered.interview.version }, alice)).json.run;
  await request('POST', `${path}/runs/${recoveredRun.id}/failure`, { code: 'MODEL_NOT_CONFIGURED' }, alice, { internal: true });
  interview = (await request('GET', path, undefined, alice)).json;
  assert.equal(interview.turns[0].text, turnInput.text);
  mark('service identity, idempotent run and answer, changed-request rejection, saved answer survives generation contention and model failure');

  await request('POST', `/resumes/${resume.id}/confirm`, { claims: [{ text: '不可重写历史', anchor: '段落1' }] }, alice, { status: 409 });
  const next = (await request('POST', `${path}/start`, { requestId: 'acceptance-next-request-001', expectedVersion: interview.version }, alice)).json;
  await request('POST', `/resumes/${resume.id}/consent`, { consent: false }, alice);
  await request('GET', `/internal/interviews/${interview.id}/context`, undefined, alice, { status: 403, internal: true });
  await request('POST', `${path}/runs/${next.run.id}/result`, questionInput, alice, { status: 409, internal: true });
  interview = (await request('GET', path, undefined, alice)).json;
  assert.equal(interview.runs[next.run.id].status, 'CANCELLED');
  await request('POST', `/resumes/${resume.id}/consent`, { consent: true }, alice);
  mark('historical claims frozen, consent withdrawal cancels run and blocks context and stale results');

  interview = (await request('POST', `${path}/control`, { action: 'CODING', expectedVersion: interview.version }, alice)).json;
  const problem = (await request('GET', `/problems/${interview.problemId}?version=${encodeURIComponent(interview.problemVersion)}`, undefined, alice)).json;
  assert.equal(problem.version, interview.problemVersion);
  assert.ok(problem.templates.GO && problem.templates.JAVASCRIPT);
  const submissionPath = `${path}/submissions/acceptance-submission-${runId}`;
  const submissionInput = { requestId: 'acceptance-code-request-001', kind: 'FORMAL', language: 'JAVASCRIPT', code: "throw new Error('this code must never execute');", expectedVersion: interview.version };
  const submission = (await request('POST', submissionPath, submissionInput, alice, { status: 201 })).json;
  assert.equal(submission.attempts[0].status, 'SYSTEM_ERROR');
  assert.equal(submission.attempts[0].errorCode, 'JUDGE_NOT_CONFIGURED');
  assert.equal((await request('POST', submissionPath, submissionInput, alice)).json.attempts.length, 1);
  await request('POST', submissionPath, { ...submissionInput, requestId: 'acceptance-code-request-002', code: 'different code' }, alice, { status: 409 });
  interview = (await request('PUT', `${path}/complexity`, { time: 'O(n)', space: 'O(n)', explanation: '哈希集合保存输入；这是用户论证，并非运行测量。', expectedVersion: interview.version }, alice)).json;
  await request('POST', `${path}/control`, { action: 'FINISH', expectedVersion: interview.version }, alice, { status: 409 });
  interview = (await request('POST', `${path}/control`, { action: 'FINISH', expectedVersion: interview.version, selectedSubmissionId: submission.id, selectedAttemptId: submission.attempts[0].id }, alice)).json;
  const report = (await request('POST', `${path}/report`, {}, alice)).json;
  assert.equal(report.status, 'PENDING_EVIDENCE');
  assert.equal(report.totalScore, null);
  assert.equal(report.selectedAttemptId, submission.attempts[0].id);
  mark('fixed original problem, immutable code snapshot, unconfigured Judge error, complexity and explicit unscored report selection');

  const task = (await request('POST', '/tasks', { text: '补充事务回滚测试', interviewId: interview.id }, alice, { status: 201 })).json;
  await request('POST', `/tasks/${task.id}`, { done: true, expectedVersion: task.version }, alice);
  await request('POST', `/tasks/${task.id}`, { done: false, expectedVersion: task.version }, alice, { status: 409 });
  await request('POST', `/tasks/${task.id}`, { done: true }, bob, { status: 404 });
  assert.deepEqual((await request('GET', '/tasks', undefined, bob)).json.items, []);
  mark('user-confirmed task ownership and stale version rejection');

  await request('DELETE', `/resumes/${resume.id}`, undefined, alice);
  const redacted = (await request('GET', path, undefined, alice)).json;
  assert.equal(redacted.questions[0].text, '来源已删除，相关问题内容已遮蔽');
  assert.equal(redacted.turns[0].text, turnInput.text);
  await stop();
  await start();
  const restored = (await request('GET', path, undefined, alice)).json;
  assert.equal(restored.status, 'COMPLETED');
  assert.equal(restored.selectedSubmissionId, submission.id);
  assert.equal((await request('GET', `${path}/submissions`, undefined, alice)).json.items[0].code, submissionInput.code);
  assert.equal((await request('GET', '/tasks', undefined, alice)).json.items[0].done, true);
  assert.equal((await request('GET', '/reports', undefined, alice)).json.items[0].totalScore, null);
  assert.deepEqual((await request('GET', '/resumes', undefined, alice)).json.items, []);
  const redactedReport=(await request('GET',`/reports/${report.id}`,undefined,alice)).json;
  assert.equal(redactedReport.sourceRedacted,true);
  assert.equal(redactedReport.totalScore,null);
  assert.equal(redactedReport.archives[0].evaluation,undefined);
  await request('POST', '/auth/logout', {}, alice);
  await request('GET', '/me', undefined, alice, { status: 401 });
  const login = await request('POST', '/auth/login', { email: aliceEmail.toUpperCase(), password: 'acceptance-only-password-123' });
  const renewed = login.response.headers.get('set-cookie').split(';')[0];
  assert.equal((await request('GET', '/me', undefined, renewed)).json.user.email, aliceEmail);
  mark('source deletion redaction, saved answers retained, process restart persistence and logout revocation');

  const deletion={expectedVersion:restored.version,confirm:true};
  await request('DELETE',path,deletion,bob,{status:404});
  await request('DELETE',path,{expectedVersion:restored.version},renewed,{status:400});
  await request('DELETE',path,{...deletion,expectedVersion:restored.version-1},renewed,{status:409});
  assert.equal((await request('DELETE',path,deletion,renewed)).json.onlineTextCleared,true);
  await request('DELETE',path,deletion,renewed);
  await request('GET',path,undefined,renewed,{status:404});
  await request('GET',`${path}/submissions`,undefined,renewed,{status:404});
  await request('GET',`/reports/${report.id}`,undefined,renewed,{status:404});
  await request('GET',`/internal/interviews/${interview.id}/context`,undefined,renewed,{status:404,internal:true});
  await request('POST',`${path}/runs/${next.run.id}/result`,questionInput,renewed,{status:404,internal:true});
  assert.equal((await request('GET','/interviews',undefined,renewed)).json.items.some(item=>item.id===interview.id),false);
  assert.equal((await request('GET','/reports',undefined,renewed)).json.items.some(item=>item.interviewId===interview.id),false);
  assert.equal((await request('GET','/tasks',undefined,renewed)).json.items.some(item=>item.id===task.id),false);
  mark('explicit versioned interview deletion, idempotent receipt, cascade invisibility and late generation rejection');

  const lastLogin=await request('POST','/auth/login',{email:aliceEmail,password:'acceptance-only-password-123'});
  const lastCookie=lastLogin.response.headers.get('set-cookie').split(';')[0];
  await request('POST','/memory',{requestId:randomUUID(),category:'PREFERENCE',content:'账号删除验收的私人偏好',confirmed:true},renewed);
  const otherMemory=(await request('POST','/memory',{requestId:randomUUID(),category:'PREFERENCE',content:'另一用户独立保留的偏好',confirmed:true},bob)).json;
  const starts=Date.now()+3600000;
  let practice=(await request('POST','/practices',{requestId:randomUUID(),title:'账号删除验收的私人活动',startsAt:new Date(starts).toISOString(),endsAt:new Date(starts+3600000).toISOString(),registrationDeadline:new Date(starts-1800000).toISOString(),capacity:2,visibility:'PUBLIC',meetingUrl:'https://example.test/private-room'},renewed)).json;
  practice=(await request('POST',`/practices/${practice.id}/publish`,{requestId:randomUUID(),expectedVersion:practice.version},renewed)).json;
  await request('POST',`/practices/${practice.id}/register`,{requestId:randomUUID()},bob);
  await request('DELETE','/account',{password:'acceptance-only-password-123'},renewed,{status:400});
  await request('DELETE','/account',{password:'incorrect-password',confirmation:'DELETE'},renewed,{status:401});
  await request('GET','/me',undefined,lastCookie);
  assert.equal((await request('DELETE','/account',{password:'acceptance-only-password-123',confirmation:'DELETE'},renewed)).json.status,'DELETED');
  for(const oldCookie of [renewed,lastCookie])await request('GET','/me',undefined,oldCookie,{status:401});
  await request('POST','/auth/login',{email:aliceEmail,password:'acceptance-only-password-123'},undefined,{status:401});
  await request('POST','/memory',{requestId:randomUUID(),category:'PREFERENCE',content:'禁止迟到内容',confirmed:true},lastCookie,{status:401});
  const cancelled=(await request('GET',`/practices/${practice.id}`,undefined,bob)).json;
  assert.equal(cancelled.status,'CANCELLED');assert.equal(cancelled.meetingUrl,'');assert.notEqual(cancelled.title,practice.title);
  assert.equal((await request('GET','/memory',undefined,bob)).json.items.find(item=>item.id===otherMemory.id).content,otherMemory.content);
  await stop();await start();
  await request('GET','/me',undefined,lastCookie,{status:401});
  await request('GET','/me',undefined,bob);
  await request('POST','/auth/logout',{},bob);
  mark('fresh-password account deletion, all-session revocation, personal module cascade, other participant preservation and restart persistence');
} catch (error) {
  failure = error;
} finally {
  try { await stop(); } catch (error) { failure ??= error; }
}

const result = { status: failure ? 'failed' : 'passed', completedAt: new Date().toISOString(), storage:'mysql',redis:true,checks, checkCount: checks.length, processStopped: startedPids.every(pid => stoppedPids.includes(pid)), processCount: startedPids.length, scope: 'Real local Go HTTP process; real MySQL and isolated Redis test database; no model or Judge configured; no browser.', ...(failure ? { error: safeDiagnostic(failure.stack ?? failure), apiLog: safeDiagnostic(stderr) } : {}) };
if (args.get('--output')) {
  const output = resolve(args.get('--output'));
  await mkdir(dirname(output), { recursive: true });
  await writeFile(output, `${JSON.stringify(result, null, 2)}\n`);
}
if (failure) throw new Error(safeDiagnostic(failure.stack??failure));
process.stdout.write(`PASS ${checks.length} acceptance groups; API process stopped.\n`);


