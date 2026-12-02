export function throwIfAborted(signal) {
  if (signal?.aborted) throw new DOMException('Operation aborted', 'AbortError');
}

export function abortableSleep(ms, signal) {
  throwIfAborted(signal);
  return new Promise((resolve, reject) => {
    const cleanup = () => {
      clearTimeout(timer);
      signal?.removeEventListener('abort', onAbort);
    };
    const onAbort = () => {
      cleanup();
      reject(new DOMException('Operation aborted', 'AbortError'));
    };
    const timer = setTimeout(() => { cleanup(); resolve(); }, ms);
    signal?.addEventListener('abort', onAbort, { once: true });
  });
}

export function untilAborted(work, signal) {
  if (!signal) return Promise.resolve(work);
  return new Promise((resolve, reject) => {
    if (signal.aborted) { reject(new DOMException('Operation aborted', 'AbortError')); return; }
    const finish = (callback, value) => {
      signal.removeEventListener('abort', onAbort);
      callback(value);
    };
    const onAbort = () => finish(reject, new DOMException('Operation aborted', 'AbortError'));
    signal.addEventListener('abort', onAbort, { once: true });
    Promise.resolve(work).then(value => finish(resolve, value), error => finish(reject, error));
  });
}

export async function runAbortable(operation, { signal, timeoutMs, label = 'Operation' } = {}) {
  throwIfAborted(signal);
  const controller = new AbortController();
  const onAbort = () => controller.abort();
  signal?.addEventListener('abort', onAbort, { once: true });
  let timedOut = false;
  const timer = timeoutMs > 0 ? setTimeout(() => {
    timedOut = true;
    controller.abort();
  }, timeoutMs) : null;
  try {
    return await untilAborted(Promise.resolve().then(() => {
      throwIfAborted(controller.signal);
      return operation(controller.signal);
    }), controller.signal);
  } catch (error) {
    if (timedOut) {
      const timeout = new Error(`${label} timeout after ${timeoutMs}ms`);
      timeout.code = 'operation-timeout';
      throw timeout;
    }
    throw error;
  } finally {
    clearTimeout(timer);
    signal?.removeEventListener('abort', onAbort);
    controller.abort();
  }
}
