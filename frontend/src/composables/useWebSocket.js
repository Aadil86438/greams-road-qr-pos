import { onUnmounted, ref } from 'vue'

export function useWebSocket(scope, { onEvent, onReconnect } = {}) {
  const status = ref('disconnected') // connected | reconnecting | disconnected
  const lastEventId = ref(0)

  let ws = null
  let stopped = false
  let attempt = 0
  let reconnectTimer = null
  let hasConnectedOnce = false

  function buildUrl() {
    const customBase = (import.meta.env.VITE_WS_BASE_URL || '').replace(/\/$/, '')
    if (customBase) {
      return `${customBase}/ws?scope=${encodeURIComponent(scope)}`
    }
    const proto = window.location.protocol === 'https:' ? 'wss:' : 'ws:'
    return `${proto}//${window.location.host}/ws?scope=${encodeURIComponent(scope)}`
  }

  function connect() {
    stopped = false
    clearTimeout(reconnectTimer)
    if (ws && (ws.readyState === WebSocket.OPEN || ws.readyState === WebSocket.CONNECTING)) {
      return
    }

    try {
      ws = new WebSocket(buildUrl())
    } catch {
      scheduleReconnect()
      return
    }

    ws.onopen = () => {
      const wasReconnect = hasConnectedOnce
      hasConnectedOnce = true
      attempt = 0
      status.value = 'connected'
      if (wasReconnect && typeof onReconnect === 'function') {
        onReconnect()
      }
    }

    ws.onmessage = (evt) => {
      try {
        const msg = JSON.parse(evt.data)
        if (msg?.eventId && msg.eventId <= lastEventId.value) {
          return
        }
        if (msg?.eventId) {
          lastEventId.value = msg.eventId
        }
        if (typeof onEvent === 'function') {
          onEvent(msg)
        }
      } catch {
        // Ignore malformed non-JSON frames
      }
    }

    ws.onclose = () => {
      if (stopped) {
        status.value = 'disconnected'
        return
      }
      scheduleReconnect()
    }

    ws.onerror = () => {
      if (ws) {
        try {
          ws.close()
        } catch {
          // ignore
        }
      }
    }
  }

  function scheduleReconnect() {
    if (stopped) return
    status.value = 'reconnecting'
    const delay = Math.min(8000, 800 * Math.pow(1.6, attempt))
    attempt += 1
    clearTimeout(reconnectTimer)
    reconnectTimer = setTimeout(connect, delay)
  }

  function disconnect() {
    stopped = true
    clearTimeout(reconnectTimer)
    if (ws) {
      try {
        ws.close()
      } catch {
        // ignore
      }
      ws = null
    }
    status.value = 'disconnected'
  }

  function handleWakeup() {
    if (stopped) return
    if (document.visibilityState === 'visible' && (!ws || ws.readyState !== WebSocket.OPEN)) {
      connect()
    }
  }

  if (typeof window !== 'undefined') {
    window.addEventListener('online', handleWakeup)
    document.addEventListener('visibilitychange', handleWakeup)
  }

  onUnmounted(() => {
    if (typeof window !== 'undefined') {
      window.removeEventListener('online', handleWakeup)
      document.removeEventListener('visibilitychange', handleWakeup)
    }
    disconnect()
  })

  return {
    status,
    lastEventId,
    connect,
    disconnect,
  }
}
