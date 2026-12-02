<script setup lang="ts">
/**
 * PhotoSlot is one photo of the page (the logo, the cover or the footer
 * photo): the photo as saved, its hint, "Enviar" or "Trocar" and "Remover".
 * They change on the server at once, not with a group's "Salvar", so every
 * control waits while any slot is being sent.
 */
import type { PortalPhotoSlot } from '@encomendo/api'
import { BaseButton } from '@encomendo/ui'
import { useId } from 'vue'

const props = defineProps<{
  photo: PortalPhotoSlot
  /** legend names the photo ("Logo", "Foto de capa", "Imagem do rodapé"). */
  legend: string
  hint: string
  /** url is the photo as saved, or undefined when there is none. */
  url?: string
  /** uploading is the slot being sent or removed, or null when none is. */
  uploading: PortalPhotoSlot | null
}>()

const emit = defineEmits<{
  upload: [slot: PortalPhotoSlot, file: File]
  remove: [slot: PortalPhotoSlot]
}>()

const prefix = useId()

function chosen(event: Event): void {
  const input = event.target
  if (!(input instanceof HTMLInputElement) || input.files === null) return
  const file = input.files[0]
  // The same file can be chosen again after a refusal.
  input.value = ''
  if (file !== undefined) emit('upload', props.photo, file)
}
</script>

<template>
  <fieldset class="photo">
    <legend>{{ legend }}</legend>
    <img
      v-if="url"
      :src="url"
      :alt="`${legend} atual`"
      :class="`photo__image photo__image--${photo}`"
    >
    <p class="hint">
      {{ hint }}
    </p>
    <div class="row">
      <label
        class="pick"
        :for="`${prefix}-file`"
      >{{ url ? 'Trocar' : 'Enviar' }}<span class="enc-visually-hidden">{{ ` ${legend.toLowerCase()}` }}</span></label>
      <input
        :id="`${prefix}-file`"
        class="enc-visually-hidden"
        type="file"
        accept="image/jpeg,image/png,image/webp"
        :disabled="uploading !== null"
        @change="chosen"
      >
      <BaseButton
        v-if="url"
        :disabled="uploading !== null"
        :aria-label="`Remover ${legend.toLowerCase()}`"
        @click="emit('remove', photo)"
      >
        Remover
      </BaseButton>
      <span
        v-if="uploading === photo"
        role="status"
        class="hint"
      >Enviando a foto…</span>
    </div>
  </fieldset>
</template>

<style scoped>
p {
  margin: 0;
}
.hint {
  color: var(--enc-ink-secondary);
}
fieldset {
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-width: 0;
  margin: 0;
  padding: 12px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
}
legend {
  padding: 0 4px;
  font-weight: 600;
}
.photo__image {
  max-width: 100%;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  object-fit: cover;
}
.photo__image--logo {
  width: 96px;
  height: 96px;
  object-fit: contain;
}
.photo__image--cover,
.photo__image--footer {
  width: 320px;
  height: 107px;
}
.row {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
}
.pick {
  display: inline-flex;
  align-items: center;
  height: var(--enc-control-height, 32px);
  padding: 0 14px;
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
  font-weight: 600;
  cursor: pointer;
}
.row:focus-within .pick {
  outline: 2px solid var(--enc-accent);
  outline-offset: 2px;
}

@media (max-width: 640px) {
  .photo__image--cover,
  .photo__image--footer {
    width: 100%;
    height: auto;
    aspect-ratio: 3 / 1;
  }
  .pick {
    justify-content: center;
    min-height: var(--enc-control-height);
  }
  .row > * {
    flex: 1 1 auto;
  }
}
</style>
