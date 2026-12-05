<script setup lang="ts">
/**
 * UnpaidView is the blocking screen of a store suspended or cancelled for not
 * paying Encomendo (ADR 0049), for everyone but its Dono, who is taken to
 * Configurações › Plano instead. It says what happened and who can fix it, and
 * leaves through "Trocar de loja" or "Sair"; it shows nothing of the store.
 */
import { BaseButton } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { RouterLink } from 'vue-router'

import AuthCard from '../../auth/components/AuthCard.vue'
import { useAuthStore } from '../../auth/store'

const auth = useAuthStore()
const { loggingOut, logOutError } = storeToRefs(auth)
</script>

<template>
  <AuthCard>
    <h1>Loja suspensa</h1>
    <p role="status">
      Esta loja está suspensa por falta de pagamento do Encomendo. Fale com o Dono da loja.
    </p>
    <RouterLink
      :to="{ name: 'stores' }"
      class="switch"
    >
      Trocar de loja
    </RouterLink>
    <BaseButton
      :disabled="loggingOut"
      @click="auth.logOut()"
    >
      Sair
    </BaseButton>
    <p
      v-if="logOutError"
      role="alert"
    >
      {{ logOutError }}
    </p>
  </AuthCard>
</template>

<style scoped>
h1 {
  margin: 0;
  font-size: 20px;
}
p {
  margin: 0;
}
.switch {
  display: inline-flex;
  align-items: center;
  min-height: var(--enc-control-height);
}
</style>
