<script setup lang="ts">
import { computed, nextTick, ref, watch } from "vue";

import SkeletonBlock from "../components/SkeletonBlock.vue";
import BlacklistConfirm from "./BlacklistConfirm.vue";
import { useBlacklist } from "./catalog";

const props = defineProps<{ id: string; name: string }>();
const { data, isPending, isError, refetch } = useBlacklist();
const blacklisted = computed(
  () => !!data.value?.artists.some(({ id }) => id === props.id),
);
const button = ref<HTMLButtonElement>();
const selected = ref<boolean>();

watch(
  () => props.id,
  () => {
    selected.value = undefined;
  },
);

async function close() {
  selected.value = undefined;
  await nextTick();
  button.value?.focus();
}
</script>

<template>
  <button
    v-if="data"
    ref="button"
    type="button"
    class="button blacklist-action"
    aria-haspopup="dialog"
    @click="selected = blacklisted">
    {{ blacklisted ? "Unblacklist artist" : "Blacklist artist" }}
  </button>
  <button
    v-else-if="isError"
    class="button blacklist-action"
    type="button"
    @click="refetch()">
    Retry loading blacklist
  </button>
  <SkeletonBlock v-else-if="isPending" class="blacklist-action-skeleton" />
  <BlacklistConfirm
    v-if="selected !== undefined"
    :id="id"
    :name="name || id"
    :blacklisted="selected"
    @close="close" />
</template>

<style scoped>
.blacklist-action {
  white-space: nowrap;
}
/* Reserves the button's footprint so neighbouring controls stay put. */
.blacklist-action-skeleton {
  display: inline-block;
  width: 9.5em;
  height: 32px;
  border-radius: var(--radius);
}
</style>
