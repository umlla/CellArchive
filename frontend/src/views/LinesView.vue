<template>
  <div class="panel">
    <div class="panel-head">
      <div>
        <h2>细胞株管理</h2>
        <p class="sub">共 {{ lines.length }} 株，其中 {{ activeCount }} 株正在培养</p>
      </div>
      <div class="row">
        <el-button @click="openSpeciesColors">
          <el-icon><Brush /></el-icon>标签色系
        </el-button>
        <el-button :disabled="!unlabeledCount" @click="openBulkSpecies">
          批量标注标签<template v-if="unlabeledCount">（{{ unlabeledCount }}）</template>
        </el-button>
        <el-button type="primary" @click="openCreate">
          <el-icon><Plus /></el-icon>新建细胞株
        </el-button>
      </div>
    </div>

    <div class="panel-body">
      <div class="filter-bar" style="margin-bottom: 14px">
        <el-input v-model="search" placeholder="搜索名称或备注" clearable class="search-input">
          <template #prefix><el-icon><Search /></el-icon></template>
        </el-input>
        <span class="small faint">删除细胞株会同时删除其批次、传代记录、冻存管和分组关系</span>
      </div>

      <el-table :data="filteredLines" size="default" max-height="620">
        <el-table-column label="细胞株" min-width="180">
          <template #default="{ row }">
            <div class="line-cell">
              <span class="dot" :class="{ on: row.active_batch_count > 0 }" />
              <span class="name">{{ row.name }}</span>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="标签" width="118" show-overflow-tooltip>
          <template #default="{ row }">
            <span class="species-tag" :style="{ '--tag-color': speciesColor(row.species) }">
              <i class="swatch" />
              {{ row.species || '未标注' }}
            </span>
          </template>
        </el-table-column>
        <el-table-column label="类型" width="90">
          <template #default="{ row }">
            <el-tag size="small" effect="plain" :type="row.type === '原代' ? 'warning' : 'info'">{{ row.type || '—' }}</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="建株 PD" width="92" align="center">
          <template #default="{ row }">
            <span v-if="row.type === '原代'">{{ row.origin_pd ?? 0 }}</span>
            <span v-else class="small faint" title="非原代细胞复苏后一律从 0 开始">从 0 开始</span>
          </template>
        </el-table-column>
        <el-table-column label="默认间隔" width="92" align="center">
          <template #default="{ row }">{{ row.default_passage_interval ? `${row.default_passage_interval} 天` : '—' }}</template>
        </el-table-column>
        <el-table-column prop="revival_date" label="首次复苏" width="110" />
        <el-table-column label="在养批次" width="90" align="center">
          <template #default="{ row }">
            <span class="badge" :class="{ zero: !row.active_batch_count }">{{ row.active_batch_count }}</span>
          </template>
        </el-table-column>
        <el-table-column label="历史批次" width="90" align="center">
          <template #default="{ row }">{{ row.batch_count }}</template>
        </el-table-column>
        <el-table-column label="冻存管" width="100" align="center">
          <template #default="{ row }">{{ row.in_stock_vials }} / {{ row.total_vials }}</template>
        </el-table-column>
        <el-table-column prop="notes" label="备注" min-width="140" show-overflow-tooltip />
        <el-table-column label="操作" width="190" fixed="right">
          <template #default="{ row }">
            <el-button link type="primary" size="small" @click="$router.push({ path: '/', query: { mode: 'line', line: row.id } })">查看</el-button>
            <el-button link type="primary" size="small" @click="openEdit(row)">编辑</el-button>
            <el-button link type="danger" size="small" @click="removeLine(row)">删除</el-button>
          </template>
        </el-table-column>
      </el-table>
    </div>

    <el-dialog v-model="bulkVisible" title="批量标注标签" width="min(720px, 96vw)">
      <div class="small faint" style="margin-bottom: 10px">
        标签不预设含义，填什么就是什么；同一标签的细胞株自动用同一色系。
        输入时只会提示你已经用过的标签。
      </div>

      <div class="row" style="margin-bottom: 10px; gap: 8px; flex-wrap: wrap">
        <span class="small faint">
          共 {{ suggestions.length }} 株 · 未填 {{ unlabeledCount }} 株
        </span>
      </div>

      <el-table :data="suggestions" size="small" max-height="380">
        <el-table-column prop="name" label="细胞株" min-width="180" show-overflow-tooltip />
        <el-table-column label="标签" width="200">
          <template #default="{ row }">
            <el-autocomplete
              v-model="row.suggested"
              :fetch-suggestions="querySpecies"
              size="small"
              clearable
              placeholder="填写标签"
              style="width: 100%"
            />
          </template>
        </el-table-column>
        <el-table-column label="颜色" width="80" align="center">
          <template #default="{ row }">
            <i class="swatch" :style="{ '--tag-color': speciesColor(row.suggested) }" />
          </template>
        </el-table-column>
      </el-table>

      <template #footer>
        <el-button @click="bulkVisible = false">取消</el-button>
        <el-button type="primary" :loading="bulkSaving" @click="saveBulkSpecies">
          确认写入 {{ suggestions.filter((row) => row.suggested).length }} 株
        </el-button>
      </template>
    </el-dialog>

    <el-dialog v-model="dialogVisible" title="编辑细胞株" width="min(540px, 94vw)">
      <el-form :model="form" label-width="120px" label-position="left">
        <el-form-item label="名称" required>
          <el-input v-model="form.name" placeholder="例如 HeLa、A549、MCF-7" />
        </el-form-item>
        <el-form-item label="类型">
          <el-select v-model="form.type" style="width: 100%">
            <el-option label="永生化" value="永生化" />
            <el-option label="原代" value="原代" />
          </el-select>
        </el-form-item>
        <el-form-item v-if="form.type === '原代'" label="建株累计 PD">
          <el-input-number v-model="form.origin_pd" :min="0" :precision="2" :step="0.1" />
          <span class="small faint" style="margin-left: 8px">新建批次时默认沿用</span>
        </el-form-item>
        <el-form-item v-else label="初始 PD">
          <el-tag size="small" type="info" effect="plain">从 0 开始</el-tag>
          <span class="small faint" style="margin-left: 8px">非原代细胞复苏后一律从 0 计算</span>
        </el-form-item>
        <el-form-item label="默认容器">
          <el-input v-model="form.culture_container" placeholder="例如 T25 瓶 / 6 孔板" clearable />
        </el-form-item>
        <el-form-item label="标签">
          <el-autocomplete
            v-model="form.species"
            :fetch-suggestions="querySpecies"
            clearable
            placeholder="自由填写，例如 物种 / 细胞类型 / 项目代号"
            style="width: 100%"
          >
            <template #default="{ item }">
              <span class="species-tag" :style="{ '--tag-color': speciesColor(item.value) }">
                <i class="swatch" />{{ item.value }}
              </span>
            </template>
          </el-autocomplete>
          <div class="small faint" style="margin-top: 4px">
            标签不预设含义，填什么都行；同一标签的细胞株在图表中用相近颜色，不同标签颜色明显区分
          </div>
        </el-form-item>
        <el-form-item label="首次复苏日期">
          <el-date-picker v-model="form.revival_date" type="date" value-format="YYYY-MM-DD" style="width: 100%" />
        </el-form-item>
        <el-form-item label="默认传代间隔">
          <el-input-number v-model="form.default_passage_interval" :min="0" :step="1" />
          <span class="small faint" style="margin-left: 8px">天，0 表示不设默认提醒</span>
        </el-form-item>
        <el-form-item label="备注">
          <el-input v-model="form.notes" type="textarea" :rows="3" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="dialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="saving" @click="save">保存修改</el-button>
      </template>
    </el-dialog>

    <!-- 标签色系：给每个标签指定主色，该标签下所有细胞株在该色相附近取深浅 -->
    <el-dialog v-model="colorVisible" title="标签色系" width="min(760px, 96vw)">
      <div class="small faint" style="margin-bottom: 12px; line-height: 1.7">
        给标签指定一个主色，该标签下的所有细胞株会在这个颜色附近自动取深浅，
        这样「同一标签一眼能认出、同标签内各株仍可区分」。
        不设置则沿用系统按标签名自动分配的色相。
      </div>

      <div v-if="!colorItems.length" class="empty-hint" style="padding: 32px">
        <span class="icon">🎨</span>还没有打过标签的细胞株
      </div>

      <el-table v-else :data="colorItems" size="small" max-height="420">
        <el-table-column label="标签" min-width="150">
          <template #default="{ row }">
            <span class="species-tag" :style="{ '--tag-color': row.previewColor }">
              <i class="swatch" />{{ row.species }}
            </span>
          </template>
        </el-table-column>
        <el-table-column label="细胞株数" width="90" align="center">
          <template #default="{ row }">{{ row.line_count }}</template>
        </el-table-column>
        <el-table-column label="主色" width="220">
          <template #default="{ row }">
            <div class="row" style="gap: 8px">
              <el-color-picker v-model="row.base_color" size="small" :predefine="presetColors" />
              <span class="mono small faint">{{ row.base_color || '自动' }}</span>
            </div>
          </template>
        </el-table-column>
        <el-table-column label="状态" width="110" align="center">
          <template #default="{ row }">
            <el-tag v-if="row.customized" size="small" type="success" effect="plain">自定义</el-tag>
            <el-tag v-else size="small" type="info" effect="plain">自动</el-tag>
          </template>
        </el-table-column>
        <el-table-column label="操作" width="90" align="center">
          <template #default="{ row }">
            <el-button
              v-if="row.customized"
              link
              size="small"
              @click="row.base_color = null"
            >恢复自动</el-button>
          </template>
        </el-table-column>
      </el-table>

      <template #footer>
        <el-button @click="colorVisible = false">取消</el-button>
        <el-button type="primary" :loading="savingColors" @click="saveSpeciesColors">
          保存
        </el-button>
      </template>
    </el-dialog>

    <!-- 新建细胞株：可一次填多条，2 条及以上自动按组创建 -->
    <CreateCellsDialog v-model="createVisible" mode="cell" :lines="lines" @saved="reload" />
  </div>
