<template>
  <div v-loading="loading">
    <!-- ==================== 培养概览（从首页挪过来） ==================== -->
    <div class="stat-grid">
      <StatTile
        label="在养细胞株"
        :value="dashboard?.stats?.active_cell_lines ?? '—'"
        icon="Collection"
        hint="有活跃批次的细胞株"
      />
      <StatTile
        label="待处理实验"
        :value="experimentStats.active_experiments ?? '—'"
        icon="AlarmClock"
        :hint="experimentHint"
        tint="rgba(15, 118, 110, 0.08)"
        class="clickable-tile"
        @click="goExperiments"
      />
      <StatTile
        label="需要传代"
        :value="dashboard?.due_soon?.length ?? '—'"
        icon="Timer"
        hint="3 天内或已逾期 · 点击查看"
        tint="rgba(196, 127, 23, 0.1)"
        class="clickable-tile"
        @click="dueDialogVisible = true"
      />
      <StatTile
        label="待录入位置"
        :value="dashboard?.stats?.unplaced_vials ?? '—'"
        icon="Box"
        hint="在库但未填位置的冻存管 · 点击查看"
        tint="rgba(124, 58, 237, 0.08)"
        class="clickable-tile"
        @click="openVialDialogList"
      />
    </div>

    <div class="panel">
      <div class="panel-head" style="padding-bottom: 0; border-bottom: none">
        <el-tabs v-model="mode" style="width: 100%" @tab-change="onTabChange">
          <el-tab-pane label="按细胞株查看" name="line" />
          <el-tab-pane label="按细胞组查看" name="group" />
        </el-tabs>
      </div>

      <div class="cells-toolbar">
        <el-button size="small" @click="$router.push('/lines')">
          <el-icon><Setting /></el-icon>细胞株管理
        </el-button>
        <el-button size="small" @click="$router.push('/groups')">
          <el-icon><Files /></el-icon>细胞组管理
        </el-button>
        <span class="small faint">删除细胞株、批量标注标签等操作在「细胞株管理」里</span>
      </div>

      <!-- ==================== 按细胞株 ==================== -->
      <div v-if="mode === 'line'" class="line-layout">
        <aside class="line-list">
          <div style="padding: 12px">
            <el-input v-model="search" placeholder="搜索细胞株" clearable size="default">
              <template #prefix><el-icon><Search /></el-icon></template>
            </el-input>
          </div>
          <div class="line-items">
            <button
              v-for="line in filteredLines"
              :key="line.id"
              :class="['line-item', { active: line.id === selectedLineId }]"
              :title="line.name"
              @click="selectLine(line.id)"
            >
              <span class="line-item-main">
                <span class="line-name">
                  <i class="swatch" :style="{ background: lineColor(line.id) }" />
                  <span class="line-name-text">{{ line.name }}</span>
                </span>
                <span class="line-sub">
                  {{ line.species ? `${line.species} · ` : '' }}{{ line.type || '—' }} · {{ line.active_batch_count }} 个在养批次
                </span>
              </span>
              <span class="line-count" :class="{ zero: !line.active_batch_count }" :title="`在养批次 ${line.active_batch_count} 个`">
                {{ line.active_batch_count }}
              </span>
            </button>
            <div v-if="!filteredLines.length" class="empty-hint" style="padding: 26px 12px">
              <span class="icon">🧫</span>没有匹配的细胞株
            </div>
          </div>
        </aside>

        <section class="line-detail">
          <div v-if="lineDetail" class="line-detail-inner">
            <div class="line-head">
              <div>
                <div class="row" style="gap: 8px">
                  <h2 style="margin: 0; font-size: 19px">{{ lineDetail.cell_line.name }}</h2>
                  <el-tag size="small" effect="plain">{{ lineDetail.cell_line.type || '未分类' }}</el-tag>
                </div>
                <p class="small muted" style="margin: 6px 0 0">
                  默认传代间隔 {{ lineDetail.cell_line.default_passage_interval || 0 }} 天 ·
                  首次复苏 {{ lineDetail.cell_line.revival_date || '—' }} ·
                  共 {{ lineDetail.cell_line.batch_count }} 个批次
                  <template v-if="lineDetail.cell_line.notes"> · {{ lineDetail.cell_line.notes }}</template>
                </p>
                <div v-if="lineExperiments.length" class="line-experiments">
                  <button
                    v-for="exp in lineExperiments"
                    :key="exp.experiment_id"
                    class="line-exp-chip"
                    :class="`state-${exp.next_state || 'scheduled'}`"
                    @click="openExperiment(exp.experiment_id)"
                  >
                    <el-icon><AlarmClock /></el-icon>
                    <span>{{ exp.name }}</span>
                    <em v-if="exp.next_due_label">下次 {{ exp.next_due_label }}</em>
                  </button>
                </div>
              </div>
              <div class="row">
                <el-button
                  size="small"
                  type="primary"
                  :disabled="!activeBatches.length"
                  @click="openRecordEntry(lineDetail.cell_line.id, activeBatches[0]?.id)"
                >
                  ＋ 录入传代
                </el-button>
                <el-switch v-model="includeEnded" active-text="显示已终止" @change="reloadLine" />
                <el-button
                  v-if="endedBatches.length"
                  size="small"
                  type="warning"
                  plain
                  @click="restoreLineBatches"
                >
                  撤销全部终止（{{ endedBatches.length }}）
                </el-button>
                <el-button size="small" @click="openLineEdit">编辑信息</el-button>
                <el-button size="small" type="primary" plain @click="openLineBatchCreate">
                  ＋ 新建批次
                </el-button>
              </div>
            </div>

            <div class="row between" style="margin: 16px 0 10px">
              <h3 style="margin: 0; font-size: 14px">🧪 培养批次</h3>
              <span class="small faint">共 {{ lineDetail.batches.length }} 个</span>
            </div>

            <div v-if="lineDetail.batches.length" class="batch-grid">
              <BatchCard
                v-for="batch in lineDetail.batches"
                :key="batch.id"
                :batch="{ ...batch, cell_line_id: lineDetail.cell_line.id }"
                @refresh="reloadAll"
                @record="(target) => openRecordEntry(lineDetail.cell_line.id, target.id)"
              />
            </div>
            <div v-else class="empty-hint">
              <span class="icon">🧪</span>该细胞株还没有培养批次
              <div style="margin-top: 10px">
                <el-button type="primary" size="small" @click="openLineBatchCreate">新建批次</el-button>
              </div>
            </div>

            <div class="row between" style="margin: 22px 0 10px">
              <h3 style="margin: 0; font-size: 14px">❄️ 冻存状态</h3>
              <div class="row" style="gap: 12px">
                <span class="small faint">
                  共 {{ lineDetail.vials.length }} 支 · 总细胞数 {{ fmtNum(totalVialCells) }}
                </span>
                <el-button size="small" type="primary" plain @click="openVialDialog">
                  ＋ 新增冻存管
                </el-button>
              </div>
            </div>
            <el-table v-if="lineDetail.vials.length" :data="lineDetail.vials" size="small" max-height="260">
              <el-table-column prop="freeze_date" label="冻存日期" width="110" />
              <el-table-column prop="location" label="位置" min-width="160" show-overflow-tooltip />
              <el-table-column label="细胞数" width="110" align="right">
                <template #default="{ row }">{{ fmtNum(row.cell_count) }}</template>
              </el-table-column>
              <el-table-column label="PD" width="76" align="right">
                <template #default="{ row }">{{ row.pd === null || row.pd === undefined ? '—' : fmtNum(row.pd) }}</template>
              </el-table-column>
              <el-table-column label="状态" width="90" align="center">
                <template #default="{ row }">
                  <el-tag size="small" :type="statusTagType(row.status)" effect="light">{{ row.status }}</el-tag>
                </template>
              </el-table-column>
            </el-table>
            <div v-else class="empty-hint" style="padding: 22px">
              <span class="icon">❄️</span>暂无冻存记录
            </div>
          </div>
          <div v-else class="empty-hint">
            <span class="icon">🧬</span>从左侧选择一个细胞株
          </div>
        </section>
      </div>

      <!-- ==================== 按细胞组 ==================== -->
      <div v-else>
        <div class="group-toolbar">
          <el-select v-model="selectedGroupId" placeholder="选择细胞组" style="width: 220px" @change="loadGroupAll">
            <el-option v-for="group in groups" :key="group.id" :label="`${group.group_name}（${group.member_count}）`" :value="group.id" />
          </el-select>
          <el-button
            size="small"
            type="primary"
            :disabled="!selectedGroupId || !groupStatus.length"
            @click="openRecordEntry(null, null, selectedGroupId)"
          >
            ＋ 录入传代
          </el-button>
          <el-button size="small" :disabled="!selectedGroupId" @click="terminateGroupVisible = true">批量终止</el-button>
          <el-button size="small" :disabled="!selectedGroupId" @click="openGroupBatchCreate">批量新建批次</el-button>
          <el-button size="small" type="primary" plain @click="openCreateForGroup">
            ＋ 新建细胞株 / 批次
          </el-button>
          <div class="row" style="margin-left: auto">
            <el-checkbox v-model="exportAll" size="small">导出含已终止</el-checkbox>
            <el-button size="small" :disabled="!selectedGroupId" @click="exportGroup">导出 Excel</el-button>
          </div>
        </div>

        <div style="padding: 16px 18px">
          <div v-if="!groups.length" class="empty-hint">
            <span class="icon">📂</span>还没有细胞组
            <div style="margin-top: 10px"><el-button size="small" @click="$router.push('/groups')">去创建</el-button></div>
          </div>
          <template v-else>
            <div class="row between" style="margin-bottom: 10px">
              <span class="small muted">组内活跃批次（{{ groupStatus.length }}）</span>
              <span class="small faint">红色=已逾期 · 黄色=2 天内 · 绿色=时间充裕</span>
            </div>
            <el-table :data="groupStatus" size="small" :row-class-name="rowClass" max-height="440">
              <el-table-column prop="cell_name" label="细胞株" min-width="130" fixed>
                <template #default="{ row }">
                  <span class="line-label">
                    <i class="swatch" :style="{ background: lineColor(row.cell_line_id) }" />
                    <span class="cell-wrap">{{ row.cell_name }}</span>
                  </span>
                </template>
              </el-table-column>
              <el-table-column prop="species" label="标签" width="76" />
              <el-table-column prop="batch_name" label="批次" min-width="180">
                <template #default="{ row }">
                  <!-- 批次名完整显示，过长换行而不是省略 -->
                  <span class="cell-wrap">{{ row.batch_name }}</span>
                </template>
              </el-table-column>
              <el-table-column prop="type" label="类型" width="76" />
              <el-table-column label="代次" width="64" align="center">
                <template #default="{ row }">P{{ row.passage ?? '—' }}</template>
              </el-table-column>
              <el-table-column prop="last_passage" label="上次传代" width="104" />
              <el-table-column prop="inoculum_dishes" label="盘数" width="60" align="center" />
              <el-table-column label="细胞总数" width="94" align="right">
                <template #default="{ row }">{{ fmtNum(row.inoculum_cells) }}</template>
              </el-table-column>
              <el-table-column label="累计PD" width="80" align="right">
                <template #default="{ row }">{{ fmtNum(row.cumulative_pd) }}</template>
              </el-table-column>
              <el-table-column prop="status" label="状态" width="70" align="center" />
              <el-table-column prop="next_passage_date" label="下次传代" width="104" />
              <el-table-column label="剩余" width="104">
                <template #default="{ row }">
                  <span :class="['remaining-dot', remainingMeta(row.remaining_days).type]">
                    {{ remainingMeta(row.remaining_days).text }}
                  </span>
                </template>
              </el-table-column>
              <el-table-column label="" width="46" align="center" fixed="right">
                <template #default="{ row }">
                  <el-button link size="small" @click="$router.push({ path: '/cells', query: { mode: 'line', line: row.cell_line_id } })">
                    查看
                  </el-button>
                </template>
              </el-table-column>
            </el-table>

            <div class="charts-grid section-gap">
              <div class="panel">
                <div class="panel-head">
                  <div>
                    <h2>📊 增殖速度对比</h2>
                    <p class="sub">整段 PD/天 · 柱子右侧为倍增时间</p>
                  </div>
                  <el-checkbox v-model="ratesIncludeEnded" size="small" @change="loadGroupRates">
                    包含已终止批次
                  </el-checkbox>
                </div>
                <div class="panel-body">
                  <Chart
                    v-if="rateRowsSorted.length"
                    :option="ratesOpt"
                    :height="`${Math.max(200, rateRowsSorted.length * 46 + 40)}px`"
                  />
                  <div v-else class="empty-hint" style="padding: 26px">
                    <span class="icon">📊</span>组内还没有足够记录计算速率
                  </div>
                </div>
              </div>

              <div class="panel">
                <div class="panel-head" style="align-items: flex-start">
                  <div>
                    <h2>📈 组内生长曲线</h2>
                    <p class="sub">{{ normalize ? '扩增倍数（相对基准点）' : '累计 PD 随日期变化' }}</p>
                  </div>
                  <div class="curves-controls">
                    <el-switch v-model="normalize" active-text="标准化" size="small" @change="onNormalizeChange" />
                    <el-select
                      v-if="normalize"
                      v-model="startDate"
                      placeholder="基准日期"
                      size="small"
                      style="width: 132px"
                      @change="loadCurves"
                    >
                      <el-option v-for="day in curves.dates || []" :key="day" :label="day" :value="day" />
                    </el-select>
                  </div>
                </div>
                <div class="panel-body">
                  <div v-if="endedTotal" class="ended-filter">
                    <span class="small faint ended-title">已终止批次（{{ endedTotal }}）</span>
                    <el-checkbox
                      :model-value="allEndedChecked"
                      :indeterminate="endedIndeterminate"
                      size="small"
                      class="ended-all"
                      @change="toggleAllEnded"
                    >
                      全选
                    </el-checkbox>
                    <el-checkbox-group v-model="endedIds" size="small" class="ended-list" @change="loadCurves">
                      <el-checkbox
                        v-for="batch in curves.ended_batches"
                        :key="batch.batch_id"
                        :value="batch.batch_id"
                      >
                        <!-- 批次名一般已含株名，这里只显示批次名 + 色块，避免标签过长 -->
                        <span class="ended-item" :title="`${batch.cell_line} · ${batch.batch_name}`">
                          <i class="ended-dot" :style="{ background: batch.color }" />
                          {{ batch.batch_name }}
                        </span>
                      </el-checkbox>
                    </el-checkbox-group>
                  </div>
                  <div v-if="curveLegend.length > 1" class="curve-legend">
                    <button
                      v-for="entry in curveLegend"
                      :key="entry.cell_line_id"
                      type="button"
                      class="legend-chip"
                      :class="{
                        off: hiddenLineIds.includes(entry.cell_line_id),
                        ended: entry.allEnded,
                      }"
                      :title="`${entry.cell_line}${entry.species ? `（${entry.species}）` : ''} · 点击显示/隐藏`"
                      @click="toggleCurveLine(entry.cell_line_id)"
                    >
                      <i class="legend-swatch" :style="{ background: entry.color }" />
                      <span class="legend-name">{{ entry.cell_line }}</span>
                      <em v-if="entry.species" class="legend-species">{{ entry.species }}</em>
                      <span v-if="entry.batches > 1" class="legend-count">×{{ entry.batches }}</span>
                    </button>
                  </div>
                  <Chart v-if="curves.series?.length" :option="curvesOpt" height="320px" />
                  <div v-else class="empty-hint" style="padding: 40px">
                    <span class="icon">📈</span>组内尚无传代记录
                  </div>
                  <div v-if="normalize && curves.skipped?.length" class="small faint" style="margin-top: 8px">
                    未参与标准化：{{ curves.skipped.map((item) => `批次 #${item.batch_id}（${item.reason}）`).join('；') }}
                  </div>
                </div>
              </div>
            </div>
          </template>
        </div>
      </div>
    </div>

    <!-- 编辑细胞株 -->
    <el-dialog v-model="lineEditVisible" title="编辑细胞株信息" width="min(540px, 94vw)">
      <el-form v-if="lineForm" :model="lineForm" label-width="110px" label-position="left">
        <el-form-item label="名称"><el-input v-model="lineForm.name" /></el-form-item>
        <el-form-item label="类型">
          <el-select v-model="lineForm.type" style="width: 100%">
            <el-option label="永生化" value="永生化" />
            <el-option label="原代" value="原代" />
          </el-select>
        </el-form-item>
        <el-form-item label="默认间隔（天）">
          <el-input-number v-model="lineForm.default_passage_interval" :min="0" :step="1" />
        </el-form-item>
        <el-form-item label="首次复苏日期">
          <el-date-picker v-model="lineForm.revival_date" type="date" value-format="YYYY-MM-DD" style="width: 100%" />
        </el-form-item>
        <el-form-item label="备注">
          <el-input v-model="lineForm.notes" type="textarea" :rows="3" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="lineEditVisible = false">取消</el-button>
        <el-button type="primary" :loading="savingLine" @click="saveLine">保存</el-button>
      </template>
    </el-dialog>

    <!-- 待录入位置的冻存管 -->
    <el-dialog v-model="vialListVisible" title="待录入位置的冻存管" width="min(920px, 94vw)" top="8vh">
      <div v-if="vialListRows.length">
        <div class="row between" style="margin-bottom: 10px">
          <span class="small muted">
            共 {{ vialListRows.length }} 支在库但还没填位置，按冻存日期倒序显示。
          </span>
          <el-button link type="primary" size="small" @click="goVialsUnplaced">
            去冻存管页面补位置 →
          </el-button>
        </div>
        <el-table :data="vialListRows" size="small" max-height="480">
          <el-table-column prop="cell_name" label="细胞株" min-width="130" fixed />
          <el-table-column prop="freeze_date" label="冻存日期" width="110" />
          <el-table-column label="位置" min-width="170">
            <template #default="{ row }">
              <span v-if="row.location">{{ row.location }}</span>
              <span v-else class="unplaced-tag">未填写</span>
            </template>
          </el-table-column>
          <el-table-column label="细胞数" width="96" align="right">
            <template #default="{ row }">{{ fmtNum(row.cell_count) }}</template>
          </el-table-column>
          <el-table-column label="PD" width="76" align="right">
            <template #default="{ row }">{{ row.pd === null || row.pd === undefined ? '—' : fmtNum(row.pd) }}</template>
          </el-table-column>
          <el-table-column prop="notes" label="备注" min-width="120" show-overflow-tooltip />
          <el-table-column label="操作" width="76" align="center">
            <template #default="{ row }">
              <el-button link type="primary" size="small" @click="jumpToVialLine(row)">查看</el-button>
            </template>
          </el-table-column>
        </el-table>
      </div>
      <div v-else class="empty-hint">
        <span class="icon">✅</span>所有在库冻存管都已填好位置
      </div>
      <template #footer>
        <el-button @click="vialListVisible = false">关闭</el-button>
      </template>
    </el-dialog>

    <!-- 录入传代记录 -->
    <RecordEntryDialog
      v-model="recordEntryVisible"
      :groups="groups"
      :lines="lines"
      :default-line-id="recordEntryLineId"
      :default-batch-id="recordEntryBatchId"
      :default-group-id="recordEntryGroupId"
      @saved="reloadAll"
    />

    <!-- 需要传代的细胞 -->
    <el-dialog v-model="dueDialogVisible" title="需要传代的细胞" width="min(880px, 94vw)" top="8vh">
      <div v-if="dashboard?.due_soon?.length">
        <div class="small muted" style="margin-bottom: 10px">
          共 {{ dashboard.due_soon.length }} 个批次在 3 天内到期或已逾期，按建议传代日期排序。
        </div>
        <el-table :data="dashboard.due_soon" size="small" max-height="480">
          <el-table-column prop="cell_line" label="细胞株" min-width="170" fixed />
          <el-table-column prop="batch_name" label="批次" min-width="200" show-overflow-tooltip />
          <el-table-column label="分组" min-width="170">
            <template #default="{ row }">
              <template v-if="(groupsByLine[row.cell_line_id] || []).length">
                <el-tag
                  v-for="name in groupsByLine[row.cell_line_id]"
                  :key="name"
                  size="small"
                  effect="plain"
                  style="margin-right: 4px; margin-bottom: 2px"
                >
                  {{ name }}
                </el-tag>
              </template>
              <span v-else class="small faint">未分组</span>
            </template>
          </el-table-column>
          <el-table-column label="代次" width="60" align="center">
            <template #default="{ row }">P{{ row.passage ?? '—' }}</template>
          </el-table-column>
          <el-table-column prop="next_passage_date" label="建议传代" width="104" />
          <el-table-column label="剩余" width="104">
            <template #default="{ row }">
              <span :class="['remaining-dot', remainingMeta(row.remaining_days).type]">
                {{ remainingMeta(row.remaining_days).text }}
              </span>
            </template>
          </el-table-column>
          <el-table-column label="" width="60" align="center">
            <template #default="{ row }">
              <el-button link type="primary" size="small" @click="jumpToLine(row)">查看</el-button>
            </template>
          </el-table-column>
        </el-table>
      </div>
      <div v-else class="empty-hint">
        <span class="icon">✅</span>暂时没有需要传代的细胞
      </div>
      <template #footer>
        <el-button @click="dueDialogVisible = false">关闭</el-button>
      </template>
    </el-dialog>

    <!-- 新增冻存管 -->
    <el-dialog v-model="vialDialogVisible" title="新增冻存管" width="min(540px, 94vw)">
      <div v-if="lineDetail" class="vial-dialog-head">
        <strong>{{ lineDetail.cell_line.name }}</strong>
        <el-tag size="small" effect="plain">{{ lineDetail.cell_line.type || '未分类' }}</el-tag>
        <span v-if="lineCurrentPd !== null && lineCurrentPd !== undefined" class="small faint">
          当前累计 PD {{ fmtNum(lineCurrentPd) }}
        </span>
      </div>
      <el-form :model="vialForm" label-width="112px" label-position="left">
        <el-form-item label="冻存日期">
          <el-date-picker v-model="vialForm.freeze_date" type="date" value-format="YYYY-MM-DD" style="width: 100%" />
        </el-form-item>
        <el-form-item label="每管细胞数" required>
          <el-input-number v-model="vialForm.cell_count" :min="0.01" :precision="2" :step="0.5" style="width: 100%" />
          <div class="form-tip">单位 ×10⁵ cells，例如填 5 表示每管 5×10⁵</div>
        </el-form-item>
        <el-form-item label="复管数量">
          <el-input-number v-model="vialForm.count" :min="1" :max="200" :step="1" style="width: 100%" />
        </el-form-item>
        <el-form-item label="从记录填入">
          <div style="width: 100%">
            <el-select
              v-model="vialPdRecordId"
              clearable
              filterable
              placeholder="选择某次传代记录（可选）"
              style="width: 100%"
              @change="applyPdRecord"
            >
              <el-option
                v-for="record in vialPdRecords"
                :key="record.id"
                :value="record.id"
                :label="pdRecordLabel(record)"
              />
            </el-select>
            <el-radio-group
              v-if="vialPdRecordId"
              v-model="vialPdMode"
              size="small"
              style="margin-top: 8px"
              @change="applyPdRecord"
            >
              <el-radio value="cumulative">累计 PD</el-radio>
              <el-radio value="single">本次 PD</el-radio>
            </el-radio-group>
            <div class="form-tip">用于补录之前传代时冻存的细胞：选一条记录即可自动填入对应 PD</div>
          </div>
        </el-form-item>
        <el-form-item label="冻存 PD">
          <template v-if="isPrimaryLine">
            <el-input-number v-model="vialForm.pd" :min="0" :precision="2" :step="0.1" style="width: 100%" />
            <div class="form-tip">原代细胞必须记录 PD；已自动填入当前累计 PD，可手动修正</div>
          </template>
          <template v-else>
            <el-checkbox v-model="vialIncludePd">记录当前累计 PD</el-checkbox>
            <el-input-number
              v-if="vialIncludePd"
              v-model="vialForm.pd"
              :min="0"
              :precision="2"
              :step="0.1"
              style="width: 100%; margin-top: 6px"
            />
            <div class="form-tip">永生化细胞可以不填 PD，只记录日期和管数</div>
          </template>
        </el-form-item>
        <el-form-item label="存放位置">
          <el-input v-model="vialForm.location" placeholder="可留空，稍后在冻存管页补充" />
        </el-form-item>
        <el-form-item label="备注">
          <el-input v-model="vialForm.notes" type="textarea" :rows="2" placeholder="可选" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="vialDialogVisible = false">取消</el-button>
        <el-button type="primary" :loading="vialSaving" @click="saveVial">添加</el-button>
      </template>
    </el-dialog>

    <!-- 批量终止 -->
    <el-dialog v-model="terminateGroupVisible" title="终止组内全部批次" width="min(420px, 92vw)">
      <p class="small muted">将终止「{{ currentGroupName }}」中所有活跃批次。</p>
      <el-form label-width="92px" label-position="left">
        <el-form-item label="终止原因">
          <el-select v-model="groupTerminateReason" style="width: 100%">
            <el-option v-for="item in reasons" :key="item" :label="item" :value="item" />
          </el-select>
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="terminateGroupVisible = false">取消</el-button>
        <el-button type="danger" :loading="terminatingGroup" @click="terminateGroup">确认终止</el-button>
      </template>
    </el-dialog>

    <!-- 批量新建批次 -->
    <el-dialog v-model="groupBatchVisible" title="为组内所有细胞株新建批次" width="min(560px, 94vw)">
      <el-form :model="groupBatchForm" label-width="120px" label-position="left">
        <el-form-item label="复苏日期">
          <el-date-picker v-model="groupBatchForm.revival_date" type="date" value-format="YYYY-MM-DD" style="width: 100%" />
        </el-form-item>
        <el-form-item label="初始 PD">
          <el-input-number v-model="groupBatchForm.initial_pd" :min="0" :precision="2" :step="0.1" style="width: 100%" />
        </el-form-item>
        <el-form-item label="复苏接种细胞数">
          <el-input-number v-model="groupBatchForm.initial_cell_count" :min="0" :precision="2" style="width: 100%" />
        </el-form-item>
        <el-form-item label="冻存来源日期">
          <el-date-picker v-model="groupBatchForm.source_freeze_date" type="date" value-format="YYYY-MM-DD" style="width: 100%" />
        </el-form-item>
        <el-form-item label="批次备注">
          <el-input v-model="groupBatchForm.notes" type="textarea" :rows="2" />
        </el-form-item>
      </el-form>
      <template #footer>
        <el-button @click="groupBatchVisible = false">取消</el-button>
        <el-button type="primary" :loading="creatingGroupBatches" @click="createGroupBatches">创建</el-button>
      </template>
    </el-dialog>

    <!-- 新建细胞株 / 为单个细胞株新建批次 -->
    <CreateCellsDialog
      v-model="createVisible"
      :mode="createMode"
      :lines="lines"
      :preset-line-id="createPresetLineId"
      :preset-group-name="createPresetGroupName"
      @saved="onCellsCreated"
    />
  </div>
