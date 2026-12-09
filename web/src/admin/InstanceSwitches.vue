<script setup lang="ts">
import { SwitchRoot, SwitchThumb } from "reka-ui";
import { computed, ref } from "vue";

import SkeletonBlock from "../components/SkeletonBlock.vue";
import {
  settingsError,
  useAdminSettings,
  useSaveAdminSettings,
} from "../settings/account";

type Flag = "allowRegistrations" | "allowAffinity";
const props = defineProps<{ only?: Flag[]; wide?: boolean }>();
const settings = useAdminSettings();
const save = useSaveAdminSettings();

const allFlags = [
  {
    key: "allowRegistrations",
    heading: "Registrations",
    label: "Allow new registrations",
    note: "Let new listeners create an account by signing in with Spotify. Existing accounts can always sign in.",
  },
  {
    key: "allowAffinity",
    heading: "Affinity",
    label: "Allow account comparisons",
    note: "Let listeners compare their listening tastes with other accounts on this instance.",
  },
] as const satisfies readonly {
  key: Flag;
  heading: string;
  label: string;
  note: string;
}[];
const flags = computed(() =>
  allFlags.filter(({ key }) => !props.only || props.only.includes(key)),
);
const changed = ref<Flag>();
function toggle(flag: Flag, value: boolean) {
  if (save.isPending.value) return;
  changed.value = flag;
  void save.mutateAsync({ [flag]: value }).catch(() => {});
}
</script>

<template>
  <template v-if="settings.data.value?.settings">
    <section
      v-for="flag in flags"
      :key="flag.key"
      class="settings-panel"
      :class="{ 'settings-wide': wide }"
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
      :class="{ 'settings-wide': wide }"
      aria-hidden="true">
      <SkeletonBlock class="settings-skeleton-heading" />
      <SkeletonBlock class="settings-skeleton-note" />
      <div class="settings-skeleton-line">
        <SkeletonBlock class="settings-skeleton-label" />
        <SkeletonBlock class="switch-skeleton" />
      </div>
    </div>
    <p class="sr-only" role="status">Loading instance settings…</p>
  </template>
  <div v-else class="settings-panel settings-wide">
    <p class="settings-error" role="alert">Could not load instance settings.</p>
    <button type="button" class="button" @click="settings.refetch()">
      Try again
    </button>
  </div>
</template>

<style scoped>
.switch-skeleton {
  width: 40px;
  height: 24px;
  border-radius: 12px;
}
</style>
