<script setup lang="ts">
/**
 * LookTab is "Aparência": the logo and the cover photo, each with "Enviar",
 * "Trocar" and "Remover" (they change on the server at once), and "Cor da
 * loja" as named swatches. The colour is saved with "Salvar". The swatch
 * names and values are the storefront package's, so the preview and the
 * store page paint the same colour. Colour never stands alone: the chosen
 * swatch carries a check and its name.
 */
import type { PaletteColour, PortalPhotoSlot, Storefront } from '@encomendo/api'
import { BaseButton, IconCheck } from '@encomendo/ui'
import { paletteColours, paletteHex, paletteNames } from '@encomendo/storefront'
import { useId } from 'vue'

defineProps<{
  storefront: Storefront
  /** uploading is the slot being sent or removed; every photo control waits while one is. */
  uploading: PortalPhotoSlot | null
  photoError: string | null
  busy: boolean
}>()

const colour = defineModel<PaletteColour>('colour', { required: true })

const emit = defineEmits<{
  upload: [slot: PortalPhotoSlot, file: File]
  remove: [slot: PortalPhotoSlot]
  save: []
}>()

const prefix = useId()

function chosen(slot: PortalPhotoSlot, event: Event): void {
  const input = event.target
  if (!(input instanceof HTMLInputElement) || input.files === null) return
  const file = input.files[0]
  // The same file can be chosen again after a refusal.
  input.value = ''
  if (file !== undefined) emit('upload', slot, file)
}

const slots: { slot: PortalPhotoSlot; legend: string; hint: string }[] = [
  { slot: 'logo', legend: 'Logo', hint: 'Quadrada, com pelo menos 256 px. JPEG, PNG ou WebP até 5 MB.' },
  { slot: 'cover', legend: 'Foto de capa', hint: 'Larga, com pelo menos 1200 × 400 px. JPEG, PNG ou WebP até 5 MB.' },
]
</script>

<template>
  <form
    class="tab"
    aria-label="Aparência"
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
    <fieldset
      v-for="entry in slots"
      :key="entry.slot"
      class="photo"
    >
      <legend>{{ entry.legend }}</legend>
      <img
        v-if="storefront[entry.slot]"
        :src="storefront[entry.slot]?.url"
        :alt="`${entry.legend} atual`"
        :class="`photo__image photo__image--${entry.slot}`"
      >
      <p class="hint">
        {{ entry.hint }}
      </p>
      <div class="row">
        <label
          class="pick"
          :for="`${prefix}-${entry.slot}`"
        >{{ storefront[entry.slot] ? 'Trocar' : 'Enviar' }}<span class="enc-visually-hidden">{{ ` ${entry.legend.toLowerCase()}` }}</span></label>
        <input
          :id="`${prefix}-${entry.slot}`"
          class="enc-visually-hidden"
          type="file"
          accept="image/jpeg,image/png,image/webp"
          :disabled="uploading !== null"
          @change="chosen(entry.slot, $event)"
        >
        <BaseButton
          v-if="storefront[entry.slot]"
          :disabled="uploading !== null"
          :aria-label="`Remover ${entry.legend.toLowerCase()}`"
          @click="emit('remove', entry.slot)"
        >
          Remover
        </BaseButton>
        <span
          v-if="uploading === entry.slot"
          role="status"
          class="hint"
        >Enviando a foto…</span>
      </div>
    </fieldset>

    <fieldset class="colours">
      <legend>Cor da loja</legend>
      <label
        v-for="key in paletteColours"
        :key="key"
        class="swatch enc-check"
        :class="{ 'swatch--chosen': colour === key }"
      >
        <input
          v-model="colour"
          type="radio"
          name="colour"
          :value="key"
        >
        <span
          class="swatch__chip"
          :style="{ background: paletteHex[key] }"
          aria-hidden="true"
        >
          <IconCheck
            v-if="colour === key"
            :size="16"
            aria-hidden="true"
          />
        </span>
        {{ paletteNames[key] }}
      </label>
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
  gap: 16px;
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
  gap: 8px;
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
.photo__image--cover {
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
.colours {
  flex-direction: row;
  flex-wrap: wrap;
  gap: 8px 16px;
}
.swatch {
  align-items: center;
}
.swatch__chip {
  display: inline-grid;
  place-items: center;
  width: 24px;
  height: 24px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-badge);
  color: #fff;
}
.swatch--chosen {
  font-weight: 600;
}
.actions {
  display: flex;
  gap: 8px;
}

@media (max-width: 640px) {
  .photo__image--cover {
    width: 100%;
    height: auto;
    aspect-ratio: 3 / 1;
  }
  .pick {
    justify-content: center;
    min-height: var(--enc-control-height);
  }
}
</style>
