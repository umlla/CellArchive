<template>
  <div class="schedule-board">
    <div class="sb-toolbar">
      <el-radio-group v-if="!hideSwitch" v-model="mode" size="small" class="sb-switch">
        <el-radio-button value="month">月视图</el-radio-button>
        <el-radio-button value="week">周视图</el-radio-button>
      </el-radio-group>
      <span class="sb-hint">
        {{ hideSwitch ? '按天查看检查与传代安排' : (mode === 'month' ? '按月看整体安排' : '每天空间更大，能看到更多待办') }}
      </span>
      <div class="row" style="margin-left: auto; gap: 8px">
        <el-button size="small" @click="toggleShelf">
          {{ shelfOpen ? '收起搁置' : (shelved.length ? `搁置 ${shelved.length}` : '搁置') }}
        </el-button>
        <el-button size="small" type="primary" plain @click="addVisible = true">
          <el-icon><Plus /></el-icon>添加待办
        </el-button>
        <el-button size="small" @click="openDone">已完成</el-button>
      </div>
    </div>

    <div class="sb-body" :class="{ 'with-shelf': shelfOpen }">
      <!-- 搁置清单：拖到右边日历上即可安排日期 -->
      <aside v-if="shelfOpen" class="sb-shelf">
        <div class="shelf-head">
          <el-icon><Box /></el-icon>
          <span>搁置{{ shelved.length ? ` ${shelved.length}` : '' }}</span>
          <button class="shelf-manage" title="搜索 / 选日期 / 删除" @click="shelvedDialogVisible = true">
            管理
          </button>
          <button class="shelf-close" title="收起搁置清单" @click="shelfOpen = false">×</button>
        </div>
        <p class="shelf-tip">拖到右侧某一天即可安排</p>

        <div v-if="shelved.length" class="shelf-list">
          <div
            v-for="item in shelved"
            :key="`${item.kind || 'todo'}-${item.id}`"
            class="shelf-item"
            draggable="true"
            :data-todo-id="item.id"
            :title="item.notes || item.title"
            @dragstart="onShelfDragStart(item, $event)"
            @dragend="onShelfDragEnd"
          >
            <span class="si-dot" :class="item.kind === 'experiment' ? 'is-exp' : ''" />
            <span class="si-text">{{ item.title }}</span>
            <em v-if="item.kind === 'experiment'" class="si-tag">实验</em>
          </div>
        </div>

        <!-- 新建搁置：没有搁置项时也能从这里加 -->
        <div v-if="shelfAdding" class="shelf-add">
          <input
            ref="shelfInput"
            v-model="shelfNewTitle"
            class="shelf-input"
            placeholder="要搁置什么？回车保存"
            maxlength="200"
            @keydown.enter.prevent="saveShelfNew"
            @keydown.esc.prevent="cancelShelfNew"
            @blur="shelfNewTitle.trim() ? saveShelfNew() : cancelShelfNew()"
          />
        </div>
        <button v-else class="shelf-new" @click="startShelfNew">＋ 添加搁置</button>

        <div v-if="!shelved.length && !shelfAdding" class="shelf-empty">
          还没有搁置项
        </div>
      </aside>

      <div class="sb-main">
        <MonthCalendar
          v-if="mode === 'month'"
          ref="monthRef"
          @open-check="$emit('open-check', $event)"
          @open-passage="$emit('open-passage', $event)"
          @open-passage-line="$emit('open-passage-line', $event)"
          @open-todo="openTodo"
          @more="$emit('more', $event)"
          @changed="onChanged"
          @drop-shelved="onDropShelved"
          @request-complete="$emit('request-complete', $event)"
        />
        <WeekCalendar
          v-else
          ref="weekRef"
          :compact="weekCompact"
          @open-check="$emit('open-check', $event)"
          @open-passage="$emit('open-passage', $event)"
          @open-passage-line="$emit('open-passage-line', $event)"
          @open-todo="openTodo"
          @more="$emit('more', $event)"
          @changed="onChanged"
          @drop-shelved="onDropShelved"
          @request-complete="$emit('request-complete', $event)"
        />
      </div>
    </div>

    <!-- 添加 / 编辑待办 -->
    <TodoDialog
      v-model="addVisible"
      :todo="editingTodo"
      :default-date="defaultDate"
      @saved="onTodoSaved"
    />

    <!-- 已完成待办查询 -->
    <DoneTodosDialog v-model="doneVisible" @changed="onChanged" />

    <!-- 搁置清单管理：搜索 / 放回指定日期 / 删除 -->
    <ShelvedTodosDialog v-model:visible="shelvedDialogVisible" @changed="onChanged" />
  </div>
