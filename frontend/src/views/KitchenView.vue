
<script setup>
import { computed, onMounted, onUnmounted, ref, watch } from 'vue'
import {
  ChefHat,
  Volume2,
  VolumeX,
  Clock,
  CheckCircle2,
  RefreshCw,
  ArrowLeft,
  LogOut,
  BellRing,
  Utensils,
  Flame,
  Activity,
  CircleCheck,
  Siren,
} from 'lucide-vue-next'

import StaffAuthGate from '@/components/common/StaffAuthGate.vue'
import ConnectionBadge from '@/components/common/ConnectionBadge.vue'
import { useKitchenTickets } from '@/composables/useKitchenTickets'
import { useWebSocket } from '@/composables/useWebSocket'
import { useNotifications } from '@/composables/useNotifications'
import { formatElapsed, formatTime, unlockAudio } from '@/utils/format'

const notify = useNotifications()

const {
  tickets,
  loading,
  includeServed,
  soundEnabled,
  highlightedIds,
  clockOffsetMs,
  fetchTickets,
  handleWsEvent,
  advanceTicket,
} = useKitchenTickets()

const nowMs = ref(Date.now())
const busyOrderId = ref(0)
const alertingIds = ref(new Set())

let timer = null
let alarmInterval = null
let audioContext = null
let knownTicketIds = new Set()
let initialTicketsLoaded = false

const pendingCount = computed(() =>
  tickets.value.filter(
    t => t.status !== 'SERVED' && t.status !== 'CANCELLED'
  ).length
)

const newOrderCount = computed(() => alertingIds.value.size)

const servedCount = computed(() =>
  tickets.value.filter(t => t.status === 'SERVED').length
)

const activeCount = computed(() =>
  tickets.value.filter(
    t => t.status !== 'SERVED' && t.status !== 'CANCELLED'
  ).length
)

// WEBSOCKET
const ws = useWebSocket('kitchen', {
  onEvent: msg => {
    handleWsEvent(msg).catch(() => {})
  },
  onReconnect: () => {
    fetchTickets().catch(() => {})
  },
})

// NEW ORDER DETECTION
watch(
  () => tickets.value.map(t => t.id),
  ids => {
    const currentIds = new Set(ids)

    if (initialTicketsLoaded) {
      ids.forEach(id => {
        if (!knownTicketIds.has(id)) {
          alertingIds.value = new Set([
            ...alertingIds.value,
            id,
          ])
        }
      })
    }

    alertingIds.value = new Set(
      [...alertingIds.value].filter(id => currentIds.has(id))
    )

    knownTicketIds = currentIds
  },
  { flush: 'sync' }
)

// AUDIO SYSTEM
function createAudio() {
  if (audioContext) return true

  const AudioContextClass =
    window.AudioContext || window.webkitAudioContext

  if (!AudioContextClass) {
    notify.error('Audio is not supported in this browser')
    return false
  }

  audioContext = new AudioContextClass()
  return true
}

function playAlarm() {
  if (!audioContext || !soundEnabled.value) return

  if (audioContext.state === 'suspended') {
    audioContext.resume().catch(() => {})
    return
  }

  const frequencies = [880, 660, 880, 660, 1046]
  const ctx = audioContext

  frequencies.forEach((frequency, index) => {
    const start = ctx.currentTime + index * 0.23

    const oscillator = ctx.createOscillator()
    const gain = ctx.createGain()

    oscillator.type = 'square'
    oscillator.frequency.setValueAtTime(frequency, start)

    gain.gain.setValueAtTime(0.0001, start)
    gain.gain.linearRampToValueAtTime(0.16, start + 0.025)
    gain.gain.linearRampToValueAtTime(0.0001, start + 0.19)

    oscillator.connect(gain)
    gain.connect(ctx.destination)

    oscillator.start(start)
    oscillator.stop(start + 0.20)
  })
}

function stopAlarm() {
  if (alarmInterval) {
    clearInterval(alarmInterval)
    alarmInterval = null
  }
}