</template>

<script setup>
import { computed, onMounted, ref, watch } from 'vue'
import { useRoute, useRouter } from 'vue-router'
import { ElMessage, ElMessageBox } from 'element-plus'
import { batchApi, groupApi, lineApi, metaApi, vialApi } from '../api'
import { groupCurvesOption, lineColor, ratesOption } from '../charts'
import { loadMeta } from '../store'
import { reminders, refreshReminders } from '../reminders'
import { downloadUrl, fmtNum, remainingMeta, statusTagType, todayISO } from '../utils'
import Chart from '../components/Chart.vue'
import StatTile from '../components/StatTile.vue'
import BatchCard from '../components/BatchCard.vue'
import RecordEntryDialog from '../components/RecordEntryDialog.vue'
import CreateCellsDialog from '../components/CreateCellsDialog.vue'

const route = useRoute()
const router = useRouter()
const loading = ref(true)
const dashboard = ref(null)
const lines = ref([])
const groups = ref([])
const search = ref('')
const selectedLineId = ref(null)
const lineDetail = ref(null)
const includeEnded = ref(false)
const mode = ref('line')

const selectedGroupId = ref(null)
const groupStatus = ref([])
const groupRates = ref([])
const ratesIncludeEnded = ref(false)
const curves = ref({ series: [], dates: [], ended_batches: [] })
const normalize = ref(false)
const startDate = ref(null)
const endedIds = ref([])
const hiddenLineIds = ref([])
const exportAll = ref(true)

