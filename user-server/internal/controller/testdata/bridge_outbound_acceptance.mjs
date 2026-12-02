import assert from 'node:assert/strict';
import fs from 'node:fs';
import { performance } from 'node:perf_hooks';

const config = JSON.parse(fs.readFileSync(process.argv[2], 'utf8'));
const mode = process.argv[3];
const records = config.journalPath && fs.existsSync(config.journalPath)
  ? JSON.parse(fs.readFileSync(config.journalPath, 'utf8')) : {};
const requests = [];
const executions = [];
let injected = false;
let adapterCalls = 0;
const nativeFetch = globalThis.fetch;
const started = performance.now();
console.log = () => {};
console.debug = () => {};
console.warn = () => {};

globalThis.chrome = {
  storage: {
    local: {
      async get(keys) {
        return structuredClone(keys == null ? records
          : Object.fromEntries(keys.filter(key => Object.hasOwn(records, key)).map(key => [key, records[key]])));
      },
      async set(values) {
        Object.assign(records, structuredClone(values));
        if (config.journalPath) fs.writeFileSync(config.journalPath, JSON.stringify(records));
      },
    },
  },
};

globalThis.fetch = async (url, options) => {
  const began = performance.now();
  const path = new URL(url).pathname;
  const entry = { path, method: options?.method || 'GET', status: 0, elapsedMs: 0 };
  requests.push(entry);
  try {
    const response = await nativeFetch(url, options);
    entry.status = response.status;
    if (!injected && response.ok && ((mode === 'permit-loss' && path.endsWith('/commit'))
      || (mode === 'ack-loss' && path.endsWith('/ack')))) {
      await response.arrayBuffer();
      injected = true;
      entry.injected = true;
      throw new TypeError('029-response-discarded-after-server-commit');
    }
    await response.clone().arrayBuffer();
    return response;
  } catch (error) {
    entry.error = error.message;
    throw error;
  } finally {
    entry.elapsedMs = performance.now() - began;
  }
};

const { pollDownlink, drainPendingAcks } = await import(config.downlinkURL);
const pathCounts = suffix => requests.filter(item => item.path.endsWith(suffix)).length;
const percentile = (values, fraction) => values.length ? values[Math.ceil(values.length * fraction) - 1] : 0;

function report(extra = {}) {
  const endpoints = {};
  for (const path of [...new Set(requests.map(item => item.path))]) {
    const values = requests.filter(item => item.path === path).map(item => item.elapsedMs).sort((a, b) => a - b);
    endpoints[path] = {
      requests: values.length, p50Ms: percentile(values, 0.5), p95Ms: percentile(values, 0.95),
      p99Ms: percentile(values, 0.99), maxMs: values.at(-1),
    };
  }
  const elapsedMs = performance.now() - started;
  const value = {
    mode, elapsedMs, executed: executions.length, adapterCalls, commitRequests: pathCounts('/commit'),
    ackRequests: pathCounts('/ack'), pollRequests: pathCounts('/outbox'), injected,
    unexpectedErrors: requests.filter(item => item.error && !item.injected),
    nonSuccessResponses: requests.filter(item => item.status !== 200),
    requestsPerSecond: requests.length * 1000 / elapsedMs,
    messagesPerSecond: executions.length * 1000 / elapsedMs,
    endpoints, memory: process.memoryUsage(), resourceUsage: process.resourceUsage(),
    executions, records: Object.values(records), ...extra,
  };
  fs.writeFileSync(config.outputPath, JSON.stringify(value, null, 2));
  return value;
}

async function poll(account) {
  const getConfig = async () => ({ serverUrl: config.serverURL, token: account.token });
  await pollDownlink('douyin', account.accountId, getConfig, {
    outboxBatchSize: config.batchSize || 200,
    assertIdentity: () => true,
    sendOutbound: async (text, target, options) => {
      adapterCalls++;
      assert.equal(options.accountId, account.accountId);
      assert.equal(text, `029验收消息🙂 ${target}`);
      if (mode === 'preflight-failure') return { ok: false, error: '029-synthetic-preflight-failure' };
      await options.beforeCommit();
      const execution = { accountId: account.accountId, target };
      assert.ok(!executions.some(item => item.accountId === execution.accountId && item.target === target), '重复执行');
      executions.push(execution);
      if (mode === 'crash') {
        fs.writeFileSync(config.executionPath, JSON.stringify(executions));
        report({ interrupted: true });
        process.kill(process.pid, 'SIGKILL');
      }
      return { ok: true };
    },
  });
}

try {
  if (mode === 'load') {
    await Promise.all(config.accounts.flatMap(account => [poll(account), poll(account)]));
    assert.equal(executions.length, config.expectedMessages);
    assert.equal(pathCounts('/commit'), config.expectedMessages);
    assert.equal(pathCounts('/ack'), config.expectedMessages);
    assert.equal(Object.keys(records).length, config.expectedMessages);
    assert.ok(Object.values(records).every(item => item.phase === 'terminal' && item.settled && item.ack.status === 'delivered'));
  } else if (mode === 'recover') {
    const account = config.accounts[0];
    const result = await drainPendingAcks('douyin', {
      serverUrl: config.serverURL, token: account.token, accountId: account.accountId,
    });
    assert.deepEqual(result, { retried: 1, success: 1, fail: 0 });
    await poll(account);
    assert.equal(adapterCalls, 0);
    assert.equal(pathCounts('/commit'), 0);
    assert.equal(JSON.parse(fs.readFileSync(config.executionPath, 'utf8')).length, 1);
    assert.ok(Object.values(records).every(item => item.settled && item.ack.status === 'unknown'));
  } else {
    await poll(config.accounts[0]);
    await poll(config.accounts[0]);
    const terminal = Object.values(records);
    assert.equal(terminal.length, 1);
    assert.ok(terminal[0].settled);
    if (mode === 'permit-loss') {
      assert.ok(injected);
      assert.equal(executions.length, 0);
      assert.equal(pathCounts('/commit'), 1);
      assert.equal(adapterCalls, 1);
      assert.equal(terminal[0].ack.status, 'unknown');
    } else if (mode === 'ack-loss') {
      assert.ok(injected);
      assert.equal(executions.length, 1);
      assert.equal(pathCounts('/commit'), 1);
      assert.equal(pathCounts('/ack'), 2);
      assert.equal(terminal[0].ack.status, 'delivered');
    } else if (mode === 'preflight-failure') {
      assert.equal(executions.length, 0);
      assert.equal(pathCounts('/commit'), 0);
      assert.equal(adapterCalls, 1);
      assert.equal(terminal[0].ack.status, 'failed');
    } else {
      assert.fail(`未知模式 ${mode}`);
    }
  }
  assert.equal(requests.filter(item => item.error && !item.injected).length, 0);
  assert.ok(requests.every(item => item.status === 200));
  report({ passed: true });
} catch (error) {
  report({ passed: false, failure: error.stack });
  console.error(error);
  process.exitCode = 1;
}
