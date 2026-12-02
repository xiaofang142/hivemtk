import { assertConvOrAbort } from './dom.js';
import { throwIfAborted, untilAborted } from './abort.js';

export function assertSubmissionActive(editor, options = {}) {
  throwIfAborted(options.signal);
  assertConvOrAbort(editor, options.assertConv);
}

export async function prepareSubmission(editor, options = {}) {
  assertSubmissionActive(editor, options);
  if (options.beforeCommit) await untilAborted(options.beforeCommit({ signal: options.signal }), options.signal);
  assertSubmissionActive(editor, options);
}
