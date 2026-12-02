import assert from 'node:assert/strict';
import { test } from 'node:test';
import { api } from './index.ts';

test('paged list methods encode cursors and legacy interview lists still return a complete array', async (t) => {
  const originalFetch = globalThis.fetch;
  const requests = [];
  globalThis.fetch = async (input, init) => {
    requests.push({ input: String(input), init });
    return requests.length % 2 === 1
      ? Response.json({ items: [{ id: 'first' }], nextCursor: 'next / page' })
      : Response.json({ items: [{ id: 'second' }], nextCursor: '' });
  };
  t.after(() => { globalThis.fetch = originalFetch; });

  const page = await api.interviewPage('next / page', 2);
  assert.deepEqual(page.items.map((item) => item.id), ['first']);
  const firstQuery = new URL(requests[0].input, 'http://careerlab.test').searchParams;
  assert.equal(firstQuery.get('limit'), '2');
  assert.equal(firstQuery.get('cursor'), 'next / page');
  assert.equal(requests[0].init.credentials, 'include');

  requests.length = 0;
  const all = await api.interviews();
  assert.deepEqual(all.map((item) => item.id), ['first', 'second']);
  assert.equal(requests.length, 2);
});

test('growth list page methods use the shared bounded cursor contract', async (t) => {
  const originalFetch = globalThis.fetch;
  const requests = [];
  globalThis.fetch = async (input) => {
    requests.push(String(input));
    return Response.json({ items: [], nextCursor: '' });
  };
  t.after(() => { globalThis.fetch = originalFetch; });

  await api.resumePage('', 20);
  await api.jobPage('job cursor', 30);
  await api.taskPage('', 40);
  for (const [index, [resource, expected]] of [['resumes', '20'], ['jobs', '30'], ['tasks', '40']].entries()) {
    const query = new URL(requests[index], 'http://careerlab.test').searchParams;
    assert.equal(query.get('limit'), expected);
    assert.equal(query.has('cursor'), index === 1);
    assert.ok(requests[index].startsWith(`/api/v1/${resource}?`));
  }
  assert.equal(new URL(requests[1], 'http://careerlab.test').searchParams.get('cursor'), 'job cursor');
});

test('account email actions use the public auth routes and keep tokens in POST bodies', async (t) => {
  const originalFetch = globalThis.fetch;
  const requests = [];
  globalThis.fetch = async (input, init) => {
    requests.push({ url: String(input), init, body: init?.body ? JSON.parse(String(init.body)) : undefined });
    return Response.json({ status: 'OK', emailVerificationEnabled: true, emailPasswordRecoveryEnabled: true });
  };
  t.after(() => { globalThis.fetch = originalFetch; });

  assert.equal((await api.authOptions()).emailVerificationEnabled, true);
  await api.register('person@example.test', 'long-password-123', 'Person');
  await api.requestEmailVerification('person@example.test');
  await api.confirmEmailVerification('verification-secret');
  await api.requestPasswordReset('person@example.test');
  await api.resetPasswordWithEmail('reset-secret', 'new-long-password-123');

  assert.deepEqual(requests.map(({ url }) => new URL(url, 'http://careerlab.test').pathname), [
    '/api/v1/auth/options',
    '/api/v1/auth/register',
    '/api/v1/auth/email-verification/request',
    '/api/v1/auth/email-verification/confirm',
    '/api/v1/auth/password-reset/request',
    '/api/v1/auth/password-reset/confirm'
  ]);
  assert.deepEqual(requests[3].body, { token: 'verification-secret' });
  assert.deepEqual(requests[5].body, { token: 'reset-secret', password: 'new-long-password-123' });
  assert.equal(requests.every(({ init }) => init.credentials === 'include'), true);
});
