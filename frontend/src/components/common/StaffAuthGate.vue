<script setup>
import { computed, onMounted, ref } from 'vue'
import { ShieldCheck, LogOut, AlertTriangle, ArrowLeft } from 'lucide-vue-next'
import { api } from '@/api/client'
import { useNotifications } from '@/composables/useNotifications'

const props = defineProps({
  allowedRoles: {
    type: Array,
    required: true,
  },
  title: {
    type: String,
    required: true,
  },
  preferredUsername: {
    type: String,
    default: '',
  },
  dark: {
    type: Boolean,
    default: false,
  },
})

const emit = defineEmits(['authenticated', 'logged-out'])
const notify = useNotifications()

const checking = ref(true)
const loggingIn = ref(false)
const user = ref(null)
const demoAccounts = ref([])
const demoMode = ref(false)
const backendError = ref('')

const hasAccess = computed(() => {
  return Boolean(user.value && props.allowedRoles.includes(user.value.role))
})

async function loadState() {
  checking.value = true
  backendError.value = ''
  try {
    const demoCfg = await api.getDemoConfig()
    demoMode.value = Boolean(demoCfg?.demoMode)
    demoAccounts.value = demoCfg?.staffAccounts || []
  } catch (err) {
    backendError.value = err.message || 'Cannot connect to backend'
  }

  try {
    const me = await api.getStaffMe()
    user.value = me?.user || null
    if (hasAccess.value) {
      emit('authenticated', user.value)
    }
  } catch {
    user.value = null
  } finally {
    checking.value = false
  }
}

async function loginAs(username) {
  loggingIn.value = true
  try {
    const res = await api.demoStaffLogin(username)
    user.value = res.user
    if (hasAccess.value) {
      notify.success(`Signed in as ${res.user.fullName}`)
      emit('authenticated', res.user)
    } else {
      notify.warning(`Signed in as ${res.user.role}, which does not have permission for ${props.title}.`)
    }
  } catch (err) {
    notify.error(err.message || 'Sign-in failed')
  } finally {
    loggingIn.value = false
  }
}

async function logout() {
  try {
    await api.staffLogout()
  } catch {
    // ignore
  }
  user.value = null
  emit('logged-out')
}

onMounted(loadState)
</script>

<template>
  <div v-if="checking" class="min-h-screen flex items-center justify-center p-6">
    <div class="text-sm font-medium opacity-70">Verifying staff session...</div>
  </div>

  <div v-else-if="!hasAccess" :class="['min-h-screen flex items-center justify-center p-4', dark ? 'bg-zinc-950 text-zinc-50' : 'bg-[#FAF8F5] text-zinc-900']">
    <div :class="['w-full max-w-md rounded-2xl border p-6 shadow-sm', dark ? 'bg-zinc-900 border-zinc-800' : 'bg-white border-zinc-200']">
      <div class="flex items-center justify-between gap-3 mb-4">
        <RouterLink to="/" :class="['inline-flex items-center gap-1.5 text-xs font-medium min-h-[36px]', dark ? 'text-zinc-400 hover:text-zinc-100' : 'text-zinc-500 hover:text-zinc-900']">
          <ArrowLeft class="w-4 h-4" />
          Demo Launcher
        </RouterLink>
        <span class="text-xs font-semibold px-2.5 py-1 rounded-full bg-amber-500/15 text-amber-600">
          Staff Access
        </span>
      </div>

      <h1 class="text-xl font-bold tracking-tight">{{ title }}</h1>
      <p :class="['text-sm mt-1', dark ? 'text-zinc-400' : 'text-zinc-600']">
        Authorized roles: <span class="font-semibold">{{ allowedRoles.join(', ') }}</span>
      </p>

      <div v-if="backendError" class="mt-4 rounded-xl border border-red-300 bg-red-50 text-red-800 p-3 text-xs flex items-start gap-2">
        <AlertTriangle class="w-4 h-4 shrink-0 mt-0.5" />
        <span>{{ backendError }}</span>
      </div>

      <div v-if="user && !hasAccess" class="mt-4 rounded-xl border border-amber-300 bg-amber-50 text-amber-900 p-3 text-xs">
        Currently signed in as <strong>{{ user.fullName }} ({{ user.role }})</strong>. Switch to an authorized role below or sign out.
      </div>

      <div v-if="demoMode && demoAccounts.length" class="mt-5">
        <div :class="['text-xs font-semibold uppercase tracking-wider mb-2.5', dark ? 'text-zinc-400' : 'text-zinc-500']">
          Demo Staff Quick Sign-In (DEMO_MODE)
        </div>
        <div class="space-y-2">
          <button
            v-for="acc in demoAccounts"
            :key="acc.id"
            type="button"
            :disabled="loggingIn"
            @click="loginAs(acc.username)"
            :class="[
              'w-full flex items-center justify-between px-4 py-3 rounded-xl border text-left transition min-h-[48px]',
              allowedRoles.includes(acc.role)
                ? dark
                  ? 'border-emerald-700/60 bg-emerald-950/30 hover:bg-emerald-950/60 text-zinc-50'
                  : 'border-emerald-200 bg-emerald-50/70 hover:bg-emerald-100/70 text-zinc-900'
                : dark
                  ? 'border-zinc-800 bg-zinc-900/60 opacity-60 hover:opacity-90'
                  : 'border-zinc-200 bg-zinc-50 opacity-65 hover:opacity-95',
              preferredUsername === acc.username ? 'ring-2 ring-amber-500' : '',
            ]"
          >
            <div>
              <div class="text-sm font-semibold">{{ acc.fullName }}</div>
              <div :class="['text-xs', dark ? 'text-zinc-400' : 'text-zinc-500']">@{{ acc.username }}</div>
            </div>
            <span class="text-xs font-bold px-2.5 py-1 rounded-lg bg-zinc-900 text-white">
              {{ acc.role }}
            </span>
          </button>
        </div>
      </div>

      <div v-else-if="!demoMode" class="mt-5 rounded-xl border border-zinc-200 p-4 text-sm text-zinc-600">
        Demo quick login is disabled in production mode. Please authenticate via your configured staff identity provider.
      </div>
    </div>
  </div>

  <div v-else>
    <slot :user="user" :logout="logout" :switch-role="loginAs" :demo-accounts="demoAccounts" :demo-mode="demoMode" />
  </div>
</template>
