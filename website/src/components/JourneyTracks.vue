<script setup>
import { computed } from 'vue'
import { journeyAgents } from '../config/messageJourney.js'

const props = defineProps({
  seconds: { type: Number, required: true },
  sourceIndex: { type: Number, required: true },
  vertical: Boolean,
})

const paths = computed(() => {
  if (props.vertical) return [{ path: 'M19 20V48', start: 2, end: 3 }]
  const routes = []
  const sourceGroupCount = 5
  const sourcesPerLane = 3
  const selected = Math.floor(props.sourceIndex / sourcesPerLane)
  const sourceDepth = props.sourceIndex % sourcesPerLane
  for (let index = 0; index < sourceGroupCount; index++) {
    const position = (index + 0.5) * 360 / sourceGroupCount
    const depth = index === selected ? sourceDepth : sourcesPerLane - 1
    const origin = (depth + 0.5) / sourcesPerLane
    const exit = depth < sourcesPerLane - 1 ? position + (index < sourceGroupCount / 2 ? 1 : -1) * 180 / sourceGroupCount : position
    routes.push({
      path: `M${origin * 234} ${position} V${exit} H234 C330 ${exit} 300 180 400 180`,
      start: index === selected ? 0.6 : Infinity,
      end: 2,
    })
  }
  journeyAgents.forEach(({ start }, index) => {
    const position = (index + 0.5) * 360 / journeyAgents.length
    routes.push({
      path: `M400 180 C473 180 452 ${position} 540 ${position}`,
      start: start - 1, end: start,
    })
  })
  return routes
})

function progress(route) {
  if (props.seconds <= route.start) return 0
  return Math.min(1, (props.seconds - route.start) / (route.end - route.start))
}
</script>

<template>
  <svg :viewBox="vertical ? '0 0 38 48' : '0 0 1000 360'" preserveAspectRatio="none" aria-hidden="true">
    <g v-for="route in paths" :key="route.path" fill="none" stroke-linecap="round">
      <path :d="route.path" stroke="#416058" vector-effect="non-scaling-stroke" stroke-width="1.3" />
      <template v-if="seconds > route.start">
        <path :d="route.path" pathLength="1" stroke="var(--honey)" stroke-width="2" :stroke-dasharray="`${progress(route)} 1`" />
        <path v-if="seconds < route.end" :d="route.path" class="spark" pathLength="1" stroke="var(--paper)" stroke-width="7" stroke-dasharray="0.001 1" :stroke-dashoffset="-progress(route)" />
      </template>
    </g>
  </svg>
</template>

<style scoped>
svg { position: absolute; inset: 0; width: 100%; height: 100%; pointer-events: none; }
.spark { filter: drop-shadow(0 0 4px var(--honey)) drop-shadow(0 0 8px var(--honey)); }
@media (prefers-reduced-motion: reduce) { .spark { display: none; } }
</style>
