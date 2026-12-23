<script setup lang="ts">
import { computed, ref, onMounted, onUnmounted } from 'vue'
import { NSwitch, useMessage, useDialog } from 'naive-ui'
import {
  LayoutDashboard,
  Folders,
  Settings2,
  LogOut,
  FolderClosed,
  FolderPlus,
  HardDrive,
  Film,
  Images,
  ArrowRight,
  Trash2,
  Check,
  Eye,
  EyeOff,
  Server,
  RefreshCw,
  ScanLine,
  Smartphone,
  QrCode,
} from '@lucide/vue'
import DirectoryPicker from './DirectoryPicker.vue'
import Invitation from './Invitation.vue'
import Devices from './Devices.vue'
import Preferences from './Preferences.vue'
import Illustration from './Illustration.vue'
import { request, explain, size, type Library, type Snapshot, type Session } from './api'

const nav = [
  { id: 'home', title: '概览', icon: LayoutDashboard },
  { id: 'folders', title: '共享目录', icon: Folders },
  { id: 'devices', title: '设备管理', icon: Smartphone },
  { id: 'scan', title: '扫描任务', icon: ScanLine },
  { id: 'settings', title: '设置', icon: Settings2 },
]
const page = ref('home'),
  picker = ref(false),
  pairing = ref(false)
const session = ref<Session>(),
  data = ref<Snapshot>()
const password = ref(''),
  confirm = ref(''),
  visible = ref(false),
  busy = ref(false)
const msg = useMessage(),
  dialog = useDialog()
const error = ref('')
const title = computed(() => nav.find((item) => item.id === page.value)?.title)
const totals = computed(() => {
  const libs = data.value?.libraries ?? []
  return [
    { label: '已共享目录', value: libs.length, icon: Folders },
    {
      label: '视频数量',
      value: libs.reduce((n, l) => n + l.videos, 0).toLocaleString('zh-CN'),
      icon: Film,
    },
    {
      label: '图片数量',
      value: libs.reduce((n, l) => n + l.images, 0).toLocaleString('zh-CN'),
      icon: Images,
    },
    { label: '媒体总大小', value: size(libs.reduce((n, l) => n + l.bytes, 0)), icon: HardDrive },
  ]
})
const labels: Record<string, string> = {
  pending: '等待扫描',
  scanning: '扫描中',
  ready: '已就绪',
  offline: '离线',
  error: '扫描异常',
}
let epoch = 0
function reset() {
  epoch++
  picker.value = false
  pairing.value = false
  data.value = undefined
  password.value = confirm.value = ''
  visible.value = false
  if (session.value) session.value.authenticated = false
  page.value = 'home'
}
async function logout() {
  try {
    await request('logout', 'POST')
    reset()
  } catch (e) {
    msg.error(explain(e))
  }
}
function added() {
  picker.value = false
  void refresh()
}
async function refresh() {
  const seq = ++epoch
  try {
    const result = await request<Snapshot>('state')
    if (seq === epoch) {
      data.value = result
      error.value = ''
    }
  } catch (e) {
    if (seq === epoch) error.value = explain(e)
  }
}
async function init() {
  error.value = ''
  try {
    session.value = await request<Session>('session')
    if (session.value.authenticated) await refresh()
  } catch (e) {
    error.value = explain(e)
  }
}
async function login() {
  if (!session.value || busy.value) return
  if (session.value.needsSetup && password.value !== confirm.value) {
    error.value = '两次输入的密码不一致'
    return
  }
  busy.value = true
  try {
    await request(session.value.needsSetup ? 'setup' : 'login', 'POST', { password: password.value })
    password.value = confirm.value = ''
    visible.value = false
    await init()
  } catch (e) {
    error.value = explain(e)
  } finally {
    busy.value = false
  }
}
async function rescan(l: Library) {
  try {
    await request('libraries/' + l.id + '/scan', 'POST')
    msg.success('已加入扫描队列')
    await refresh()
  } catch (e) {
    msg.error(explain(e))
  }
}
const updatingImages = ref(new Set<string>())
function toggleImages(library: Library) {
  const { id, name, includeImages } = library
  const change = async () => {
    if (updatingImages.value.has(id)) return
    updatingImages.value.add(id)
    try {
      await request('libraries/' + id + '/images', 'PUT', { includeImages: !includeImages })
      await refresh()
      msg.success(includeImages ? '已停止共享图片，原文件仍在电脑上' : '已开启图片共享，正在扫描目录')
    } catch (e) {
      msg.error(explain(e))
    } finally {
      updatingImages.value.delete(id)
    }
  }
  if (includeImages) {
    void change()
    return
  }
  dialog.warning({
    title: '开启图片共享？',
    content: '已配对的设备将能查看「' + name + '」及其所有子目录中的图片原件。',
    positiveText: '开启共享',
    negativeText: '取消',
    onPositiveClick: change,
  })
}
function remove(l: Library) {
  dialog.warning({
    title: '移除共享目录？',
    content: '移除「' + l.name + '」后，手机将无法访问其中的媒体文件。电脑上的原文件会保留。',
    positiveText: '移除共享',
    negativeText: '取消',
    onPositiveClick: async () => {
      try {
        await request('libraries/' + l.id, 'DELETE')
        await refresh()
        msg.success('已移除共享')
      } catch (e) {
        msg.error(explain(e))
      }
    },
  })
}
let poll: ReturnType<typeof setInterval>
onMounted(() => {
  window.addEventListener('piko-logout', reset)
  init()
  let ticks = 0
  poll = setInterval(() => {
    if (
      data.value &&
      !document.hidden &&
      (pairing.value || data.value.progress.libraryId || ++ticks % 5 === 0)
    )
      refresh()
  }, 1000)
})
onUnmounted(() => {
  clearInterval(poll)
  window.removeEventListener('piko-logout', reset)
})
</script>

