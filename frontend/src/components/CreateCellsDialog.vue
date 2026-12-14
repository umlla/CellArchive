<template>
  <el-dialog
    v-model="visible"
    :title="dialogTitle"
    width="min(980px, 96vw)"
    top="5vh"
    append-to-body
    @open="onOpen"
  >
    <!-- ==================== 顶部：模式 / 细胞株 ==================== -->
    <div class="create-head">
      <el-radio-group v-model="kind" size="default">
        <el-radio-button value="cell">新建细胞株</el-radio-button>
        <el-radio-button value="batch" :disabled="!cellLineOptions.length">新建批次</el-radio-button>
      </el-radio-group>

      <template v-if="kind === 'batch'">
        <el-select
          v-model="batchLineId"
          filterable
          placeholder="选择要复苏的细胞株"
          style="width: 260px"
          @change="onBatchLineChange"
        >
          <el-option
            v-for="line in cellLineOptions"
            :key="line.id"
            :label="`${line.name}（${line.type || '未分类'}）`"
            :value="line.id"
          />
        </el-select>
        <span v-if="batchLine" class="small faint">
          {{ batchLine.type }} · 已有 {{ batchLine.batch_count }} 个批次 ·
          {{ batchLine.active_batch_count }} 个在养
        </span>
      </template>

      <span v-else class="small faint">
        可一次填多条；<b>2 条及以上</b>会自动按组创建，每条都会建好对应的一个批次
      </span>
    </div>

    <!-- ==================== 新建批次：只填批次信息 ==================== -->
    <template v-if="kind === 'batch'">
      <el-form v-if="batchLine" :model="batchForm" label-width="128px" label-position="left" class="create-form">
        <div class="form-grid">
          <el-form-item label="复苏日期" required>
            <el-date-picker v-model="batchForm.revival_date" type="date" value-format="YYYY-MM-DD" style="width: 100%" />
          </el-form-item>
          <el-form-item label="批次名称">
            <el-input v-model="batchForm.batch_name" :placeholder="batchPreviewName" clearable />
          </el-form-item>
          <el-form-item label="复苏接种细胞数">
            <el-input-number v-model="batchForm.initial_cell_count" :min="0" :precision="2" :step="1" style="width: 100%" />
          </el-form-item>
          <el-form-item label="培养容器">
            <el-select v-model="batchForm.container" filterable allow-create default-first-option clearable style="width: 100%">
              <el-option v-for="item in containerOptions" :key="item" :label="item" :value="item" />
            </el-select>
          </el-form-item>
          <el-form-item label="来源冻存管" class="span-2">
            <el-select
              v-model="batchForm.vial_id"
              clearable
              filterable
              :placeholder="batchVials.length ? '可绑定一管在库冻存管' : '该细胞株没有在库冻存管'"
              style="width: 100%"
              :disabled="!batchVials.length"
              @change="onBatchVialChange"
            >
              <el-option
                v-for="vial in batchVials"
                :key="vial.id"
                :label="`${vial.freeze_date || '—'} | ${vial.location || '无位置'} | ${fmtNum(vial.cell_count)} cells`"
                :value="vial.id"
              />
            </el-select>
          </el-form-item>
          <el-form-item label="初始 PD" class="span-2">
            <div v-if="batchLine.type === '原代'" class="pd-box primary">
              <el-input-number v-model="batchForm.initial_pd" :min="0" :precision="2" :step="0.1" style="width: 180px" />
              <span class="small faint">原代细胞：默认沿用建株累计 PD（{{ fmtNum(batchLine.origin_pd) }}），可改</span>
            </div>
            <div v-else class="pd-box locked">
              <el-tag type="info" effect="plain" size="small">PD = 0</el-tag>
              <span class="small faint">非原代细胞复苏后一律从 0 开始计算，不需要填写</span>
            </div>
          </el-form-item>
          <el-form-item label="批次备注" class="span-2">
            <el-input v-model="batchForm.notes" type="textarea" :rows="2" placeholder="可选" />
          </el-form-item>
        </div>
      </el-form>
      <div v-else class="empty-hint">
        <span class="icon">🧫</span>请先选择一个细胞株
      </div>
    </template>

    <!-- ==================== 新建细胞株：公共设置 + 逐条填写 ==================== -->
    <template v-else>
      <div class="defaults-card">
        <div class="defaults-title">
          <el-icon><Setting /></el-icon>
          <span>公共设置</span>
          <em>下面每条没单独改的，都用这里的值</em>
        </div>
        <div class="defaults-grid">
          <div class="field">
            <label>是否原代细胞</label>
            <el-radio-group v-model="defaults.type" size="small">
              <el-radio-button value="永生化">非原代（永生化）</el-radio-button>
              <el-radio-button value="原代">原代细胞</el-radio-button>
            </el-radio-group>
          </div>
          <div v-if="defaults.type === '原代'" class="field">
            <label>建株累计 PD</label>
            <el-input-number v-model="defaults.origin_pd" :min="0" :precision="2" :step="0.1" size="small" style="width: 100%" />
          </div>
          <div v-else class="field">
            <label>初始 PD</label>
            <span class="pd-locked small faint">非原代：复苏后一律从 0 开始</span>
          </div>
          <div class="field">
            <label>复苏日期</label>
            <el-date-picker v-model="defaults.revival_date" type="date" value-format="YYYY-MM-DD" size="small" style="width: 100%" />
          </div>
          <div class="field">
            <label>培养容器</label>
            <el-select v-model="defaults.culture_container" filterable allow-create default-first-option clearable size="small" placeholder="例如 T25 瓶 / 6 孔板" style="width: 100%">
              <el-option v-for="item in containerOptions" :key="item" :label="item" :value="item" />
            </el-select>
          </div>
          <div class="field">
            <label>默认传代间隔</label>
            <el-input-number v-model="defaults.default_passage_interval" :min="0" :step="1" size="small" style="width: 100%" />
          </div>
          <div class="field">
            <label>标签</label>
            <el-autocomplete
              v-model="defaults.species"
              :fetch-suggestions="querySpecies"
              clearable
              size="small"
              placeholder="自由填写"
              style="width: 100%"
            />
          </div>
        </div>
        <div class="small faint" style="margin-top: 8px">
          非原代细胞复苏后初始 PD 一律从 0 开始，不需要填写；原代细胞填「建株时已累计的 PD」，会带到第一个批次上。
        </div>
      </div>

      <div class="rows-head">
        <div class="rows-title">
          <span>细胞株清单</span>
          <el-tag size="small" effect="plain" :type="rows.length >= 2 ? 'success' : 'info'">
            {{ rows.length }} 条{{ rows.length >= 2 ? ' · 将自动按组创建' : '' }}
          </el-tag>
        </div>
        <div class="row">
          <el-button size="small" :disabled="rows.length >= maxRows" @click="addRow">
            <el-icon><Plus /></el-icon>增加一条
          </el-button>
        </div>
      </div>

      <div class="rows-scroll">
        <div v-for="(row, index) in rows" :key="row.key" class="line-row">
          <span class="row-index">{{ index + 1 }}</span>
          <div class="row-fields">
            <div class="field grow">
              <label>细胞株名称 <b class="req">*</b></label>
              <el-input
                v-model="row.name"
                size="small"
                :placeholder="`第 ${index + 1} 条，例如 HeLa / A549`"
                @keydown.enter.prevent="addRowIfLast(index)"
              />
            </div>
            <div class="field w-type">
              <label>是否原代</label>
              <el-select v-model="row.type" size="small" style="width: 100%">
                <el-option label="非原代" value="永生化" />
                <el-option label="原代" value="原代" />
              </el-select>
            </div>
            <div class="field w-pd">
              <label>初始 PD</label>
              <el-input-number
                v-if="row.type === '原代'"
                v-model="row.origin_pd"
                :min="0"
                :precision="2"
                :step="0.1"
                size="small"
                style="width: 100%"
              />
              <span v-else class="pd-locked small faint" title="非原代细胞复苏后一律从 0 开始">从 0 开始</span>
            </div>
            <div class="field w-notes">
              <label>备注</label>
              <el-input v-model="row.notes" size="small" placeholder="可选" />
            </div>
          </div>
          <el-tooltip content="删除这一条" placement="top">
            <el-button text circle size="small" :disabled="rows.length <= 1" @click="removeRow(index)">
              <el-icon><Delete /></el-icon>
            </el-button>
          </el-tooltip>
        </div>
      </div>

      <div v-if="rows.length >= 2" class="group-card">
        <div class="field grow">
          <label>细胞组名称 <span class="small faint">（留空自动生成）</span></label>
          <el-input v-model="groupName" size="small" :placeholder="autoGroupName" />
        </div>
        <div class="small faint group-hint">
          <el-icon><Files /></el-icon>
          将创建 1 个细胞组「{{ groupName || autoGroupName }}」，包含上面 {{ rows.length }} 株细胞，
          可直接在「按细胞组查看」里做增殖对比
        </div>
      </div>
    </template>

    <template #footer>
      <span v-if="kind === 'cell'" class="small faint footer-hint">
        共 {{ validRows.length }} 条有效{{ validRows.length >= 2 ? ' · 自动建组' : '' }}
      </span>
      <el-button @click="visible = false">取消</el-button>
      <el-button type="primary" :loading="saving" :disabled="!canSubmit" @click="submit">
        {{ submitText }}
      </el-button>
    </template>
  </el-dialog>