</template>

<script setup>
import { nextTick, onMounted, ref, watch } from 'vue'
import { ElMessage } from 'element-plus'
import { todoApi, experimentApi } from '../api'
import MonthCalendar from './MonthCalendar.vue'
import WeekCalendar from './WeekCalendar.vue'
import TodoDialog from './TodoDialog.vue'
import DoneTodosDialog from './DoneTodosDialog.vue'
import ShelvedTodosDialog from './ShelvedTodosDialog.vue'

const props = defineProps({
  modelValue: { type: String, default: 'month' },
  // 周视图是否压缩成单行高度（细胞实验页用，避免和首页功能重复）
  weekCompact: { type: Boolean, default: false },
  // 是否隐藏「月视图 / 周视图」切换（细胞实验页固定用周视图）
  hideSwitch: { type: Boolean, default: false },
  // 是否显示搁置板块（默认显示；同时决定搁置栏里是否列出搁置的实验）
  showShelf: { type: Boolean, default: true },
})
const emit = defineEmits([
  'update:modelValue',
  'open-check',
  'open-passage',
  'open-passage-line',
  'more',
  'changed',
  'request-complete',
])

// 隐藏切换时固定用周视图
const mode = ref(props.hideSwitch || props.modelValue === 'week' ? 'week' : 'month')
const monthRef = ref(null)
const weekRef = ref(null)

const addVisible = ref(false)
const editingTodo = ref(null)
const defaultDate = ref('')
const doneVisible = ref(false)

watch(mode, (value) => emit('update:modelValue', value))

function addTodo(date = '') {
  editingTodo.value = null
  defaultDate.value = date
  addVisible.value = true
}

function openTodo(todo) {
  editingTodo.value = todo
  defaultDate.value = todo.due_date || ''
  addVisible.value = true
}

function openDone() {
  doneVisible.value = true
}

function reload() {
  if (mode.value === 'month') monthRef.value?.reload()
  else weekRef.value?.reload()
}

function onTodoSaved() {
  reload()
  emit('changed')
}

function onChanged() {
  reload()
  loadShelved()
  emit('changed')
}

// ---------------- 搁置清单：可拖到日历上安排日期 ----------------
const shelved = ref([])
// 常驻：默认展开，点按钮才收起
const shelfOpen = ref(true)
const shelvedDialogVisible = ref(false)
const draggingId = ref(0)

// 侧栏里内联新建搁置
const shelfAdding = ref(false)
const shelfNewTitle = ref('')
const shelfInput = ref(null)
const shelfSaving = ref(false)

async function loadShelved() {
  // 搁置清单里同时放「待办」和「实验」两类，统一展示、都可拖到日历上
  const [todos, experiments] = await Promise.all([
    todoApi.shelvedList().catch(() => []),
    props.showShelf
      ? experimentApi.list({ only_shelved: 1 }).catch(() => [])
      : Promise.resolve([]),
  ])
  shelved.value = [
    ...(todos || []).map((item) => ({ ...item, kind: 'todo' })),
    ...(experiments || []).map((item) => ({
      id: item.id,
      kind: 'experiment',
      title: item.name,
      notes: item.notes || '',
      interval_text: item.interval_text,
    })),
  ]
}