function startAlarm() {
  if (
    alarmInterval ||
    !soundEnabled.value ||
    alertingIds.value.size === 0
  ) return

  playAlarm()

  alarmInterval = setInterval(() => {
    if (!soundEnabled.value || alertingIds.value.size === 0) {
      stopAlarm()
      return
    }

    playAlarm()
  }, 2000)
}

watch(
  [() => alertingIds.value.size, soundEnabled],
  ([count, enabled]) => {
    if (count > 0 && enabled) {
      startAlarm()
    } else {
      stopAlarm()
    }
  }
)

function toggleSound() {
  if (soundEnabled.value) {
    soundEnabled.value = false
    stopAlarm()
    return
  }

  unlockAudio()

  if (!createAudio()) return

  audioContext.resume().then(() => {
    soundEnabled.value = true

    if (alertingIds.value.size) {
      startAlarm()
    } else {
      playAlarm()
    }

    notify.success('Kitchen alarm activated')
  }).catch(() => {
    notify.error('Unable to activate audio')
  })
}

// ACKNOWLEDGE
function acknowledgeTicket(id) {
  const updated = new Set(alertingIds.value)
  updated.delete(id)
  alertingIds.value = updated

  notify.success('Order alert acknowledged')
}

// AUTHENTICATION
async function onAuthenticated() {
  await fetchTickets().catch(err => notify.error(err.message))

  knownTicketIds = new Set(tickets.value.map(t => t.id))
  initialTicketsLoaded = true

  ws.connect()
}

// ORDER ACTION
async function handleAdvance(ticket, nextStatus) {
  busyOrderId.value = ticket.id

  try {
    await advanceTicket(ticket.id, nextStatus)

    if (nextStatus === 'SERVED') {
      acknowledgeTicket(ticket.id)
    }
  } catch (err) {
    notify.error(err.message)
  } finally {
    busyOrderId.value = 0
  }
}

function cardClass(t) {
  if (alertingIds.value.has(t.id)) return 'ticket-new'
  if (t.status === 'SERVED') return 'ticket-served'
  return 'ticket-active'
}

function statusLabel(status) {
  if (status === 'SERVED') return 'COMPLETED'
  if (status === 'CANCELLED') return 'CANCELLED'
  return status
}

// LIFECYCLE
onMounted(() => {
  timer = setInterval(() => {
    nowMs.value = Date.now()
  }, 1000)
})

onUnmounted(() => {
  clearInterval(timer)
  stopAlarm()

  if (audioContext) {
    audioContext.close().catch(() => {})
    audioContext = null
  }
})
</script>

