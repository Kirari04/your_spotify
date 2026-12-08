<script setup lang="ts">
import { useRoute } from "vue-router";

import AuthenticatedApp from "./AuthenticatedApp.vue";

const route = useRoute();
</script>

<template>
  <RouterView
    v-if="route.meta.sharedStatistics"
    :key="String(route.params.token)" />
  <AuthenticatedApp v-else-if="route.name" />
</template>
