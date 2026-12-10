<script setup lang="ts">
import { computed, ref } from "vue";

import SkeletonBlock from "../components/SkeletonBlock.vue";
import type { ListedUser } from "../gen/yourspotify/v1/account_pb";
import type { SessionUser } from "../gen/yourspotify/v1/app_pb";
import {
  settingsError,
  useAdminUsers,
  useManageUsers,
  type UserAction,
} from "../settings/account";
import ConfirmAction from "../settings/ConfirmAction.vue";
import TrackingSummary from "../settings/TrackingSummary.vue";
import ResetLinkDialog from "./ResetLinkDialog.vue";

defineProps<{ user: SessionUser }>();
const users = useAdminUsers(true);
const manage = useManageUsers();

const summary = computed(() => {
  const list = users.data.value?.users ?? [];
  const admins = list.filter(({ admin }) => admin).length;
  const reconnect = list.filter(
    (account) => account.spotifyReauthRequired,
  ).length;
  const parts = [
    `${list.length.toLocaleString()} ${list.length === 1 ? "account" : "accounts"}`,
    `${admins.toLocaleString()} ${admins === 1 ? "admin" : "admins"}`,
  ];
  if (reconnect)
    parts.push(`${reconnect.toLocaleString()} waiting for a Spotify sign-in`);
  return parts.join(" · ");
});

const confirmation = ref<{ target: ListedUser; action: UserAction }>();
const accountHeading = ref<HTMLHeadingElement | null>(null);
const accountInvoker = ref<HTMLButtonElement | null>(null);
function accountLabel(account: ListedUser) {
  return account.displayName
    ? `${account.displayName} (ID ${account.id})`
    : `ID ${account.id}`;
}
function ask(target: ListedUser, kind: UserAction["kind"], event: MouseEvent) {
  manage.reset();
  accountInvoker.value = event.currentTarget as HTMLButtonElement;
  confirmation.value = {
    target,
    action:
      kind === "delete"
        ? { kind, id: target.id }
        : { kind, id: target.id, admin: !target.admin },
  };
}

const prompt = computed(() => {
  const item = confirmation.value;
  if (!item) return;
  const name = item.target.displayName || item.target.id;
  if (item.action.kind === "delete")
    return {
      title: `Delete ${name}?`,
      description:
        "This permanently deletes the account, its listening history, and its settings.",
      label: "Delete permanently",
      destructive: true,
    };
  return item.action.admin
    ? {
        title: `Make ${name} an admin?`,
        description:
          "This opens the admin panel to them, where they can change settings for the whole instance and manage other accounts.",
        label: "Make admin",
        destructive: false,
      }
    : {
        title: `Remove admin from ${name}?`,
        description:
          "This closes the admin panel to them, with its instance settings and account management.",
        label: "Remove admin",
        destructive: true,
      };
});
const resetTarget = ref<ListedUser>();
function openReset(target: ListedUser, event: MouseEvent) {
  accountInvoker.value = event.currentTarget as HTMLButtonElement;
  resetTarget.value = target;
}
const userStatus = ref("");
async function apply() {
  const pending = confirmation.value;
  if (!pending || manage.isPending.value) return;
  userStatus.value = "";
  try {
    await manage.mutateAsync(pending.action);
    userStatus.value =
      pending.action.kind === "delete"
        ? "Account deleted."
        : "Account role updated.";
    confirmation.value = undefined;
  } catch {
    // The confirmation shows the mutation error.
  }
}
</script>

<template>
  <section class="settings-panel settings-wide" aria-labelledby="accounts">
    <h2 id="accounts" ref="accountHeading" tabindex="-1">Manage accounts</h2>
    <p class="settings-note">
      Admins can open this panel and change settings for the whole instance. A
      reset link lets someone set a new password for password sign-in. Deleting
      an account removes its listening history and settings.
    </p>
    <p v-if="users.data.value" class="settings-status account-summary-line">
      {{ summary }}
    </p>
    <template v-if="users.isPending.value">
      <p class="sr-only" role="status">Loading accounts…</p>
      <div aria-hidden="true">
        <div
          v-for="row in 3"
          :key="row"
          class="settings-skeleton-line account-skeleton">
          <span>
            <SkeletonBlock class="account-skeleton-name" />
            <SkeletonBlock class="account-skeleton-status" />
          </span>
          <span class="settings-actions">
            <SkeletonBlock class="settings-skeleton-button" />
            <SkeletonBlock class="settings-skeleton-button" />
          </span>
        </div>
      </div>
    </template>
    <template v-else-if="!users.data.value">
      <p class="settings-error" role="alert">Could not load accounts.</p>
      <button type="button" class="button" @click="users.refetch()">
        Try again
      </button>
    </template>
    <ul v-else class="account-list">
      <li
        v-for="account in users.data.value.users"
        :key="account.id"
        class="settings-line">
        <div class="account-summary">
          <div class="account-name">
            {{ account.displayName || account.id }}
            <span v-if="account.id === user.id" class="settings-id">(you)</span>
          </div>
          <div class="account-status">
            {{ account.admin ? "Admin" : "Member" }}
            ·
            {{
              account.localUsername
                ? `Username ${account.localUsername}`
                : "No password sign-in"
            }}
            <template v-if="account.spotifyReauthRequired">
              · Spotify sign-in required</template
            >
          </div>
          <TrackingSummary
            :tracking="account.tracking"
            :viewer="user"
            :reauth-required="account.spotifyReauthRequired" />
        </div>
        <div class="settings-actions">
          <button
            type="button"
            class="button"
            :aria-label="`${account.admin ? 'Remove admin from' : 'Make admin for'} ${accountLabel(account)}`"
            @click="ask(account, 'role', $event)">
            {{ account.admin ? "Remove admin" : "Make admin" }}
          </button>
          <button
            type="button"
            class="button"
            :aria-label="`Create password reset link for ${accountLabel(account)}`"
            @click="openReset(account, $event)">
            Reset link
          </button>
          <button
            type="button"
            class="button settings-danger"
            :aria-label="`Delete account for ${accountLabel(account)}`"
            @click="ask(account, 'delete', $event)">
            Delete account
          </button>
        </div>
      </li>
    </ul>
    <p v-if="userStatus" class="settings-status" role="status">
      {{ userStatus }}
    </p>
  </section>
  <ConfirmAction
    v-if="prompt"
    v-bind="prompt"
    :pending="manage.isPending.value"
    :invoker="accountInvoker"
    :fallback-focus="() => accountHeading"
    :error="
      manage.error.value
        ? settingsError(
            manage.error.value,
            'Could not update this account. Try again.',
          )
        : ''
    "
    @confirm="apply"
    @close="confirmation = undefined" />
  <ResetLinkDialog
    v-if="resetTarget"
    :account="resetTarget"
    :invoker="accountInvoker"
    :fallback-focus="() => accountHeading"
    @close="resetTarget = undefined" />
</template>

<style scoped>
.account-summary-line {
  margin: 0 0 4px;
}
.account-list {
  margin: 0;
  padding: 0;
  list-style: none;
}
.account-summary {
  flex: 1 1 18rem;
  min-width: 0;
}
.account-name {
  font-weight: 600;
  overflow-wrap: anywhere;
}
.account-status {
  margin-top: 3px;
  color: var(--muted);
  font-size: 13px;
}
.account-skeleton {
  min-height: 61px;
}
.account-skeleton-name {
  width: 9rem;
  height: 15px;
}
.account-skeleton-status {
  width: 6rem;
  height: 12px;
  margin-top: 6px;
}
</style>
