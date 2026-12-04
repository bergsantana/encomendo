<script setup lang="ts">
/**
 * StepHow is step 2 of "Novo anúncio", "Como as pessoas respondem": the three
 * kinds of ad with what each does, and the fields of the chosen kind: the
 * optional "Título" of a visit ad, the "Mensagem de boas-vindas" of a WhatsApp
 * ad, and the two boxes of the form of a "Formulário" ad. A visit ad needs the
 * store page on the air, so it says so and leads to Página da loja when it is
 * off (the server refuses it too, `store_not_published`).
 */
import { BaseInput } from '@encomendo/ui'
import { RouterLink } from 'vue-router'

import { kindHint, kindWord, kinds } from '../labels'
import { type Errors, limits, type NewAdDraft } from '../newAdForm'
import AdTextArea from './AdTextArea.vue'

const draft = defineModel<NewAdDraft>('draft', { required: true })

defineProps<{
  errors: Errors
  /** pageOffAir is true when the store page is known to be unpublished. */
  pageOffAir: boolean
}>()
</script>

<template>
  <div class="step">
    <fieldset class="group">
      <legend class="enc-visually-hidden">
        Tipo do anúncio
      </legend>
      <label
        v-for="kind in kinds"
        :key="kind"
        class="kind enc-check"
      >
        <input
          v-model="draft.kind"
          type="radio"
          name="ad-kind"
          :value="kind"
        >
        <span class="kind__text">
          <strong>{{ kindWord[kind] }}</strong>
          <span class="muted">{{ kindHint[kind] }}</span>
        </span>
      </label>
    </fieldset>

    <template v-if="draft.kind === 'traffic'">
      <p
        v-if="pageOffAir"
        class="blocked"
        role="alert"
      >
        Publique a página da loja antes de criar um anúncio de visita.
        <RouterLink :to="{ name: 'portal' }">
          Abrir Página da loja
        </RouterLink>
      </p>
      <BaseInput
        v-model="draft.headline"
        label="Título (opcional)"
        hint="Aparece abaixo da foto. Até 40 caracteres."
        :error="errors.headline ?? null"
      />
    </template>

    <template v-else-if="draft.kind === 'whatsapp'">
      <AdTextArea
        v-model="draft.welcomeMessage"
        label="Mensagem de boas-vindas"
        :limit="limits.welcomeMessage"
        :rows="3"
        hint="A primeira mensagem que a pessoa vê na conversa."
        :error="errors.welcomeMessage ?? null"
      />
      <p class="muted">
        O WhatsApp da loja precisa estar ligado à página do Facebook na Meta.
      </p>
    </template>

    <template v-else>
      <p>O formulário pede nome e WhatsApp.</p>
      <p class="muted">
        O formulário leva ao aviso de privacidade da loja.
      </p>
      <label class="enc-check">
        <input
          v-model="draft.asksEmail"
          type="checkbox"
        >
        Pedir e-mail
      </label>
      <div class="optin">
        <label class="enc-check">
          <input
            v-model="draft.asksOptIn"
            type="checkbox"
          >
          Perguntar se quer receber novidades pelo WhatsApp
        </label>
        <p class="muted">
          A pessoa vê "Quero receber novidades da loja pelo WhatsApp", desmarcado.
        </p>
      </div>
      <p
        v-if="errors.leadForm"
        class="error"
        role="alert"
      >
        {{ errors.leadForm }}
      </p>
    </template>
  </div>
</template>

<style scoped>
.step {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-4);
  max-width: 560px;
}
p {
  margin: 0;
}
.group {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
  min-width: 0;
  margin: 0;
  padding: 0;
  border: 0;
}
.kind {
  align-items: flex-start;
}
.kind__text {
  display: flex;
  flex-direction: column;
}
.muted {
  color: var(--enc-ink-secondary);
}
.error,
.blocked {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.optin {
  display: flex;
  flex-direction: column;
}
</style>
