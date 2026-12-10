<script setup lang="ts">
import { mdiClose } from "@mdi/js";
import {
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogOverlay,
  DialogPortal,
  DialogRoot,
  DialogTitle,
} from "reka-ui";
import { computed, ref } from "vue";

import Icon from "../components/Icon.vue";
import type { SessionUser } from "../gen/yourspotify/v1/app_pb";
import { dateLocale, timeZoneOrLocal } from "../history/period";
import { payoff, type OnboardingState } from "./onboarding";

import "./onboarding.css";

const props = defineProps<{
  user: SessionUser;
  ready: OnboardingState["historyReady"];
}>();
const emit = defineEmits<{ close: []; explore: [] }>();
const heading = ref<HTMLElement>();
const summary = computed(() =>
  payoff(
    props.ready,
    timeZoneOrLocal(props.user.timezone),
    dateLocale(props.user.dateFormat),
    new Date(),
  ),
);

function focusHeading(event: Event) {
  event.preventDefault();
  heading.value?.focus({ preventScroll: true });
}
</script>

<template>
  <DialogRoot :open="true" @update:open="!$event && emit('close')">
    <DialogPortal>
      <DialogOverlay class="onboarding-overlay" />
      <DialogContent
        class="onboarding-dialog history-ready"
        @open-auto-focus="focusHeading"
        @interact-outside="$event.preventDefault()">
        <DialogTitle as-child>
          <h2 ref="heading" tabindex="-1">Your Spotify history is ready</h2>
        </DialogTitle>
        <p v-if="summary" class="onboarding-payoff">
          {{
            summary.fromImport
              ? "Your import added"
              : "Your imported history has"
          }}
          <strong>{{ summary.plays }}</strong
          ><template v-if="summary.since"
            >, going back to <strong>{{ summary.since }}</strong></template
          >.
        </p>
        <DialogDescription>
          Your past listening now counts in every chart and insight, next to the
          plays recorded from now on.
        </DialogDescription>
        <div class="onboarding-actions">
          <DialogClose as-child>
            <button type="button" class="button">Not now</button>
          </DialogClose>
          <button type="button" class="button primary" @click="emit('explore')">
            Explore my stats
          </button>
        </div>
        <DialogClose class="icon-button onboarding-close" aria-label="Close">
          <Icon :path="mdiClose" />
        </DialogClose>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>
