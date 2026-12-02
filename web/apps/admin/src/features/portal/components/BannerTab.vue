<script setup lang="ts">
/**
 * BannerTab is "Banner principal": the cover photo and the point of it that
 * stays in view, then the title, text and button the styles draw over it, and
 * how the text reads over the photo. The photo changes on the server at once;
 * the rest is saved with "Salvar". On Padrão the cover sits under the header
 * with no title or button (ADR 0036), and the tab says so.
 */
import type { Attribute, PortalPhotoSlot, Storefront, StoreWords } from '@encomendo/api'
import type { SectionState } from '@encomendo/storefront'
import { BaseButton } from '@encomendo/ui'
import { computed } from 'vue'

import { fitQuestionFor, type HeroDraft, type Issues } from '../form'
import FocalPointPicker from './FocalPointPicker.vue'
import HeroFields from './HeroFields.vue'
import PhotoSlot from './PhotoSlot.vue'

const props = withDefaults(
  defineProps<{
    storefront: Storefront
    uploading: PortalPhotoSlot | null
    photoError: string | null
    busy: boolean
    /** styled says the page has a style; without one it is Padrão. */
    styled: boolean
    /** state says which destinations lead somewhere in the draft. */
    state: SectionState
    /** filterAttributeId is the drafted "Filtro da página", whose question is a destination. */
    filterAttributeId: string
    attributes: readonly Attribute[]
    words: StoreWords
    issues: Issues
    /** storeName and description are the placeholders of "Título" and "Texto". */
    storeName?: string
    description?: string
  }>(),
  { storeName: '', description: '' },
)

const hero = defineModel<HeroDraft>('hero', { required: true })

const emit = defineEmits<{
  upload: [slot: PortalPhotoSlot, file: File]
  remove: [slot: PortalPhotoSlot]
  save: []
}>()

/** fitQuestion is the question of the drafted filter, worded as the page asks it, or null with no filter. */
const fitQuestion = computed(() => {
  const attribute = props.attributes.find((candidate) => candidate.id === props.filterAttributeId)
  return attribute === undefined ? null : fitQuestionFor(attribute, props.words)
})
</script>

<template>
  <form
    class="tab"
    aria-label="Banner principal"
    novalidate
    @submit.prevent="emit('save')"
  >
    <p
      v-if="photoError"
      role="alert"
      class="error"
    >
      {{ photoError }}
    </p>
    <p
      v-if="!styled"
      class="note"
    >
      No estilo Padrão, a foto aparece abaixo do cabeçalho, sem título nem botão. Escolha um estilo em Identidade e cores para usar o banner completo.
    </p>

    <PhotoSlot
      photo="cover"
      legend="Foto de capa"
      hint="Larga, com pelo menos 1200 × 400 px. JPEG, PNG ou WebP até 5 MB."
      :url="storefront.cover?.url"
      :uploading="uploading"
      @upload="(slot, file) => emit('upload', slot, file)"
      @remove="emit('remove', $event)"
    />
    <FocalPointPicker
      v-if="storefront.cover"
      v-model="hero.focal"
      :src="storefront.cover.url"
      :error="issues['hero.focalPoint'] ?? null"
    />

    <HeroFields
      v-model:hero="hero"
      :issues="issues"
      :state="state"
      :fit-question="fitQuestion"
      :fit-fallback="words.fitsQuestion ?? 'Filtro da página'"
      :store-name="storeName"
      :description="description"
      :on-photo="storefront.cover !== undefined"
    />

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
}
p {
  margin: 0;
}
.error {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.note {
  padding: var(--enc-space-3);
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
.actions {
  display: flex;
  gap: var(--enc-space-2);
}
</style>
