<script setup lang="ts">
/**
 * HeaderTab is "Cabeçalho" (ADR 0037): what the header shows of the store
 * ("Logo e nome", "Só o logo", "Só o nome"), up to three links to sections of
 * the page, and the cart. A link is words and a section, never an address or
 * an anchor typed by the owner. A link whose section is off is kept and
 * marked "Destino oculto": the page leaves it out until the section is back.
 */
import type { HeaderBrand } from '@encomendo/api'
import { sectionTargets, targetAvailable } from '@encomendo/storefront'
import type { SectionState } from '@encomendo/storefront'
import { BaseButton, BaseInput, BaseSelect, IconPlus } from '@encomendo/ui'
import { computed, ref, useId } from 'vue'

import { type HeaderDraft, type Issues, maxHeaderLinks } from '../form'
import { useListRows } from '../useListRows'
import RowActions from './RowActions.vue'

defineProps<{
  /** state says which sections the page shows in the draft, to mark a link to one that is off. */
  state: SectionState
  issues: Issues
  busy: boolean
}>()

const model = defineModel<HeaderDraft>({ required: true })

const emit = defineEmits<{
  save: []
}>()

const prefix = useId()
const root = ref<HTMLElement | null>(null)
const rows = useListRows(root, () => model.value.links.length)

const brands: readonly { value: HeaderBrand; label: string }[] = [
  { value: 'logo_name', label: 'Logo e nome' },
  { value: 'logo', label: 'Só o logo' },
  { value: 'name', label: 'Só o nome' },
]

const carts: readonly { value: HeaderDraft['cart']; label: string }[] = [
  { value: '', label: 'Não mostrar no cabeçalho' },
  { value: 'icon', label: 'Só ícone' },
  { value: 'icon_text', label: 'Ícone e texto' },
  { value: 'text', label: 'Só texto' },
]

const targetOptions = sectionTargets.map((entry) => ({ value: entry.target, label: entry.label }))
const full = computed(() => model.value.links.length >= maxHeaderLinks)

function set(patch: Partial<HeaderDraft>): void {
  model.value = { ...model.value, ...patch }
}

function setLink(index: number, patch: Partial<HeaderDraft['links'][number]>): void {
  set({ links: model.value.links.map((link, position) => (position === index ? { ...link, ...patch } : link)) })
}

function move(index: number, by: -1 | 1): void {
  const links = [...model.value.links]
  const moved = links[index]
  const other = links[index + by]
  if (moved === undefined || other === undefined) return
  links[index] = other
  links[index + by] = moved
  set({ links })
  void rows.moved(index, by)
}

function addLink(): void {
  set({ links: [...model.value.links, { label: '', target: 'kits' }] })
  void rows.added()
}

function removeLink(index: number): void {
  set({ links: model.value.links.filter((_, position) => position !== index) })
  void rows.removed(index)
}

function pickTarget(index: number, value: string): void {
  const found = sectionTargets.find((entry) => entry.target === value)
  if (found !== undefined) setLink(index, { target: found.target })
}
</script>

<template>
  <form
    ref="root"
    class="tab"
    aria-label="Cabeçalho"
    novalidate
    @submit.prevent="emit('save')"
  >
    <fieldset>
      <legend>Mostrar</legend>
      <label
        v-for="brand in brands"
        :key="brand.value"
        class="enc-check"
      >
        <input
          type="radio"
          :name="`${prefix}-brand`"
          :value="brand.value"
          :checked="model.brand === brand.value"
          @change="set({ brand: brand.value })"
        >
        {{ brand.label }}
      </label>
    </fieldset>

    <fieldset>
      <legend>Links do cabeçalho</legend>
      <p class="hint">
        Até 3 links para partes da página.
      </p>
      <p
        v-if="issues['header.links']"
        role="alert"
        class="error"
      >
        {{ issues['header.links'] }}
      </p>
      <fieldset
        v-for="(link, index) in model.links"
        :key="rows.ids.value[index] ?? index"
        :data-row-id="rows.ids.value[index]"
        class="link"
      >
        <legend>{{ `Link ${index + 1}` }}</legend>
        <BaseInput
          :model-value="link.label"
          label="Texto do link"
          hint="Até 24 caracteres."
          :error="issues[`header.links[${index}].label`] ?? null"
          @update:model-value="setLink(index, { label: $event })"
        />
        <BaseSelect
          :model-value="link.target"
          label="Leva para"
          :options="targetOptions"
          :error="issues[`header.links[${index}].target`] ?? null"
          @update:model-value="pickTarget(index, $event)"
        />
        <p
          v-if="!targetAvailable(link.target, state)"
          class="hint"
        >
          Destino oculto: este link não aparece na loja.
        </p>
        <RowActions
          noun="link"
          :index="index"
          :count="model.links.length"
          @up="move(index, -1)"
          @down="move(index, 1)"
          @remove="removeLink(index)"
        />
      </fieldset>
      <BaseButton
        data-list-add
        :disabled="full"
        @click="addLink"
      >
        <IconPlus
          :size="16"
          aria-hidden="true"
        />
        Adicionar link
      </BaseButton>
      <p
        v-if="full"
        class="hint"
      >
        Use até 3 links.
      </p>
    </fieldset>

    <fieldset>
      <legend>Carrinho no cabeçalho</legend>
      <label
        v-for="cart in carts"
        :key="cart.value"
        class="enc-check"
      >
        <input
          type="radio"
          :name="`${prefix}-cart`"
          :value="cart.value"
          :checked="model.cart === cart.value"
          @change="set({ cart: cart.value })"
        >
        {{ cart.label }}
      </label>
      <BaseInput
        v-if="model.cart !== ''"
        :model-value="model.cartLabel"
        label="Texto do carrinho"
        hint="Até 20 caracteres. Vazio: Carrinho."
        placeholder="Carrinho"
        :error="issues['header.cartLabel'] ?? null"
        @update:model-value="set({ cartLabel: $event })"
      />
    </fieldset>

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
  gap: var(--enc-space-4);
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
fieldset {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-3);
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
.link {
  align-self: stretch;
}
.link :deep(.enc-field) {
  align-self: stretch;
}
.actions {
  display: flex;
  gap: var(--enc-space-2);
}

@media (max-width: 640px) {
  fieldset > .enc-button {
    align-self: stretch;
  }
  .link > :deep(.row-actions) {
    align-self: stretch;
  }
}
</style>