const lineEditVisible = ref(false)
const lineForm = ref(null)
const savingLine = ref(false)

const vialDialogVisible = ref(false)
const vialIncludePd = ref(true)
const vialSaving = ref(false)
const vialForm = ref(defaultVialForm())
const vialPdRecords = ref([])
const vialPdRecordId = ref(null)
const vialPdMode = ref('cumulative')
const dueDialogVisible = ref(false)

// 「待处理实验」卡片：数据来自全站共享的提醒汇总
const experimentStats = computed(() => reminders.summary?.stats || {})
const experimentHint = computed(() => {
  const stats = experimentStats.value
  const overdue = stats.overdue_checkpoints || 0
  const today = stats.today_checkpoints || 0
  if (overdue && today) return `已到计划时间 ${overdue} 个 · 今天 ${today} 个 · 点击查看`
  if (overdue) return `已到计划时间 ${overdue} 个检查点 · 点击查看`
  if (today) return `今天 ${today} 个检查点 · 点击查看`
  return '进行中的细胞实验 · 点击查看'
})

function goExperiments() {
  router.push('/experiments')
}

const vialListVisible = ref(false)
const vialListRows = ref([])
const recordEntryVisible = ref(false)
const recordEntryLineId = ref(null)
const recordEntryBatchId = ref(null)
const recordEntryGroupId = ref(null)