<template>
  <main v-if="!data" class="login">
    <section class="welcome">
      <div class="intro">
        <div class="brand"><img :src="'/logo.svg'" alt="" />Piko Server</div>
        <Illustration />
        <div>
          <h2>电脑共享，手机观看</h2>
          <p>视频和图片保留在电脑上，通过局域网浏览。</p>
        </div>
      </div>
      <form v-if="session && !session.authenticated" @submit.prevent="login" class="credentials">
        <h1>{{ session.needsSetup ? '设置管理密码' : '登录管理台' }}</h1>
        <p>
          {{
            session.needsSetup
              ? '首次使用，请为这台电脑设置管理密码。'
              : '输入本机管理密码，继续管理共享目录。'
          }}
        </p>
        <label
          >管理密码
          <span class="pass">
            <input
              :type="visible ? 'text' : 'password'"
              v-model="password"
              :autocomplete="session.needsSetup ? 'new-password' : 'current-password'"
              required
              minlength="10"
              placeholder="至少 10 个字符"
            />
            <button
              type="button"
              :aria-label="visible ? '隐藏密码' : '显示密码'"
              @click="visible = !visible"
              class="icon"
            >
              <EyeOff v-if="visible" /><Eye v-else />
            </button>
          </span>
        </label>
        <label v-if="session.needsSetup"
          >确认密码<input
            :type="visible ? 'text' : 'password'"
            v-model="confirm"
            autocomplete="new-password"
            required
            placeholder="再次输入管理密码"
        /></label>
        <p v-if="error" role="alert">{{ error }}</p>
        <button class="primary" :disabled="busy">
          {{ busy ? '请稍候…' : session.needsSetup ? '创建并进入' : '登录' }}<ArrowRight />
        </button>
      </form>
      <div class="credentials" v-else>
        <p>{{ error || '正在连接…' }}</p>
        <button v-if="error" @click="init">重新连接</button>
      </div>
    </section>
  </main>
  <div v-else class="shell">
    <aside>
      <div class="brand"><img :src="'/logo.svg'" alt="" />Piko Server</div>
      <nav>
        <button
          v-for="item in nav"
          :key="item.id"
          :aria-current="page === item.id ? 'page' : undefined"
          @click="page = item.id"
        >
          <component :is="item.icon" />{{ item.title }}
        </button>
      </nav>
      <div class="server-badge">
        <Server />
        <div>
          <b>{{ data.settings.name }}</b><small>{{ data.version }}</small>
        </div>
      </div>
      <button class="logout" aria-label="退出登录" @click="logout">
        <LogOut /><span>退出登录</span>
      </button>
    </aside>
    <main class="workspace">
      <header class="topline">
        <h1>{{ title }}</h1>
        <button class="retry" v-if="error" @click="refresh"><RefreshCw />{{ error }}</button>
        <span v-else class="live"><i></i>服务运行中</span>
      </header>
      <section v-if="page === 'home'" class="panel totals">
        <div v-for="s in totals" :key="s.label">
          <span><component :is="s.icon" /></span>
          <div>
            <small>{{ s.label }}</small><strong>{{ s.value }}</strong>
          </div>
        </div>
      </section>
      <div v-if="page !== 'settings' && page !== 'scan'" :class="{ overview: page !== 'folders' }">
        <Devices v-if="page === 'devices'" :devices="data.devices" @refresh="refresh" />
        <section v-else class="panel libraries">
          <header>
            <h2>{{ page === 'home' ? '共享目录' : '所有目录' }}</h2>
            <button class="primary" @click="picker = true"><FolderPlus />添加目录</button>
          </header>
          <div v-if="!data.libraries.length" class="empty">
            <span class="folder-art"><FolderClosed /></span>
            <h3>还没有共享目录</h3>
            <p>添加电脑上的文件夹，选择要共享的媒体。</p>
          </div>
          <article v-for="l in data.libraries" :key="l.id" class="library">
            <FolderClosed class="folder-icon" />
            <div class="metadata">
              <h3>{{ l.name }}</h3>
              <p :title="l.path">{{ l.path }}</p>
              <small class="counts">
                <span>{{ l.videos }} 个视频</span>
                <span v-if="l.includeImages">{{ l.images }} 张图片</span>
                <span>{{ size(l.bytes) }}</span>
              </small>
              <div class="image-option">
                <NSwitch
                  size="small"
                  :aria-label="'共享图片 ' + l.name"
                  :value="l.includeImages"
                  :loading="updatingImages.has(l.id)"
                  @update:value="toggleImages(l)"
                />
                <span>共享图片</span>
              </div>
              <small v-if="l.detail">{{ l.detail }}</small>
            </div>
            <span :class="['status', l.status]"
              ><Check v-if="l.status === 'ready'" />{{ labels[l.status] || l.status }}</span
            >
            <button class="icon remove" :aria-label="'移除 ' + l.name" @click="remove(l)">
              <Trash2 />
            </button>
          </article>
        </section>
        <section v-if="page !== 'folders'" class="panel connection">
          <Illustration />
          <h2>手机连接</h2>
          <template v-if="data.network.url">
            <p>在同一局域网，用 Piko 扫码配对。</p>
            <code>{{ data.network.url }}</code>
            <button class="primary" @click="pairing = true"><QrCode />连接手机</button>
          </template>
          <template v-else>
            <p>{{ data.network.notice || '选择本机的局域网地址，再使用 Piko 扫码配对。' }}</p>
            <button class="primary" @click="page = 'settings'">设置连接地址<ArrowRight /></button>
          </template>
        </section>
      </div>
      <section class="panel libraries" v-if="page === 'scan'">
        <header>
          <h2>索引进度</h2>
          <button @click="refresh"><RefreshCw />刷新</button>
        </header>
        <p v-if="!data.libraries.length">添加共享目录后，扫描任务会自动开始。</p>
        <article v-for="l in data.libraries" :key="l.id" class="library">
          <div class="metadata">
            <h3>{{ l.name }}</h3>
            <template v-if="l.id === data.progress.libraryId">
              <progress :value="data.progress.done" :max="Math.max(data.progress.total, 1)"></progress>
              <small
                >已检查 {{ data.progress.done }} / {{ data.progress.total }} 项，探测
                {{ data.progress.probed }} 个，失败 {{ data.progress.failed }} 个</small
              >
            </template>
            <small v-else>{{
              l.updated ? '上次扫描 ' + new Date(l.updated * 1000).toLocaleString() : '等待首次扫描'
            }}</small>
            <small v-if="l.detail">{{ l.detail }}</small>
          </div>
          <span :class="['status', l.status]">{{ labels[l.status] }}</span>
          <button
            class="icon"
            :aria-label="'重新扫描 ' + l.name"
            title="重新扫描"
            :disabled="['scanning', 'pending'].includes(l.status)"
            @click="rescan(l)"
          >
            <RefreshCw />
          </button>
        </article>
      </section>
      <Preferences
        v-if="page === 'settings'"
        :settings="data.settings"
        :network="data.network"
        @saved="refresh"
      />
    </main>
    <Invitation v-if="pairing" :devices="data.devices" @close="pairing = false" />
    <DirectoryPicker v-if="picker" @close="picker = false" @added="added" />
  </div>
</template>
