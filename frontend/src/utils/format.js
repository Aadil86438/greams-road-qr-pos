export function formatPaise(paise) {
  const num = Number(paise || 0) / 100
  return new Intl.NumberFormat('en-IN', {
    style: 'currency',
    currency: 'INR',
    minimumFractionDigits: num % 1 === 0 ? 0 : 2,
    maximumFractionDigits: 2,
  }).format(num)
}

export function formatTime(iso, tz = 'Asia/Kolkata') {
  if (!iso) return ''
  try {
    return new Intl.DateTimeFormat('en-IN', {
      hour: '2-digit',
      minute: '2-digit',
      hour12: true,
      timeZone: tz,
    }).format(new Date(iso))
  } catch {
    return new Date(iso).toLocaleTimeString()
  }
}

export function formatDateTime(iso, tz = 'Asia/Kolkata') {
  if (!iso) return ''
  try {
    return new Intl.DateTimeFormat('en-IN', {
      day: '2-digit',
      month: 'short',
      hour: '2-digit',
      minute: '2-digit',
      hour12: true,
      timeZone: tz,
    }).format(new Date(iso))
  } catch {
    return new Date(iso).toLocaleString()
  }
}

export function formatElapsed(fromIso, nowMs = Date.now()) {
  if (!fromIso) return '0s'
  const diffSec = Math.max(0, Math.floor((nowMs - new Date(fromIso).getTime()) / 1000))
  const mins = Math.floor(diffSec / 60)
  const secs = diffSec % 60
  if (mins >= 60) {
    const hrs = Math.floor(mins / 60)
    return `${hrs}h ${mins % 60}m`
  }
  if (mins > 0) {
    return `${mins}m ${String(secs).padStart(2, '0')}s`
  }
  return `${secs}s`
}

export function newIdempotencyKey() {
  if (typeof crypto !== 'undefined' && typeof crypto.randomUUID === 'function') {
    return crypto.randomUUID()
  }
  return 'idem-' + Math.random().toString(36).slice(2) + '-' + Date.now()
}

// Web Audio chimes (works smoothly once user interacts with the page)
let audioCtx = null

export function unlockAudio() {
  try {
    const Ctx = window.AudioContext || window.webkitAudioContext
    if (!Ctx) return false
    if (!audioCtx) {
      audioCtx = new Ctx()
    }
    if (audioCtx.state === 'suspended') {
      audioCtx.resume()
    }
    return true
  } catch {
    return false
  }
}

export function playToneSequence(notes = [{ freq: 587.33, dur: 0.14 }, { freq: 880, dur: 0.22 }]) {
  try {
    const Ctx = window.AudioContext || window.webkitAudioContext
    if (!Ctx) return false
    if (!audioCtx) {
      audioCtx = new Ctx()
    }
    if (audioCtx.state === 'suspended') {
      audioCtx.resume()
    }
    let start = audioCtx.currentTime
    for (const note of notes) {
      const osc = audioCtx.createOscillator()
      const gain = audioCtx.createGain()
      osc.type = 'sine'
      osc.frequency.setValueAtTime(note.freq, start)
      gain.gain.setValueAtTime(0.001, start)
      gain.gain.exponentialRampToValueAtTime(0.14, start + 0.02)
      gain.gain.exponentialRampToValueAtTime(0.001, start + note.dur)
      osc.connect(gain)
      gain.connect(audioCtx.destination)
      osc.start(start)
      osc.stop(start + note.dur + 0.02)
      start += note.dur * 0.85
    }
    return true
  } catch {
    return false
  }
}

export function playKitchenBell() {
  return playToneSequence([
    { freq: 659.25, dur: 0.14 },
    { freq: 880, dur: 0.16 },
    { freq: 1046.5, dur: 0.28 },
  ])
}

export function playSuccessChime() {
  return playToneSequence([
    { freq: 523.25, dur: 0.12 },
    { freq: 659.25, dur: 0.12 },
    { freq: 783.99, dur: 0.24 },
  ])
}
