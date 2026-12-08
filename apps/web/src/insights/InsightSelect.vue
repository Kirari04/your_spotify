<script setup lang="ts" generic="T extends string">
defineProps<{
  label: string;
  options: readonly { value: T; label: string }[];
}>();
const model = defineModel<T>({ required: true });
</script>

<template>
  <label class="insight-control">
    <span class="stats-sr-only">{{ label }}</span>
    <select v-model="model">
      <option
        v-for="option in options"
        :key="option.value"
        :value="option.value">
        {{ option.label }}
      </option>
    </select>
  </label>
</template>
