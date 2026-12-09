<script setup lang="ts">
import { mdiCalendarBlankOutline } from "@mdi/js";
import { ref, useId, watch } from "vue";

import Icon from "../components/Icon.vue";
import LoadingSpinner from "../components/LoadingSpinner.vue";
import type { EmptyState } from "./emptyPeriod";

import "./styles.css";

const props = defineProps<{
  pending?: boolean;
  /**
   * The first answer has not arrived, though the content shows its own
   * placeholders meanwhile. Nothing is announced before it has.
   */
  waiting?: boolean;
  failed?: boolean;
  empty?: boolean;
  subject: string;
  errorText?: string;
  emptyText?: string;
  /** Shows a whole-page empty state with ways out instead of emptyText. */
  emptyState?: EmptyState;
  /** The empty state's heading level, 3 inside a titled section. */
  headingLevel?: 2 | 3;
}>();
defineEmits<{ retry: [] }>();
const id = useId();

// The page's own heading already names an empty page that was opened
// directly; only a change on the open page is announced.
const announcement = ref("");
let settled = false;
watch(
  () =>
    props.emptyState && !props.pending && !props.waiting && !props.failed
      ? props.empty
        ? props.emptyState.title
        : ""
      : undefined,
  (value) => {
    if (value === undefined) return;
    if (settled) announcement.value = value;
    settled = true;
  },
  { immediate: true },
);
</script>

<template>
  <div v-if="pending" role="status">
    <template v-if="$slots.loading">
      <span class="sr-only">Loading {{ subject }}…</span>
      <slot name="loading" />
    </template>
    <p v-else class="stats-message loading-message">
      <LoadingSpinner /> Loading {{ subject }}…
    </p>
  </div>
  <div v-else-if="failed" class="stats-error" role="alert">
    <p>{{ errorText ?? `Could not load ${subject}.` }}</p>
    <button class="button" type="button" @click="$emit('retry')">
      Try again
    </button>
  </div>
  <template v-else-if="empty && emptyState">
    <!-- Figures that still read well at zero, such as a stat strip. -->
    <slot name="summary" />
    <section class="stats-empty" :aria-labelledby="id">
      <span class="stats-empty-icon"
        ><Icon :path="mdiCalendarBlankOutline" :size="22"
      /></span>
      <component
        :is="`h${headingLevel ?? 2}`"
        :id="id"
        class="stats-empty-title">
        {{ emptyState.title }}
      </component>
      <p v-if="emptyState.detail">{{ emptyState.detail }}</p>
      <div v-if="emptyState.actions?.length" class="stats-empty-actions">
        <button
          v-for="(action, index) in emptyState.actions"
          :key="action.label"
          type="button"
          class="button"
          :class="{ primary: index === 0 }"
          @click="action.select()">
          {{ action.label }}
        </button>
      </div>
    </section>
  </template>
  <p v-else-if="empty" class="stats-message">
    {{ emptyText ?? "Nothing played in this period." }}
  </p>
  <slot v-else />
  <p v-if="emptyState" class="sr-only stats-empty-status" role="status">
    {{ announcement }}
  </p>
</template>
