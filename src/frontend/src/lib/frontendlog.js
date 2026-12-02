// Frontend diagnostics: sends one line to the terminal the app was launched
// from (AppService.FrontendLog, Go side, prints "[frontend] <level>: <msg>").
//
// Never throws or rejects. A logging call must not break the read or action
// it sits in, so binding errors are dropped, and when the bindings are not
// loaded (tests, stubs) the call is a no-op.

import { AppService } from '../../bindings/github.com/ChristianWSmith/spectra';

export function frontendLog(level, msg) {
  try {
    const fn = AppService?.FrontendLog;
    if (typeof fn !== 'function') return;
    Promise.resolve(fn.call(AppService, String(level), String(msg))).catch(() => {});
  } catch {
    // Swallowed by design: see the module comment.
  }
}
