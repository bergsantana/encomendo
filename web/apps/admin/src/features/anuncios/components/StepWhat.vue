<script setup lang="ts">
/**
 * StepWhat is step 1 of "Novo anúncio", "O que anunciar": an item, a kit,
 * "Monte o seu" or the store page; the photo (one of the item's or kit's, or the
 * store page's cover; "Monte o seu" and the page use the cover only); the text
 * above the photo; and the name only the store sees. "Buscar item" and
 * "Buscar kit" open the catalog search of Novo pedido, which offers no archived
 * one. The draft is the parent's; this step only edits it and asks the store
 * for the rest.
 */
import type { ItemSummary, KitSummary, Photo } from '@encomendo/api'
import { BaseButton, BaseInput } from '@encomendo/ui'
import { ref } from 'vue'
import { RouterLink } from 'vue-router'

import CatalogPicker from '../../pedidos/components/CatalogPicker.vue'
import { coverChoice, type Errors, limits, type NewAdDraft, type TargetKind } from '../newAdForm'
import AdTextArea from './AdTextArea.vue'

const draft = defineModel<NewAdDraft>('draft', { required: true })

defineProps<{
  errors: Errors
  photos: readonly Photo[]
  photosLoading: boolean
  photosError: string | null
  hasCover: boolean
  coverUrl: string | undefined
  items: readonly ItemSummary[]
  kits: readonly KitSummary[]
  searching: boolean
  pickerError: string | null
}>()

const emit = defineEmits<{
  chooseKind: [kind: TargetKind]
  search: [what: 'items' | 'kits', text: string]
  chooseTarget: [id: string]
  typeName: [text: string]
}>()

const kinds: readonly { value: TargetKind; label: string }[] = [
  { value: 'item', label: 'Um item' },
  { value: 'kit', label: 'Um kit' },
  { value: 'build', label: 'Monte o seu' },
  { value: 'page', label: 'A página da loja' },
]

const picking = ref<'items' | 'kits' | null>(null)

function choose(id: string): void {
  picking.value = null
  emit('chooseTarget', id)
}
</script>

<template>
  <div class="step">
    <fieldset class="group">
      <legend>O que você quer anunciar?</legend>
      <label
        v-for="option in kinds"
        :key="option.value"
        class="enc-check"
      >
        <input
          type="radio"
          name="target-kind"
          :value="option.value"
          :checked="draft.targetKind === option.value"
          @change="emit('chooseKind', option.value)"
        >
        {{ option.label }}
      </label>
      <p
        v-if="errors.target"
        class="error"
        role="alert"
      >
        {{ errors.target }}
      </p>
    </fieldset>

    <div
      v-if="draft.targetKind === 'item' || draft.targetKind === 'kit'"
      class="choice"
    >
      <p
        v-if="draft.target"
        class="chosen"
      >
        <span class="muted">{{ draft.targetKind === 'item' ? 'Item escolhido' : 'Kit escolhido' }}</span>
        <strong>{{ draft.target.name }}</strong>
      </p>
      <BaseButton @click="picking = draft.targetKind === 'item' ? 'items' : 'kits'">
        {{ draft.targetKind === 'item' ? 'Buscar item' : 'Buscar kit' }}
      </BaseButton>
    </div>
    <CatalogPicker
      v-if="picking"
      :what="picking"
      :title="picking === 'items' ? 'Buscar item' : 'Buscar kit'"
      :items="items"
      :kits="kits"
      :searching="searching"
      :error="pickerError"
      offer-on-request
      @search="(text) => emit('search', picking ?? 'items', text)"
      @choose="choose"
      @close="picking = null"
    />

    <fieldset
      v-if="draft.targetKind !== ''"
      class="group"
    >
      <legend>Foto</legend>
      <template v-if="draft.targetKind === 'build' || draft.targetKind === 'page'">
        <p
          v-if="hasCover"
          class="muted"
        >
          Este anúncio usa a foto de capa da página da loja.
        </p>
        <p
          v-else
          class="muted"
        >
          A loja ainda não tem foto de capa. Adicione em <RouterLink :to="{ name: 'portal' }">
            Página da loja
          </RouterLink>.
        </p>
        <img
          v-if="hasCover && coverUrl"
          class="photo"
          :src="coverUrl"
          alt=""
        >
      </template>
      <template v-else-if="photosLoading || photosError || draft.target">
        <p
          v-if="photosLoading"
          role="status"
          class="muted"
        >
          Carregando as fotos…
        </p>
        <p
          v-else-if="photosError"
          role="alert"
          class="error"
        >
          {{ photosError }}
        </p>
        <div
          v-else-if="draft.target"
          class="photos"
        >
          <label
            v-for="(photo, index) in photos"
            :key="photo.id"
            class="enc-check photo-choice"
          >
            <input
              v-model="draft.photo"
              type="radio"
              name="ad-photo"
              :value="photo.id"
            >
            <img
              class="photo"
              :src="photo.url"
              alt=""
            >
            Foto {{ index + 1 }}
          </label>
          <label
            v-if="hasCover"
            class="enc-check photo-choice"
          >
            <input
              v-model="draft.photo"
              type="radio"
              name="ad-photo"
              :value="coverChoice"
            >
            <img
              v-if="coverUrl"
              class="photo"
              :src="coverUrl"
              alt=""
            >
            Foto de capa da loja
          </label>
          <p
            v-if="photos.length === 0 && !hasCover"
            class="muted"
          >
            A loja ainda não tem foto de capa. Adicione em <RouterLink :to="{ name: 'portal' }">
              Página da loja
            </RouterLink>.
          </p>
        </div>
      </template>
      <p
        v-else
        class="muted"
      >
        Escolha {{ draft.targetKind === 'item' ? 'o item' : 'o kit' }} para ver as fotos.
      </p>
      <p
        v-if="errors.photo"
        class="error"
        role="alert"
      >
        {{ errors.photo }}
      </p>
    </fieldset>

    <AdTextArea
      v-model="draft.text"
      label="Texto do anúncio"
      :limit="limits.text"
      hint="Aparece acima da foto. A Meta mostra as primeiras linhas e esconde o resto em &quot;Ver mais&quot;."
      :error="errors.text ?? null"
    />

    <BaseInput
      :model-value="draft.name"
      label="Nome do anúncio"
      hint="Só para você achar o anúncio no Encomendo. Os clientes não veem."
      :error="errors.name ?? null"
      @update:model-value="emit('typeName', $event)"
    />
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
  gap: var(--enc-space-1);
  min-width: 0;
  margin: 0;
  padding: 0;
  border: 0;
}
legend {
  padding: 0;
  font-weight: 600;
}
.choice {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: var(--enc-space-2) var(--enc-space-3);
}
.chosen {
  display: flex;
  flex-direction: column;
}
.muted {
  color: var(--enc-ink-secondary);
}
.error {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.photos {
  display: flex;
  flex-wrap: wrap;
  gap: var(--enc-space-2) var(--enc-space-3);
}
.photo-choice {
  flex-wrap: wrap;
}
.photo {
  width: 64px;
  height: 64px;
  border-radius: var(--enc-radius-card);
  object-fit: cover;
}

@media (max-width: 640px) {
  .choice > .enc-button {
    flex: 1 1 100%;
  }
}
</style>