</template>

<script setup>
import { computed, onMounted, ref } from 'vue'
import { ElMessage, ElMessageBox } from 'element-plus'
import { lineApi } from '../api'
import { speciesColor } from '../charts'
import { loadMeta } from '../store'
import { todayISO } from '../utils'
import CreateCellsDialog from '../components/CreateCellsDialog.vue'

const lines = ref([])
const search = ref('')
const createVisible = ref(false)
const dialogVisible = ref(false)
const editing = ref(true)
const saving = ref(false)
const form = ref(emptyForm())

// 标签色系
const colorVisible = ref(false)
const colorItems = ref([])
const savingColors = ref(false)
const originalColors = ref({})
// 常用预置色：包含棕黄系、蓝色系等常用色
const presetColors = [
  '#a16207', '#b45309', '#92400e', '#78350f', // 棕黄系
  '#1d4ed8', '#2563eb', '#0ea5e9', '#0369a1', // 蓝色系
  '#0f766e', '#059669', '#7c3aed', '#be123c',
]

const bulkVisible = ref(false)
const suggestions = ref([])
const bulkSaving = ref(false)

const unlabeledCount = computed(() => lines.value.filter((line) => !line.species).length)

// 物种不预设：候选只来自「当前已用过的标签」，输入新词也能直接生效
const knownSpecies = computed(() => {
  const used = lines.value.map((line) => line.species).filter(Boolean)
  return [...new Set(used)].sort()
})

