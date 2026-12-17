<script setup>
import ToastContainer from '@/components/common/ToastContainer.vue'
</script>

<template>
  <div class="min-h-screen bg-[#FAF8F5] text-[#18181B]">
    <RouterView />
    <ToastContainer />
  </div>
</template>
