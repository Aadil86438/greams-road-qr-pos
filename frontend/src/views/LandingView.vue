<script setup>
import { onMounted, ref } from 'vue'
import {
  ChefHat,
  Store,
  QrCode,
  CheckCircle2,
  AlertTriangle,
  ExternalLink,
  RefreshCw,
  ShieldAlert,
  Sparkles,
} from 'lucide-vue-next'
import { api } from '@/api/client'
import QrCodeBox from '@/components/common/QrCodeBox.vue'

const loading = ref(true)
const backendUp = ref(false)
const dbReady = ref(false)
const connectionWarning = ref('')
const demoConfig = ref(null)

async function loadDemo() {
  loading.value = true
  connectionWarning.value = ''
  try {
    await api.getHealth()
    backendUp.value = true
    try {
      await api.getReady()
      dbReady.value = true
    } catch {
      dbReady.value = false
    }
    demoConfig.value = await api.getDemoConfig()
  } catch (err) {
    backendUp.value = false
    dbReady.value = false
    connectionWarning.value = err.message || 'Cannot connect to backend at localhost:8080'
  } finally {
    loading.value = false
  }
}

function tableLink(tbl) {
  return `/t/${tbl.qrToken}`
}

function qrTargetUrl(tbl) {
  if (typeof window !== 'undefined') {
    return `${window.location.origin}/t/${tbl.qrToken}`
  }
  return tbl.customerUrl
}

const floorPillClass = (st) => {
  return st === 'AVAILABLE'
    ? 'bg-emerald-100 text-emerald-800 border-emerald-200'
    : 'bg-sky-100 text-sky-900 border-sky-200'
}

onMounted(loadDemo)
</script>

