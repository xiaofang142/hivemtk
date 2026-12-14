<script setup>
defineProps({ channel: { type: Object, required: true } })

const marks = import.meta.glob('../assets/channels/*.webp', { eager: true, import: 'default' })
const symbols = {
  web_embed: 'M3 4h18v14H9l-5 3v-3H3ZM3 8h18M7 13h2m3 0h5',
  custom: 'm7 7-5 5 5 5m10-10 5 5-5 5M14 4l-4 16',
  in_app: 'M4 18h16l-2-4v-4a6 6 0 0 0-12 0v4ZM10 21h4M12 2v2',
  sms: 'M6 2h12v20H6ZM11 18h2M6 6h12',
  email: 'M2 5h20v14H2ZM3 6l9 7 9-7',
  card: 'M2 4h20v16H2ZM6 9h4v4H6Zm8 0h4m-4 4h2M6 16h12',
}
</script>

<template>
  <span class="mark" aria-hidden="true">
    <svg v-if="symbols[channel.id]" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
      <path :d="symbols[channel.id]" />
    </svg>
    <template v-else>
      <img :src="marks[`../assets/channels/${channel.mark || channel.id}.webp`]" alt="" width="64" height="64">
      <img v-if="channel.id === 'taobao'" class="badge" :src="marks['../assets/channels/tmall.webp']" alt="" width="64" height="64">
      <svg v-if="channel.id === 'wecombot'" class="badge" viewBox="0 0 20 20" fill="none" stroke="white" stroke-width="1.8">
        <path d="M3 6h14v10H3ZM10 2v4M7 9v3m6-3v3" />
      </svg>
    </template>
  </span>
</template>

<style scoped>
.mark { display: inline-grid; place-items: center; position: relative; background: var(--paper); color: var(--ink); border-radius: 25%; width: 1em; height: 1em; flex-shrink: 0; vertical-align: middle; }
img { width: 100%; height: 100%; border-radius: inherit; }
svg { width: 70%; height: 70%; }
.badge { position: absolute; bottom: -6%; right: -9%; width: 60%; height: 60%; border-radius: 25%; background: #0876bb; box-shadow: 0 0 0 1px var(--ink); }
</style>
