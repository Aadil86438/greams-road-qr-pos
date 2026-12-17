<script setup>
import { onMounted, ref, watch } from 'vue'
import QRCode from 'qrcode'
import { Download } from 'lucide-vue-next'

const props = defineProps({
  value: {
    type: String,
    required: true,
  },
  size: {
    type: Number,
    default: 180,
  },
  label: {
    type: String,
    default: 'Table QR',
  },
  showDownload: {
    type: Boolean,
    default: false,
  },
})

const dataUrl = ref('')

async function renderQR() {
  if (!props.value) return
  try {
    dataUrl.value = await QRCode.toDataURL(props.value, {
      width: props.size * 2,
      margin: 1,
      color: {
        dark: '#18181B',
        light: '#FFFFFF',
      },
    })
  } catch {
    dataUrl.value = ''
  }
}

function downloadPNG() {
  if (!dataUrl.value) return
  const link = document.createElement('a')
  link.href = dataUrl.value
  link.download = `${props.label.toLowerCase().replace(/[^a-z0-9]+/g, '-')}-qr.png`
  link.click()
}

onMounted(renderQR)
watch(() => props.value, renderQR)
</script>

<template>
  <div class="inline-flex flex-col items-center gap-2">
    <div class="bg-white p-2.5 rounded-2xl border border-zinc-200 shadow-sm">
      <img
        v-if="dataUrl"
        :src="dataUrl"
        :alt="`QR code for ${label}`"
        :style="{ width: `${size}px`, height: `${size}px` }"
        class="block rounded-lg"
      />
      <div
        v-else
        :style="{ width: `${size}px`, height: `${size}px` }"
        class="flex items-center justify-center bg-zinc-100 rounded-lg text-xs text-zinc-500"
      >
        Generating QR...
      </div>
    </div>
    <button
      v-if="showDownload && dataUrl"
      type="button"
      @click="downloadPNG"
      class="inline-flex items-center gap-1.5 text-xs font-medium text-zinc-700 hover:text-zinc-950 px-3 py-1.5 rounded-lg border border-zinc-200 bg-white hover:bg-zinc-50 min-h-[36px]"
    >
      <Download class="w-3.5 h-3.5" />
      Download QR
    </button>
  </div>
</template>