function querySpecies(queryString, callback) {
  const keyword = (queryString || '').trim().toLowerCase()
  const items = knownSpecies.value
    .filter((name) => !keyword || name.toLowerCase().includes(keyword))
    .map((name) => ({ value: name }))
  callback(items)
}

const activeCount = computed(() => lines.value.filter((line) => line.active_batch_count > 0).length)
const filteredLines = computed(() => {
  const keyword = search.value.trim().toLowerCase()
  if (!keyword) return lines.value
  return lines.value.filter(
    (line) =>
      line.name.toLowerCase().includes(keyword) ||
      (line.notes || '').toLowerCase().includes(keyword),
  )
})

function emptyForm() {
  return {
    id: null,
    name: '',
    type: '永生化',
    species: '',
    revival_date: todayISO(),
    default_passage_interval: 0,
    notes: '',
    origin_pd: 0,
    culture_container: '',
  }
}

async function reload() {
  lines.value = await lineApi.list()
  await loadMeta()
}

function openCreate() {
  createVisible.value = true
}

async function openSpeciesColors() {
  const result = await lineApi.speciesColors()
  const items = result?.items || []
  colorItems.value = items.map((item) => ({
    ...item,
    base_color: item.base_color || null,
    // 预览色：自定义用主色，未设置用系统自动分配的色
    previewColor: item.base_color || speciesColor(item.species),
  }))
  originalColors.value = Object.fromEntries(
    items.map((item) => [item.species, item.base_color || null]),
  )
  colorVisible.value = true
}

