<script setup lang="ts">
import { ref, onMounted, watch } from 'vue'
import { NModal, NCard, NSwitch, useMessage } from 'naive-ui'
import { ArrowUp, ArrowRight, ChevronRight, Folder, X } from '@lucide/vue'
import { request, type Directory, explain, leaf } from './api'

const emit = defineEmits<{ close: []; added: [] }>()
const dir = ref<Directory>()
const path = ref(''),
  name = ref(''),
  includeImages = ref(false),
  busy = ref(false)
const msg = useMessage()
watch(path, () => {
  includeImages.value = false
})
async function browse(value: string) {
  if (busy.value) return
  busy.value = true
  try {
    dir.value = await request<Directory>('browse', 'POST', { path: value })
    path.value = dir.value.path
  } catch (e) {
    msg.error(explain(e))
  } finally {
    busy.value = false
  }
}
async function add() {
  if (busy.value) return
  busy.value = true
  try {
    await request('libraries', 'POST', {
      path: path.value,
      name: name.value,
      includeImages: includeImages.value,
    })
    msg.success('已添加共享目录')
    emit('added')
  } catch (e) {
    msg.error(explain(e))
  } finally {
    busy.value = false
  }
}
onMounted(() => browse(''))
</script>
<template>
  <NModal show @update:show="emit('close')">
    <NCard
      class="picker"
      role="dialog"
      aria-label="添加共享目录"
      :bordered="false"
      style="width: min(560px, 94vw); border-radius: 20px"
    >
      <header>
        <h2>添加共享目录</h2>
        <button aria-label="关闭" class="icon" @click="emit('close')"><X /></button>
      </header>
      <p>默认只共享此目录及子目录中的视频。已配对的设备只能读取。</p>
      <div class="quick-links">
        <button v-for="(root, i) in dir?.roots" :key="root" @click="browse(root)">
          {{ i === 0 ? '主目录' : root === '/' ? '根目录' : root }}
        </button>
      </div>
      <form class="path" @submit.prevent="browse(path)">
        <button
          class="icon"
          type="button"
          aria-label="上一级目录"
          :disabled="busy || !dir || dir.path === dir.parent"
          @click="dir && browse(dir.parent)"
        >
          <ArrowUp />
        </button>
        <input
          v-model="path"
          aria-label="共享路径"
          :disabled="busy"
          placeholder="输入电脑上的绝对路径"
        />
        <button class="icon" aria-label="打开目录" :disabled="busy"><ArrowRight /></button>
      </form>
      <div class="directory-list">
        <p v-if="busy">正在读取…</p>
        <template v-else>
          <button v-for="d in dir?.directories" :key="d" @click="browse(d)">
            <Folder /> <span>{{ leaf(d) }}</span><ChevronRight />
          </button>
          <p v-if="dir && !dir.directories.length">没有子目录，可以直接添加此目录</p>
        </template>
      </div>
      <label
        >显示名称（选填）<input
          v-model="name"
          :placeholder="leaf(path) || '默认使用目录名'"
          maxlength="100"
      /></label>
      <div class="image-option">
        <NSwitch v-model:value="includeImages" aria-label="同时共享图片" :disabled="busy" />
        <div>同时共享图片<small>包含子目录中的 JPG、JPEG、PNG、WebP 和 GIF 原图</small></div>
      </div>
      <footer>
        <button @click="emit('close')">取消</button
        ><button class="primary" :disabled="busy || !path" @click="add">添加此目录</button>
      </footer>
    </NCard>
  </NModal>
</template>