<template>
  <StaffAuthGate
    :allowed-roles="['KITCHEN', 'MANAGER', 'ADMIN']"
    title="Kitchen Display System"
    preferred-username="kitchen"
    :dark="true"
    @authenticated="onAuthenticated"
    @logged-out="ws.disconnect()"
  >
    <template #default="{ user, logout }">

      <div
        class="kds-app min-h-screen text-white flex flex-col"
        :class="{ 'has-alert': newOrderCount > 0 }"
      >

        <!-- HEADER -->
        <header class="kds-header sticky top-0 z-30">
          <div class="max-w-[1800px] mx-auto px-4 sm:px-7 py-4">

            <div class="flex flex-wrap items-center justify-between gap-4">

              <div class="flex items-center gap-3">

                <RouterLink
                  to="/"
                  class="header-icon"
                  aria-label="Back"
                >
                  <ArrowLeft class="w-5 h-5"/>
                </RouterLink>

                <div class="brand-icon">
                  <ChefHat class="w-7 h-7"/>
                </div>

                <div>
                  <h1 class="text-lg sm:text-xl font-black tracking-tight">
                    GREAMS ROAD
                    <span class="text-amber-400">KITCHEN</span>
                  </h1>

                  <p class="text-[10px] tracking-[3px] text-zinc-500 font-bold uppercase">
                    Kitchen Display System
                  </p>
                </div>

              </div>

              <div class="flex items-center flex-wrap gap-2">

                <div class="user-chip">
                  <Activity class="w-4 h-4 text-emerald-400"/>
                  <span>{{ user.fullName }}</span>
                </div>

                <ConnectionBadge
                  :status="ws.status.value"
                  :dark="true"
                />

                <button
                  @click="toggleSound"
                  class="control-button"
                  :class="soundEnabled ? 'sound-active' : ''"
                >
                  <Volume2 v-if="soundEnabled" class="w-4 h-4"/>
                  <VolumeX v-else class="w-4 h-4"/>
                  {{ soundEnabled ? 'Sound ON' : 'Enable Sound' }}
                </button>

                <button
                  @click="includeServed = !includeServed; fetchTickets()"
                  class="control-button"
                >
                  {{ includeServed ? 'Hide Completed' : 'Show Completed' }}
                </button>

                <button
                  @click="fetchTickets()"
                  class="header-icon"
                  aria-label="Refresh"
                >
                  <RefreshCw
                    class="w-5 h-5"
                    :class="{ 'animate-spin': loading }"
                  />
                </button>

                <button
                  @click="logout"
                  class="header-icon logout-button"
                  aria-label="Logout"
                >
                  <LogOut class="w-5 h-5"/>
                </button>

              </div>

            </div>
          </div>
        </header>

        <!-- MAIN CONTENT -->
        <main class="flex-1 max-w-[1800px] w-full mx-auto p-4 sm:p-7">

          <!-- TITLE -->
          <section class="mb-7">

            <div class="flex flex-wrap justify-between items-end gap-4">

              <div>
                <div class="flex items-center gap-2 mb-2">
                  <span class="live-dot"></span>
                  <span class="text-xs text-emerald-400 font-bold tracking-widest uppercase">
                    Live Kitchen Operations
                  </span>
                </div>

                <h2 class="text-3xl sm:text-4xl font-black tracking-tight">
                  Order <span class="text-amber-400">Overview</span>
                </h2>

                <p class="text-zinc-500 text-sm mt-2">
                  Monitor incoming orders and kitchen preparation.
                </p>
              </div>

              <div class="text-right">
                <p class="text-xs text-zinc-500 uppercase tracking-widest">
                  Today's Kitchen Queue
                </p>
                <p class="text-2xl font-black font-mono">
                  {{ String(nowMs ? new Date(nowMs).getHours() : 0).padStart(2, '0') }}:{{ String(nowMs ? new Date(nowMs).getMinutes() : 0).padStart(2, '0') }}
                </p>
              </div>

            </div>
          </section>

          <!-- NEW ORDER ALERT -->
          <section
            v-if="newOrderCount > 0"
            class="new-order-banner mb-6 p-5 rounded-2xl flex flex-wrap items-center justify-between gap-4"
          >
            <div class="flex items-center gap-4">

              <div class="alert-icon">
                <Siren class="w-8 h-8"/>
              </div>

              <div>
                <h3 class="text-xl sm:text-2xl font-black">
                  NEW ORDER RECEIVED!
                </h3>
                <p class="text-red-200 text-sm mt-1">
                  {{ newOrderCount }} new order(s) require attention.
                </p>
              </div>

            </div>

            <div class="flex items-center gap-2 text-xs font-black tracking-widest">
              <span class="w-2 h-2 bg-white rounded-full animate-ping"></span>
              ALERT ACTIVE
            </div>
          </section>

          <!-- STATISTICS -->
          <section class="grid grid-cols-1 sm:grid-cols-3 gap-4 mb-8">

            <div class="stat-card">
              <div class="flex justify-between items-center">
                <div>
                  <p class="stat-label">ACTIVE ORDERS</p>
                  <h3 class="stat-number">{{ activeCount }}</h3>
                  <p class="stat-caption">Currently in kitchen</p>
                </div>
                <div class="stat-icon amber-icon">
                  <Utensils class="w-7 h-7"/>
                </div>
              </div>
            </div>

            <div class="stat-card">
              <div class="flex justify-between items-center">
                <div>
                  <p class="stat-label">NEW ALERTS</p>
                  <h3 class="stat-number text-red-400">{{ newOrderCount }}</h3>
                  <p class="stat-caption">Awaiting acknowledgement</p>
                </div>
                <div class="stat-icon red-icon">
                  <BellRing class="w-7 h-7"/>
                </div>
              </div>
            </div>

            <div class="stat-card">
              <div class="flex justify-between items-center">
                <div>
                  <p class="stat-label">COMPLETED ORDERS</p>
                  <h3 class="stat-number text-emerald-400">{{ servedCount }}</h3>
                  <p class="stat-caption">Served tickets displayed</p>
                </div>
                <div class="stat-icon green-icon">
                  <CircleCheck class="w-7 h-7"/>
                </div>
              </div>
            </div>

          </section>

          <!-- QUEUE HEADING -->
          <div class="flex items-center justify-between mb-5">

            <div class="flex items-center gap-3">
              <Flame class="w-5 h-5 text-amber-400"/>
              <h3 class="text-lg font-black tracking-wide">
                ORDER QUEUE
              </h3>
              <span class="queue-count">{{ pendingCount }}</span>
            </div>

            <span class="text-xs text-zinc-500 font-semibold">
              {{ tickets.length }} TICKETS DISPLAYED
            </span>

          </div>

          <!-- EMPTY STATE -->
          <div
            v-if="!tickets.length"
            class="empty-state"
          >
            <div class="empty-icon">
              <ChefHat class="w-12 h-12"/>
            </div>

            <h3 class="text-2xl font-black mt-5">
              Kitchen is Clear
            </h3>

            <p class="text-zinc-500 text-sm mt-2 max-w-sm mx-auto">
              No pending orders right now. New QR and counter orders will appear here automatically.
            </p>

            <div class="flex items-center justify-center gap-2 mt-6 text-xs text-emerald-400 font-bold">
              <span class="live-dot"></span>
              WAITING FOR ORDERS
            </div>
          </div>

          <!-- TICKETS -->
          <section
            v-else
            class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4 gap-5 items-start"
          >

            <article
              v-for="t in tickets"
              :key="t.id"
              class="ticket-card"
              :class="cardClass(t)"
            >

              <!-- CARD HEADER -->
              <div class="ticket-header">

                <div>
                  <div class="flex items-center flex-wrap gap-2">

                    <span class="order-label">
                      #{{ t.orderNumber }}
                    </span>

                    <span
                      v-if="alertingIds.has(t.id)"
                      class="new-badge"
                    >
                      <BellRing class="w-3 h-3"/>
                      NEW
                    </span>

                    <span
                      v-else-if="t.status === 'SERVED'"
                      class="completed-badge"
                    >
                      DONE
                    </span>

                  </div>

                  <p class="table-label">
                    TABLE {{ t.tableNumber }}
                  </p>

                  <p class="round-label">
                    ROUND {{ t.roundNumber }}
                    <span v-if="t.source === 'WALK_IN'"> · WALK-IN</span>
                  </p>

                </div>

                <div class="text-right">

                  <div class="timer-display">
                    <Clock class="w-4 h-4"/>
                    {{ formatElapsed(t.createdAt, nowMs + clockOffsetMs) }}
                  </div>

                  <p class="ticket-time">
                    {{ formatTime(t.createdAt) }}
                  </p>

                </div>

              </div>

              <!-- ITEMS -->
              <div class="ticket-body">

                <div
                  v-for="it in t.items"
                  :key="it.id"
                  class="food-item"
                  :class="{ 'cancelled-item': it.status === 'CANCELLED' }"
                >

                  <div class="flex items-start justify-between gap-2">

                    <div class="flex gap-2 min-w-0">

                      <span class="quantity-badge">
                        {{ it.quantity }}×
                      </span>

                      <h4 class="food-name">
                        {{ it.itemName }}
                      </h4>

                    </div>

                    <span
                      v-if="it.status === 'CANCELLED'"
                      class="text-[10px] text-red-400 font-bold"
                    >
                      CANCELLED
                    </span>

                  </div>

                  <ul
                    v-if="it.modifiers?.length"
                    class="modifier-list"
                  >
                    <li
                      v-for="m in it.modifiers"
                      :key="m.id"
                    >
                      <span class="modifier-dot"></span>
                      {{ m.name }}
                    </li>
                  </ul>

                  <div
                    v-if="it.specialInstructions"
                    class="special-note"
                  >
                    <span class="font-black uppercase text-[10px] block mb-1">
                      Special Instructions
                    </span>
                    {{ it.specialInstructions }}
                  </div>

                </div>

              </div>

              <!-- FOOTER -->
              <div class="ticket-footer">

                <button
                  v-if="alertingIds.has(t.id)"
                  type="button"
                  @click="acknowledgeTicket(t.id)"
                  class="acknowledge-button"
                >
                  <BellRing class="w-4 h-4"/>
                  ACKNOWLEDGE ALERT
                </button>

                <button
                  v-if="t.status !== 'SERVED' && t.status !== 'CANCELLED'"
                  type="button"
                  :disabled="busyOrderId === t.id"
                  @click="handleAdvance(t, 'SERVED')"
                  class="complete-button"
                >
                  <CheckCircle2 class="w-5 h-5"/>
                  {{ busyOrderId === t.id ? 'PROCESSING...' : 'COMPLETE ORDER' }}
                </button>

                <div
                  v-else
                  class="completed-footer"
                >
                  <CheckCircle2 class="w-4 h-4"/>
                  {{ statusLabel(t.status) }}
                </div>

              </div>

            </article>

          </section>

        </main>

        <!-- FOOTER -->
        <footer class="kds-footer">
          <div class="max-w-[1800px] mx-auto px-5 py-4 flex flex-wrap justify-between gap-2">
            <span>GREAMS ROAD · KITCHEN OPERATIONS</span>
            <span>LIVE ORDER MANAGEMENT SYSTEM</span>
          </div>
        </footer>

      </div>
    </template>
  </StaffAuthGate>