const terminateGroupVisible = ref(false)
const groupTerminateReason = ref('其他')
const terminatingGroup = ref(false)
const groupBatchVisible = ref(false)
const creatingGroupBatches = ref(false)
const groupBatchForm = ref({
  revival_date: todayISO(),
  initial_pd: 0,
  initial_cell_count: 0,
  source_freeze_date: todayISO(),
  notes: '',
})

// 新建细胞株 / 为单个细胞株新建批次（在养细胞页内的入口）
const createVisible = ref(false)
const createMode = ref('cell')
const createPresetLineId = ref(null)
const createPresetGroupName = ref('')

function openLineBatchCreate() {
  const lineId = lineDetail.value?.cell_line?.id
  if (!lineId) {
    ElMessage.warning('请先从左侧选择一个细胞株')
    return
  }
  createMode.value = 'batch'
  createPresetLineId.value = lineId
  createPresetGroupName.value = ''
  createVisible.value = true
}

function openCreateForGroup() {
  createMode.value = 'cell'
  createPresetLineId.value = null
  createPresetGroupName.value = currentGroupName.value ? `${currentGroupName.value}-新增` : ''
  createVisible.value = true
}

async function onCellsCreated(result) {
  await reloadAll()
  if (result?.kind === 'cell' && result.group_id) {
    mode.value = 'group'
    selectedGroupId.value = result.group_id
    await loadGroupAll()
  } else if (result?.kind === 'batch' && result.cell_line_id) {
    mode.value = 'line'
    selectedLineId.value = result.cell_line_id
    await reloadLine()
  } else if (result?.cell_line_ids?.length) {
    mode.value = 'line'
    selectedLineId.value = result.cell_line_ids[0]
    await reloadLine()
  }
}

