<script setup lang="ts">
/**
 * StoreTermsDialog shows the store terms ("Termos de uso", the hand-copied
 * `storeTerms`, version {label}) from the box of the Dados de cobrança, to read
 * only: accepting them is that box. A sheet on the phone.
 */
import { BaseButton, BaseDialog } from '@encomendo/ui'

import LegalText from '../../../components/LegalText.vue'
import { spans } from '../../../components/legalText'
import { storeTerms } from './storeTerms'

const emit = defineEmits<{ close: [] }>()

const intro = spans(storeTerms.intro)
</script>

<template>
  <BaseDialog
    title="Termos de uso"
    @close="emit('close')"
  >
    <div class="terms">
      <p class="version">
        Versão {{ storeTerms.label }}
      </p>
      <p>
        <template
          v-for="(span, at) in intro"
          :key="at"
        >
          <strong v-if="span.strong">{{ span.text }}</strong>
          <template v-else>
            {{ span.text }}
          </template>
        </template>
      </p>
      <section
        v-for="section in storeTerms.sections"
        :key="section.heading"
      >
        <h3>{{ section.heading }}</h3>
        <LegalText :lines="section.lines" />
      </section>
      <div class="buttons enc-sheet-actions">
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
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}
</style>
