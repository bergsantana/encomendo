<script setup lang="ts">
/**
 * MetaAssetsForm is the three pickers of Configurações › Anúncios (the Dono,
 * `ads:connect`): "Página do Facebook", "Conta de anúncios" and "Conjunto de
 * dados", filled from what Meta offers now. An ad account that is not in
 * reais is listed but cannot be chosen, with the reason beside its name; the
 * API refuses it too. Nothing is saved until "Salvar".
 */
import type { MetaAssets, MetaAssetsChoice, MetaConnection } from '@encomendo/api'
import { BaseButton, BaseSelect, type SelectOption } from '@encomendo/ui'
import { computed, reactive, watch } from 'vue'

const props = defineProps<{
  /** assets is what Meta offers; null while it is being read or could not be. */
  assets: MetaAssets | null
  /** assetsError is why the lists could not be read, in pt-BR. */
  assetsError: string | null
  /** current is the connection a "Trocar" starts from; its choices are selected first. */
  current: MetaConnection | null
  saving: boolean
  /** error is the message above the form; `fieldErrors` the ones next to the pickers, keyed by the API's field names. */
  error: string | null
  fieldErrors: Readonly<Record<string, string>>
  /** cancellable offers "Cancelar" (a "Trocar" can be given up; a first choice cannot). */
  cancellable: boolean
}>()

const emit = defineEmits<{
  save: [draft: MetaAssetsChoice]
  cancel: []
  retry: []
}>()

const draft = reactive<MetaAssetsChoice>({
  pageId: props.current?.page?.id ?? '',
  adAccountId: props.current?.adAccount?.id ?? '',
  datasetId: props.current?.dataset?.id ?? '',
})

const none: SelectOption = { value: '', label: 'Escolha…' }
const empty: SelectOption = { value: '', label: 'Nenhuma encontrada' }

/** options lists a picker's choices after its first, empty one. */
function options(items: readonly SelectOption[]): SelectOption[] {
  return [items.length === 0 ? empty : none, ...items]
}

const pages = computed(() => options((props.assets?.pages ?? []).map((page) => ({ value: page.id, label: page.name }))))
const datasets = computed(() => options((props.assets?.datasets ?? []).map((dataset) => ({ value: dataset.id, label: dataset.name }))))
// Product rule: ads are billed in reais, so only a BRL account can be chosen (ADR 0043).
const adAccounts = computed(() =>
  options((props.assets?.adAccounts ?? []).map((account) => (account.currency === 'BRL' ? { value: account.id, label: account.name } : { value: account.id, label: `${account.name} (não está em reais)`, disabled: true }))),
)

// A saved choice Meta no longer offers shows as blank, so the draft must not keep sending it.
watch(
  () => props.assets,
  (offered) => {
    if (offered === null) return
    if (!offered.pages.some((page) => page.id === draft.pageId)) draft.pageId = ''
    if (!offered.adAccounts.some((account) => account.id === draft.adAccountId)) draft.adAccountId = ''
    if (!offered.datasets.some((dataset) => dataset.id === draft.datasetId)) draft.datasetId = ''
  },
  { immediate: true },
)

const err = (field: keyof MetaAssetsChoice) => props.fieldErrors[field] ?? null
</script>

<template>
  <div
    v-if="assetsError"
    class="problem"
  >
    <p
      role="alert"
      class="error"
    >
      {{ assetsError }}
    </p>
    <BaseButton @click="emit('retry')">
      Tentar de novo
    </BaseButton>
  </div>
  <p
    v-else-if="assets === null"
    class="muted"
  >
    Carregando o que a Meta oferece…
  </p>

  <form
    v-else
    class="form"
    novalidate
    @submit.prevent="emit('save', { ...draft })"
  >
    <BaseSelect
      v-model="draft.pageId"
      label="Página do Facebook"
      :options="pages"
      :error="err('pageId')"
    />
    <BaseSelect
      v-model="draft.adAccountId"
      label="Conta de anúncios"
      :options="adAccounts"
      :error="err('adAccountId')"
    />
    <BaseSelect
      v-model="draft.datasetId"
      label="Conjunto de dados"
      :options="datasets"
      :error="err('datasetId')"
    />

    <p
      v-if="error"
      role="alert"
      class="error"
    >
      {{ error }}
    </p>

    <div class="buttons">
      <BaseButton
        type="submit"
        variant="primary"
        :disabled="saving"
      >
        Salvar
      </BaseButton>
      <BaseButton
        v-if="cancellable"
        :disabled="saving"
        @click="emit('cancel')"
      >
        Cancelar
      </BaseButton>
    </div>
  </form>
</template>

<style scoped>
p {
  margin: 0;
}
.form,
.problem {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-3);
  width: 100%;
  max-width: 420px;
}
.form :deep(.enc-field) {
  width: 100%;
}
.muted {
  color: var(--enc-ink-secondary);
}
.error {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-2);
}

@media (max-width: 640px) {
  .form,
  .problem {
    max-width: none;
    align-items: stretch;
  }
  .buttons {
    flex-direction: column;
    align-items: stretch;
  }
}
</style>