const reasons = ['污染', '全部冻存', '丢弃', '实验结束', '其他']

// 当前细胞株关联的进行中细胞实验
const lineExperiments = computed(() => lineDetail.value?.cell_line?.active_experiments || [])

function openExperiment(experimentId) {
  router.push({ path: '/experiments', query: { exp: experimentId } })
}

const filteredLines = computed(() => {
  const keyword = search.value.trim().toLowerCase()
  if (!keyword) return lines.value
  return lines.value.filter((line) => line.name.toLowerCase().includes(keyword))
})

const totalVialCells = computed(() =>
  (lineDetail.value?.vials || []).reduce((total, vial) => total + (Number(vial.cell_count) || 0), 0),
)

const isPrimaryLine = computed(() => lineDetail.value?.cell_line?.type === '原代')

const activeBatches = computed(() =>
  (lineDetail.value?.batches || []).filter((batch) => batch.is_active),
)

const endedBatches = computed(() =>
  (lineDetail.value?.batches || []).filter((batch) => !batch.is_active),
)

// 优先用后端汇总的 latest_pd；旧版后端没有该字段时，从批次当前记录里取
const lineCurrentPd = computed(() => {
  const line = lineDetail.value?.cell_line
  if (!line) return null
  if (line.latest_pd !== null && line.latest_pd !== undefined) return line.latest_pd
  const batches = lineDetail.value?.batches || []
  const candidates = batches
    .filter((batch) => batch.current_record)
    .sort((a, b) => {
      const dateA = a.current_record?.date || ''
      const dateB = b.current_record?.date || ''
      return dateB.localeCompare(dateA) || (b.current_record?.id || 0) - (a.current_record?.id || 0)
    })
  return candidates[0]?.current_record?.cumulative_pd ?? null
})

