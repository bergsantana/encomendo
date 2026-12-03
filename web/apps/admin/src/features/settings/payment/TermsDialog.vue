<script setup lang="ts">
/**
 * TermsDialog shows the text of the online payment terms (the hand-copied
 * `paymentTerms`, version {label}). Opened to read before the first account,
 * it only has "Fechar". Opened from the banner "Os termos … mudaram", it also
 * has "Li e aceito os termos", which accepts the version the account named.
 * It refuses to offer acceptance when the text bundled here is not that
 * version, so nobody accepts a text they did not read. A sheet on the phone.
 */
import { BaseButton, BaseDialog } from '@encomendo/ui'

import { paymentTerms } from './paymentTerms'

defineProps<{
  /** current is the terms version the API names as current (`termsCurrent`). */
  current: number
  /** canAccept offers "Li e aceito os termos". */
  canAccept: boolean
  busy: boolean
}>()

const emit = defineEmits<{
  accept: []
  close: []
}>()
</script>

<template>
  <BaseDialog
    title="Termos do pagamento online"
    @close="emit('close')"
  >
    <div class="terms">
      <p class="version">
        Versão {{ paymentTerms.label }}
      </p>
      <p
        v-if="current !== paymentTerms.version"
        role="alert"
        class="stale"
      >
        Há uma versão mais nova destes termos. Recarregue a página para lê-la.
      </p>
      <p>{{ paymentTerms.intro }}</p>
      <section
        v-for="section in paymentTerms.sections"
        :key="section.heading"
      >
        <h3>{{ section.heading }}</h3>
        <p
          v-for="clause in section.clauses"
          :key="clause"
        >
          {{ clause }}
        </p>
      </section>
      <div class="buttons enc-sheet-actions">
        <BaseButton
          v-if="canAccept && current === paymentTerms.version"
          variant="primary"
          :disabled="busy"
          @click="emit('accept')"
        >
          Li e aceito os termos
        </BaseButton>
        <BaseButton @click="emit('close')">
          Fechar
        </BaseButton>
      </div>
    </div>
  </BaseDialog>
</template>

<style scoped>
.terms {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
}
p,
h3 {
  margin: 0;
}
section {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-2);
}
h3 {
  font-size: var(--enc-text-section);
}
.version {
  color: var(--enc-ink-secondary);
}
.stale {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}
</style>
