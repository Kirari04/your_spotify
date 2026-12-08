<script setup lang="ts">
import { computed, ref } from "vue";

import ConfirmAction from "../settings/ConfirmAction.vue";
import { useSetBlacklist } from "./catalog";

import "../settings/settings.css";

const props = defineProps<{ id: string; name: string; blacklisted: boolean }>();
const emit = defineEmits<{ close: [saved: boolean] }>();
const save = useSetBlacklist();
const failed = ref(false);
const verb = computed(() => (props.blacklisted ? "Unblacklist" : "Blacklist"));

async function confirm() {
  failed.value = false;
  try {
    await save.set(props.id, !props.blacklisted);
    emit("close", true);
  } catch {
    failed.value = true;
  }
}
</script>

<template>
  <ConfirmAction
    :title="`${verb} ${name}?`"
    :description="
      blacklisted
        ? 'Plays hidden by this blacklist will return to your overall statistics and listening history.'
        : 'Past and future plays with this artist as the primary artist will be hidden from your overall statistics and listening history. You can unblacklist them in Settings.'
    "
    :label="`${verb} artist`"
    :pending="save.isPending.value"
    :error="failed ? 'Could not update your blacklist. Try again.' : ''"
    :destructive="!blacklisted"
    @confirm="confirm"
    @close="emit('close', false)" />
</template>
