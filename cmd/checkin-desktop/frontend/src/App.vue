<script setup lang="ts">
import { computed, onMounted, onUnmounted, reactive, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import zhCn from 'element-plus/es/locale/lang/zh-cn'
import {
  DocumentCopy, QuestionFilled, RefreshRight, Lock, Check,
  VideoPlay, VideoPause, Delete, Download, ArrowRight, CircleCheckFilled,
} from '@element-plus/icons-vue'
import { desktop, subscribe, tutorialURL, type CaptureState } from './bridge'
import catLogo from './assets/signflow-cat.png'
import { prepareSuccessSound, playSuccessSound, closeSuccessSound } from './success-sound'

const state = reactive<CaptureState>({
  revision: 0,
  phase: 'idle', message: '准备开始抓包', error: '', token: '', url: '', capturedAt: '',
  certificate: { available: false, installed: false, expired: false, expiresAt: '', fingerprint: '' },
})
const tutorialOpen = ref(false)
const certificateOpen = ref(false)
const pending = ref(false)
const copied = ref(false)
const checking = ref(false)
const connected = ref(false)
let unsubscribe = () => {}
let copyTimer: ReturnType<typeof setTimeout> | undefined
let lastSuccess = ''

const capturing = computed(() => ['preparing', 'installing', 'capturing', 'stopping'].includes(state.phase))
const busy = computed(() => capturing.value || state.phase === 'certificate' || pending.value)
const certificateReady = computed(() => state.certificate.installed && !state.certificate.expired)
const certificateLabel = computed(() => {
  if (!connected.value) return '等待连接'
  if (state.certificate.expired) return '已过期'
  return state.certificate.installed ? '已安装' : '未安装'
})
const expiry = computed(() => state.certificate.available
  ? new Date(state.certificate.expiresAt).toLocaleDateString('zh-CN') : '安装后显示')
const capturedTime = computed(() => state.token
  ? new Date(state.capturedAt).toLocaleTimeString('zh-CN', { hour12: false }) : '')
const sourcePath = computed(() => {
  try { const url = new URL(state.url); return url.pathname } catch { return '' }
})

function applyState(next: CaptureState, sound = true) {
  if (next.revision < state.revision) return
  if (next.phase === 'success' && next.token && next.capturedAt !== lastSuccess) {
    lastSuccess = next.capturedAt
    if (sound) void playSuccessSound().catch(() => ElMessage.warning('Token 已获取，提示音播放失败'))
  }
  if (next.phase === 'installing' && state.phase !== 'installing') {
    ElMessage.info('需要安装 SSL 证书，正在自动安装，请同意系统提示')
  }
  Object.assign(state, next)
}

function showError(error: unknown) {
  const message = error instanceof Error ? error.message : String(error)
  ElMessage.error(message)
}

async function refreshCertificate() {
  checking.value = true
  try {
    applyState(await desktop().GetState())
    connected.value = true
  } catch (error) { showError(error) }
  finally { checking.value = false }
}

async function startCapture() {
  if (busy.value) return
  void prepareSuccessSound().catch(() => {})
  pending.value = true
  try {
    await desktop().StartCapture()
    tutorialOpen.value = false
  } catch (error) { showError(error) }
  finally { pending.value = false }
}

async function stopCapture() {
  try { await desktop().StopCapture() } catch (error) { showError(error) }
}

async function manageCertificate(install: boolean) {
  if (busy.value) return
  if (!install) {
    try {
      await ElMessageBox.confirm('删除后，下次开始抓包时会自动重新安装。', '删除 SSL 证书', {
        confirmButtonText: '删除证书', cancelButtonText: '取消', type: 'warning',
      })
    } catch { return }
  }
  pending.value = true
  try {
    if (install) await desktop().InstallCertificate()
    else await desktop().RemoveCertificate()
    await refreshCertificate()
    ElMessage.success(install ? '证书已安装' : '证书已删除')
  } catch (error) { showError(error) }
  finally { pending.value = false }
}

async function copyToken() {
  try {
    await desktop().CopyToken()
    copied.value = true
    clearTimeout(copyTimer)
    copyTimer = setTimeout(() => { copied.value = false }, 2000)
  } catch (error) { showError(error) }
}

async function copyLink() {
  try {
    if (connected.value) await desktop().CopyTutorialLink()
    else await navigator.clipboard.writeText(tutorialURL)
    ElMessage.success('授权链接已复制，请发送到微信好友或文件传输助手')
  } catch (error) { showError(error) }
}

onMounted(async () => {
  unsubscribe = subscribe(applyState)
  if (window.go?.desktop?.App) {
    try {
      applyState(await desktop().GetState(), false)
      connected.value = true
    } catch (error) { showError(error) }
  }
})
onUnmounted(() => { unsubscribe(); clearTimeout(copyTimer); closeSuccessSound() })
</script>

<template>
  <el-config-provider :locale="zhCn">
    <div class="app-shell">
      <main class="workspace">
          <section class="panel work-panel" aria-label="Token 抓包">
            <div class="target-row">
              <img class="cat-logo" :src="catLogo" alt="" aria-hidden="true" />
              <strong class="target-domain">xhbcs.henau.edu.cn</strong>
              <el-tag class="scope-tag" effect="plain" type="info">全部路径</el-tag>
              <el-button class="tutorial-button" text :icon="QuestionFilled" @click="tutorialOpen = true">教程</el-button>
            </div>
            <div class="capture-actions">
              <el-button v-if="!capturing" class="capture-primary" type="primary" :icon="VideoPlay"
                :disabled="busy" :loading="pending" @click="startCapture">开始抓包</el-button>
              <el-button v-else class="capture-primary" :icon="VideoPause"
                :loading="state.phase === 'stopping'" :disabled="state.phase === 'stopping'" @click="stopCapture">停止抓包</el-button>
              <p class="capture-message" :class="state.phase" role="status" aria-live="polite">
                <i class="status-dot"></i><span>{{ state.message }}</span>
              </p>
            </div>
            <el-alert v-if="state.error" class="state-alert" :title="state.error" type="error" :closable="false" show-icon />
            <section class="token-section" aria-labelledby="token-title">
              <div class="section-header">
                <div class="result-heading">
                  <h2 id="token-title">Token</h2>
                  <el-icon v-if="state.token" class="success-icon"><CircleCheckFilled /></el-icon>
                  <span class="field-description">已去除 Bearer 前缀</span>
                </div>
                <el-button class="copy-token" :icon="copied ? Check : DocumentCopy" :disabled="!state.token" @click="copyToken">
                  {{ copied ? '已复制' : '复制' }}
                </el-button>
              </div>
              <el-input id="token-value" :model-value="state.token" type="textarea" :rows="6"
                readonly resize="none" aria-label="抓到的 Token"
                placeholder="抓到的 Token 会显示在这里" spellcheck="false" />
              <div class="result-footer">
                <span v-if="state.token" class="result-source" :title="state.url">来自 {{ sourcePath }}</span>
                <span v-else>抓取完成后窗口会继续保留，方便复制。</span>
                <span v-if="state.token" class="captured-time">{{ capturedTime }}</span>
              </div>
            </section>
            <div class="utility-row">
              <el-button class="ssl-status-button" text :icon="Lock" @click="certificateOpen = true">
                <span>SSL 证书</span>
                <el-tag :type="certificateReady ? 'success' : 'info'" effect="light">{{ certificateLabel }}</el-tag>
                <el-icon><ArrowRight /></el-icon>
              </el-button>
            </div>
          </section>
      </main>

      <el-dialog v-model="certificateOpen" title="SSL 证书管理" width="420px" class="certificate-dialog" align-center>
            <section class="panel certificate-panel" aria-labelledby="certificate-title">
              <div class="section-header">
                <h2 id="certificate-title">证书状态</h2>
                <el-button class="refresh-button" text :icon="RefreshRight" :loading="checking"
                  :disabled="busy" aria-label="刷新证书状态" title="刷新证书状态" @click="refreshCertificate" />
              </div>
              <div class="certificate-state">
                <div class="certificate-symbol" :class="{ installed: certificateReady }"><el-icon :size="21"><Lock /></el-icon></div>
                <div><el-tag :type="certificateReady ? 'success' : 'info'" effect="light">{{ certificateLabel }}</el-tag>
                  <p>{{ certificateReady ? '已信任，可以直接抓包' : '开始抓包时会自动安装' }}</p></div>
              </div>
              <div class="certificate-details"><span>有效期至</span><strong>{{ expiry }}</strong></div>
              <p class="certificate-hint">证书默认保留。删除后，下次抓包时会提示并自动安装。</p>
              <el-button v-if="!certificateReady" class="certificate-action" :icon="Download"
                :disabled="busy" @click="manageCertificate(true)">安装证书</el-button>
              <el-button v-else class="certificate-action remove-certificate" :icon="Delete"
                :disabled="busy" @click="manageCertificate(false)">删除证书</el-button>
              <section class="connection-summary" aria-label="代理状态">
                <div><span>本地代理</span><code>127.0.0.1:8899</code></div>
                <div><span>系统代理</span><strong>{{ capturing ? '抓包任务运行中' : state.phase === 'success' ? '已恢复原代理' : state.phase === 'error' ? '请检查任务信息' : '等待抓包时启用' }}</strong></div>
                <p>完成抓包或手动停止后，自动恢复原代理。</p>
              </section>
            </section>
        <template #footer>
          <el-button @click="certificateOpen = false">关闭</el-button>
        </template>
      </el-dialog>

      <el-dialog v-model="tutorialOpen" title="如何获取 Token" width="600px" class="tutorial-dialog" align-center>
        <div class="tutorial-intro">请使用这台电脑上的微信完成以下操作。</div>
        <div class="tutorial-step">
          <div class="step-number">1</div>
          <div class="step-content">
            <h3>把授权链接发送给微信好友</h3>
            <p>复制下面的链接，发送给好友或文件传输助手。</p>
            <el-input :model-value="tutorialURL" type="textarea" :rows="3" readonly resize="none" aria-label="微信授权链接" />
            <el-button class="copy-link" :icon="DocumentCopy" @click="copyLink">复制授权链接</el-button>
          </div>
        </div>
        <div class="tutorial-step">
          <div class="step-number">2</div>
          <div class="step-content"><h3>回到这里，点击“开始抓包”</h3><p>证书未安装时会自动安装，出现证书确认提示时请点击同意。</p></div>
        </div>
        <div class="tutorial-step">
          <div class="step-number">3</div>
          <div class="step-content"><h3>在电脑微信中打开刚发送的链接</h3><p>进入签到页面后，会自动获取 Token。回到本窗口点击“复制 Token”即可。</p></div>
        </div>
        <template #footer>
          <el-button @click="tutorialOpen = false">关闭教程</el-button>
          <el-button type="primary" :disabled="busy" :icon="ArrowRight" @click="startCapture">开始抓包</el-button>
        </template>
      </el-dialog>
    </div>
  </el-config-provider>
</template>
