<script setup lang="ts">
/**
 * ContaView is "Minha conta", open to every role: the member's name and
 * e-mail (read only), the store and the role there, and the group "Avisos
 * por e-mail" with the switch for store page orders and, while Meta is on in
 * the server, the one for new Interessados (ADR 0043). A switch saves at once
 * and is per store.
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
const shownLeads = ref(false)
watch(
  () => membership.value?.notifyStoreOrders,
  (saved) => (shown.value = saved ?? false),
  { immediate: true },
)
watch(
  () => membership.value?.notifyNewLeads,
  (saved) => (shownLeads.value = saved ?? false),
  { immediate: true },
)

/** statusText is what the live region says: the wait for the membership, or that the switch was saved. */
const statusText = computed(() => (loading.value && membership.value === null && loadError.value === null ? 'Carregando…' : (notice.value ?? '')))

/**
 * toggled saves a switch the moment it changes. The switch stays enabled while saving, so the keyboard keeps its
 * place; a change meanwhile is put back, and a refused save puts the switch where the server last said.
 */
async function toggled(event: Event, which: 'orders' | 'leads'): Promise<void> {
  if (!(event.target instanceof HTMLInputElement)) return
  const shownOf = which === 'orders' ? shown : shownLeads
  if (saving.value) {
    event.target.checked = shownOf.value
    return
  }
  shownOf.value = event.target.checked
  const saved = await (which === 'orders' ? store.setStoreOrders(shownOf.value) : store.setNewLeads(shownOf.value))
  if (!saved) shownOf.value = (which === 'orders' ? membership.value?.notifyStoreOrders : membership.value?.notifyNewLeads) ?? false
}
</script>

<template>
  <section class="conta">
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
              @change="toggled($event, 'orders')"
            >
            Avisar quando chegar um pedido pela página da loja
          </label>
          <label
            v-if="membership.notifyNewLeads !== undefined"
            class="enc-check"
          >
            <input
              type="checkbox"
              role="switch"
              :checked="shownLeads"
              :aria-disabled="saving"
              :aria-describedby="hintId"
              @change="toggled($event, 'leads')"
            >
            Avisar quando chegar um novo interessado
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
.conta {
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
  .conta {
    align-items: stretch;
  }
}
</style>
