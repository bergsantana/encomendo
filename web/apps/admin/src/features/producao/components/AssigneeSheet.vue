<script setup lang="ts">
/**
 * AssigneeSheet is "Escolher responsável": the store's team, one button per
 * person who can make jobs, and "Cancelar". A refusal of the choice shows
 * above the list. A full-screen sheet on the phone.
 */
import type { Member } from '@encomendo/api'
import { BaseButton, BaseDialog } from '@encomendo/ui'

import { roleLabel } from '../../members/roles'
import { noTeamMessage, teamLoadingMessage } from '../labels'
import type { Problem } from '../store'

defineProps<{
  /** name is the item the responsável is for. */
  name: string
  team: readonly Member[]
  loaded: boolean
  loading: boolean
  error: string | null
  problem: Problem | null
  /** currentId is who is responsável now, marked in the list. */
  currentId: string | null
  busy: boolean
}>()

const emit = defineEmits<{
  pick: [member: Member]
  retry: []
  reload: []
  close: []
}>()
</script>

<template>
  <BaseDialog
    title="Escolher responsável"
    variant="drawer"
    @close="emit('close')"
  >
    <div class="sheet">
      <p class="subject">
        <strong>{{ name }}</strong>
      </p>
      <div
        v-if="problem"
        class="alert"
      >
        <p role="alert">
          {{ problem.text }}
        </p>
        <BaseButton
          v-if="problem.stale"
          @click="emit('reload')"
        >
          Recarregar
        </BaseButton>
      </div>
      <div
        v-if="error"
        class="alert"
      >
        <p role="alert">
          {{ error }}
        </p>
        <BaseButton @click="emit('retry')">
          Tentar de novo
        </BaseButton>
      </div>
      <p
        v-if="loading && !loaded"
        class="muted"
      >
        {{ teamLoadingMessage }}
      </p>
      <ul
        v-if="team.length > 0"
        class="team"
        aria-label="Equipe"
      >
        <li
          v-for="member in team"
          :key="member.userId"
        >
          <BaseButton
            :disabled="busy"
            :aria-current="member.userId === currentId ? 'true' : undefined"
            @click="emit('pick', member)"
          >
            <span>{{ member.name }}</span>
            <span class="role">{{ roleLabel(member.role) }}</span>
          </BaseButton>
        </li>
      </ul>
      <p
        v-else-if="loaded && !loading"
        class="muted"
      >
        {{ noTeamMessage }}
      </p>
      <div class="buttons enc-sheet-actions">
        <BaseButton @click="emit('close')">
          Cancelar
        </BaseButton>
      </div>
    </div>
  </BaseDialog>
</template>

<style scoped>
.sheet {
  display: flex;
  flex-direction: column;
  gap: 16px;
}
p {
  margin: 0;
}
.muted,
.role {
  color: var(--enc-ink-secondary);
}
.alert {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px 12px;
}
.alert p {
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
.team {
  display: flex;
  flex-direction: column;
  gap: 8px;
  margin: 0;
  padding: 0;
  list-style: none;
}
.team .enc-button {
  display: flex;
  justify-content: space-between;
  gap: 12px;
  width: 100%;
  text-align: left;
}
.team .enc-button[aria-current='true'] {
  box-shadow: inset 0 0 0 2px var(--enc-accent);
}
.buttons {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
</style>
