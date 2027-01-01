<script>
  // CopyButton — a ghost icon button that copies `text` to the clipboard and flashes a check for a
  // moment. The check shows only once the write succeeded; a refused write goes to `onerror` and
  // the copy icon stays. Every copy button that gives feedback uses this one.
  import { copyText } from '../clipboard.js';

  let { text, label, doneLabel, onerror = null } = $props();

  let copied = $state(false);
  let timer = null;

  function copy() {
    if (!text) return;
    copyText(text).then(
      () => {
        copied = true;
        clearTimeout(timer);
        timer = setTimeout(() => (copied = false), 1500);
      },
      (e) => onerror?.(e),
    );
  }

  $effect(() => () => clearTimeout(timer));
</script>

<button
  class="btn small ghost"
  title={copied ? doneLabel : label}
  aria-label={copied ? doneLabel : label}
  onclick={copy}
>
  <span class="codicon {copied ? 'codicon-check' : 'codicon-copy'}" aria-hidden="true"></span>
</button>