// 细胞株 → 所属细胞组，供「需要传代」弹窗展示
const groupsByLine = computed(() => {
  const mapping = {}
  for (const group of groups.value) {
    for (const member of group.members || []) {
      if (!mapping[member.cell_line_id]) mapping[member.cell_line_id] = []
      mapping[member.cell_line_id].push(group.group_name)
    }
  }
  return mapping
})

const currentGroupName = computed(
  () => groups.value.find((group) => group.id === selectedGroupId.value)?.group_name || '',
)

const rateRowsSorted = computed(() =>
  [...groupRates.value]
    .filter((row) => row.overall_pd_per_day !== null && row.overall_pd_per_day !== undefined)
    .sort((a, b) => b.overall_pd_per_day - a.overall_pd_per_day),
)
const ratesOpt = computed(() => ratesOption(groupRates.value))
const curvesOpt = computed(() => groupCurvesOption(curves.value, hiddenLineIds.value))

// 右侧图例按细胞株合并：同一细胞株的多个批次共用一个色块，
// 这样组内批次再多，图例也只是「细胞株条数」，永远不会挤成分页
const curveLegend = computed(() => {
  const entries = new Map()
  for (const item of curves.value.series || []) {
    const id = Number(item.cell_line_id)
    if (!entries.has(id)) {
      entries.set(id, {
        cell_line_id: id,
        cell_line: item.cell_line,
        species: item.species,
        color: lineColor(id),
        batches: 0,
        allEnded: true,
      })
    }
    const entry = entries.get(id)
    entry.batches += 1
    if (!item.ended) entry.allEnded = false
  }
  return [...entries.values()]
})

function toggleCurveLine(id) {
  const key = Number(id)
  hiddenLineIds.value = hiddenLineIds.value.includes(key)
    ? hiddenLineIds.value.filter((item) => item !== key)
    : [...hiddenLineIds.value, key]
}

const endedTotal = computed(() => curves.value.ended_batches?.length || 0)
const allEndedChecked = computed(
  () => endedTotal.value > 0 && endedIds.value.length === endedTotal.value,
)
const endedIndeterminate = computed(
  () => endedIds.value.length > 0 && endedIds.value.length < endedTotal.value,
)

function toggleAllEnded(checked) {
  endedIds.value = checked ? (curves.value.ended_batches || []).map((batch) => batch.batch_id) : []
  loadCurves()
}

async function loadBase() {
  const [dash, lineList, groupList] = await Promise.all([
    metaApi.dashboard(),
    lineApi.list(),
    groupApi.list(),
  ])
  dashboard.value = dash
  lines.value = lineList
  groups.value = groupList
  vialListRows.value = []
}

async function reloadAll() {
  await loadBase()
  if (mode.value === 'line' && selectedLineId.value) await reloadLine()
  if (mode.value === 'group') await loadGroupAll()
}

async function reloadLine() {
  if (!selectedLineId.value) return
  lineDetail.value = await lineApi.detail(selectedLineId.value, includeEnded.value)
}

async function selectLine(id) {
  selectedLineId.value = id
  lineDetail.value = null
  await reloadLine()
}

async function loadGroupAll() {
  if (!selectedGroupId.value) return
  groupStatus.value = await groupApi.status(selectedGroupId.value)
  ratesIncludeEnded.value = false
  normalize.value = false
  endedIds.value = []
  hiddenLineIds.value = []
  startDate.value = null
  await Promise.all([loadGroupRates(), loadCurves()])
}

async function loadGroupRates() {
  if (!selectedGroupId.value) return
  groupRates.value = await groupApi.rates(selectedGroupId.value, {
    include_ended: ratesIncludeEnded.value,
  })
}

async function loadCurves() {
  if (!selectedGroupId.value) return
  if (normalize.value && !startDate.value) {
    const first = curves.value.dates?.[0]
    if (first) startDate.value = first
  }
  const data = await groupApi.curves(selectedGroupId.value, {
    normalize: normalize.value,
    start_date: normalize.value ? startDate.value : undefined,
    ended_ids: endedIds.value.join(','),
  })
  curves.value = data
}

function onNormalizeChange(value) {
  if (value && !startDate.value) startDate.value = curves.value.dates?.[0] || null
  loadCurves()
}

function onTabChange() {
  if (mode.value === 'group' && selectedGroupId.value) {
    loadGroupAll()
  }
}

function rowClass({ row }) {
  const days = row.remaining_days
  if (days === null || days === undefined) return ''
  if (days <= 0) return 'row-danger'
  if (days <= 2) return 'row-warning'
  return ''
}

function openLineEdit() {
  const line = lineDetail.value.cell_line
  lineForm.value = {
    id: line.id,
    name: line.name,
    type: line.type || '永生化',
    default_passage_interval: line.default_passage_interval || 0,
    revival_date: line.revival_date,
    notes: line.notes || '',
  }
  lineEditVisible.value = true
}

async function restoreLineBatches() {
  const batches = endedBatches.value
  if (!batches.length) return
  try {
    await ElMessageBox.confirm(
      `撤销「${lineDetail.value.cell_line.name}」的 ${batches.length} 个已终止批次，全部恢复为在养？`,
      '撤销终止',
      { type: 'info', confirmButtonText: '撤销终止', cancelButtonText: '取消' },
    )
  } catch {
    return
  }
  let ok = 0
  for (const batch of batches) {
    try {
      await batchApi.restore(batch.id)
      ok += 1
    } catch {
      // 单条失败不阻断其余批次
    }
  }
  ElMessage.success(`已恢复 ${ok} 个批次`)
  await reloadAll()
}

async function saveLine() {
  savingLine.value = true
  try {
    await lineApi.update(lineForm.value.id, lineForm.value)
    ElMessage.success('细胞株信息已更新')
    lineEditVisible.value = false
    await reloadAll()
  } finally {
    savingLine.value = false
  }
}

function defaultVialForm() {
  return {
    freeze_date: todayISO(),
    cell_count: 5,
    count: 1,
    pd: null,
    location: '',
    notes: '',
  }
}

function openVialDialog() {
  if (!lineDetail.value) return
  vialForm.value = {
    ...defaultVialForm(),
    pd: lineCurrentPd.value ?? null,
  }
  vialIncludePd.value = true
  vialPdRecordId.value = null
  vialPdMode.value = 'cumulative'
  vialPdRecords.value = []
  vialDialogVisible.value = true
  loadVialPdRecords()
}

async function loadVialPdRecords() {
  if (!lineDetail.value) return
  const lineId = lineDetail.value.cell_line.id
  try {
    const batches = await lineApi.batches(lineId, true)
    const chunks = await Promise.all(
      batches.map(async (batch) => {
        const rows = await batchApi.records(batch.id)
        return rows.map((row) => ({
          ...row,
          batch_name: batch.batch_name,
          batch_active: batch.is_active,
        }))
      }),
    )
    if (lineDetail.value?.cell_line?.id !== lineId) return
    const records = chunks.flat()
    records.sort(
      (a, b) => (b.date || '').localeCompare(a.date || '') || (b.id || 0) - (a.id || 0),
    )
    vialPdRecords.value = records.slice(0, 200)
  } catch {
    vialPdRecords.value = []
  }
}

