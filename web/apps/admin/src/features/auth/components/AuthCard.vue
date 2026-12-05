<script setup lang="ts">
/**
 * AuthCard is the one focused column the screens outside the management
 * shell share (login, sign-up, forgot password, invitation, store picker):
 * the brand, then a single task on a white sheet. The slot's `h1` names the
 * task; a `role="alert"` or `role="status"` paragraph is drawn as a notice
 * that says its state in words, never in colour alone.
 */
</script>

<template>
  <main class="auth">
    <div class="auth__card">
      <div class="auth__brand">
        <span
          class="auth__mark"
          aria-hidden="true"
        />
        Encomendo
      </div>
      <slot />
    </div>
  </main>
</template>

<style scoped>
.auth {
  display: grid;
  place-items: center;
  min-height: 100vh;
  padding: 16px;
  box-sizing: border-box;
}
.auth__card {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-4);
  width: 100%;
  max-width: 420px;
  padding: 28px;
  border: 1px solid var(--enc-hairline);
  border-radius: var(--enc-radius-card);
  background: var(--enc-surface);
}
.auth__brand {
  display: flex;
  align-items: center;
  gap: var(--enc-space-2);
  font-size: 16px;
  font-weight: 600;
}
.auth__mark {
  width: 20px;
  height: 20px;
  border-radius: 6px;
  background: var(--enc-accent);
}
:slotted(h1) {
  margin: 0;
  font-size: 24px;
  font-weight: 600;
  line-height: 1.2;
  letter-spacing: -0.02em;
  text-wrap: balance;
}
:slotted(form) {
  display: flex;
  flex-direction: column;
  gap: var(--enc-space-4);
}
:slotted([role='alert']) {
  margin: 0;
  padding: var(--enc-space-2) var(--enc-space-3);
  border-radius: var(--enc-radius-card);
  background: var(--enc-status-alert-fill);
  color: var(--enc-status-alert-text);
  font-weight: 600;
}
:slotted([role='status']) {
  margin: 0;
  padding: var(--enc-space-2) var(--enc-space-3);
  border-radius: var(--enc-radius-card);
  background: var(--enc-ground);
  font-weight: 600;
}

/* Phone: the card is the screen itself, edge to edge. */
@media (max-width: 640px) {
  .auth {
    place-items: start stretch;
    padding: 0;
    background: var(--enc-surface);
  }
  .auth__card {
    box-sizing: border-box;
    max-width: none;
    padding: 24px 16px;
    border: 0;
    border-radius: 0;
  }
}
</style>

<!-- Not scoped: the buttons and links to size live inside the screens' slots, deeper than :slotted reaches. -->
<style>
/* Phone: buttons are full width, and standalone links (Esqueci a senha, Criar conta, Voltar para o login) are as tall as the controls. Links inside a sentence would need their own rule. */
@media (max-width: 640px) {
  .auth__card .enc-button {
    width: 100%;
  }
  .auth__card a {
    display: inline-flex;
    align-items: center;
    min-height: var(--enc-control-height);
  }
}
</style>
