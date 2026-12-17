import { ref } from 'vue'

const toasts = ref([])
let nextId = 1

export function useNotifications() {
  function push(message, type = 'info', duration = 3800) {
    const id = nextId++
    toasts.value.push({ id, message, type })
    if (duration > 0) {
      setTimeout(() => dismiss(id), duration)
    }
    return id
  }

  function dismiss(id) {
    toasts.value = toasts.value.filter((t) => t.id !== id)
  }

  return {
    toasts,
    success: (msg, dur) => push(msg, 'success', dur),
    error: (msg, dur = 5000) => push(msg, 'error', dur),
    warning: (msg, dur = 4500) => push(msg, 'warning', dur),
    info: (msg, dur) => push(msg, 'info', dur),
    dismiss,
  }
}
