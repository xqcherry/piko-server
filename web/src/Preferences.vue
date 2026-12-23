<script setup lang="ts">
import { reactive, ref } from 'vue'
import { useMessage } from 'naive-ui'
import { Check } from '@lucide/vue'
import { type Settings, type Network, request, explain } from './api'
const props = defineProps<{ settings: Settings; network: Network }>()
const emit = defineEmits<{ saved: [] }>()
const form = reactive({ ...props.settings })
const busy = ref(false)
const msg = useMessage()
async function save() {
  busy.value = true
  try {
    await request('settings', 'PUT', form)
    msg.success('设置已保存')
    emit('saved')
  } catch (e) {
    msg.error(explain(e))
  } finally {
    busy.value = false
  }
}
</script>
<template>
  <form class="panel settings" @submit.prevent="save">
    <h2>服务设置</h2>
    <p>修改后将保存在这台电脑上。</p>
    <label>服务器名称<input required v-model.trim="form.name" maxlength="60" /></label>
    <label
      >手机连接地址
      <select v-model="form.address">
        <option value="">关闭手机访问</option>
        <option v-for="a in network.addresses" :key="a.ip" :value="a.ip">
          {{ a.ip }}（{{ a.adapter }}）
        </option>
      </select>
      <small>选择与手机在同一局域网的网卡地址，保存后可在概览页配对。</small>
      <small v-if="network.notice" role="alert">{{ network.notice }}</small>
    </label>
    <label
      >手机连接端口<input type="number" required min="1024" max="65535" v-model.number="form.port"
    /></label>
    <label
      >自动扫描间隔（分钟）<input
        type="number"
        required
        min="0"
        max="10080"
        v-model.number="form.scanMinutes"
      /><small>填 0 关闭定时扫描，新目录仍会自动扫描。</small></label
    >
    <label
      >封面缓存上限（MB）<input
        type="number"
        required
        min="32"
        max="16384"
        v-model.number="form.cacheMb"
    /></label>
    <button class="primary" :disabled="busy"><Check />保存设置</button>
  </form>
</template>
