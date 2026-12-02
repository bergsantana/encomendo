<script setup lang="ts">
/**
 * StripTab is "Faixa" (ADR 0037): the strip of up to four short promises
 * under the banner. Each item has words, an optional icon (drawn beside its
 * name in the list), a "Tipo" ("Só texto", "Link", "Botão") and, for a link
 * or button, where it leads: a section of the page or an external `https`
 * address. A plain-text item has no destination and is never drawn as a link.
 * "Mostrar a faixa" hides the strip without losing its items.
 */
import type { StripIcon, StripItemKind } from '@encomendo/api'
import { sectionTargets, stripIconComponents, stripIcons, targetAvailable } from '@encomendo/storefront'
import type { SectionState } from '@encomendo/storefront'
import { BaseButton, BaseInput, BaseSelect, IconPlus } from '@encomendo/ui'
import { computed, ref } from 'vue'

import { type Issues, maxStripItems, type StripDraft, type StripItemDraft } from '../form'
import { useListRows } from '../useListRows'
import RowActions from './RowActions.vue'

defineProps<{
  state: SectionState
  issues: Issues
  busy: boolean
}>()

const model = defineModel<StripDraft>({ required: true })
const root = ref<HTMLElement | null>(null)
const rows = useListRows(root, () => model.value.items.length)

const emit = defineEmits<{
  save: []
}>()

// Bound from script: a static attribute holding `//` breaks vue-tsc's template scope analysis.
const httpsPlaceholder = 'https://'
const externalHint = 'Comece com https://. Abre em outra aba.'
const kinds: readonly { value: StripItemKind; label: string }[] = [
  { value: 'info', label: 'Só texto' },
  { value: 'link', label: 'Link' },
  { value: 'button', label: 'Botão' },
]

const iconOptions = [{ value: '', label: 'Sem ícone' }, ...stripIcons.map((entry) => ({ value: entry.icon, label: entry.label }))]
const targetOptions = [{ value: '', label: 'Escolha um destino' }, ...sectionTargets.map((entry) => ({ value: entry.target, label: entry.label })), { value: 'external', label: 'Endereço externo' }]
const full = computed(() => model.value.items.length >= maxStripItems)

const isKind = (value: string): value is StripItemKind => kinds.some((kind) => kind.value === value)
const isIcon = (value: string): value is StripIcon => stripIcons.some((entry) => entry.icon === value)

function set(patch: Partial<StripDraft>): void {
  model.value = { ...model.value, ...patch }
}

function setItem(index: number, patch: Partial<StripItemDraft>): void {
  set({ items: model.value.items.map((item, position) => (position === index ? { ...item, ...patch } : item)) })
}

function move(index: number, by: -1 | 1): void {
  const items = [...model.value.items]
  const moved = items[index]
  const other = items[index + by]
  if (moved === undefined || other === undefined) return
  items[index] = other
  items[index + by] = moved
  set({ items })
  void rows.moved(index, by)
}

function addItem(): void {
  set({ items: [...model.value.items, { text: '', icon: '', kind: 'info', target: '', url: '' }] })
  void rows.added()
}

function removeItem(index: number): void {
  set({ items: model.value.items.filter((_, position) => position !== index) })
  void rows.removed(index)
}

function pickIcon(index: number, value: string): void {
  setItem(index, { icon: isIcon(value) ? value : '' })
}

function pickKind(index: number, value: string): void {
  setItem(index, { kind: isKind(value) ? value : 'info' })
}

function pickTarget(index: number, value: string): void {
  const found = sectionTargets.find((entry) => entry.target === value)
  setItem(index, { target: value === 'external' ? 'external' : (found?.target ?? '') })
}

function hidden(item: StripItemDraft, state: SectionState): boolean {
  return item.kind !== 'info' && item.target !== '' && item.target !== 'external' && !targetAvailable(item.target, state)
}
</script>

