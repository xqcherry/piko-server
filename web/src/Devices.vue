<script setup lang="ts">
import { Smartphone, Unplug } from '@lucide/vue'
import { useDialog, useMessage } from 'naive-ui'
import { request, explain, type Device } from './api'
defineProps<{ devices: Device[] }>()
const emit = defineEmits<{ refresh: [] }>()
const dialog = useDialog()
const msg = useMessage()
function revoke(device: Device) {
  dialog.warning({
    title: '撤销设备授权？',
    content: '「' + device.name + '」的播放将中断，需要重新配对后才能访问。',
    positiveText: '撤销授权',
    negativeText: '取消',
    onPositiveClick: async () => {
      try {
        await request('devices/' + device.id, 'DELETE')
        msg.success('已撤销授权')
        emit('refresh')
      } catch (e) {
        msg.error(explain(e))
      }
    },
  })
}
</script>
<template>
  <section class="panel libraries">
    <header>
      <h2>已授权设备（{{ devices.length }}）</h2>
    </header>
    <div v-if="!devices.length" class="empty">
      <span class="folder-art"><Smartphone /></span>
      <h3>还没有设备</h3>
      <p>配对后即可从这里管理手机的访问权限。</p>
    </div>
    <article v-for="device in devices" :key="device.id" class="library">
      <Smartphone />
      <div class="metadata">
        <h3>{{ device.name }}</h3>
        <small>最近访问 {{ new Date(device.lastSeen * 1000).toLocaleString() }}</small>
        <small>配对于 {{ new Date(device.created * 1000).toLocaleString() }}</small>
      </div>
      <button class="remove" @click="revoke(device)"><Unplug />撤销授权</button>
    </article>
  </section>
</template>
