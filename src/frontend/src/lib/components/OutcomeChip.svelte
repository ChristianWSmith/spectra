<script>
  // OutcomeChip: a clutch's outcome as a status chip. `won` picks the ok tone, a loss the bad tone;
  // `text` is the caller's word for the outcome (the strings catalog).
  let { won, text } = $props();
</script>

<span class="chip status {won ? 'ok' : 'bad'}">{text}</span>
