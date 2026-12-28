<script setup lang="ts">
import { computed, nextTick, ref, useTemplateRef, watch } from 'vue'
import type { Reach } from './api'
import { blockers } from './approval'
import { formatNumber } from './describe'
import ProblemNote from './ProblemNote.vue'
import type { CampaignState } from './state'

const { campaign, reach } = defineProps<{ campaign: CampaignState; reach: Reach }>()

const closed = computed(() => campaign.busy !== null || blockers(campaign).length > 0)
/** İkinci adım: gönderilecek sayı ve "Gönder". İstek yalnızca oradan gider. */
const asking = ref(false)
const cancel = useTemplateRef<HTMLButtonElement>('cancel')
const amount = computed(() =>
  campaign.selected.map((channel) => `${formatNumber(reach[channel])} ${channel === 'sms' ? 'SMS' : 'email'}`).join(' ve '),
)

// Metin veya kanal değişirse adım kapanır; değişiklik geri alınsa da kendiliğinden açılmaz.
watch(closed, () => {
  asking.value = false
})

async function ask() {
  asking.value = true
  await nextTick()
  cancel.value?.focus() // klavyede ikinci Enter göndermesin
}
</script>

<template>
  <footer>
    <div class="inner">
      <!-- Düğmenin yerinde değil üstünde açılır: çift tıklamanın ikincisi "Gönder"e denk gelmesin. -->
      <div v-if="asking" class="row question" role="group" aria-label="Son onay">
        <p>{{ amount }} gidecek, geri alınamaz</p>
        <div class="row">
          <button ref="cancel" type="button" @click="asking = false">Vazgeç</button>
          <button type="button" class="primary" @click="campaign.approve()">Gönder</button>
        </div>
      </div>
      <template v-else>
        <ProblemNote :campaign="campaign" place="save" />
        <ProblemNote :campaign="campaign" place="approve" />
      </template>
      <div class="row">
        <span v-if="campaign.textsChanged" class="unsaved">Kaydedilmemiş metin var</span>
        <span v-else class="muted">{{ campaign.hasText('sms') || campaign.hasText('email') ? 'Metinler kayıtlı' : '' }}</span>
        <div class="row">
          <button type="button" :disabled="campaign.busy !== null || !campaign.textsChanged" @click="campaign.save()">Kaydet</button>
          <button type="button" class="primary" :disabled="closed || asking" @click="ask">
            {{ campaign.busy === 'approve' ? 'Gönderiliyor…' : 'Onayla ve gönder' }}
          </button>
        </div>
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

.question {
  margin-bottom: 12px;
  padding-bottom: 12px;
  font-weight: 600;
  border-bottom: 1px solid var(--line);
}
</style>