</template>

<script setup>
import { computed, ref } from 'vue'
import { ElMessage } from 'element-plus'
import { lineApi } from '../api'
import { loadMeta } from '../store'
import { fmtNum, todayISO } from '../utils'

const props = defineProps({
  modelValue: { type: Boolean, default: false },
  // 'cell' 新建细胞株（可多条，自动分组） / 'batch' 为已有细胞株新建批次
  mode: { type: String, default: 'cell' },
  // 打开时预选的细胞株 / 预填的细胞组
  presetLineId: { type: Number, default: null },
  presetGroupName: { type: String, default: '' },
  // 已加载的细胞株列表（App / CellsView 都会传，避免重复请求）
  lines: { type: Array, default: () => [] },
})

const emit = defineEmits(['update:modelValue', 'saved'])

const maxRows = 50
const containerOptions = ['T10 皿', 'T25 瓶', 'T75 瓶', '6 孔板', '12 孔板', '24 孔板', '96 孔板']

const visible = computed({
  get: () => props.modelValue,
  set: (value) => emit('update:modelValue', value),
})

const kind = ref('cell')
const saving = ref(false)
const groupName = ref('')

// 行 key 的自增计数器：必须在 rows 初始化之前声明，
// 否则 emptyRow() 在模块求值时会读到尚未初始化的 rowSeed（TDZ 报错）
let rowSeed = 0

