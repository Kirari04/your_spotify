<script setup lang="ts">
import { computed, nextTick, ref, watch } from "vue";

import BlacklistConfirm from "./BlacklistConfirm.vue";
import { useBlacklist } from "./catalog";

const props = defineProps<{ id: string; name: string }>();
const { data, isError, refetch } = useBlacklist();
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
    class="button"
    aria-haspopup="dialog"
    @click="selected = blacklisted">
    {{ blacklisted ? "Unblacklist artist" : "Blacklist artist" }}
  </button>
  <button v-else-if="isError" class="button" type="button" @click="refetch()">
    Retry loading blacklist
  </button>
  <BlacklistConfirm
    v-if="selected !== undefined"
    :id="id"
    :name="name || id"
    :blacklisted="selected"
    @close="close" />
</template>
