<script setup lang="ts">
/**
 * MembersView is the Equipe screen: who is on the store's team and with
 * which role, the pending invitations, and the invite form. It needs
 * `members:manage`; when a change takes that away from the member (their
 * own role), they are sent to Hoje.
 */
import type { Invitation, InvitableRole, Member } from '@encomendo/api'
import { BaseButton, PageHeader, PageSection } from '@encomendo/ui'
import { storeToRefs } from 'pinia'
import { nextTick, onMounted, useTemplateRef, watch } from 'vue'
import { useRouter } from 'vue-router'

import { usePermission } from '../../../composables/usePermission'
import { useSessionStore } from '../../../stores/session'
import InvitationsTable from '../components/InvitationsTable.vue'
import InviteForm from '../components/InviteForm.vue'
import MemberRow from '../components/MemberRow.vue'
import { useMembersStore } from '../store'

const store = useMembersStore()
const {
  members,
  membersLoading,
  hasMoreMembers,
  invitations,
  hasMoreInvitations,
  inviting,
  inviteError,
  inviteFieldErrors,
  notice,
  error,
  rowError,
  busy,
} = storeToRefs(store)
const { user } = storeToRefs(useSessionStore())
const canManage = usePermission('members:manage')
const router = useRouter()
const inviteForm = useTemplateRef('inviteForm')
const status = useTemplateRef<HTMLElement>('status')

onMounted(() => store.open())

watch(canManage, (allowed) => {
  if (!allowed) void router.replace({ name: 'hoje' })
})

async function invite(invitation: { email: string; role: InvitableRole }): Promise<void> {
  if (await store.sendInvitation(invitation)) inviteForm.value?.clear()
  else if (inviteFieldErrors.value.email !== undefined) await inviteForm.value?.focusEmail()
}

// The button just clicked is gone or waits (a removed row, a saved role, a
// sent invitation): focus lands on what happened.
async function focusStatus(): Promise<void> {
  await nextTick()
  status.value?.focus()
}

async function changeRole(member: Member, role: InvitableRole): Promise<void> {
  if (await store.changeRole(member, role)) await focusStatus()
}

async function remove(member: Member): Promise<void> {
  if (await store.remove(member)) await focusStatus()
}

async function resend(invitation: Invitation): Promise<void> {
  if (await store.resend(invitation)) await focusStatus()
}

async function revoke(invitation: Invitation): Promise<void> {
  if (await store.revoke(invitation)) await focusStatus()
}
</script>

<template>
  <section class="members">
    <PageHeader title="Equipe" />
    <p
      v-if="notice"
      ref="status"
      role="status"
      tabindex="-1"
    >
      {{ notice }}
    </p>
    <p
      v-if="error"
      role="alert"
    >
      {{ error }}
    </p>
    <BaseButton
      v-if="error && members.length === 0 && !membersLoading"
      class="members__retry"
      @click="store.open()"
    >
      Tentar de novo
    </BaseButton>

    <div class="members__grid">
      <PageSection
        class="members__list"
        title="Membros"
        surface
      >
        <table
          v-if="members.length > 0"
          class="enc-cards enc-cards--rows"
        >
          <thead>
            <tr>
              <th scope="col">
                Nome
              </th>
              <th scope="col">
                E-mail
              </th>
              <th scope="col">
                Papel
              </th>
              <th scope="col">
                <span class="enc-visually-hidden">Ações</span>
              </th>
            </tr>
          </thead>
          <tbody>
            <MemberRow
              v-for="member in members"
              :key="member.userId"
              :member="member"
              :is-me="member.userId === user?.id"
              :busy="busy === member.userId"
              :error="rowError?.key === member.userId ? rowError.message : null"
              @change-role="(role) => changeRole(member, role)"
              @remove="remove(member)"
            />
          </tbody>
        </table>
        <p
          v-else-if="membersLoading"
          class="loading"
        >
          Carregando a equipe…
        </p>
        <div
          v-if="hasMoreMembers"
          class="more"
        >
          <BaseButton @click="store.loadMoreMembers()">
            Carregar mais
          </BaseButton>
        </div>
      </PageSection>

      <InviteForm
        ref="inviteForm"
        class="members__invite"
        :submitting="inviting"
        :error="inviteError"
        :field-errors="inviteFieldErrors"
        @submit="invite"
      />

      <PageSection
        v-if="invitations.length > 0"
        class="members__pending"
        title="Convites pendentes"
        surface
      >
        <InvitationsTable
          :invitations="invitations"
          :busy="busy"
          :row-error="rowError"
          @resend="resend"
          @revoke="revoke"
        />
        <div
          v-if="hasMoreInvitations"
          class="more"
        >
          <BaseButton @click="store.loadMoreInvitations()">
            Carregar mais convites
          </BaseButton>
        </div>
      </PageSection>
    </div>
  </section>
</template>

<style scoped>
.members {
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  gap: var(--enc-space-4);
}
p {
  margin: 0;
}
[role='alert'],
[role='status'] {
  font-weight: 600;
}
.members__grid {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-4);
  width: 100%;
}
table {
  width: 100%;
  border-collapse: collapse;
  font-size: var(--enc-table-size, 13px);
}
th {
  padding: 8px 12px;
  border-bottom: 1px solid var(--enc-hairline);
  text-align: left;
  color: var(--enc-ink-secondary);
}
.loading {
  color: var(--enc-ink-secondary);
}
.more {
  display: flex;
}

/*
 * Desktop: the members and the pending invitations are the left column and the
 * invite form is a 320 px sheet beside them, as tall as both. The DOM order
 * stays the reading order (members, invite form, pending invitations).
 */
@media (min-width: 1024px) {
  .members__grid {
    display: grid;
    grid-template-columns: minmax(0, 1fr) 320px;
    align-items: start;
  }
  .members__list {
    grid-column: 1;
    grid-row: 1;
  }
  .members__invite {
    grid-column: 2;
    grid-row: 1 / span 2;
  }
  .members__pending {
    grid-column: 1;
    grid-row: 2;
  }
}

/* Phone: the page is one column of full-width sheets; the tables are cards (enc-cards). */
@media (max-width: 640px) {
  .members {
    align-items: stretch;
  }
  .more > .enc-button {
    flex: 1 1 auto;
  }
}
</style>
