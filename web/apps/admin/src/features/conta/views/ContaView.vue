<script setup lang="ts">
/**
 * ContaView is "Minha conta", open to every role: the member's name and
 * e-mail (read only), the store and the role there, and the group "Avisos
 * por e-mail" with the switch for store page orders. The switch saves at
 * once and is per store.
 */
import { BaseButton, PageHeader } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { computed, onMounted, ref, useId, watch } from 'vue'

import { roleLabel } from '../../members/roles'
import { useSessionStore } from '../../../stores/session'
import { useAccountStore } from '../store'

const store = useAccountStore()
const { membership, loading, loadError, saving, notice, saveError, conflict } = storeToRefs(store)
const { user } = storeToRefs(useSessionStore())
const hintId = useId()

onMounted(() => store.open())

// What the switch shows: it flips at once, and goes back to what the server last said if the save is refused.
const shown = ref(false)
watch(
  () => membership.value?.notifyStoreOrders,
  (saved) => (shown.value = saved ?? false),
  { immediate: true },
)

/** statusText is what the live region says: the wait for the membership, or that the switch was saved. */
const statusText = computed(() => (loading.value && membership.value === null && loadError.value === null ? 'Carregando…' : (notice.value ?? '')))

async function toggled(event: Event): Promise<void> {
  if (!(event.target instanceof HTMLInputElement)) return
  // The switch stays enabled while saving, so the keyboard keeps its place; a change meanwhile is put back.
  if (saving.value) {
    event.target.checked = shown.value
    return
  }
  shown.value = event.target.checked
  if (!(await store.setStoreOrders(shown.value))) shown.value = membership.value?.notifyStoreOrders ?? false
}
</script>

<template>
  <section class="account">
    <PageHeader title="Minha conta" />

    <dl class="facts">
      <div>
        <dt>Nome</dt>
        <dd>{{ user?.name }}</dd>
      </div>
      <div>
        <dt>E-mail</dt>
        <dd>{{ user?.email }}</dd>
      </div>
    </dl>

    <div
      v-if="loadError"
      class="alert"
    >
      <p role="alert">
        {{ loadError }}
      </p>
      <BaseButton @click="store.open()">
        Tentar de novo
      </BaseButton>
    </div>

    <div class="rest">
      <template v-if="membership">
        <p>Loja: {{ membership.storeName }}</p>
        <p>Papel: {{ roleLabel(membership.role) }}</p>

        <fieldset>
          <legend>Avisos por e-mail</legend>
          <label class="enc-check">
            <input
              type="checkbox"
              role="switch"
              :checked="shown"
              :aria-disabled="saving"
              :aria-describedby="hintId"
              @change="toggled"
            >
            Avisar quando chegar um pedido pela página da loja
          </label>
          <p
            :id="hintId"
            class="muted"
          >
            Vale só para esta loja.
          </p>
          <div
            v-if="saveError"
            class="alert"
          >
            <p role="alert">
              {{ saveError }}
            </p>
            <BaseButton
              v-if="conflict"
              @click="store.open()"
            >
              Recarregar
            </BaseButton>
          </div>
        </fieldset>
      </template>
      <!-- Always in the page, so a screen reader hears the text arrive: "Carregando…", "Aviso ligado.". -->
      <p role="status">
        {{ statusText }}
      </p>
    </div>
  </section>
</template>

<style scoped>
.account {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: 12px;
}
p {
  margin: 0;
}
.rest {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.facts {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin: 0;
}
.facts dt {
  color: var(--enc-ink-secondary);
}
.facts dd {
  margin: 0;
  font-weight: 600;
  overflow-wrap: anywhere;
}
fieldset {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin: 8px 0 0;
  padding: 12px 16px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
legend {
  padding: 0 4px;
  font-weight: 600;
}
.muted {
  color: var(--enc-ink-secondary);
}
.alert {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 12px;
}
[role='alert'] {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
[role='status'] {
  font-weight: 600;
}

/* Phone: one full-width column. */
@media (max-width: 640px) {
  .account {
    align-items: stretch;
  }
}
</style>