const defaults = ref(emptyDefaults())
const rows = ref([emptyRow()])

const batchLineId = ref(null)
const batchLine = ref(null)
const batchVials = ref([])
const batchForm = ref(emptyBatchForm())

const dialogTitle = computed(() =>
  kind.value === 'batch' ? '新建批次' : '新建细胞株',
)

const cellLineOptions = computed(() =>
  [...props.lines].sort((a, b) => (b.active_batch_count > 0) - (a.active_batch_count > 0)),
)

const validRows = computed(() => rows.value.filter((row) => row.name.trim()))

const canSubmit = computed(() => {
  if (kind.value === 'batch') return Boolean(batchLineId.value && batchForm.value.revival_date)
  return validRows.value.length > 0 && !saving.value
})

const submitText = computed(() => {
  if (kind.value === 'batch') return '创建批次'
  const count = validRows.value.length
  if (!count) return '创建'
  return count >= 2 ? `创建 ${count} 株细胞 + ${count} 个批次` : '创建细胞株 + 批次'
})

const autoGroupName = computed(() => {
  const date = todayISO()
  const names = validRows.value.map((row) => row.name.trim())
  if (!names.length || names.length > 3) return `新建细胞组 ${date}`
  return `新建细胞组 ${date}（${names.join('、')}）`
})

const batchPreviewName = computed(() => {
  if (!batchLine.value) return ''
  const cutoff = (batchForm.value.revival_date || todayISO()).replaceAll('-', '').slice(2, 8)
  return `${batchLine.value.name}-${cutoff}`
})

const knownSpecies = computed(() =>
  [...new Set(props.lines.map((line) => line.species).filter(Boolean))].sort(),
)

function querySpecies(queryString, callback) {
  const keyword = (queryString || '').trim().toLowerCase()
  callback(
    knownSpecies.value
      .filter((name) => !keyword || name.toLowerCase().includes(keyword))
      .map((name) => ({ value: name })),
  )
}

function emptyDefaults() {
  return {
    type: '永生化',
    origin_pd: 0,
    revival_date: todayISO(),
    culture_container: '',
    default_passage_interval: 0,
    species: '',
  }
}

function emptyRow() {
  rowSeed += 1
  return {
    key: rowSeed,
    name: '',
    type: null, // null = 跟随公共设置
    origin_pd: 0,
    notes: '',
  }
}

