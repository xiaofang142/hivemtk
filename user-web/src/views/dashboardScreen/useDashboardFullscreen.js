import { onBeforeUnmount, onMounted, ref } from 'vue'

export function useDashboardFullscreen(resizeCharts) {
  const isFullscreen = ref(false)
  const switchingFullscreen = ref(false)
  const fullscreenError = ref('')
  let ownsFullscreen = false
  let unmounted = false

  const documentIsFullscreen = () => document.fullscreenElement === document.documentElement

  function syncFullscreenState() {
    const active = documentIsFullscreen()
    if (!active) ownsFullscreen = false
    if (active === isFullscreen.value) return
    isFullscreen.value = active
    fullscreenError.value = ''
    resizeCharts()
  }

  async function releaseFullscreen() {
    if (!ownsFullscreen || !documentIsFullscreen()) return
    ownsFullscreen = false
    try {
      await document.exitFullscreen()
    } catch {
      return
    }
  }

  async function toggleFullscreen(event) {
    if (switchingFullscreen.value || event.repeat) return
    const entering = !documentIsFullscreen()
    const canEnter = document.fullscreenEnabled !== false && typeof document.documentElement.requestFullscreen === 'function'
    if (entering && !canEnter) {
      fullscreenError.value = 'unavailable'
      return
    }
    fullscreenError.value = ''
    switchingFullscreen.value = true
    try {
      if (entering) {
        await document.documentElement.requestFullscreen()
        ownsFullscreen = documentIsFullscreen()
      } else {
        await document.exitFullscreen()
      }
    } catch {
      return
    } finally {
      switchingFullscreen.value = false
      if (unmounted) {
        await releaseFullscreen()
      } else {
        syncFullscreenState()
        if (isFullscreen.value !== entering) fullscreenError.value = entering ? 'enterFailed' : 'exitFailed'
      }
    }
  }

  onMounted(() => {
    syncFullscreenState()
    document.addEventListener('fullscreenchange', syncFullscreenState)
  })

  onBeforeUnmount(() => {
    unmounted = true
    document.removeEventListener('fullscreenchange', syncFullscreenState)
    if (!switchingFullscreen.value) releaseFullscreen()
  })

  return { isFullscreen, switchingFullscreen, fullscreenError, toggleFullscreen }
}