<template>
  <div class="min-h-screen bg-[#FAF8F5] text-[#18181B]">
    <!-- Top Header -->
    <header class="border-b border-zinc-200/80 bg-white/90 backdrop-blur sticky top-0 z-30">
      <div class="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8 py-4 flex flex-wrap items-center justify-between gap-3">
        <div class="flex items-center gap-3">
          <div class="w-11 h-11 rounded-2xl bg-[#18181B] text-amber-400 flex items-center justify-center shadow-sm">
            <Sparkles class="w-5 h-5" />
          </div>
          <div>
            <div class="flex items-center gap-2">
              <h1 class="text-lg sm:text-xl font-bold tracking-tight">Fruit Shop on Greams Road</h1>
              <span class="hidden sm:inline-flex text-[11px] font-semibold uppercase tracking-wider px-2 py-0.5 rounded-full bg-amber-100 text-amber-800">
                Chennai · Demo Suite
              </span>
            </div>
            <p class="text-xs text-zinc-500">
              Synchronized QR Ordering · Kitchen Display · Cashier POS · Restaurant Admin
            </p>
          </div>
        </div>

        <div class="flex items-center gap-2.5">
          <div
            :class="[
              'inline-flex items-center gap-2 px-3 py-1.5 rounded-full text-xs font-semibold border',
              backendUp && dbReady
                ? 'bg-emerald-50 text-emerald-800 border-emerald-200'
                : 'bg-red-50 text-red-800 border-red-200',
            ]"
          >
            <CheckCircle2 v-if="backendUp && dbReady" class="w-3.5 h-3.5 text-emerald-600" />
            <AlertTriangle v-else class="w-3.5 h-3.5 text-red-600" />
            <span>
              {{ backendUp && dbReady ? 'Backend & PostgreSQL Connected' : backendUp ? 'Database Unavailable' : 'Backend Offline' }}
            </span>
          </div>
          <button
            type="button"
            @click="loadDemo"
            class="inline-flex items-center gap-1.5 px-3 py-1.5 rounded-full border border-zinc-200 bg-white hover:bg-zinc-50 text-xs font-medium min-h-[36px]"
            aria-label="Refresh demo status"
          >
            <RefreshCw :class="['w-3.5 h-3.5', loading ? 'animate-spin' : '']" />
            Refresh
          </button>
        </div>
      </div>
    </header>

    <main class="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8 py-6 sm:py-10 space-y-8">
      <!-- Warning if backend offline -->
      <div
        v-if="connectionWarning"
        class="rounded-2xl border border-red-300 bg-red-50 p-4 sm:p-5 flex items-start gap-3 text-red-900"
      >
        <ShieldAlert class="w-5 h-5 shrink-0 mt-0.5 text-red-600" />
        <div class="text-sm">
          <div class="font-bold">Backend Connection Required</div>
          <p class="mt-0.5 text-red-800">
            {{ connectionWarning }}. Ensure PostgreSQL is running and start the Go backend with
            <code class="px-1.5 py-0.5 rounded bg-red-100 font-mono text-xs">cd backend && go run .</code>.
          </p>
        </div>
      </div>

      <!-- Hero Intro & Staff Interfaces -->
      <section class="grid grid-cols-1 lg:grid-cols-12 gap-6 items-stretch">
        <div class="lg:col-span-5 rounded-3xl bg-[#18181B] text-[#FAF8F5] p-6 sm:p-8 flex flex-col justify-between shadow-sm">
          <div>
            <span class="inline-flex items-center gap-1.5 text-xs font-semibold uppercase tracking-widest text-amber-400">
              <QrCode class="w-3.5 h-3.5" />
              Live Operational Prototype
            </span>
            <h2 class="text-2xl sm:text-3xl font-bold tracking-tight mt-3 leading-tight">
              Hospitality built for Greams Road speed &amp; warmth.
            </h2>
            <p class="mt-3 text-sm text-zinc-300 leading-relaxed">
              Scan any table QR below on your mobile phone (or open it in a browser window), then watch orders,
              modifications, bills, and simulated payments sync across Kitchen, Cashier, and Admin in real time.
            </p>
          </div>

          <div class="mt-6 pt-5 border-t border-zinc-800 grid grid-cols-2 gap-3 text-xs">
            <div class="rounded-2xl bg-zinc-900 border border-zinc-800 p-3">
              <div class="text-zinc-400">Demo Payment PIN</div>
              <div class="text-lg font-bold text-amber-400 tracking-widest mt-0.5">
                {{ demoConfig?.demoPaymentPin || '1101' }}
              </div>
              <div class="text-[11px] text-zinc-500 mt-0.5">Simulated gateway only</div>
            </div>
            <div class="rounded-2xl bg-zinc-900 border border-zinc-800 p-3">
              <div class="text-zinc-400">Active Outlet</div>
              <div class="text-sm font-semibold text-white mt-1 truncate">
                {{ demoConfig?.branch?.name || 'Greams Road Flagship' }}
              </div>
              <div class="text-[11px] text-zinc-500 mt-0.5">GST 5% · INR (₹)</div>
            </div>
          </div>
        </div>

        <!-- Two Staff Console Launch Cards -->
        <div class="lg:col-span-7 grid grid-cols-1 sm:grid-cols-2 gap-4">
          <RouterLink
            to="/kitchen"
            class="group rounded-3xl bg-white border border-zinc-200 p-6 sm:p-7 flex flex-col justify-between hover:border-zinc-900 hover:shadow-md transition"
          >
            <div>
              <div class="w-12 h-12 rounded-2xl bg-amber-100 text-amber-800 flex items-center justify-center mb-4">
                <ChefHat class="w-6 h-6" />
              </div>
              <h3 class="text-lg font-bold">Kitchen Display</h3>
              <p class="text-sm text-zinc-600 mt-1.5 leading-relaxed">
                Live KDS tickets, modifiers, timers, sound alerts, and one-tap preparation updates.
              </p>
            </div>
            <div class="mt-6 inline-flex items-center gap-1.5 text-sm font-semibold text-zinc-900 group-hover:translate-x-0.5 transition-transform">
              Open /kitchen
              <ExternalLink class="w-4 h-4" />
            </div>
          </RouterLink>

          <RouterLink
            to="/counter"
            class="group rounded-3xl bg-white border border-zinc-200 p-6 sm:p-7 flex flex-col justify-between hover:border-zinc-900 hover:shadow-md transition"
          >
            <div>
              <div class="w-12 h-12 rounded-2xl bg-emerald-100 text-emerald-800 flex items-center justify-center mb-4">
                <Store class="w-6 h-6" />
              </div>
              <h3 class="text-lg font-bold">Counter &amp; Store</h3>
              <p class="text-sm text-zinc-600 mt-1.5 leading-relaxed">
                Tables, walk-in orders, cash collection, menu availability &amp; prices, and today's sales.
              </p>
            </div>
            <div class="mt-6 inline-flex items-center gap-1.5 text-sm font-semibold text-zinc-900 group-hover:translate-x-0.5 transition-transform">
              Open /counter
              <ExternalLink class="w-4 h-4" />
            </div>
          </RouterLink>
        </div>
      </section>

      <!-- Table QR Cards -->
      <section>
        <div class="flex flex-wrap items-end justify-between gap-2 mb-4">
          <div>
            <h2 class="text-xl font-bold tracking-tight">Customer Table QR Codes (Demo Credentials)</h2>
            <p class="text-sm text-zinc-600">
              Each table uses a cryptographically random QR token stored in PostgreSQL plus its demo 4-digit Table PIN.
            </p>
          </div>
        </div>

        <div v-if="loading" class="grid grid-cols-1 md:grid-cols-3 gap-5">
          <div v-for="n in 3" :key="n" class="h-80 rounded-3xl bg-white border border-zinc-200 animate-pulse" />
        </div>

        <div v-else-if="demoConfig?.tables?.length" class="grid grid-cols-1 md:grid-cols-3 gap-5">
          <div
            v-for="tbl in demoConfig.tables"
            :key="tbl.id"
            class="rounded-3xl bg-white border border-zinc-200 p-6 flex flex-col items-center text-center shadow-sm"
          >
            <div class="w-full flex items-center justify-between gap-2 mb-4">
              <div class="text-left">
                <div class="text-base font-bold">{{ tbl.label }}</div>
                <div class="text-xs text-zinc-500">Table {{ tbl.tableNumber }} · Seats {{ tbl.capacity }}</div>
              </div>
              <span :class="['text-[11px] font-bold px-2.5 py-1 rounded-full border', floorPillClass(tbl.floorStatus)]">
                {{ tbl.floorStatus.replace(/_/g, ' ') }}
              </span>
            </div>

            <QrCodeBox :value="qrTargetUrl(tbl)" :size="172" :label="`Table-${tbl.tableNumber}`" />

            <div class="mt-4 w-full rounded-2xl bg-[#FAF8F5] border border-zinc-200/80 px-4 py-2.5 flex items-center justify-between text-xs">
              <span class="text-zinc-600 font-medium">Demo Table PIN</span>
              <span class="font-mono text-base font-bold tracking-widest text-zinc-900">
                {{ tbl.pinCode || 'Configured' }}
              </span>
            </div>

            <RouterLink
              :to="tableLink(tbl)"
              class="mt-4 w-full inline-flex items-center justify-center gap-2 rounded-xl bg-[#18181B] hover:bg-zinc-800 text-white text-sm font-semibold px-4 py-3 min-h-[44px] transition"
            >
              Open Table {{ tbl.tableNumber }} Ordering
              <ExternalLink class="w-4 h-4" />
            </RouterLink>
          </div>
        </div>
      </section>
    </main>
  </div>
</template>