async function saveSpeciesColors() {
  const changed = colorItems.value.filter(
    (item) => (item.base_color || null) !== (originalColors.value[item.species] || null),
  )
  if (!changed.length) {
    ElMessage.info('没有改动')
    colorVisible.value = false
    return
  }
  savingColors.value = true
  try {
    for (const item of changed) {
      await lineApi.setSpeciesColor(item.species, item.base_color || '')
    }
    ElMessage.success(`已更新 ${changed.length} 个标签的色系`)
    colorVisible.value = false
    await loadMeta()
    await reload()
  } finally {
    savingColors.value = false
  }
}

function openEdit(row) {
  editing.value = true
  form.value = {
    id: row.id,
    name: row.name,
    type: row.type || '永生化',
    species: row.species || '',
    revival_date: row.revival_date,
    default_passage_interval: row.default_passage_interval || 0,
    notes: row.notes || '',
    origin_pd: Number(row.origin_pd) || 0,
    culture_container: row.culture_container || '',
  }
  dialogVisible.value = true
}

async function save() {
  if (!form.value.name.trim()) {
    ElMessage.warning('请输入细胞株名称')
    return
  }
  saving.value = true
  try {
    await lineApi.update(form.value.id, form.value)
    ElMessage.success('细胞株信息已更新')
    dialogVisible.value = false
    await reload()
  } finally {
    saving.value = false
  }
}

function openBulkSpecies() {
  // 标签完全由用户填写，这里只列出所有细胞株，不做任何推断
  suggestions.value = lines.value.map((line) => ({
    cell_line_id: line.id,
    name: line.name,
    species: line.species || '',
    suggested: line.species || '',
  }))
  bulkVisible.value = true
}

async function saveBulkSpecies() {
  const entries = suggestions.value
    .filter((row) => row.suggested && row.suggested !== row.species)
    .map((row) => ({ id: row.cell_line_id, species: row.suggested }))
  if (!entries.length) {
    ElMessage.info('没有需要更新的标签')
    return
  }
  bulkSaving.value = true
  try {
    const result = await lineApi.assignSpecies({ entries })
    ElMessage.success(`已更新 ${result.updated} 株细胞株的标签`)
    bulkVisible.value = false
    await reload()
  } finally {
    bulkSaving.value = false
  }
}

async function removeLine(row) {
  try {
    await ElMessageBox.confirm(
      `删除「${row.name}」会级联删除 ${row.batch_count} 个批次、其全部传代记录、${row.total_vials} 支冻存管及分组关系，且不可恢复。`,
      '删除细胞株',
      { type: 'warning', confirmButtonText: '确认删除', cancelButtonText: '取消' },
    )
  } catch {
    return
  }
  await lineApi.remove(row.id)
  ElMessage.success('细胞株已删除')
  await reload()
}

onMounted(reload)
</script>

<style scoped>
.line-cell {
  display: flex;
  align-items: center;
  gap: 8px;
}

.dot {
  width: 7px;
  height: 7px;
  border-radius: 50%;
  background: #cfd8d6;
}

.dot.on {
  background: var(--ct-accent);
  box-shadow: 0 0 0 3px rgba(20, 184, 166, 0.14);
}

.name {
  font-weight: 550;
}

/* 物种标签：左侧色块就是该物种在图表中的色系，一眼对应 */
.species-tag {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  padding: 1px 9px 1px 7px;
  border-radius: 999px;
  background: color-mix(in srgb, var(--tag-color) 12%, #ffffff);
  border: 1px solid color-mix(in srgb, var(--tag-color) 30%, #ffffff);
  color: color-mix(in srgb, var(--tag-color) 78%, #111827);
  font-size: 12px;
  line-height: 20px;
  white-space: nowrap;
}

.swatch {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: var(--tag-color);
  flex: none;
}

.badge {
  display: inline-flex;
  min-width: 24px;
  height: 22px;
  padding: 0 7px;
  border-radius: 999px;
  align-items: center;
  justify-content: center;
  background: var(--ct-primary-soft);
  color: var(--ct-primary);
  font-size: 12px;
  font-variant-numeric: tabular-nums;
}

.badge.zero {
  background: #f3f5f5;
  color: var(--ct-faint);
}
</style>
