<script setup lang="ts">
import type { Rule } from './api'
import { describeRule } from './describe'

defineProps<{ rule: Rule }>()
</script>

<template>
  <dl>
    <div v-for="(label, i) in describeRule(rule)" :key="i">
      <dt class="muted">{{ label.name }}</dt>
      <dd>{{ label.value }}</dd>
    </div>
  </dl>
</template>

<style scoped>
dl {
  display: flex;
  flex-wrap: wrap;
  gap: 16px 40px;
  margin: 18px 0;
}

dd {
  font-weight: 500;
}
</style>
