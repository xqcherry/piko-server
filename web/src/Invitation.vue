<script setup lang="ts">
import { onMounted, onUnmounted, ref, computed, watch } from 'vue'
import { NModal, NCard, useMessage } from 'naive-ui'
import { X, RefreshCw } from '@lucide/vue'
import QRCode from 'qrcode'
import { request, explain, type Invitation, type Device } from './api'

const props = defineProps<{ devices: Device[] }>()
const emit = defineEmits<{ close: [] }>()
const msg = useMessage()
const qr = ref(''),
  invitation = ref<Invitation>()
const busy = ref(false),
  now = ref(Math.floor(Date.now() / 1000))
const remaining = computed(() => Math.max((invitation.value?.expires ?? 0) - now.value, 0))
const known = new Set(props.devices.map((d) => d.id))
const timer = setInterval(() => (now.value = Math.floor(Date.now() / 1000)), 1000)
let closed = false
async function generate() {
  if (busy.value) return
  busy.value = true
  try {
    const pair = await request<Invitation>('invitation', 'POST', {})
    if (closed) {
      await request('invitation', 'DELETE')
      return
    }
    const image = await QRCode.toDataURL(JSON.stringify(pair), {
      width: 384,
      margin: 4,
      errorCorrectionLevel: 'M',
    })
    qr.value = image
    invitation.value = pair
  } catch (e) {
    msg.error(explain(e))
    emit('close')
  } finally {
    busy.value = false
  }
}
async function close() {
  if (busy.value) return
  try {
    await request('invitation', 'DELETE')
  } catch (e) {
    msg.error(explain(e))
  }
  emit('close')
}
watch(
  () => props.devices,
  (ds) => {
    const added = ds.find((d) => !known.has(d.id))
    if (added) {
      msg.success('已连接 ' + added.name)
      emit('close')
    }
  }
)
onMounted(generate)
onUnmounted(() => {
  closed = true
  clearInterval(timer)
})
</script>
<template>
  <NModal show @update:show="close">
    <NCard
      class="pair"
      role="dialog"
      aria-label="连接手机"
      :bordered="false"
      style="width: min(440px, 94vw); border-radius: 20px"
    >
      <header>
        <h2>连接手机</h2>
        <button aria-label="关闭" class="icon" :disabled="busy" @click="close"><X /></button>
      </header>
      <p>让手机与电脑连接同一局域网。打开 Piko 的「本地服务器」，选择扫码连接。</p>
      <div v-if="busy" class="qr">正在生成配对码…</div>
      <template v-else-if="invitation && remaining">
        <img class="qr" :src="qr" alt="手机配对二维码" />
        <div class="pair-key">{{ invitation.code.slice(0, 4) }} {{ invitation.code.slice(4) }}</div>
        <small>一次性配对码，{{ remaining }} 秒后失效</small>
        <details>
          <summary>手动连接信息</summary>
          <p>服务器地址</p>
          <code>{{ invitation.address }}</code>
          <p>证书指纹（SHA-256）</p>
          <code>{{ invitation.fingerprint }}</code>
        </details>
      </template>
      <div v-else class="qr">
        <button @click="generate" class="primary"><RefreshCw />重新生成配对码</button>
      </div>
    </NCard>
  </NModal>
</template>