</template>

<style scoped>
.kds-app {
  background:
    radial-gradient(ellipse at 50% -20%, rgba(245,158,11,.09), transparent 55%),
    #0b0d11;
}

.kds-header {
  background: rgba(17,19,24,.94);
  backdrop-filter: blur(18px);
  border-bottom: 1px solid #292c33;
}

.brand-icon {
  width: 46px;
  height: 46px;
  border-radius: 14px;
  display: flex;
  align-items: center;
  justify-content: center;
  background: linear-gradient(135deg,#fbbf24,#d97706);
  color: #171717;
  box-shadow: 0 5px 22px rgba(245,158,11,.2);
}

.header-icon {
  min-width: 42px;
  min-height: 42px;
  display: inline-flex;
  justify-content: center;
  align-items: center;
  border-radius: 12px;
  background: #22252d;
  color: #cbd5e1;
  transition: .2s;
}

.header-icon:hover {
  background: #343844;
  color: white;
}

.logout-button:hover {
  background: #7f1d1d;
}

.user-chip {
  display: flex;
  align-items: center;
  gap: 8px;
  padding: 10px 13px;
  border-radius: 11px;
  background: #20232b;
  color: #d4d4d8;
  font-size: 12px;
  font-weight: 700;
}

.control-button {
  min-height: 42px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 7px;
  padding: 9px 13px;
  border-radius: 11px;
  border: 1px solid #353943;
  background: #20232b;
  color: #e4e4e7;
  font-size: 11px;
  font-weight: 800;
  transition: .2s;
}

.control-button:hover {
  background: #343844;
}

.sound-active {
  background: #047857;
  border-color: #10b981;
  color: white;
}

.live-dot {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  display: inline-block;
  background: #10b981;
  box-shadow: 0 0 12px #10b981;
  animation: livePulse 1.5s infinite;
}

.stat-card {
  padding: 23px;
  border: 1px solid #292d36;
  border-radius: 18px;
  background: linear-gradient(145deg,#1b1e26,#13151b);
  transition: .2s;
}

.stat-card:hover {
  border-color: #57504a;
  transform: translateY(-2px);
}

.stat-label {
  color: #888e9b;
  font-size: 10px;
  font-weight: 900;
  letter-spacing: 1.8px;
}

.stat-number {
  font-size: 38px;
  line-height: 1.2;
  font-weight: 900;
  margin-top: 8px;
  font-variant-numeric: tabular-nums;
}

.stat-caption {
  color: #737987;
  font-size: 11px;
  margin-top: 5px;
}

.stat-icon {
  width: 55px;
  height: 55px;
  border-radius: 16px;
  display: flex;
  justify-content: center;
  align-items: center;
}

.amber-icon {
  background: #422f0c;
  color: #fbbf24;
}

.red-icon {
  background: #481c22;
  color: #fb7185;
}

.green-icon {
  background: #123a2c;
  color: #34d399;
}

.queue-count {
  padding: 4px 10px;
  border-radius: 8px;
  background: #33270e;
  color: #fbbf24;
  font-size: 12px;
  font-weight: 900;
}

.ticket-card {
  overflow: hidden;
  border: 1px solid #30343e;
  border-radius: 19px;
  background: #171a21;
  box-shadow: 0 12px 30px rgba(0,0,0,.2);
  transition: border-color .2s, box-shadow .2s;
}

.ticket-active {
  border-top: 3px solid #d99a24;
}

.ticket-new {
  border: 2px solid #ef4444;
  box-shadow: 0 0 15px rgba(239,68,68,.2);
  animation: ticketGlow 1.4s infinite;
}

.ticket-served {
  border-top: 3px solid #10b981;
  opacity: .8;
}

.ticket-header {
  padding: 19px;
  display: flex;
  justify-content: space-between;
  gap: 10px;
  background: linear-gradient(125deg,#272019,#201d1c);
  border-bottom: 1px solid #38312b;
}

.ticket-new .ticket-header {
  background: linear-gradient(125deg,#451b21,#271a20);
}

.ticket-served .ticket-header {
  background: linear-gradient(125deg,#123c2e,#172923);
}

.order-label {
  font-size: 27px;
  line-height: 1;
  font-weight: 950;
  letter-spacing: -1px;
  color: #fff;
}

.new-badge {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  padding: 5px 8px;
  border-radius: 7px;
  background: #ef4444;
  color: white;
  font-size: 10px;
  font-weight: 950;
  animation: badgePulse 1s infinite;
}

.completed-badge {
  padding: 5px 8px;
  background: #065f46;
  border-radius: 7px;
  color: #6ee7b7;
  font-size: 9px;
  font-weight: 900;
}

.table-label {
  margin-top: 9px;
  color: #fbbf24;
  font-size: 12px;
  font-weight: 900;
  letter-spacing: 1px;
}

.round-label {
  margin-top: 4px;
  color: #92929b;
  font-size: 10px;
  font-weight: 700;
}

.timer-display {
  display: flex;
  justify-content: flex-end;
  align-items: center;
  gap: 5px;
  color: #fbbf24;
  font-family: monospace;
  font-size: 15px;
  font-weight: 900;
}

.ticket-time {
  margin-top: 7px;
  color: #92929b;
  font-size: 10px;
}

.ticket-body {
  padding: 15px;
  display: flex;
  flex-direction: column;
  gap: 11px;
}

.food-item {
  padding: 13px;
  border: 1px solid #30343e;
  border-radius: 12px;
  background: #20232b;
}

.quantity-badge {
  min-width: 34px;
  height: 29px;
  display: flex;
  justify-content: center;
  align-items: center;
  border-radius: 7px;
  background: #4b340c;
  color: #fbbf24;
  font-size: 13px;
  font-weight: 950;
}

.food-name {
  color: #f4f4f5;
  font-size: 15px;
  font-weight: 850;
  line-height: 1.5;
  overflow-wrap: anywhere;
}

.modifier-list {
  margin-top: 10px;
  padding-left: 4px;
  display: flex;
  flex-direction: column;
  gap: 7px;
}

.modifier-list li {
  display: flex;
  align-items: center;
  gap: 8px;
  color: #6ee7b7;
  font-size: 12px;
  font-weight: 700;
}

.modifier-dot {
  width: 6px;
  height: 6px;
  background: #34d399;
  border-radius: 50%;
}

.special-note {
  margin-top: 11px;
  padding: 11px;
  border-radius: 9px;
  background: #382b13;
  border: 1px solid #80601f;
  color: #fcd98a;
  font-size: 12px;
  line-height: 1.5;
}

.cancelled-item {
  opacity: .4;
  text-decoration: line-through;
}

.ticket-footer {
  padding: 13px;
  background: #12151a;
  border-top: 1px solid #292d36;
}

.acknowledge-button,
.complete-button {
  width: 100%;
  min-height: 48px;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 9px;
  border-radius: 11px;
  font-size: 11px;
  font-weight: 950;
  letter-spacing: .6px;
  transition: .2s;
}

.acknowledge-button {
  margin-bottom: 9px;
  background: #b91c1c;
  color: white;
}

.acknowledge-button:hover {
  background: #ef4444;
}

.complete-button {
  background: linear-gradient(110deg,#10b981,#059669);
  color: #052e24;
}

.complete-button:hover:not(:disabled) {
  background: #34d399;
  transform: translateY(-1px);
}

.complete-button:disabled {
  opacity: .55;
  cursor: wait;
}

.completed-footer {
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 8px;
  padding: 13px;
  border-radius: 10px;
  background: #123c2e;
  color: #6ee7b7;
  font-size: 11px;
  font-weight: 950;
}

.new-order-banner {
  border: 1px solid #ef4444;
  background: linear-gradient(110deg,#651b25,#30151b);
  box-shadow: 0 0 25px rgba(239,68,68,.15);
  animation: bannerGlow 1.4s infinite;
}

.alert-icon {
  width: 57px;
  height: 57px;
  flex-shrink: 0;
  display: flex;
  align-items: center;
  justify-content: center;
  border-radius: 15px;
  background: #991b1b;
  color: white;
  animation: iconFlash .8s infinite;
}

.empty-state {
  padding: 70px 20px;
  text-align: center;
  border: 1px dashed #343944;
  border-radius: 22px;
  background: #15181f;
}

.empty-icon {
  width: 85px;
  height: 85px;
  margin: auto;
  display: flex;
  justify-content: center;
  align-items: center;
  border-radius: 25px;
  background: #29251b;
  color: #d99a24;
}

.kds-footer {
  margin-top: 35px;
  border-top: 1px solid #272b33;
  background: #111319;
  color: #656b77;
  font-size: 9px;
  font-weight: 900;
  letter-spacing: 1.5px;
}

@keyframes livePulse {
  50% { opacity: .4; }
}

@keyframes ticketGlow {
  50% {
    box-shadow: 0 0 28px rgba(239,68,68,.55);
  }
}

@keyframes badgePulse {
  50% { opacity: .55; }
}

@keyframes bannerGlow {
  50% {
    box-shadow: 0 0 28px rgba(239,68,68,.4);
  }
}

@keyframes iconFlash {
  50% {
    background: #ef4444;
    transform: scale(1.06);
  }
}

@media (max-width: 640px) {
  .stat-number {
    font-size: 30px;
  }

  .ticket-header {
    padding: 15px;
  }

  .order-label {
    font-size: 24px;
  }

  .user-chip {
    display: none;
  }
}

@media (prefers-reduced-motion: reduce) {
  .ticket-new,
  .new-badge,
  .new-order-banner,
  .alert-icon {
    animation: none;
  }
}
</style>
