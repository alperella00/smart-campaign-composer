<script setup lang="ts">
// Açılış sayfasındaki liste. Bir kez okunur; okunamazsa yeni kampanya yine açılabilir.
import { ref } from 'vue'
import { type RecentCampaign, Rejection, request } from './api'
import { campaignStatusNames, formatDate, formatNumber } from './describe'

const campaigns = ref<RecentCampaign[]>([])
const failed = ref(false)

async function load() {
  try {
    campaigns.value = (await request<{ campaigns: RecentCampaign[] }>('GET', '/api/campaigns')).campaigns
  } catch (error) {
    if (!(error instanceof Rejection)) throw error
    failed.value = true
  }
}
void load()

/** "SMS 132 / 135 · Email 150 / 153". Mesajı olmayan kanal yazmaz, taslakta ikisi de yoktur. */
function amounts(c: RecentCampaign): string {
  return [
    { name: 'SMS', sent: c.sms_sent, total: c.sms_total },
    { name: 'Email', sent: c.email_sent, total: c.email_total },
  ]
    .filter((channel) => channel.total > 0)
    .map((channel) => `${channel.name} ${formatNumber(channel.sent)} / ${formatNumber(channel.total)}`)
    .join(' · ')
}
</script>

<template>
  <section v-if="failed || campaigns.length" class="card" aria-labelledby="recent">
    <h2 id="recent">Son kampanyalar</h2>
    <p v-if="failed" class="muted">Liste şu an okunamadı. Yeni kampanya yine açabilirsin.</p>
    <ul>
      <li v-for="c in campaigns" :key="c.id">
        <a :href="`/?campaign=${c.id}`">
          <span class="brief">{{ c.brief }}</span>
          <span :class="c.status">{{ campaignStatusNames[c.status] }}</span>
          <span class="muted">{{ formatDate(c.approved_at ?? c.created_at) }}</span>
          <span class="muted">{{ amounts(c) }}</span>
        </a>
      </li>
    </ul>
  </section>
</template>

<style scoped>
.card {
  margin-top: 24px;
}

ul {
  margin-top: 10px;
  padding: 0;
  list-style: none;
}

a {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 110px 150px 260px;
  gap: 4px 20px;
  align-items: center;
  padding: 12px 10px;
  color: inherit;
  text-decoration: none;
  border-top: 1px solid var(--line);
}

a:hover {
  background: var(--field);
}

.brief {
  overflow: hidden;
  font-weight: 500;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.completed {
  color: var(--success);
}

.draft {
  color: var(--muted);
}

.muted {
  font-variant-numeric: tabular-nums;
}

@media (max-width: 960px) {
  a {
    grid-template-columns: auto 1fr;
  }

  .brief {
    grid-column: 1 / -1;
  }
}
</style>
