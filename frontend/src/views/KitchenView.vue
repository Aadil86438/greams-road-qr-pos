<script setup>
import { computed, onMounted, onUnmounted, ref } from 'vue'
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
} from 'lucide-vue-next'
import StaffAuthGate from '@/components/common/StaffAuthGate.vue'
import ConnectionBadge from '@/components/common/ConnectionBadge.vue'
import { useKitchenTickets } from '@/composables/useKitchenTickets'
import { useWebSocket } from '@/composables/useWebSocket'
import { useNotifications } from '@/composables/useNotifications'
import { formatElapsed, formatTime, playKitchenBell, unlockAudio } from '@/utils/format'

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
let timer = null

const ws = useWebSocket('kitchen', {
  onEvent: (msg) => {
    handleWsEvent(msg).catch(() => {})
  },
  onReconnect: () => {
    fetchTickets().catch(() => {})
  },
})

onMounted(() => {
  timer = setInterval(() => {
    nowMs.value = Date.now()
  }, 1000)
})

onUnmounted(() => {
  clearInterval(timer)
})

async function onAuthenticated() {
  await fetchTickets().catch((err) => notify.error(err.message))
  ws.connect()
}

function toggleSound() {
  if (!soundEnabled.value) {
    unlockAudio()
    soundEnabled.value = true
    playKitchenBell()
    notify.success('Kitchen sound alerts enabled')
  } else {
    soundEnabled.value = false
  }
}

async function handleAdvance(ticket, nextStatus) {
  busyOrderId.value = ticket.id
  try {
    await advanceTicket(ticket.id, nextStatus)
  } catch (err) {
    notify.error(err.message)
  } finally {
    busyOrderId.value = 0
  }
}

const pendingCount = computed(() => tickets.value.filter((t) => t.status !== 'SERVED' && t.status !== 'CANCELLED').length)

function cardBorderClass(t) {
  if (highlightedIds.value.has(t.id)) {
    return 'border-amber-400 ring-2 ring-amber-400/70'
  }
  return t.status === 'SERVED' ? 'border-zinc-700' : 'border-amber-500/80'
}

function headerBgClass(t) {
  if (t.status === 'SERVED') {
    return 'bg-zinc-800 text-zinc-200 border-b border-zinc-700'
  }
  return 'bg-amber-950/90 text-amber-100 border-b border-amber-800/70'
}
</script>