<template>
  <form
    ref="root"
    class="tab"
    aria-label="Faixa"
    novalidate
    @submit.prevent="emit('save')"
  >
    <label class="enc-check">
      <input
        type="checkbox"
        :checked="model.visible"
        @change="set({ visible: ($event.target as HTMLInputElement).checked })"
      >
      Mostrar a faixa
    </label>
    <p class="hint">
      Até 4 itens, logo abaixo do banner.
    </p>
    <p
      v-if="issues['strip.items']"
      role="alert"
      class="error"
    >
      {{ issues['strip.items'] }}
    </p>

    <fieldset
      v-for="(item, index) in model.items"
      :key="rows.ids.value[index] ?? index"
      :data-row-id="rows.ids.value[index]"
      class="item"
    >
      <legend>{{ `Item ${index + 1}` }}</legend>
      <BaseInput
        :model-value="item.text"
        label="Texto"
        hint="Até 40 caracteres."
        :error="issues[`strip.items[${index}].text`] ?? null"
        @update:model-value="setItem(index, { text: $event })"
      />
      <div class="icon">
        <BaseSelect
          :model-value="item.icon"
          label="Ícone"
          :options="iconOptions"
          :error="issues[`strip.items[${index}].icon`] ?? null"
          @update:model-value="pickIcon(index, $event)"
        />
        <div
          v-if="item.icon !== ''"
          class="icon__preview"
          aria-hidden="true"
        >
          <component
            :is="stripIconComponents[item.icon]"
            :size="28"
          />
        </div>
      </div>
      <BaseSelect
        :model-value="item.kind"
        label="Tipo"
        :options="kinds"
        @update:model-value="pickKind(index, $event)"
      />
      <template v-if="item.kind !== 'info'">
        <BaseSelect
          :model-value="item.target"
          label="Leva para"
          :options="targetOptions"
          :error="issues[`strip.items[${index}].target`] ?? null"
          @update:model-value="pickTarget(index, $event)"
        />
        <BaseInput
          v-if="item.target === 'external'"
          :model-value="item.url"
          label="Endereço externo"
          type="text"
          :hint="externalHint"
          :placeholder="httpsPlaceholder"
          inputmode="url"
          :error="issues[`strip.items[${index}].url`] ?? null"
          @update:model-value="setItem(index, { url: $event })"
        />
        <p
          v-if="hidden(item, state)"
          class="hint"
        >
          Destino oculto: este item aparece só como texto na loja.
        </p>
      </template>
      <RowActions
        noun="item"
        :index="index"
        :count="model.items.length"
        @up="move(index, -1)"
        @down="move(index, 1)"
        @remove="removeItem(index)"
      />
    </fieldset>

    <BaseButton
      data-list-add
      :disabled="full"
      @click="addItem"
    >
      <IconPlus
        :size="16"
        aria-hidden="true"
      />
      Adicionar item
    </BaseButton>
    <p
      v-if="full"
      class="hint"
    >
      Use até 4 itens.
    </p>

    <div class="actions enc-sheet-actions">
      <BaseButton
        type="submit"
        :disabled="busy"
      >
        Salvar
      </BaseButton>
    </div>
  </form>
</template>

<style scoped>
.tab {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-3);
  min-width: 0;
  max-width: 560px;
}
p {
  margin: 0;
}
.hint {
  color: var(--enc-ink-secondary);
}
.error {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.item {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
  align-self: stretch;
  min-width: 0;
  margin: 0;
  padding: var(--enc-space-3);
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
}
legend {
  padding: 0 4px;
  font-weight: 600;
}
.icon {
  display: flex;
  align-items: flex-end;
  gap: var(--enc-space-3);
}
.icon :deep(.enc-field) {
  flex: 1;
}
.icon__preview {
  flex: none;
  align-self: center;
  margin-top: var(--enc-space-5);
}
.actions {
  display: flex;
  gap: var(--enc-space-2);
}

@media (max-width: 640px) {
  .tab {
    align-items: stretch;
  }
}
</style>
