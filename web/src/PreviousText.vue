<script setup lang="ts">
import type { Previous } from './state'

defineProps<{ previous: Previous; disabled: boolean }>()
defineEmits<{ restore: [] }>()
</script>

<template>
  <div class="previous">
    <div class="row">
      <h3>{{ previous.mine ? 'Senin yazdığın, kaydedilmedi' : 'Önceki metin' }}</h3>
      <button type="button" :disabled="disabled" @click="$emit('restore')">{{ previous.mine ? 'Benimkini kullan' : 'Eskiye dön' }}</button>
    </div>
    <p v-for="(text, field) in previous.texts" :key="field" class="muted" :class="{ subject: field === 'email_subject' }">{{ text }}</p>
  </div>
</template>

<style scoped>
.previous {
  margin-top: 16px;
  padding-top: 16px;
  border-top: 1px solid var(--line);
}

h3 {
  font-size: 15px;
  font-weight: 600;
}

p {
  margin-top: 6px;
  white-space: pre-line;
}

.subject {
  font-weight: 600;
}
</style>
