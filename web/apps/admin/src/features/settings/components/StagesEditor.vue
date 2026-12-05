<script setup lang="ts">
/**
 * StagesEditor is "Etapas da produção": the columns of the Produção board in
 * order, one row per stage with its name and "Subir", "Descer" and "Remover",
 * and "Nova etapa". It edits the rows it is given and shows the messages it
 * is given; "Salvar", on the form around it, saves them. The first stage of a
 * new store is "Em produção".
 */
import { BaseButton, BaseInput, IconArrowDown, IconArrowUp, IconX } from '@encomendo/ui'
import { computed } from 'vue'

import { newKey, type StageDraft, type StageIssues } from '../stagesForm'

const props = defineProps<{
  issues: StageIssues
  /** error is a refusal of the whole save, such as a stage that has work in it. */
  error: string | null
  /** notice says what was saved although the stage list was not: "As outras configurações foram salvas.". */
  notice?: string | null
  /** conflict offers "Recarregar" beside the error. */
  conflict: boolean
}>()

const emit = defineEmits<{ reload: [] }>()

const stages = defineModel<StageDraft[]>({ required: true })

function move(index: number, by: -1 | 1): void {
  const next = [...stages.value]
  const [moved] = next.splice(index, 1)
  if (moved === undefined) return
  next.splice(index + by, 0, moved)
  stages.value = next
}

function remove(index: number): void {
  stages.value = stages.value.filter((_, at) => at !== index)
}

function add(): void {
  stages.value = [...stages.value, { key: newKey(), name: '' }]
}

function rename(index: number, name: string): void {
  stages.value = stages.value.map((stage, at) => (at === index ? { ...stage, name } : stage))
}

const message = computed(() => props.error ?? props.issues.general)
</script>

<template>
  <fieldset class="group">
    <legend>Etapas da produção</legend>
    <p class="hint">
      As colunas do quadro de Produção, na ordem. Todo trabalho começa em Na fila e termina em Pronto.
    </p>
    <div
      v-if="message"
      class="alert"
    >
      <p role="alert">
        {{ message }}
      </p>
      <BaseButton
        v-if="conflict"
        @click="emit('reload')"
      >
        Recarregar
      </BaseButton>
    </div>

    <p
      v-if="notice && message"
      role="status"
      class="saved"
    >
      {{ notice }}
    </p>

    <ol class="rows">
      <li
        v-for="(stage, index) in stages"
        :key="stage.key"
        class="row"
      >
        <BaseInput
          :model-value="stage.name"
          :label="`Etapa ${index + 1}`"
          :error="issues.rows[index] ?? null"
          @update:model-value="(name) => rename(index, name)"
        />
        <div class="buttons">
          <BaseButton
            :disabled="index === 0"
            :aria-label="`Subir etapa ${index + 1}`"
            @click="move(index, -1)"
          >
            <IconArrowUp
              :size="16"
              aria-hidden="true"
            />
            Subir
          </BaseButton>
          <BaseButton
            :disabled="index === stages.length - 1"
            :aria-label="`Descer etapa ${index + 1}`"
            @click="move(index, 1)"
          >
            <IconArrowDown
              :size="16"
              aria-hidden="true"
            />
            Descer
          </BaseButton>
          <BaseButton
            :aria-label="`Remover etapa ${index + 1}`"
            @click="remove(index)"
          >
            <IconX
              :size="16"
              aria-hidden="true"
            />
            Remover
          </BaseButton>
        </div>
      </li>
    </ol>

    <div>
      <BaseButton @click="add()">
        Nova etapa
      </BaseButton>
    </div>
  </fieldset>
</template>

<style scoped>
.group {
  display: flex;
  flex-direction: column;
  gap: 12px;
  min-width: 0;
  margin: 0;
  padding: 19px 21px;
  /* A ring and no border, so the legend sits inside the sheet as its title (a border would cut through it). */
  border: 0;
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  box-shadow: 0 0 0 1px var(--enc-hairline);
}
/* Floated, the legend is an ordinary line of the sheet, so the sheet's top edge is not drawn through it. */
legend {
  float: left;
  width: 100%;
  margin-bottom: var(--enc-space-3);
  padding: 0;
  font-size: var(--enc-text-section, 19px);
  font-weight: 600;
  line-height: 1.25;
  letter-spacing: -0.012em;
}
legend + * {
  clear: both;
}
.hint {
  margin: 0;
  color: var(--enc-ink-secondary);
}
.alert {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 12px;
}
.saved {
  margin: 0;
  font-weight: 600;
}
.alert p {
  margin: 0;
  font-weight: 600;
  color: var(--enc-status-alert-text);
}
.rows {
  display: flex;
  flex-direction: column;
  gap: 12px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.row {
  display: flex;
  flex-direction: column;
  gap: 8px;
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
.buttons .enc-button {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

@media (max-width: 640px) {
  .group {
    padding: 13px 14px;
  }
  .buttons .enc-button {
    flex: 1 1 auto;
    justify-content: center;
  }
}
</style>