function emptyBatchForm() {
  return {
    revival_date: todayISO(),
    batch_name: '',
    initial_cell_count: 0,
    container: '',
    vial_id: null,
    initial_pd: 0,
    notes: '',
  }
}

// 每一行实际生效的类型：没单独选就跟公共设置
function rowType(row) {
  return row.type || defaults.value.type
}

function rowOriginPD(row) {
  if (rowType(row) !== '原代') return 0
  return row.origin_pd ?? defaults.value.origin_pd ?? 0
}

function addRow() {
  if (rows.value.length >= maxRows) return
  const row = emptyRow()
  // 上一行如果单独改过类型，沿用过来，减少重复点击
  const last = rows.value[rows.value.length - 1]
  if (last?.type) row.type = last.type
  rows.value.push(row)
}

function addRowIfLast(index) {
  if (index === rows.value.length - 1) addRow()
}

function removeRow(index) {
  if (rows.value.length <= 1) return
  rows.value.splice(index, 1)
}

function onOpen() {
  kind.value = props.mode === 'batch' && cellLineOptions.value.length ? 'batch' : 'cell'
  defaults.value = emptyDefaults()
  rows.value = [emptyRow()]
  groupName.value = props.presetGroupName || ''
  batchForm.value = emptyBatchForm()
  batchLine.value = null
  batchVials.value = []
  batchLineId.value = props.presetLineId || null
  if (batchLineId.value) {
    if (kind.value === 'batch') onBatchLineChange(batchLineId.value)
  } else {
    const preferred = cellLineOptions.value.find((line) => line.active_batch_count > 0) || cellLineOptions.value[0]
    batchLineId.value = preferred?.id || null
    if (kind.value === 'batch' && batchLineId.value) onBatchLineChange(batchLineId.value)
  }
}

async function onBatchLineChange(lineId) {
  batchForm.value = emptyBatchForm()
  batchVials.value = []
  batchLine.value = props.lines.find((line) => line.id === lineId) || null
  if (!batchLine.value) return
  // 原代细胞默认沿用建株累计 PD
  batchForm.value.initial_pd = batchLine.value.type === '原代' ? Number(batchLine.value.origin_pd) || 0 : 0
  batchForm.value.container = batchLine.value.culture_container || ''
  try {
    const vials = await lineApi.vials(lineId)
    batchVials.value = (vials || []).filter((vial) => vial.status === '在库')
  } catch {
    batchVials.value = []
  }
}

function onBatchVialChange(vialId) {
  const vial = batchVials.value.find((item) => item.id === vialId)
  if (vial?.freeze_date) batchForm.value.revival_date = batchForm.value.revival_date || todayISO()
}

function buildLinePayload(row) {
  const type = rowType(row)
  const payload = {
    name: row.name.trim(),
    type,
    revival_date: defaults.value.revival_date || todayISO(),
    culture_container: defaults.value.culture_container || '',
    default_passage_interval: Number(defaults.value.default_passage_interval) || 0,
    species: defaults.value.species || '',
    notes: row.notes || '',
  }
  // 非原代细胞不传 PD，后端也一律按 0 处理
  if (type === '原代') payload.origin_pd = Number(rowOriginPD(row)) || 0
  return payload
}

async function submit() {
  if (!canSubmit.value) return
  saving.value = true
  try {
    if (kind.value === 'batch') {
      await submitBatch()
    } else {
      await submitLines()
    }
  } finally {
    saving.value = false
  }
}

async function submitBatch() {
  const payload = {
    revival_date: batchForm.value.revival_date,
    batch_name: batchForm.value.batch_name.trim(),
    initial_cell_count: Number(batchForm.value.initial_cell_count) || 0,
    container: batchForm.value.container || '',
    notes: batchForm.value.notes || '',
  }
  if (batchForm.value.vial_id) payload.vial_id = batchForm.value.vial_id
  // 只有原代才把 PD 传上去，避免覆盖「非原代从 0 开始」的规则
  if (batchLine.value?.type === '原代') payload.initial_pd = Number(batchForm.value.initial_pd) || 0

  const batch = await lineApi.createBatch(batchLineId.value, payload)
  ElMessage.success(`已为「${batchLine.value?.name}」创建批次「${batch.batch_name}」`)
  visible.value = false
  emit('saved', { kind: 'batch', cell_line_id: batchLineId.value, batch })
}