function pdRecordLabel(record) {
  const cumulative = record.cumulative_pd ?? '—'
  const single = record.pd ?? '—'
  return `P${record.passage} · ${record.date} · 累计 ${cumulative} / 本次 ${single} · ${record.batch_name}`
}

function applyPdRecord() {
  const record = vialPdRecords.value.find((item) => item.id === vialPdRecordId.value)
  if (!record) return
  const value = vialPdMode.value === 'cumulative' ? record.cumulative_pd : record.pd
  vialForm.value.pd = value ?? 0
  if (!isPrimaryLine.value) vialIncludePd.value = true
}

function jumpToLine(row) {
  dueDialogVisible.value = false
  router.push({ path: '/cells', query: { mode: 'line', line: row.cell_line_id } })
}

function jumpToVialLine(row) {
  vialListVisible.value = false
  router.push({ path: '/cells', query: { mode: 'line', line: row.cell_line_id } })
}

async function openVialDialogList() {
  vialListVisible.value = true
  if (vialListRows.value.length) return
  try {
    // 只取在库且没填位置的管，与卡片统计口径保持一致
    const rows = await vialApi.list({ status: '在库', unplaced: true, limit: 500 })
    vialListRows.value = rows
      .slice()
      .sort((a, b) => (b.freeze_date || '').localeCompare(a.freeze_date || ''))
  } catch {
    vialListRows.value = []
  }
}

function goVialsUnplaced() {
  vialListVisible.value = false
  router.push({ path: '/vials', query: { unplaced: '1', status: '在库' } })
}

function openRecordEntry(lineId = null, batchId = null, groupId = null) {
  recordEntryLineId.value = lineId ?? lineDetail.value?.cell_line?.id ?? null
  recordEntryBatchId.value = batchId ?? null
  recordEntryGroupId.value = groupId ?? selectedGroupId.value ?? null
  recordEntryVisible.value = true
}

async function saveVial() {
  if (!lineDetail.value) return
  const perVial = Number(vialForm.value.cell_count)
  if (!perVial || perVial <= 0) {
    ElMessage.warning('请填写每管冻存细胞数')
    return
  }
  if (isPrimaryLine.value && (vialForm.value.pd === null || vialForm.value.pd === undefined || vialForm.value.pd === '')) {
    ElMessage.warning('原代细胞必须填写冻存 PD，可先在传代记录中录入')
    return
  }
  const pdValue = isPrimaryLine.value || vialIncludePd.value ? vialForm.value.pd : null
  vialSaving.value = true
  try {
    const created = await vialApi.create({
      cell_line_id: lineDetail.value.cell_line.id,
      freeze_date: vialForm.value.freeze_date,
      cell_count: perVial,
      count: vialForm.value.count,
      pd: pdValue,
      location: vialForm.value.location || '',
      notes: vialForm.value.notes,
    })
    ElMessage.success(
      `已新增 ${created.length} 支冻存管${vialForm.value.location ? '' : '，位置可稍后在冻存管页补充'}`,
    )
    vialDialogVisible.value = false
    await reloadAll()
    await loadMeta()
  } finally {
    vialSaving.value = false
  }
}

async function terminateGroup() {
  terminatingGroup.value = true
  try {
    const result = await groupApi.terminate(selectedGroupId.value, groupTerminateReason.value)
    ElMessage.success(`已终止 ${result.count} 个批次`)
    terminateGroupVisible.value = false
    await reloadAll()
  } finally {
    terminatingGroup.value = false
  }
}

function openGroupBatchCreate() {
  if (!groupStatus.value.length && !groups.value.find((group) => group.id === selectedGroupId.value)?.member_count) {
    ElMessage.warning('该细胞组还没有成员')
    return
  }
  groupBatchVisible.value = true
}

async function createGroupBatches() {
  creatingGroupBatches.value = true
  try {
    const result = await groupApi.createBatches(selectedGroupId.value, groupBatchForm.value)
    if (result.errors?.length) {
      ElMessage.warning(`创建 ${result.created.length} 个，失败 ${result.errors.length} 个`)
    } else {
      ElMessage.success(`已创建 ${result.created.length} 个批次`)
    }
    groupBatchVisible.value = false
    await reloadAll()
  } finally {
    creatingGroupBatches.value = false
  }
}

function exportGroup() {
  downloadUrl(groupApi.exportUrl(selectedGroupId.value, exportAll.value))
}

onMounted(async () => {
  // 「待处理实验」卡片读的是全站共享的提醒汇总，进入页面时刷新一次
  refreshReminders({ silent: true })
  try {
    await loadBase()
    // 从首页「需要传代」卡片跳过来时直接打开弹窗
    if (route.query.due === '1') dueDialogVisible.value = true
    if (route.query.mode === 'group') mode.value = 'group'
    const groupFromQuery = Number(route.query.group)
    if (groupFromQuery && groups.value.some((group) => group.id === groupFromQuery)) {
      selectedGroupId.value = groupFromQuery
    } else {
      const withActivity = groups.value.find((group) =>
        (group.members || []).some((member) => member.active_batch_count > 0),
      )
      selectedGroupId.value = withActivity?.id || groups.value[0]?.id || null
    }
    const lineFromQuery = Number(route.query.line)
    if (lineFromQuery && lines.value.some((line) => line.id === lineFromQuery)) {
      selectedLineId.value = lineFromQuery
    } else {
      const withBatches = lines.value.find((line) => line.active_batch_count > 0)
      selectedLineId.value = withBatches?.id || lines.value[0]?.id || null
    }
    if (mode.value === 'line' && selectedLineId.value) await reloadLine()
    if (mode.value === 'group' && selectedGroupId.value) await loadGroupAll()
    // 旧「新建批次」入口跳过来时直接打开新建弹窗
    if (route.query.create === 'batch') {
      createMode.value = 'batch'
      createPresetLineId.value = selectedLineId.value
      createPresetGroupName.value = ''
      createVisible.value = true
    }
  } finally {
    loading.value = false
  }
})

// 支持在同一页面内通过路由参数切换（例如组状态表的「查看」按钮）
watch(
  () => route.query,
  async (query) => {
    if (!storeReady()) return
    if (query.mode === 'group' && mode.value !== 'group') mode.value = 'group'
    if (query.mode === 'line' && mode.value !== 'line') mode.value = 'line'
    const groupId = Number(query.group)
    if (groupId && groups.value.some((group) => group.id === groupId) && groupId !== selectedGroupId.value) {
      selectedGroupId.value = groupId
      await loadGroupAll()
    }
    const lineId = Number(query.line)
    if (lineId && lines.value.some((line) => line.id === lineId) && lineId !== selectedLineId.value) {
      await selectLine(lineId)
    }
    if (query.create === 'batch') {
      createMode.value = 'batch'
      createPresetLineId.value = selectedLineId.value
      createPresetGroupName.value = ''
      createVisible.value = true
    }
  },
  { deep: true },
)

