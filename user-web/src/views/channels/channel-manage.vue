<template>
  <div class="channel-manage">
    <el-card
      shadow="never"
      data-testid="channel-catalog"
    >
      <template #header>
        <div class="card-header">
          <span>{{ $t('channels.catalog') }}</span>
          <el-alert
            type="info"
            :closable="false"
            :title="$t('channels.groupsHint')"
          />
        </div>
      </template>

      <el-form
        :inline="true"
        :model="filter"
        size="small"
      >
        <el-form-item label="关键字">
          <el-input
            v-model="filter.keyword"
            placeholder="分组编码/名称"
            clearable
            style="width: 200px"
            @clear="loadList"
            @keyup.enter="loadList"
          />
        </el-form-item>
        <el-form-item>
          <el-button @click="loadList">
            查询
          </el-button>
          <el-button @click="resetFilter">
            重置
          </el-button>
        </el-form-item>
      </el-form>

      <el-table
        v-loading="loading"
        :data="rows"
        :empty-text="listFailed ? '渠道分组加载失败，请重新查询' : undefined"
        size="small"
        border
        stripe
      >
        <el-table-column
          prop="group_code"
          label="分组编码"
          min-width="140"
        />
        <el-table-column
          prop="name"
          :label="$t('channels.groupName')"
          min-width="160"
          show-overflow-tooltip
        />
        <el-table-column
          prop="direction"
          :label="$t('channels.direction')"
          width="110"
        />
        <el-table-column
          prop="outbound_path"
          :label="$t('channels.outboundPath')"
          min-width="140"
        />
        <el-table-column
          label="能力"
          min-width="200"
        >
          <template #default="{ row }">
            <el-tag
              v-for="capability in capabilityKeys(row)"
              :key="capability"
              size="small"
              type="info"
              class="capability-tag"
            >
              {{ capability }}
            </el-tag>
            <span v-if="!capabilityKeys(row).length">-</span>
          </template>
        </el-table-column>
        <el-table-column
          label="状态"
          width="110"
        >
          <template #default="{ row }">
            <el-tag :type="row.enabled ? 'success' : 'info'">
              {{ row.enabled ? '启用' : '停用' }}
            </el-tag>
            <el-tag
              v-if="row.experimental"
              type="warning"
              class="experimental-tag"
            >
              实验
            </el-tag>
          </template>
        </el-table-column>
        <el-table-column
          prop="remark"
          label="备注"
          min-width="160"
          show-overflow-tooltip
        />
      </el-table>
    </el-card>
  </div>
</template>

<script setup>
import { onMounted, reactive, ref } from 'vue'
import { listChannelGroups } from '@/api/channelGroup.js'
import { channelGroupCapabilityKeys } from '@/constants/channel'

const loading = ref(false)
const listFailed = ref(false)
let latestRequest = 0
const rows = ref([])
const filter = reactive({ keyword: '' })

function capabilityKeys(group) {
  return channelGroupCapabilityKeys(group)
}

function normalizeList(payload) {
  if (Array.isArray(payload)) return payload
  if (Array.isArray(payload?.list)) return payload.list
  if (Array.isArray(payload?.data?.list)) return payload.data.list
  if (Array.isArray(payload?.data)) return payload.data
  return []
}

async function loadList() {
  const request = ++latestRequest
  loading.value = true
  listFailed.value = false
  try {
    const res = await listChannelGroups({ keyword: filter.keyword })
    if (request !== latestRequest) return
    rows.value = normalizeList(res)
  } catch {
    if (request !== latestRequest) return
    rows.value = []
    listFailed.value = true
  } finally {
    if (request === latestRequest) loading.value = false
  }
}

function resetFilter() {
  filter.keyword = ''
  loadList()
}

onMounted(loadList)
</script>

<style scoped>
.card-header { display: flex; justify-content: space-between; align-items: center; gap: 12px; }
.capability-tag { margin: 0 6px 6px 0; }
.experimental-tag { margin-left: 6px; }
</style>
