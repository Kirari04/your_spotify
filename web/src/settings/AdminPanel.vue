<script setup lang="ts">
import { SwitchRoot, SwitchThumb } from "reka-ui";
import { computed, ref } from "vue";

import SkeletonBlock from "../components/SkeletonBlock.vue";
import type { ListedUser } from "../gen/yourspotify/v1/account_pb";
import type { SessionUser } from "../gen/yourspotify/v1/app_pb";
import {
  settingsError,
  useAdminSettings,
  useAdminUsers,
  useManageUsers,
  useSaveAdminSettings,
  type UserAction,
} from "./account";
import ConfirmAction from "./ConfirmAction.vue";

defineProps<{ user: SessionUser }>();
const settings = useAdminSettings();
const users = useAdminUsers();
const save = useSaveAdminSettings();
const manage = useManageUsers();

const flags = [
  {
    key: "allowRegistrations",
    heading: "Registrations",
    label: "Allow new registrations",
    note: "Let new listeners create an account by signing in with Spotify.",
  },
  {
    key: "allowAffinity",
    heading: "Affinity",
    label: "Allow account comparisons",
    note: "Let listeners compare their listening tastes with other accounts on this instance.",
  },
] as const;
const changed = ref<(typeof flags)[number]["key"]>();
function toggle(flag: NonNullable<typeof changed.value>, value: boolean) {
  if (save.isPending.value) return;
  changed.value = flag;
  void save.mutateAsync({ [flag]: value }).catch(() => {});
}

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
          "This grants access to instance settings and the ability to manage other accounts.",
        label: "Make admin",
        destructive: false,
      }
    : {
        title: `Remove admin from ${name}?`,
        description:
          "This removes access to instance settings and account management.",
        label: "Remove admin",
        destructive: true,
      };
});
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
  <div class="settings-panels">
    <template v-if="settings.data.value?.settings">
      <section
        v-for="flag in flags"
        :key="flag.key"
        class="settings-panel"
        :aria-labelledby="flag.key"
        :aria-busy="save.isPending.value && changed === flag.key">
        <h2 :id="flag.key">{{ flag.heading }}</h2>
        <p class="settings-note">{{ flag.note }}</p>
        <div class="settings-line">
          <label :for="`toggle-${flag.key}`">{{ flag.label }}</label>
          <SwitchRoot
            :id="`toggle-${flag.key}`"
            class="settings-switch"
            :model-value="settings.data.value.settings[flag.key]"
            :aria-disabled="save.isPending.value"
            :aria-describedby="
              changed === flag.key && save.error.value
                ? `toggle-${flag.key}-error`
                : undefined
            "
            @update:model-value="toggle(flag.key, $event)">
            <SwitchThumb class="settings-switch-thumb" />
          </SwitchRoot>
        </div>
        <p
          v-if="changed === flag.key && save.error.value"
          :id="`toggle-${flag.key}-error`"
          class="settings-error"
          role="alert">
          {{
            settingsError(
              save.error.value,
              "Could not update this setting. Try again.",
            )
          }}
        </p>
      </section>
    </template>
    <template v-else-if="settings.isPending.value">
      <div
        v-for="flag in flags"
        :key="flag.key"
        class="settings-panel"
        aria-hidden="true">
        <SkeletonBlock class="settings-skeleton-heading" />
        <SkeletonBlock class="settings-skeleton-note" />
        <div class="settings-skeleton-line">
          <SkeletonBlock class="settings-skeleton-label" />
          <SkeletonBlock class="admin-skeleton-switch" />
        </div>
      </div>
      <p class="sr-only" role="status">Loading instance settings…</p>
    </template>
    <div v-else class="settings-panel settings-wide">
      <p class="settings-error" role="alert">
        Could not load instance settings.
      </p>
      <button type="button" class="button" @click="settings.refetch()">
        Try again
      </button>
    </div>

    <section class="settings-panel settings-wide" aria-labelledby="accounts">
      <h2 id="accounts" ref="accountHeading" tabindex="-1">Manage accounts</h2>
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
              <span v-if="account.id === user.id" class="settings-id"
                >(you)</span
              >
            </div>
            <div class="account-status">
              {{ account.admin ? "Admin" : "Member" }}
              <template v-if="account.spotifyReauthRequired">
                · Spotify sign-in required</template
              >
            </div>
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
  </div>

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
</template>

<style scoped>
.account-list {
  margin: 0;
  padding: 0;
  list-style: none;
}
.account-summary {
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
.settings-switch {
  flex: none;
  width: 40px;
  height: 24px;
  padding: 3px;
  border: 1px solid var(--line);
  border-radius: 12px;
  background: var(--surface);
  cursor: pointer;
}
.settings-switch[data-state="checked"] {
  border-color: var(--up);
  background: color-mix(in srgb, var(--up) 18%, var(--surface));
}
.settings-switch-thumb {
  display: block;
  width: 16px;
  height: 16px;
  border-radius: 50%;
  background: var(--muted);
}
.settings-switch-thumb[data-state="checked"] {
  transform: translateX(16px);
  background: var(--up);
}
.admin-skeleton-switch {
  width: 40px;
  height: 24px;
  border-radius: 12px;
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
@media (prefers-reduced-motion: no-preference) {
  .settings-switch,
  .settings-switch-thumb {
    transition:
      transform var(--motion-standard) var(--ease-out),
      background-color var(--motion-fast) ease,
      border-color var(--motion-fast) ease;
  }
}
</style>