function storeReady() {
  return lines.value.length > 0 || groups.value.length > 0
}
</script>

<style scoped>
.cells-toolbar {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  padding: 10px 18px;
  border-bottom: 1px solid var(--ct-border);
  background: #fbfdfc;
}

.line-layout {
  display: grid;
  grid-template-columns: 290px minmax(0, 1fr);
  min-height: 520px;
}

.line-list {
  border-right: 1px solid var(--ct-border);
  display: flex;
  flex-direction: column;
  min-height: 0;
}

.line-items {
  overflow-y: auto;
  padding: 0 8px 12px;
  max-height: 640px;
}

.line-item {
  width: 100%;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 10px 12px;
  border: 0;
  background: transparent;
  border-radius: 10px;
  cursor: pointer;
  text-align: left;
  transition: background 0.15s ease;
  font: inherit;
  color: inherit;
}

.line-item:hover {
  background: #f4f9f8;
}

.line-item.active {
  background: var(--ct-primary-soft);
}

.line-item-main {
  display: flex;
  flex-direction: column;
  gap: 2px;
  min-width: 0;
}

.line-name {
  font-weight: 550;
  font-size: 13px;
  display: flex;
  align-items: flex-start;
  gap: 6px;
}

/* 细胞株名要能完整辨认，不做省略号截断，过长时换行 */
.line-name-text {
  word-break: break-all;
  overflow-wrap: anywhere;
}

.line-name .swatch {
  margin-top: 6px;
}

/* 细胞株色点：与图表中该细胞株的颜色一致 */
.swatch {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  flex: none;
  display: inline-block;
}

.line-label {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

/* 表格里的批次名/细胞株名完整显示，过长时换行而非省略号 */
.cell-wrap {
  word-break: break-all;
  overflow-wrap: anywhere;
  line-height: 1.45;
}

/* 待录入位置的冻存管：醒目标出「未填写」 */
.unplaced-tag {
  display: inline-block;
  padding: 0 6px;
  border-radius: 999px;
  background: #fff1f2;
  color: #be123c;
  font-size: 11px;
  line-height: 17px;
}

.line-sub {
  font-size: 11px;
  color: var(--ct-faint);
}

.line-count {
  min-width: 24px;
  height: 22px;
  padding: 0 7px;
  border-radius: 999px;
  background: #eef7f5;
  color: var(--ct-primary);
  font-size: 11px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  font-variant-numeric: tabular-nums;
}

.line-count.zero {
  background: #f4f6f6;
  color: var(--ct-faint);
}

.line-detail {
  min-width: 0;
  padding: 20px 22px;
}

.line-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  padding-bottom: 16px;
  border-bottom: 1px solid var(--ct-border);
}

/* 该细胞株关联的进行中实验 */
.line-experiments {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-top: 10px;
}

.line-exp-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  padding: 3px 9px;
  border-radius: 999px;
  border: 1px solid #cfe4e2;
  border-left-width: 3px;
  background: var(--ct-primary-soft);
  color: var(--ct-primary);
  font: inherit;
  font-size: 11.5px;
  cursor: pointer;
}

.line-exp-chip:hover {
  border-color: var(--ct-primary);
}

.line-exp-chip.state-overdue {
  background: #fff1f0;
  border-color: #f3c9c9;
  color: var(--ct-danger);
}

.line-exp-chip.state-due {
  background: #fffaf0;
  border-color: #f0dfb8;
  color: var(--ct-warning);
}

.line-exp-chip em {
  font-style: normal;
  opacity: 0.85;
  font-size: 11px;
}

.charts-grid {
  display: grid;
  grid-template-columns: minmax(0, 0.9fr) minmax(0, 1.1fr);
  gap: 14px;
}

.vial-dialog-head {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  margin-bottom: 14px;
  padding: 10px 12px;
  border-radius: 10px;
  background: #f8fbfa;
  border: 1px solid var(--ct-border);
}

.curves-controls {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

/* 已终止批次筛选：全选 + 自动换行，条目多时内部滚动，不撑高卡片 */
.ended-filter {
  display: flex;
  align-items: flex-start;
  gap: 4px 12px;
  flex-wrap: wrap;
  margin-bottom: 8px;
  padding: 6px 10px;
  border: 1px solid var(--ct-border);
  border-radius: 8px;
  background: #fafcfb;
}

.ended-all {
  flex: none;
  margin-right: 2px;
}

.ended-title {
  flex: none;
  line-height: 24px;
}

.ended-list {
  display: flex;
  flex-wrap: wrap;
  gap: 2px 12px;
  max-height: 72px;
  overflow-y: auto;
  min-width: 0;
}

.ended-list :deep(.el-checkbox) {
  margin-right: 0;
  height: 22px;
}

.ended-item {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}

.ended-dot {
  width: 8px;
  height: 8px;
  border-radius: 2px;
  flex: none;
  display: inline-block;
}

/* 曲线图例：按细胞株合并，纯前端渲染，自动换行，不需要分页 */
.curve-legend {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
  margin-bottom: 8px;
}

.legend-chip {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  max-width: 100%;
  padding: 2px 8px 2px 7px;
  border: 1px solid var(--ct-border);
  border-radius: 999px;
  background: #fff;
  color: #4b5563;
  font-size: 11px;
  font-family: inherit;
  line-height: 18px;
  cursor: pointer;
  transition: border-color 0.15s, background 0.15s, opacity 0.15s;
}

.legend-chip:hover {
  border-color: #b9c6c3;
  background: #f6faf9;
}

.legend-chip.off {
  opacity: 0.4;
}

.legend-chip.ended .legend-swatch {
  opacity: 0.5;
}

.legend-swatch {
  width: 9px;
  height: 9px;
  border-radius: 3px;
  flex: none;
  display: inline-block;
}

.legend-name {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.legend-species {
  font-style: normal;
  color: #9ca3af;
}

.legend-count {
  color: #9ca3af;
  font-variant-numeric: tabular-nums;
}

@media (max-width: 1100px) {
  .line-layout {
    grid-template-columns: 1fr;
  }
  .line-list {
    border-right: 0;
    border-bottom: 1px solid var(--ct-border);
  }
  .line-items {
    display: flex;
    gap: 6px;
    overflow-x: auto;
    max-height: none;
    padding-bottom: 10px;
  }
  .line-item {
    min-width: 200px;
  }
  .charts-grid {
    grid-template-columns: 1fr;
  }
}
</style>