async function submitLines() {
  const payload = {
    defaults: {
      type: defaults.value.type,
      revival_date: defaults.value.revival_date || todayISO(),
      culture_container: defaults.value.culture_container || '',
      default_passage_interval: Number(defaults.value.default_passage_interval) || 0,
      species: defaults.value.species || '',
      origin_pd: Number(defaults.value.origin_pd) || 0,
    },
    lines: validRows.value.map(buildLinePayload),
  }
  if (payload.lines.length >= 2 && groupName.value.trim()) {
    payload.group_name = groupName.value.trim()
  }

  const result = await lineApi.bulkCreate(payload)
  const created = result.created || []
  if (result.group_created) {
    ElMessage.success(
      `已创建 ${created.length} 株细胞和对应批次，并自动建组「${result.group?.group_name}」`,
    )
  } else {
    ElMessage.success(`已创建「${created.map((item) => item.name).join('、')}」及对应批次`)
  }
  visible.value = false
  emit('saved', {
    kind: 'cell',
    cell_line_ids: created.map((item) => item.cell_line_id),
    group_id: result.group?.id || null,
  })
  await loadMeta()
}
</script>

<style scoped>
.create-head {
  display: flex;
  align-items: center;
  gap: 14px;
  flex-wrap: wrap;
  padding-bottom: 12px;
  margin-bottom: 14px;
  border-bottom: 1px solid var(--ct-border);
}

.create-form {
  padding-top: 4px;
}

/* ---------- 公共设置 ---------- */
.defaults-card {
  background: #fbfdfc;
  border: 1px solid var(--ct-border);
  border-radius: 12px;
  padding: 12px 14px;
}

.defaults-title {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 12.5px;
  font-weight: 600;
  margin-bottom: 10px;
}

.defaults-title em {
  font-style: normal;
  font-weight: 400;
  color: var(--ct-faint);
  font-size: 11.5px;
}

.defaults-grid {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(190px, 1fr));
  gap: 10px 14px;
}

/* ---------- 逐条填写 ---------- */
.rows-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
  margin: 16px 0 8px;
}

.rows-title {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 12.5px;
  font-weight: 600;
}

.rows-scroll {
  display: flex;
  flex-direction: column;
  gap: 8px;
  max-height: 300px;
  overflow-y: auto;
  padding-right: 4px;
}

.line-row {
  display: flex;
  align-items: flex-end;
  gap: 10px;
  padding: 10px 10px 10px 8px;
  border: 1px solid var(--ct-border);
  border-radius: 10px;
  background: #fff;
}

.row-index {
  flex: none;
  width: 22px;
  height: 22px;
  border-radius: 50%;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font-size: 11.5px;
  font-variant-numeric: tabular-nums;
  background: var(--ct-primary-soft);
  color: var(--ct-primary);
  margin-bottom: 1px;
}

.row-fields {
  display: grid;
  grid-template-columns: minmax(150px, 1.6fr) 104px 104px minmax(120px, 1.2fr);
  gap: 10px;
  flex: 1;
  min-width: 0;
}

.field {
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}

.field.grow {
  flex: 1;
}

.field label {
  font-size: 11.5px;
  color: var(--ct-faint);
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.field label .req {
  color: var(--ct-danger);
}

.pd-locked {
  display: inline-flex;
  align-items: center;
  height: 24px;
  color: var(--ct-faint);
  font-size: 12px;
  white-space: nowrap;
}

/* ---------- PD 提示 ---------- */
.pd-box {
  display: flex;
  align-items: center;
  gap: 10px;
  width: 100%;
  flex-wrap: wrap;
}

.pd-box.primary {
  padding: 4px 0;
}

.group-card {
  display: flex;
  align-items: flex-end;
  gap: 16px;
  flex-wrap: wrap;
  margin-top: 12px;
  padding: 12px 14px;
  border: 1px dashed var(--ct-border-strong);
  border-radius: 12px;
  background: var(--ct-primary-soft);
}

.group-hint {
  display: flex;
  align-items: center;
  gap: 5px;
  line-height: 1.6;
  flex: 1;
  min-width: 220px;
}

.footer-hint {
  margin-right: auto;
}

@media (max-width: 900px) {
  .row-fields {
    grid-template-columns: 1fr 1fr;
  }
  .field.grow {
    grid-column: span 2;
  }
  .field.w-notes {
    grid-column: span 2;
  }
}
</style>
