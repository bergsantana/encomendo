<script setup lang="ts">
/**
 * NewsConsentSection is "Novidades pelo WhatsApp" of one customer or one
 * Interessado (ADR 0043, phase 5): whether the person's WhatsApp receives the
 * store's news, where the aceite came from or how it ended, and "Ver histórico".
 * Whoever writes orders (`order:write`) gets "Marcar que quer receber" and
 * "Parar de enviar", each asking first in a line under the button, so no dialog
 * opens over the customer's drawer; the Visualizador reads without them. It is
 * staff data and never on the store page. With WhatsApp campaigns off on the
 * server, nothing is drawn.
 */
import { BaseButton } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { computed, ref, watch } from 'vue'

import { usePermission } from '../../../composables/usePermission'
import { formatDate } from '../../../format'
import { useStoreFeaturesStore } from '../../../stores/storeFeatures'
import { consentCloseWord, consentGivenLine, consentSourceWord, consentStoppedLine } from '../labels'
import { type Subject, useNewsConsentStore } from '../newsConsentStore'

const props = defineProps<{
  subject: Subject
  /** firstName is the person's first name, for "Marque só se {primeiro nome} pediu…". */
  firstName: string
}>()

const store = useNewsConsentStore()
const { state, loading, available, erased, loadError, actionError, notice, busy } = storeToRefs(store)
const { timeZone } = storeToRefs(useStoreFeaturesStore())
const canWrite = usePermission('order:write')

const asking = ref<'mark' | 'stop' | null>(null)
const history = ref(false)

watch(
  () => `${props.subject.kind}:${props.subject.id}`,
  () => {
    asking.value = null
    history.value = false
    void store.open(props.subject)
  },
  { immediate: true },
)

/** newest is the aceite the first line talks about: the open one while receiving, the latest closed one otherwise. */
const newest = computed(() => state.value?.history[0] ?? null)

async function confirm(subscribed: boolean): Promise<void> {
  if (await store.set(subscribed)) asking.value = null
}
</script>

<template>
  <section
    v-if="available && (state !== null || erased || loadError !== null || loading)"
    class="news"
    aria-labelledby="news-heading"
  >
    <h2 id="news-heading">
      Novidades pelo WhatsApp
    </h2>

    <p
      v-if="erased"
      class="strong"
    >
      Os dados deste interessado foram apagados.
    </p>
    <p
      v-else-if="loading && state === null"
      role="status"
      class="muted"
    >
      Carregando…
    </p>
    <div
      v-else-if="loadError"
      class="alert"
    >
      <p role="alert">
        {{ loadError }}
      </p>
      <BaseButton @click="store.open(subject)">
        Tentar de novo
      </BaseButton>
    </div>

    <template v-else-if="state">
      <p
        v-if="notice"
        role="status"
        class="strong"
      >
        {{ notice }}
      </p>
      <p
        v-if="actionError"
        role="alert"
        class="strong error"
      >
        {{ actionError }}
      </p>

      <template v-if="state.subscribed && newest">
        <p class="strong">
          {{ consentGivenLine(newest, timeZone) }}
        </p>
        <p class="muted">
          {{ consentSourceWord(newest) }}.
        </p>
      </template>
      <template v-else>
        <p class="strong">
          Não recebe novidades pelo WhatsApp.
        </p>
        <p
          v-if="newest && newest.closedAt"
          class="muted"
        >
          {{ consentStoppedLine(newest, timeZone) }}
        </p>
      </template>

      <div
        v-if="canWrite && asking === null"
        class="buttons"
      >
        <BaseButton
          v-if="!state.subscribed"
          :disabled="busy"
          @click="asking = 'mark'"
        >
          Marcar que quer receber
        </BaseButton>
        <BaseButton
          v-else
          :disabled="busy"
          @click="asking = 'stop'"
        >
          Parar de enviar
        </BaseButton>
      </div>
      <div
        v-if="asking === 'mark'"
        class="ask"
        role="group"
        aria-label="Marcar que quer receber"
      >
        <p>Marque só se {{ firstName }} pediu para receber novidades da loja pelo WhatsApp.</p>
        <div class="buttons">
          <BaseButton
            :disabled="busy"
            @click="confirm(true)"
          >
            Marcar
          </BaseButton>
          <BaseButton @click="asking = null">
            Voltar
          </BaseButton>
        </div>
      </div>
      <div
        v-if="asking === 'stop'"
        class="ask"
        role="group"
        aria-label="Parar de enviar"
      >
        <p>Parar de enviar novidades para {{ firstName }}? Só volta a receber se pedir de novo.</p>
        <div class="buttons">
          <BaseButton
            :disabled="busy"
            @click="confirm(false)"
          >
            Parar de enviar
          </BaseButton>
          <BaseButton @click="asking = null">
            Voltar
          </BaseButton>
        </div>
      </div>

      <template v-if="state.history.length > 0">
        <BaseButton
          variant="quiet"
          :aria-expanded="history"
          @click="history = !history"
        >
          Ver histórico
        </BaseButton>
        <ol
          v-if="history"
          class="history"
          aria-label="Histórico das novidades pelo WhatsApp"
        >
          <template
            v-for="(consent, index) in state.history"
            :key="index"
          >
            <li v-if="consent.closedAt">
              Parou em {{ formatDate(consent.closedAt, timeZone) }} ({{ consentCloseWord(consent) }})
            </li>
            <li>Aceitou em {{ formatDate(consent.givenAt, timeZone) }} ({{ consentSourceWord(consent) }})</li>
          </template>
        </ol>
      </template>
    </template>
  </section>
</template>

<style scoped>
.news {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-2);
}
h2 {
  margin: 0;
  font-size: var(--enc-text-section);
}
p,
ol {
  margin: 0;
}
.muted {
  color: var(--enc-ink-secondary);
}
.strong {
  font-weight: 600;
}
.error,
[role='alert'] {
  color: var(--enc-status-alert-text);
}
.alert,
.ask {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-2);
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}
.history {
  padding-left: var(--enc-space-4);
}

@media (max-width: 640px) {
  .news,
  .alert,
  .ask {
    align-items: stretch;
  }
}
</style>