function toggleShelf() {
  shelfOpen.value = !shelfOpen.value
  if (!shelfOpen.value) {
    shelfAdding.value = false
    shelfNewTitle.value = ''
  }
}

function startShelfNew() {
  if (shelfAdding.value) return
  shelfAdding.value = true
  shelfNewTitle.value = ''
  nextTick(() => {
    const el = Array.isArray(shelfInput.value) ? shelfInput.value[0] : shelfInput.value
    el?.focus()
  })
}

function cancelShelfNew() {
  shelfAdding.value = false
  shelfNewTitle.value = ''
}

async function saveShelfNew() {
  const title = shelfNewTitle.value.trim()
  if (!title || shelfSaving.value) {
    cancelShelfNew()
    return
  }
  shelfSaving.value = true
  try {
    await todoApi.createShelved({ title })
    ElMessage.success('已加入搁置清单')
    shelfNewTitle.value = ''
    await loadShelved()
    emit('changed')
    // 保持输入框打开，方便连续添加
    nextTick(() => {
      const el = Array.isArray(shelfInput.value) ? shelfInput.value[0] : shelfInput.value
      el?.focus()
    })
  } catch {
    // 拦截器已统一提示
  } finally {
    shelfSaving.value = false
  }
}

function onShelfDragStart(item, event) {
  draggingId.value = item.id
  try {
    event.dataTransfer.effectAllowed = 'move'
    // 带上类型，日历那边才知道要放回「待办」还是「实验」
    event.dataTransfer.setData('text/plain', `${item.kind || 'todo'}:${item.id}`)
  } catch {
    /* 忽略 */
  }
}

function onShelfDragEnd() {
  draggingId.value = 0
}

/** 拖到某个日期后：把搁置项放回那天 */
async function onDropShelved({ todoId, date, kind }) {
  if (!todoId || !date) return
  try {
    if (kind === 'experiment') {
      // 拖到今天时用「当前时刻」，不能写死 09:00 ——
      // 否则上午 9 点后拖进来会立刻变成逾期。
      // 拖到未来日期才用那天的 09:00。
      const now = new Date()
      const pad = (n) => String(n).padStart(2, '0')
      const today = `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`
      const startedAt =
        date === today
          ? `${date} ${pad(now.getHours())}:${pad(now.getMinutes())}`
          : `${date} 09:00`
      await experimentApi.unshelve(todoId, { started_at: startedAt })
      ElMessage.success(`实验已移入 ${date}`)
    } else {
      await todoApi.unshelve(todoId, { due_date: date })
      ElMessage.success(`已安排到 ${date}`)
    }
    await loadShelved()
    reload()
    emit('changed')
  } catch {
    // 拦截器已统一提示
  }
}

onMounted(loadShelved)

defineExpose({
  reload,
  getMode: () => mode.value,
  addTodo,
  loadShelved,
})
</script>

<style scoped>
.schedule-board {
  min-width: 0;
}

.sb-toolbar {
  display: flex;
  align-items: center;
  gap: 10px;
  padding: 8px 18px;
  border-bottom: 1px solid var(--ct-border);
  background: #fbfdfc;
  flex-wrap: wrap;
}

.sb-hint {
  font-size: 11.5px;
  color: var(--ct-faint);
}

/* ---------------- 搁置清单侧栏 ---------------- */
.sb-body {
  display: block;
}

/*
 * 左侧搁置栏与右侧日历等高：
 * 左栏用绝对定位脱离文档流，高度由 top:0/bottom:0 直接取自 .sb-body 的高度，
 * 而 .sb-body 的高度只由右侧日历决定。这样无论搁置项有多少，
 * 都只会让左栏内部滚动，绝不会把整行撑高、在右侧下方留出空白。
 */
.sb-body.with-shelf {
  position: relative;
  padding-left: 190px;
  box-sizing: border-box;
}

.sb-main {
  min-width: 0;
}

