<template>
  <header class="top-bar">
    <!-- 左侧：SSH 连接标签页 -->
    <div class="tab-container">
      <div
        v-for="tab in tabs"
        :key="tab.id"
        class="tab-item"
        :class="{ active: tab.id === activeTabId, disconnected: tab.status === 'disconnected' }"
        @click="openConnection(tab.id)"
        draggable="true"
        @dragstart="handleDragStart($event, tab)"
      >
        <span class="tab-status" :class="tab.status"></span>
        <span class="tab-name" :title="'ID: ' + tab.id">{{ getTabDisplayName(tab) }}</span>
        <!-- 重连按钮（仅断线时显示） -->
        <button
          v-if="tab.status === 'disconnected'"
          class="tab-reconnect"
          @click.stop="reconnectTab(tab.id)"
          :title="t('terminal.reconnect')"
        >
          <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <path d="M23 4v6h-6"/>
            <path d="M20.49 15a9 9 0 1 1-2.12-9.36L23 10"/>
          </svg>
        </button>
        <button class="tab-close" @click.stop="closeTab(tab.id)">
          <svg width="12" height="12" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
            <line x1="18" y1="6" x2="6" y2="18"/>
            <line x1="6" y1="6" x2="18" y2="18"/>
          </svg>
        </button>
      </div>
    </div>
    
    <!-- 右侧窗口控制按钮 -->
    <div class="window-controls">
      <button class="control-btn minimize" :title="t('app.minimize')" @click="Window.Minimise()">
        <svg width="12" height="12" viewBox="0 0 12 12">
          <line x1="0" y1="6" x2="12" y2="6" stroke="currentColor" stroke-width="1.5"/>
        </svg>
      </button>
      <button class="control-btn maximize" :title="isMaximised ? t('app.restore') : t('app.maximize')" @click="toggleMaximise">
        <svg v-if="!isMaximised" width="12" height="12" viewBox="0 0 12 12">
          <rect x="1" y="1" width="10" height="10" stroke="currentColor" stroke-width="1.5" fill="none"/>
        </svg>
        <svg v-else width="12" height="12" viewBox="0 0 12 12">
          <rect x="3" y="1" width="8" height="8" stroke="currentColor" stroke-width="1.5" fill="none"/>
          <rect x="1" y="3" width="8" height="8" stroke="currentColor" stroke-width="1.5" fill="white"/>
        </svg>
      </button>
      <button class="control-btn close" :title="t('ssh.closeGroup')" @click="handleClose">
        <svg width="12" height="12" viewBox="0 0 12 12">
          <line x1="1" y1="1" x2="11" y2="11" stroke="currentColor" stroke-width="1.5"/>
          <line x1="11" y1="1" x2="1" y2="11" stroke="currentColor" stroke-width="1.5"/>
        </svg>
      </button>
    </div>
    
    <!-- 关闭标签确认对话框 -->
    <Modal
      :visible="showCloseTabModal"
      :title="t('ssh.closeConnection')"
      :content="closeTabContent"
      :confirm-text="t('common.close')"
      :cancel-text="t('common.cancel')"
      danger
      @close="showCloseTabModal = false"
      @confirm="confirmCloseTab"
    />

    <!-- 关闭窗口确认对话框 -->
    <Modal
      :visible="showCloseWindowModal"
      :title="t('ssh.closeWindow')"
      :content="t('ssh.closeWindowConfirm')"
      :confirm-text="t('ssh.closeWindow')"
      :cancel-text="t('common.cancel')"
      danger
      @close="showCloseWindowModal = false"
      @confirm="confirmCloseWindow"
    />
  </header>
</template>