<template>
  <StaffAuthGate
    :allowed-roles="['KITCHEN', 'MANAGER', 'ADMIN']"
    title="Kitchen Display System (KDS)"
    preferred-username="kitchen"
    :dark="true"
    @authenticated="onAuthenticated"
    @logged-out="ws.disconnect()"
  >
    <template #default="{ user, logout }">
      <div class="min-h-screen bg-[#111215] text-zinc-100 flex flex-col">
        <!-- KDS Top Bar -->
        <header class="sticky top-0 z-30 bg-[#18181B] border-b border-zinc-800 px-3 sm:px-6 py-3">
          <div class="max-w-[1600px] mx-auto flex flex-wrap items-center justify-between gap-3">
            <div class="flex items-center gap-3">
              <RouterLink
                to="/"
                class="p-2 rounded-xl bg-zinc-800 hover:bg-zinc-700 text-zinc-300 min-w-[42px] min-h-[42px] flex items-center justify-center"
                aria-label="Back to launcher"
              >
                <ArrowLeft class="w-4 h-4" />
              </RouterLink>
              <div class="flex items-center gap-2.5">
                <div class="w-10 h-10 rounded-xl bg-amber-500 text-zinc-950 flex items-center justify-center shrink-0">
                  <ChefHat class="w-5 h-5" />
                </div>
                <div>
                  <h1 class="text-base sm:text-lg font-extrabold tracking-tight leading-none">
                    Greams Road Kitchen Display
                  </h1>
                  <div class="text-xs text-zinc-400 mt-1">
                    {{ user.fullName }} · {{ user.role }}
                  </div>
                </div>
              </div>
            </div>

            <!-- Live Queue Count -->
            <div class="flex items-center gap-2 text-xs font-bold">
              <span class="px-3 py-1.5 rounded-lg bg-amber-950 text-amber-300 border border-amber-800">
                QUEUED ORDERS: {{ pendingCount }}
              </span>
            </div>

            <!-- Controls -->
            <div class="flex flex-wrap items-center gap-2">
              <ConnectionBadge :status="ws.status.value" :dark="true" />

              <button
                type="button"
                @click="toggleSound"
                :class="[
                  'inline-flex items-center gap-1.5 px-3 py-2 rounded-xl text-xs font-bold border min-h-[42px] transition',
                  soundEnabled
                    ? 'bg-emerald-600 text-white border-emerald-500'
                    : 'bg-zinc-800 text-zinc-200 border-zinc-700 hover:bg-zinc-700',
                ]"
              >
                <Volume2 v-if="soundEnabled" class="w-4 h-4" />
                <VolumeX v-else class="w-4 h-4" />
                <span>{{ soundEnabled ? 'Sound On' : 'Enable Kitchen Sound' }}</span>
              </button>

              <button
                type="button"
                @click="includeServed = !includeServed; fetchTickets()"
                :class="[
                  'px-3 py-2 rounded-xl text-xs font-semibold border min-h-[42px]',
                  includeServed ? 'bg-zinc-200 text-zinc-950 border-white' : 'bg-zinc-800 text-zinc-300 border-zinc-700',
                ]"
              >
                {{ includeServed ? 'Showing Completed' : 'Show Completed' }}
              </button>

              <button
                type="button"
                @click="fetchTickets()"
                aria-label="Refresh tickets"
                class="p-2.5 rounded-xl bg-zinc-800 hover:bg-zinc-700 border border-zinc-700 min-w-[42px] min-h-[42px] flex items-center justify-center"
              >
                <RefreshCw :class="['w-4 h-4', loading ? 'animate-spin' : '']" />
              </button>

              <button
                type="button"
                @click="logout"
                aria-label="Sign out"
                class="p-2.5 rounded-xl bg-zinc-800 hover:bg-red-950 text-zinc-300 hover:text-red-200 border border-zinc-700 min-w-[42px] min-h-[42px] flex items-center justify-center"
              >
                <LogOut class="w-4 h-4" />
              </button>
            </div>
          </div>
        </header>

        <!-- Ticket Grid -->
        <main class="flex-1 max-w-[1600px] w-full mx-auto p-3 sm:p-5">
          <div v-if="!tickets.length" class="mt-12 rounded-3xl border border-zinc-800 bg-zinc-900/60 p-10 text-center max-w-md mx-auto">
            <ChefHat class="w-10 h-10 text-zinc-500 mx-auto mb-3" />
            <h2 class="text-lg font-bold">Kitchen Queue Clear</h2>
            <p class="text-sm text-zinc-400 mt-1">
              Incoming QR and counter orders will appear here instantly with sound &amp; visual alerts.
            </p>
          </div>

          <div v-else class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-4 gap-4 items-start">
            <article
              v-for="t in tickets"
              :key="t.id"
              :class="['rounded-2xl bg-[#18181B] border-2 overflow-hidden flex flex-col shadow-lg transition', cardBorderClass(t)]"
            >
              <!-- Ticket Header -->
              <div :class="['px-4 py-3 flex items-center justify-between gap-2', headerBgClass(t)]">
                <div>
                  <div class="flex items-center gap-2">
                    <span class="text-xl font-black tracking-tight">ORDER #{{ t.orderNumber }}</span>
                    <span v-if="highlightedIds.has(t.id)" class="inline-flex items-center gap-1 text-[10px] font-extrabold uppercase px-2 py-0.5 rounded-full bg-amber-400 text-zinc-950 animate-pulse">
                      <BellRing class="w-3 h-3" />
                      New
                    </span>
                  </div>
                  <div class="text-xs font-bold uppercase tracking-wider opacity-90 mt-0.5">
                    TABLE {{ t.tableNumber }} · Round {{ t.roundNumber }}
                    <span v-if="t.source === 'WALK_IN'" class="ml-1 opacity-75">· Walk-in</span>
                  </div>
                </div>

                <div class="text-right">
                  <div class="inline-flex items-center gap-1 text-sm font-extrabold font-mono">
                    <Clock class="w-3.5 h-3.5" />
                    {{ formatElapsed(t.createdAt, nowMs + clockOffsetMs) }}
                  </div>
                  <div class="text-[11px] opacity-75">{{ formatTime(t.createdAt) }}</div>
                </div>
              </div>

              <!-- Items & Modifiers -->
              <div class="p-4 space-y-3 flex-1">
                <div
                  v-for="it in t.items"
                  :key="it.id"
                  :class="['rounded-xl bg-zinc-900/90 border border-zinc-800 p-3', it.status === 'CANCELLED' ? 'opacity-45 line-through' : '']"
                >
                  <div class="text-base font-bold leading-snug text-white">
                    <span class="text-amber-400 mr-1.5">{{ it.quantity }} ×</span>
                    <span>{{ it.itemName }}</span>
                  </div>

                  <ul v-if="it.modifiers?.length" class="mt-1.5 space-y-0.5 pl-4">
                    <li
                      v-for="m in it.modifiers"
                      :key="m.id"
                      class="text-sm font-semibold text-emerald-300 list-disc"
                    >
                      {{ m.name }}
                    </li>
                  </ul>

                  <div v-if="it.specialInstructions" class="mt-2 rounded-lg bg-amber-950/60 border border-amber-800/60 px-2.5 py-1.5 text-xs font-medium text-amber-200">
                    Note: {{ it.specialInstructions }}
                  </div>
                </div>
              </div>

              <!-- One-Tap Action Footer -->
              <div class="p-3 border-t border-zinc-800 bg-zinc-900/50">
                <button
                  v-if="t.status !== 'SERVED' && t.status !== 'CANCELLED'"
                  type="button"
                  :disabled="busyOrderId === t.id"
                  @click="handleAdvance(t, 'SERVED')"
                  class="w-full rounded-xl bg-emerald-500 hover:bg-emerald-400 text-zinc-950 font-extrabold text-sm py-3.5 min-h-[48px] flex items-center justify-center gap-2 transition"
                >
                  <CheckCircle2 class="w-4 h-4" />
                  <span>{{ busyOrderId === t.id ? 'Clearing...' : 'Done (Clear Ticket)' }}</span>
                </button>

                <div
                  v-else
                  class="w-full rounded-xl bg-zinc-800 text-zinc-400 font-bold text-xs py-3 text-center"
                >
                  {{ t.status === 'SERVED' ? 'DONE' : t.status }}
                </div>
              </div>
            </article>
          </div>
        </main>
      </div>
    </template>
  </StaffAuthGate>
</template>