.sb-shelf {
  position: absolute;
  top: 0;
  bottom: 0;
  left: 0;
  width: 190px;
  border-right: 1px solid var(--ct-border);
  background: #fbf9ff;
  padding: 10px;
  display: flex;
  flex-direction: column;
  gap: 8px;
  box-sizing: border-box;
  overflow: hidden;
}

.shelf-head {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 12.5px;
  font-weight: 600;
  color: #7c3aed;
}

.shelf-close {
  border: 0;
  background: transparent;
  color: var(--ct-faint);
  font-size: 15px;
  line-height: 1;
  cursor: pointer;
  padding: 0 2px;
}

.shelf-close:hover {
  color: var(--ct-danger);
}

/* 侧栏头部的「管理」入口 */
.shelf-manage {
  margin-left: auto;
  border: 0;
  background: transparent;
  color: #7c3aed;
  font-size: 11.5px;
  cursor: pointer;
  padding: 0 2px;
}

.shelf-manage:hover {
  text-decoration: underline;
}

.shelf-tip {
  margin: 0;
  font-size: 11px;
  color: var(--ct-faint);
  line-height: 1.5;
}

.shelf-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
  overflow-y: auto;
  /* 占满侧栏剩余高度，内容多了在内部滚动，不再固定 420px 把栏撑出空白 */
  flex: 1 1 auto;
  min-height: 0;
  scrollbar-width: thin;
}

/* 侧栏内联新建搁置 */
.shelf-new {
  border: 1px dashed #c4b5fd;
  background: transparent;
  color: #7c3aed;
  font-size: 12px;
  padding: 6px 8px;
  border-radius: 8px;
  cursor: pointer;
  text-align: left;
  transition: background 0.15s ease;
  /* 固定在侧栏底部，不随列表撑高 */
  flex: none;
  margin-top: auto;
}

.shelf-new:hover {
  background: #f3ecff;
}

.shelf-add {
  display: block;
}

.shelf-input {
  width: 100%;
  box-sizing: border-box;
  padding: 6px 8px;
  font: inherit;
  font-size: 12.5px;
  color: var(--ct-text);
  background: #fff;
  border: 1px solid #7c3aed;
  border-radius: 8px;
  outline: none;
  box-shadow: 0 0 0 2px rgba(124, 58, 237, 0.12);
}

.shelf-empty {
  font-size: 11.5px;
  color: var(--ct-faint);
  text-align: center;
  padding: 6px 0;
}

.shelf-item {
  display: flex;
  align-items: center;
  gap: 7px;
  padding: 7px 9px;
  background: #fff;
  border: 1px solid #e4dcf7;
  border-radius: 8px;
  font-size: 12.5px;
  color: var(--ct-text);
  cursor: grab;
  transition: border-color 0.15s ease, box-shadow 0.15s ease;
}

.shelf-item:hover {
  border-color: #7c3aed;
  box-shadow: 0 1px 4px rgba(124, 58, 237, 0.15);
}

.shelf-item:active {
  cursor: grabbing;
}

.si-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #7c3aed;
  flex: none;
}

/* 实验类搁置项用不同颜色区分 */
.si-dot.is-exp {
  background: #0f766e;
}

.si-tag {
  flex: none;
  margin-left: auto;
  font-style: normal;
  font-size: 10px;
  padding: 1px 5px;
  border-radius: 4px;
  color: #0f766e;
  background: #e6f4f1;
}

.si-text {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  min-width: 0;
}

@media (max-width: 1100px) {
  /* 窄屏：搁置栏改为普通横条排在日历上方，不再左右分栏 */
  .sb-body.with-shelf {
    padding-left: 0;
  }
  .sb-shelf {
    position: static;
    width: auto;
    max-height: 180px;
    border-right: 0;
    border-bottom: 1px solid var(--ct-border);
  }
  .shelf-list {
    flex-direction: row;
    flex-wrap: wrap;
    max-height: 120px;
  }
}
</style>
