<script setup lang="ts">
/**
 * NovoAnuncioView is "Novo anúncio" (`ads:manage`, ADR 0043) in three steps,
 * "1 de 3" over each title: "O que anunciar", "Como as pessoas respondem" and
 * "Orçamento, região e duração". "Continuar" checks the step; the last one has
 * "Criar anúncio", which sends the ad to Meta and opens the ad's page, in
 * review, or the draft Meta's refusal left. On a phone each step is one
 * column with its buttons fixed at the bottom of the screen (the bottom
 * navigation steps aside, `meta.hideBottomNav`). It composes the store's state;
 * the minimum and the total are the server's.
 */
import { BaseButton, PageHeader, PageSection } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { computed, nextTick, onBeforeUnmount, onMounted, useTemplateRef } from 'vue'
import { useRouter } from 'vue-router'

import StepBudget from '../components/StepBudget.vue'
import StepHow from '../components/StepHow.vue'
import StepWhat from '../components/StepWhat.vue'
import { useNewAdStore } from '../newAdStore'

const store = useNewAdStore()
const {
  draft,
  step,
  errors,
  targetPhotos,
  photosLoading,
  photosError,
  hasCover,
  coverUrl,
  pickerItems,
  pickerKits,
  searching,
  pickerError,
  minimumText,
  plan,
  quoting,
  quoteError,
  cities,
  citiesSearching,
  cityError,
  submitting,
  error,
  pageOffAir,
} = storeToRefs(store)
const router = useRouter()
const heading = useTemplateRef<HTMLElement>('heading')

const titles = { 1: 'O que anunciar', 2: 'Como as pessoas respondem', 3: 'Orçamento, região e duração' } as const
const blocked = computed(() => step.value === 2 && draft.value.kind === 'traffic' && pageOffAir.value)

onMounted(() => store.open())
onBeforeUnmount(() => store.dispose())

async function moveFocus(): Promise<void> {
  await nextTick()
  heading.value?.focus()
}

async function next(): Promise<void> {
  if (await store.next()) await moveFocus()
}

async function back(): Promise<void> {
  if (step.value === 1) {
    await router.push({ name: 'ads' })
    return
  }
  store.back()
  await moveFocus()
}

async function create(): Promise<void> {
  const id = await store.create()
  if (id !== null) await router.push({ name: 'ad', params: { adId: id } })
  else await moveFocus()
}
</script>

<template>
  <section class="new-ad">
    <PageHeader title="Novo anúncio" />

    <form
      class="form"
      novalidate
      @submit.prevent="step === 3 ? create() : next()"
    >
      <div class="stepper">
        <p
          ref="heading"
          class="count"
          tabindex="-1"
        >
          {{ step }} de 3
        </p>
        <PageSection :title="titles[step]">
          <StepWhat
            v-if="step === 1"
            v-model:draft="draft"
            :errors="errors"
            :photos="targetPhotos"
            :photos-loading="photosLoading"
            :photos-error="photosError"
            :has-cover="hasCover"
            :cover-url="coverUrl"
            :items="pickerItems"
            :kits="pickerKits"
            :searching="searching"
            :picker-error="pickerError"
            @choose-kind="store.chooseTargetKind"
            @search="(what, text) => store.searchTargets(what, text)"
            @choose-target="store.chooseTarget"
            @type-name="store.typeName"
          />
          <StepHow
            v-else-if="step === 2"
            v-model:draft="draft"
            :errors="errors"
            :page-off-air="pageOffAir"
          />
          <StepBudget
            v-else
            v-model:draft="draft"
            :errors="errors"
            :minimum-text="minimumText"
            :plan="plan"
            :quoting="quoting"
            :quote-error="quoteError"
            :cities="cities"
            :cities-searching="citiesSearching"
            :city-error="cityError"
            @changed="store.budgetChanged()"
            @search-cities="store.searchCities"
            @choose-city="store.chooseCity"
            @retry="store.askQuote()"
          />
        </PageSection>
      </div>

      <p
        v-if="error"
        role="alert"
        class="error"
      >
        {{ error }}
      </p>
      <p
        v-if="submitting"
        role="status"
        class="muted"
      >
        Enviando o anúncio para a Meta…
      </p>

      <div class="actions">
        <BaseButton
          v-if="step === 3"
          type="submit"
          variant="primary"
          :disabled="submitting"
        >
          Criar anúncio
        </BaseButton>
        <BaseButton
          v-else
          type="submit"
          variant="primary"
          :disabled="blocked"
        >
          Continuar
        </BaseButton>
        <BaseButton
          :disabled="submitting"
          @click="back"
        >
          {{ step === 1 ? 'Cancelar' : 'Voltar' }}
        </BaseButton>
      </div>
    </form>
  </section>
</template>

<style scoped>
.new-ad {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-4);
  width: 100%;
}
.form {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-4);
  width: 100%;
}
p {
  margin: 0;
}
.stepper {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-1);
}
.count {
  color: var(--enc-ink-secondary);
}
.count:focus {
  outline: none;
}
.error {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.muted {
  color: var(--enc-ink-secondary);
}
.actions {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2);
}

/* Phone: one column, and the buttons fixed at the bottom of the screen, the main one on top. */
@media (max-width: 640px) {
  .actions {
    position: sticky;
    bottom: 0;
    z-index: 1;
    flex-direction: column;
    margin: 0 calc(-1 * var(--enc-space-4));
    padding: var(--enc-space-3) var(--enc-space-4);
    border-top: 1px solid var(--enc-hairline);
    background: var(--enc-surface);
  }
}
</style>
