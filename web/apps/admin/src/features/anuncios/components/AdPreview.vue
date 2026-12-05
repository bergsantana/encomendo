<script setup lang="ts">
/**
 * AdPreview is "Prévia do anúncio" beside the creative fields of "Novo anúncio":
 * the photo, the text as it will read, and the title or the welcome message of
 * the kind of ad. It shows what the store typed, close to where it types it; it
 * is a sketch, not Meta's own rendering, so it says so. Text is shown as text.
 */
import type { AdKind } from '@encomendo/api'
import { computed } from 'vue'

import { kindWord } from '../labels'

const props = defineProps<{
  /** photoUrl is the chosen photo, or the store page's cover; absent before a choice. */
  photoUrl?: string | null
  text: string
  kind: AdKind
  headline: string
  welcomeMessage: string
  /** showKind is false on step 1, where the kind is not chosen yet. */
  showKind: boolean
}>()

/** second is the line the kind adds under the text: the title of a visit, the first message of a conversation. */
const second = computed(() => {
  if (!props.showKind) return ''
  if (props.kind === 'traffic') return props.headline
  if (props.kind === 'whatsapp') return props.welcomeMessage
  return ''
})
</script>

<template>
  <div class="preview">
    <img
      v-if="photoUrl"
      class="photo"
      :src="photoUrl"
      alt=""
    >
    <p
      v-else
      class="empty"
    >
      A foto aparece aqui depois que você escolher o que anunciar.
    </p>
    <p
      v-if="text"
      class="text"
    >
      {{ text }}
    </p>
    <p
      v-else
      class="empty"
    >
      O texto aparece aqui enquanto você escreve.
    </p>
    <p
      v-if="second"
      class="second"
    >
      {{ second }}
    </p>
    <p
      v-if="showKind"
      class="kind"
    >
      {{ kindWord[kind] }}
    </p>
    <p class="note">
      É só uma prévia: a Meta pode mostrar o anúncio um pouco diferente.
    </p>
  </div>
</template>

<style scoped>
.preview {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-3);
  min-width: 0;
}
p {
  margin: 0;
}
.photo {
  width: 100%;
  max-height: 260px;
  border-radius: var(--enc-radius-card);
  background: var(--enc-ground);
  object-fit: cover;
}
.text {
  white-space: pre-line;
  overflow-wrap: anywhere;
}
.second {
  font-weight: 600;
  overflow-wrap: anywhere;
}
.kind {
  align-self: flex-start;
  padding: 2px var(--enc-space-2);
  border: 1px solid var(--enc-secondary-border);
  border-radius: var(--enc-radius-badge);
  font-size: 12px;
  font-weight: 600;
}
.empty,
.note {
  color: var(--enc-ink-secondary);
}
</style>
