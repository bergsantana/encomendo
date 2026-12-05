<script setup lang="ts">
/**
 * NotTakingOrdersNotice is the quiet line under the store header while the
 * store takes no order through its page: "Esta loja ainda não recebe pedidos
 * pelo site." with "Falar com a loja" when the store has a WhatsApp (ADR
 * 0048). The page stays browsable; the cart still fills. It says nothing of
 * why, because the reason (an Asaas account not approved) is the store's
 * business, never the client's (rule 7).
 */
import { safeWhatsappUrl } from '@encomendo/storefront'
import { computed } from 'vue'

import { notTakingOrdersWords } from '../errors'

const props = defineProps<{
  /** whatsappUrl is the `wa.me` link the API sends for the store; without it there is no link. */
  whatsappUrl?: string
}>()

const whatsapp = computed(() => safeWhatsappUrl(props.whatsappUrl))
</script>

<template>
  <div class="not-taking">
    <p class="not-taking__text">
      {{ notTakingOrdersWords }}
    </p>
    <a
      v-if="whatsapp"
      class="not-taking__link"
      :href="whatsapp"
      target="_blank"
      rel="noopener noreferrer"
    >Falar com a loja</a>
  </div>
</template>

<style scoped>
.not-taking {
  box-sizing: border-box;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 16px;
  max-width: 720px;
  margin: 0 auto;
  padding: 8px 16px;
  border-bottom: 1px solid var(--enc-hairline);
  color: var(--enc-ink-secondary);
}
.not-taking__text {
  margin: 0;
}
.not-taking__link {
  display: inline-flex;
  align-items: center;
  min-height: var(--enc-control-height);
  color: var(--enc-ink);
  font-weight: 600;
}
</style>