<script setup>
import { ref, computed, onMounted, onUnmounted, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import { useRoute, useRouter } from 'vue-router'
import { Window, Events } from '@wailsio/runtime'
import { useSSHTabsStore } from '../../../stores/sshTabs'
import { useSSHConnectionsStore } from '../../../stores/sshConnections'
import { useSSHLayoutStore } from '../../../stores/sshLayout'
import { useConfigStore } from '../../../stores/config'
import * as CloudService from '../../../../bindings/changeme/ssh/cloudservice.js'
import * as SSHService from '../../../../bindings/changeme/ssh/sshservice.js'
import { storeToRefs } from 'pinia'
import Modal from '../../../components/Modal.vue'
import { Disconnect } from "../../../../bindings/changeme/ssh/sshservice.js"
import { listenToGroupUpdates } from '../../../utils/sshEvents'
import { showMessage } from '../../../utils/message'

const { t } = useI18n()
const route = useRoute()
const router = useRouter()
const tabsStore = useSSHTabsStore()
const connectionsStore = useSSHConnectionsStore()
const sshLayoutStore = useSSHLayoutStore()
const configStore = useConfigStore()
const { tabs, activeTabId } = storeToRefs(tabsStore)

// 从路由参数获取 groupID
const groupID = computed(() => route.query.group || '')
const isMaximised = ref(false)

// 断线状态映射
const disconnectedTabs = ref(new Set())

// 模态框状态
const showCloseTabModal = ref(false)
const tabToClose = ref(null)

// 事件监听器清理函数
let cleanupGroupListener = null

// 计算属性：关闭标签的内容
const closeTabContent = computed(() => {
  const name = tabToClose.value?.name || t('ssh.thisConnection')
  return t('ssh.closeTabConfirm', { name })
})

// 获取带唯一标识的标签名称
const getTabDisplayName = (tab) => {
  const sameNameTabs = tabs.value.filter(t => t.name === tab.name)
  
  if (sameNameTabs.length > 1) {
    const shortId = tab.id.slice(-8)
    return `${tab.name} (${shortId})`
  }
  
  return tab.name
}

// 切换最大化/恢复
async function toggleMaximise() {
  if (isMaximised.value) {
    await Window.Restore()
  } else {
    await Window.Maximise()
  }
}

// 更新最大化按钮状态
async function updateMaximiseButton() {
  isMaximised.value = await Window.IsMaximised()
}

// 打开SSH连接（切换到对应标签）
const openConnection = (connId) => {
  console.log('[TopBookmarkBar] 🖱️ 点击标签:', connId)
  
  // 激活标签
  tabsStore.activateTab(connId)
  
  // 更新 URL 参数，记录当前激活的连接 ID
  router.replace({
    query: {
      ...route.query,
      activeConn: connId
    }
  })
  
  // 同时设置 SSH Layout 的当前连接
  sshLayoutStore.setCurrentConnection(connId)
  
  console.log('[TopBookmarkBar] ✅ 已激活标签:', connId)
}

// 关闭标签（显示确认对话框）
const closeTab = (connId) => {
  const tab = tabs.value.find(t => t.id === connId)
  tabToClose.value = tab
  showCloseTabModal.value = true
}

// 确认关闭标签（只关闭这一条连接，不动分组）
const confirmCloseTab = async () => {
  if (!tabToClose.value) return

  try {
    const tab = tabToClose.value
    const wasActive = tab.active
    const remainingTabs = tabs.value.filter(t => t.id !== tab.id)

    // 标签页上的 ✕ = 关闭「这一条连接」：断开它并从分组里摘掉，
    // 分组本身和其它标签不受影响（彻底关闭分组请用右上角的关闭按钮）。
    // 之前只在前端 tabsStore.closeTab，没通知后端，分组里还留着这条连接，
    // 500ms 后后端广播 ssh:group-updated 又把它加回标签页。
    try {
      await Disconnect(tab.id)
    } catch (e) {
      console.warn('[TopBookmarkBar] 关闭标签时断开连接失败（继续关闭标签）:', e)
    }

    // 关闭标签
    tabsStore.closeTab(tab.id)

    // ✅ 如果关闭的是激活标签，切换到下一个标签
    if (wasActive && remainingTabs.length > 0) {
      const newActiveId = tabsStore.activeTabId
      if (newActiveId) {
        sshLayoutStore.setCurrentConnection(newActiveId)
      }
    }

    await connectionsStore.refresh()
    showCloseTabModal.value = false
    tabToClose.value = null
  } catch (error) {
    console.error('关闭连接失败:', error)
    alert(t('ssh.saveFailed', { message: error.message }))
  }
}

// 处理关闭按钮点击 - 需要确认
const showCloseWindowModal = ref(false)

// 重连标签
const reconnectTab = async (connId) => {
  console.log('[TopBookmarkBar] 🔄 尝试重连:', connId)
  try {
    const { Reconnect } = await import('../../../../bindings/changeme/ssh/sshservice.js')
    await Reconnect(connId)
    console.log('[TopBookmarkBar] ✅ 重连请求已发送')
  } catch (error) {
    console.error('[TopBookmarkBar] ❌ 重连失败:', error)
  }
}

const handleClose = () => {
  showCloseWindowModal.value = true
}

const confirmCloseWindow = async () => {
  showCloseWindowModal.value = false
  try {
    await Window.Close()
  } catch (error) {
    console.error('[TopBookmarkBar] 关闭窗口失败:', error)
  }
}

// 拖拽开始
const handleDragStart = (event, tab) => {
  event.dataTransfer.setData('text/plain', JSON.stringify(tab))
  event.dataTransfer.effectAllowed = 'move'
}

// 快捷键处理
function handleKeyboard(e) {
  const shortcutsEnabled = configStore.get('shortcuts', 'enabled')
  if (!shortcutsEnabled) return

  // Ctrl+←/→ 切换标签
  if (e.ctrlKey && !e.shiftKey && (e.key === 'ArrowLeft' || e.key === 'ArrowRight')) {
    if (!configStore.get('shortcuts', 'switchTab')) return
    const tabList = tabs.value
    if (tabList.length < 2) return

    const currentIndex = tabList.findIndex(t => t.id === activeTabId.value)
    if (currentIndex === -1) return

    let newIndex
    if (e.key === 'ArrowLeft') {
      newIndex = currentIndex > 0 ? currentIndex - 1 : tabList.length - 1
    } else {
      newIndex = currentIndex < tabList.length - 1 ? currentIndex + 1 : 0
    }

    const newTab = tabList[newIndex]
    console.log('[Shortcuts] 切换标签:', newTab.name)
    openConnection(newTab.id)
    e.preventDefault()
    return
  }

  // Ctrl+Shift+S 保存当前分组
  if (e.ctrlKey && e.shiftKey && e.key === 'S') {
    if (!configStore.get('shortcuts', 'saveGroup')) return
    console.log('[Shortcuts] 保存当前分组')
    saveCurrentGroup()
    e.preventDefault()
    return
  }

  // Ctrl+Shift+U 上传到云端
  if (e.ctrlKey && e.shiftKey && e.key === 'U') {
    if (!configStore.get('shortcuts', 'cloudUpload')) return
    console.log('[Shortcuts] 上传到云端')
    cloudUpload()
    e.preventDefault()
    return
  }

  // Ctrl+Shift+D 从云端下载
  if (e.ctrlKey && e.shiftKey && e.key === 'D') {
    if (!configStore.get('shortcuts', 'cloudDownload')) return
    console.log('[Shortcuts] 从云端下载')
    cloudDownload()
    e.preventDefault()
    return
  }
}

// 保存当前选中的连接
async function saveCurrentGroup() {
  try {
    if (!activeTabId.value) {
      showMessage(t('ssh.noSelectedConnection'), 'warning')
      return
    }
    await SSHService.SaveConnection(activeTabId.value)
    showMessage(t('ssh.connectionSaved'), 'success')
  } catch (e) {
    console.error('[Shortcuts] 保存失败:', e)
    showMessage(t('ssh.saveFailed', { message: e?.message || e }), 'error')
  }
}

// 上传到云端
async function cloudUpload() {
  try {
    const connected = await CloudService.IsConnected()
    if (!connected) {
      showMessage(t('ssh.cloudNotConnected'), 'warning')
      return
    }

    let cloudConns = []
    try {
      cloudConns = await CloudService.PullSync() || []
    } catch {}

    // 只上传用户手工保存过的连接；临时连接只存在于内存，不应上云
    const localConns = (await SSHService.GetAllConnections() || []).filter(c => c.saved)
    const now = new Date().toISOString()

    const merged = new Map()
    for (const c of cloudConns) {
      const key = `${c.host}:${c.port}`
      merged.set(key, c)
    }
    for (const c of localConns) {
      const key = `${c.host}:${c.port}`
      merged.set(key, {
        id: c.id, name: c.name, host: c.host, port: c.port || 22,
        username: c.username, password: c.password || '', keyPath: c.keyPath || '',
        source: 'local', updatedAt: now,
      })
    }

    await CloudService.PushSync(Array.from(merged.values()))
    showMessage(t('settings.uploadSuccess', { count: merged.size }), 'success')
  } catch (e) {
    console.error('[Shortcuts] 上传失败:', e)
    showMessage(t('settings.uploadFailed') + ': ' + (e?.message || e), 'error')
  }
}

// 从云端下载
async function cloudDownload() {
  try {
    const connected = await CloudService.IsConnected()
    if (!connected) {
      showMessage(t('ssh.cloudNotConnected'), 'warning')
      return
    }

    const conns = await CloudService.PullSync()
    if (!conns || conns.length === 0) {
      showMessage(t('settings.noCloudConfig'), 'info')
      return
    }

    let count = 0
    for (const c of conns) {
      try {
        await SSHService.SyncImportConnection({
          name: c.name || `${c.username}@${c.host}`,
          host: c.host,
          port: c.port || 22,
          username: c.username,
          password: c.password || '',
          keyPath: c.keyPath || '',
        })
        count++
      } catch (e) {
        console.warn('[Shortcuts] 同步导入失败:', c.name, e.message)
      }
    }
    showMessage(t('settings.syncComplete', { count }), 'success')
  } catch (e) {
    console.error('[Shortcuts] 下载失败:', e)
    showMessage(t('settings.downloadFailed') + ': ' + (e?.message || e), 'error')
  }
}

let maxCheckTimer = null
onMounted(() => {
  updateMaximiseButton()
  maxCheckTimer = setInterval(updateMaximiseButton, 500)

  // 注册快捷键监听
  document.addEventListener('keydown', handleKeyboard)
  console.log('[Shortcuts] ✓ 键盘监听已注册')

  // 监听 tabs 变化，如果全部关闭则自动关闭窗口
  watch(tabs, (newTabs) => {
    if (newTabs.length === 0) {
      console.log('[TopBookmarkBar] ⚠️ 所有标签已关闭，自动关闭窗口')
      setTimeout(() => {
        Window.Close()
      }, 100)
    }
  }, { deep: true })

  // 监听断线事件
  Events.On('ssh:connection-disconnected', (event) => {
    const data = event?.data
    if (!data) return
    console.log('[TopBookmarkBar] ⚠️ 连接断开:', data.connID)
    disconnectedTabs.value.add(data.connID)
    tabsStore.updateTabStatus(data.connID, 'disconnected')
  })

  // 监听重连成功事件
  Events.On('ssh:connection-reconnected', (event) => {
    const data = event?.data
    if (!data) return
    console.log('[TopBookmarkBar] ✅ 重连成功:', data.connID)
    disconnectedTabs.value.delete(data.connID)
    tabsStore.updateTabStatus(data.connID, 'connected')
  })

  // 监听重连中事件
  Events.On('ssh:connection-reconnecting', (event) => {
    const data = event?.data
    if (!data) return
    console.log('[TopBookmarkBar] 🔄 重连中:', data.connID)
    tabsStore.updateTabStatus(data.connID, 'reconnecting')
  })
  
  // 监听当前分组的更新事件
  if (groupID.value) {
    let lastConnectionsHash = '' // 用于检测数据是否真的变化
    
    cleanupGroupListener = listenToGroupUpdates(groupID.value, (connections) => {
      // 生成数据哈希，避免重复处理相同的数据
      const currentHash = JSON.stringify(connections.map(c => c.id))
      if (currentHash === lastConnectionsHash) {
        // 静默跳过，不打印日志
        return
      }
      
      console.log('[TopBookmarkBar] 📡 收到分组更新，连接数:', connections.length)
      lastConnectionsHash = currentHash
      
      // 如果所有连接都关闭了，自动关闭窗口
      if (connections.length === 0) {
        console.log('[TopBookmarkBar] ⚠️ 所有连接已关闭，自动关闭窗口')
        Window.Close()
        return
      }
      
      // ✅ 使用增量更新，而不是 closeAllTabs + addTab
      // 构建新的标签列表
      const newTabs = connections.map(conn => ({
        id: conn.id,
        name: conn.name || conn.host,
        status: conn.status || 'disconnected',
        active: false
      }))
      
      // 调用 store 的 refreshTabs（现在是增量更新）
      tabsStore.refreshTabs(newTabs)

      // 如果没有激活的标签，激活第一个并设置 currentConnectionId
      if (tabs.value.length > 0 && !activeTabId.value) {
        const firstConnId = tabs.value[0].id
        tabsStore.activateTab(firstConnId)
        sshLayoutStore.setCurrentConnection(firstConnId)
        console.log('[TopBookmarkBar] ✅ 已激活第一个连接:', firstConnId)
      }

      // 当前连接被移除（侧边栏「关闭连接」）后，同步把 currentConnectionId 切到剩下的标签，
      // 否则 TabContent 的 is-active 全为 false，整个内容区什么都不会显示。
      const current = sshLayoutStore.currentConnectionId
      if (current && !tabs.value.some(t => t.id === current)) {
        const next = tabs.value[0]?.id || null
        if (next) {
          tabsStore.activateTab(next)
          sshLayoutStore.setCurrentConnection(next)
          console.log('[TopBookmarkBar] 🔄 当前连接已移除，切换到:', next)
        }
      }
    })
    
    console.log('[TopBookmarkBar] 👂 已注册分组监听器:', groupID.value)
  }
})

onUnmounted(() => {
  // 清理定时器
  if (maxCheckTimer) clearInterval(maxCheckTimer)

  // 清理快捷键监听
  document.removeEventListener('keydown', handleKeyboard)

  // 清理事件监听器
  if (cleanupGroupListener) {
    cleanupGroupListener()
    console.log('[TopBookmarkBar] 🔇 已移除分组监听器')
  }

  // 清理断线事件监听
  Events.Off('ssh:connection-disconnected')
  Events.Off('ssh:connection-reconnected')
  Events.Off('ssh:connection-reconnecting')
})
</script>

<style scoped>
.top-bar {
  height: 2.5rem;
  background: var(--toolbar-1);
  border-bottom: 0.0625rem solid var(--surface-hover);
  display: flex;
  align-items: center;
  justify-content: space-between;
  padding: 0 0.5rem;
  --wails-draggable: drag;
}

/* 标签页容器 */
.tab-container {
  display: flex;
  align-items: center;
  gap: 0.125rem;
  flex: 1;
  overflow-x: auto;
}

.tab-item {
  display: flex;
  align-items: center;
  gap: 0.5rem;
  padding: 0.375rem 0.75rem;
  background: var(--toolbar-2);
  border: 0.0625rem solid transparent;
  border-bottom: 2px solid transparent;
  border-radius: 0.25rem 0.25rem 0 0;
  cursor: pointer;
  transition: all 0.2s;
  white-space: nowrap;
  min-width: 8rem;
  max-width: 15rem;
}

.tab-item:hover {
  background: var(--surface-hover);
}

.tab-item.disconnected {
  border-bottom-color: var(--accent-danger);
}

.tab-item.disconnected .tab-name {
  color: var(--accent-danger);
}

.tab-item.active {
  background: var(--toolbar-4);
  border-color: var(--surface-hover);
  border-bottom-color: var(--accent-primary);
}

.tab-status {
  width: 0.5rem;
  height: 0.5rem;
  border-radius: 50%;
  flex-shrink: 0;
}

.tab-status.connected {
  background: var(--accent-success);
  box-shadow: 0 0 0.375rem var(--success-bg);
}

.tab-status.disconnected {
  background: var(--accent-danger);
  box-shadow: 0 0 0.375rem var(--danger-bg);
}

.tab-status.reconnecting {
  background: var(--accent-warning);
  box-shadow: 0 0 0.375rem var(--warning-bg);
  animation: pulse 1.5s infinite;
}

@keyframes pulse {
  0%, 100% { opacity: 1; }
  50% { opacity: 0.5; }
}

.tab-name {
  color: var(--text-primary);
  font-size: 0.8125rem;
  flex: 1;
  overflow: hidden;
  text-overflow: ellipsis;
}

.tab-close {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 1.25rem;
  height: 1.25rem;
  background: transparent;
  border: none;
  border-radius: 0.25rem;
  color: var(--text-secondary);
  cursor: pointer;
  opacity: 0;
  transition: all 0.2s;
  flex-shrink: 0;
}

.tab-reconnect {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 1.25rem;
  height: 1.25rem;
  background: transparent;
  border: none;
  border-radius: 0.25rem;
  color: var(--accent-warning);
  cursor: pointer;
  opacity: 0;
  transition: all 0.2s;
  flex-shrink: 0;
}

.tab-item:hover .tab-reconnect {
  opacity: 1;
}

.tab-reconnect:hover {
  background: var(--warning-bg);
  color: var(--warning-light);
}

.tab-item:hover .tab-close {
  opacity: 1;
}

.tab-close:hover {
  background: var(--border-strong);
  color: var(--accent-danger);
}

/* 窗口控制按钮 */
.window-controls {
  display: flex;
  align-items: center;
  gap: 0.25rem;
  margin-left: 0.5rem;
  padding-left: 0.5rem;
  border-left: 0.0625rem solid var(--surface-hover);
}

.control-btn {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 2.25rem;
  height: 2.25rem;
  background: transparent;
  border: none;
  border-radius: 0.5rem;
  color: var(--text-secondary);
  cursor: pointer;
  transition: all 0.2s;
}

.control-btn:hover {
  background: var(--surface-hover);
  color: var(--text-primary);
}

.control-btn.close:hover {
  background: rgba(229, 62, 62, 0.2);
  color: var(--accent-danger);
}

/* 滚动条样式 */
.tab-container::-webkit-scrollbar {
  height: 0.125rem;
}

.tab-container::-webkit-scrollbar-track {
  background: transparent;
}

.tab-container::-webkit-scrollbar-thumb {
  background: var(--scrollbar-thumb);
  border-radius: 0.0625rem;
}

.tab-container::-webkit-scrollbar-thumb:hover {
  background: rgba(255, 255, 255, 0.3);
}
</style>
