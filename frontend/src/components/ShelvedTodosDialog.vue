<script setup>
import { computed, nextTick, ref, watch } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { todoApi } from '../api'
import { todayISO } from '../utils'

const props = defineProps({
  visible: { type: Boolean, default: false },
})
const emit = defineEmits(['update:visible', 'changed'])

const items = ref([])
const loading = ref(false)
const keyword = ref('')

// 新建输入
const adding = ref(false)
const newTitle = ref('')
const newInput = ref(null)
const saving = ref(false)

const filtered = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  if (!kw) return items.value
  return items.value.filter(
    (item) =>
      (item.title || '').toLowerCase().includes(kw) ||
      (item.notes || '').toLowerCase().includes(kw),
  )
})

async function load() {
  loading.value = true
  try {
    items.value = await todoApi.shelvedList()
  } catch {
    items.value = []
  } finally {
    loading.value = false
  }
}

watch(
  () => props.visible,
  (open) => {
    if (!open) return
    keyword.value = ''
    adding.value = false
    newTitle.value = ''
    load()
  },
)

function startAdd() {
  if (adding.value) return
  adding.value = true
  newTitle.value = ''
  nextTick(() => {
    const el = Array.isArray(newInput.value) ? newInput.value[0] : newInput.value
    el?.focus()
  })
}

function cancelAdd() {
  adding.value = false
  newTitle.value = ''
}

async function saveAdd() {
  const title = newTitle.value.trim()
  if (!title || saving.value) {
    cancelAdd()
    return
  }
  saving.value = true
  try {
    await todoApi.createShelved({ title })
    ElMessage.success('已加入搁置清单')
    newTitle.value = ''
    await load()
    emit('changed')
    nextTick(() => {
      const el = Array.isArray(newInput.value) ? newInput.value[0] : newInput.value
      el?.focus()
    })
  } catch {
    // 拦截器已统一提示
  } finally {
    saving.value = false
  }
}

/** 取回到日历：默认今天，也可以选具体日期 */
async function restore(item, date = '') {
  try {
    await todoApi.unshelve(item.id, { due_date: date || todayISO() })
    ElMessage.success(date ? `已安排到 ${date}` : '已放回今天')
    await load()
    emit('changed')
  } catch {
    // 拦截器已统一提示
  }
}

/** 取回时选日期 */
async function restoreWithDate(item) {
  try {
    const { value } = await ElMessageBox.prompt('放回哪一天？', '取回待办', {
      inputValue: todayISO(),
      inputPattern: /^\d{4}-\d{2}-\d{2}$/,
      inputErrorMessage: '请填 YYYY-MM-DD 格式',
      confirmButtonText: '放回',
      cancelButtonText: '取消',
    })
    await restore(item, value)
  } catch {
    /* 取消 */
  }
}

async function remove(item) {
  try {
    await ElMessageBox.confirm(`彻底删除「${item.title}」？此操作不可恢复。`, '删除搁置待办', {
      type: 'warning',
      confirmButtonText: '删除',
      cancelButtonText: '取消',
    })
  } catch {
    return
  }
  try {
    await todoApi.remove(item.id)
    ElMessage.success('已删除')
    await load()
    emit('changed')
  } catch {
    // 拦截器已统一提示
  }
}

function formatShelvedAt(value) {
  if (!value) return ''
  return value.slice(0, 10)
}
</script>

<template>
  <el-dialog
    :model-value="visible"
    title="搁置待办"
    width="560px"
    top="8vh"
    append-to-body
    @update:model-value="emit('update:visible', $event)"
  >
    <p class="shelve-hint">
      先不做但不想忘的事放在这里 · 不会出现在日历和提醒里，随时可以取回到某一天
    </p>

    <div class="shelve-toolbar">
      <el-input
        v-model="keyword"
        placeholder="搜索搁置内容"
        clearable
        size="small"
        style="width: 200px"
      />
      <el-button size="small" type="primary" plain @click="startAdd">＋ 添加搁置</el-button>
    </div>

    <div v-if="adding" class="shelve-add">
      <input
        ref="newInput"
        v-model="newTitle"
        class="shelve-input"
        placeholder="要搁置什么？回车保存"
        maxlength="200"
        @keydown.enter.prevent="saveAdd"
        @keydown.esc.prevent="cancelAdd"
        @blur="newTitle.trim() ? saveAdd() : cancelAdd()"
      />
    </div>

    <div v-loading="loading" class="shelve-list">
      <div v-if="!loading && !filtered.length" class="shelve-empty">
        {{ keyword ? '没有匹配的搁置内容' : '搁置清单是空的 · 点上方「添加搁置」' }}
      </div>

      <div v-for="item in filtered" :key="item.id" class="shelve-item">
        <div class="si-main">
          <span class="si-title">{{ item.title }}</span>
          <span v-if="item.notes" class="si-notes">{{ item.notes }}</span>
          <span class="si-meta">搁置于 {{ formatShelvedAt(item.shelved_at) }}</span>
        </div>
        <div class="si-actions">
          <el-button link size="small" @click="restore(item)">放回今天</el-button>
          <el-button link size="small" @click="restoreWithDate(item)">选日期</el-button>
          <el-button link size="small" type="danger" @click="remove(item)">删除</el-button>
        </div>
      </div>
    </div>
  </el-dialog>
</template>

<style scoped>
.shelve-hint {
  margin: 0 0 12px;
  font-size: 12px;
  color: var(--ct-faint);
  line-height: 1.6;
}

.shelve-toolbar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin-bottom: 10px;
}

.shelve-add {
  margin-bottom: 10px;
}

.shelve-input {
  width: 100%;
  box-sizing: border-box;
  padding: 8px 11px;
  font: inherit;
  font-size: 13px;
  color: var(--ct-text);
  background: #fff;
  border: 1px solid #7c3aed;
  border-radius: 8px;
  outline: none;
  box-shadow: 0 0 0 3px rgba(124, 58, 237, 0.12);
}

.shelve-list {
  max-height: 380px;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 8px;
  min-height: 120px;
}

.shelve-empty {
  padding: 28px 0;
  text-align: center;
  font-size: 13px;
  color: var(--ct-faint);
}

.shelve-item {
  border: 1px solid var(--ct-border);
  border-radius: 9px;
  padding: 9px 12px;
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  background: #faf9ff;
}

.si-main {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
}

.si-title {
  font-size: 13.5px;
  font-weight: 550;
  color: var(--ct-text);
  word-break: break-word;
}

.si-notes {
  font-size: 12px;
  color: var(--ct-muted);
}

.si-meta {
  font-size: 11px;
  color: var(--ct-faint);
}

.si-actions {
  display: flex;
  gap: 2px;
  flex-shrink: 0;
}
</style>
