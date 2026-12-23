<script setup>
import { computed } from 'vue'

const props = defineProps({
  seconds: { type: Number, required: true },
  sourceIndex: { type: Number, required: true },
  vertical: Boolean,
})

const paths = computed(() => {
  const routes = []
  const laneCount = 5
  const sourcesPerLane = 3
  const selected = props.vertical ? props.sourceIndex % laneCount : Math.floor(props.sourceIndex / sourcesPerLane)
  const sourceDepth = props.vertical ? Math.floor(props.sourceIndex / laneCount) : props.sourceIndex % sourcesPerLane
  for (let index = 0; index < laneCount; index++) {
    const position = (index + 0.5) * 360 / laneCount
    const depth = index === selected ? sourceDepth : sourcesPerLane - 1
    const origin = (depth + 0.5) / sourcesPerLane
    const exit = depth < sourcesPerLane - 1 ? position + (index < laneCount / 2 ? 1 : -1) * 180 / laneCount : position
    routes.push({
      path: props.vertical
        ? `M${position} ${origin * 164} H${exit} V164 C${exit} 221 180 185 180 243`
        : `M${origin * 234} ${position} V${exit} H234 C330 ${exit} 300 180 400 180`,
      start: index === selected ? 0.6 : Infinity,
      end: 3,
    })
  }
  for (let index = 0; index < 3; index++) {
    const position = 60 + 120 * index
    routes.push({
      path: props.vertical
        ? `M180 243 C180 311 ${position} 272 ${position} 340`
        : `M400 180 C508 180 495 ${position} 600 ${position}`,
      start: 4.4, end: 6,
    }, {
      path: props.vertical ? `M${position} 340V418` : `M600 ${position}H748`,
      start: index === 1 ? 9 : 7.4,
      end: index === 1 ? 12 : 9,
    })
  }
  return routes
})

function progress(route) {
  if (props.seconds <= route.start) return 0
  return Math.min(1, (props.seconds - route.start) / (route.end - route.start))
}
</script>

<template>
  <svg :viewBox="vertical ? '0 0 360 504' : '0 0 1000 360'" preserveAspectRatio="none" aria-hidden="true">
    <g v-for="route in paths" :key="route.path" fill="none" stroke-linecap="round">
      <path :d="route.path" stroke="#416058" stroke-width="1.3" />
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
