<script setup lang="ts">
import ProblemNote from './ProblemNote.vue'
import type { CampaignState } from './state'

defineProps<{ campaign: CampaignState }>()
</script>

<template>
  <footer>
    <div class="inner">
      <ProblemNote :campaign="campaign" place="save" />
      <div class="row">
        <span v-if="campaign.textsChanged" class="unsaved">Kaydedilmemiş metin var</span>
        <span v-else class="muted">{{ campaign.hasText('sms') || campaign.hasText('email') ? 'Metinler kayıtlı' : '' }}</span>
        <button type="button" :disabled="campaign.busy !== null || !campaign.textsChanged" @click="campaign.save()">Kaydet</button>
      </div>
    </div>
  </footer>
</template>

<style scoped>
footer {
  position: fixed;
  inset: auto 0 0;
  background: var(--card);
  border-top: 1px solid var(--line);
  box-shadow: 0 -4px 16px rgb(27 19 22 / 4%);
}

.inner {
  max-width: 1200px;
  margin: auto;
  padding: 14px 24px;
}

.inner > .note {
  margin: 0 0 12px;
}
</style>
