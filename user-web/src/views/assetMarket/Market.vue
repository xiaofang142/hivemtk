<template>
  <div class="asset-market">
    <el-card
      class="filter-bar"
      shadow="never"
    >
      <el-form inline>
        <el-form-item label="类型">
          <el-select
            v-model="filter.asset_type"
            placeholder="全部"
            clearable
            @change="searchAssets"
          >
            <el-option
              label="智能体角色"
              value="agent_persona"
            />
            <el-option
              label="销冠话术"
              value="sales_script"
            />
            <el-option
              label="AB 测试方案"
              value="ab_test_plan"
            />
            <el-option
              label="自动化工作流"
              value="marketing_workflow"
            />
            <el-option
              label="行业 SOP"
              value="industry_sop"
            />
            <el-option
              label="浏览器扩展"
              value="browser_extension"
            />
          </el-select>
        </el-form-item>
        <el-form-item label="行业">
          <el-select
            v-model="filter.industry"
            placeholder="全部"
            clearable
            @change="searchAssets"
          >
            <el-option
              v-for="i in industries"
              :key="i"
              :label="i"
              :value="i"
            />
          </el-select>
        </el-form-item>
        <el-form-item>
          <el-tag
            effect="plain"
            type="warning"
            class="credits-tag"
          >
            积分余额：{{ creditsText }}
          </el-tag>
          <el-button
            type="primary"
            @click="searchAssets"
          >
            查询
          </el-button>
          <el-button @click="$router.push('/asset-market/my-assets')">
            我的资产
          </el-button>
        </el-form-item>
      </el-form>
    </el-card>

    <div
      v-loading="loading"
      class="asset-grid"
    >
      <el-card
        v-for="a in list"
        :key="a.asset_id"
        class="asset-card"
        shadow="hover"
        @click="$router.push(`/asset-market/detail/${a.asset_id}`)"
      >
        <div class="cover-wrap">
          <img
            v-if="a.cover_url"
            :src="a.cover_url"
            class="cover"
            :alt="a.name || '封面'"
          >
          <div
            v-else
            class="cover-placeholder"
          >
            {{ typeLabel(a.asset_type)[0] }}
          </div>
        </div>
        <h3 class="title">
          {{ a.name }}
        </h3>
        <div class="tags">
          <el-tag
            size="small"
            effect="plain"
          >
            {{ a.industry }}
          </el-tag>
          <el-tag
            size="small"
            :type="typeColor(a.asset_type)"
          >
            {{ typeLabel(a.asset_type) }}
          </el-tag>
        </div>
        <p class="desc">
          {{ a.description || '暂无描述' }}
        </p>
        <div class="footer">
          <div class="meta">
            <el-rate
              v-model="a.rating_avg"
              disabled
              size="small"
            />
            <span class="downloads">↓ {{ a.download_count || 0 }}</span>
          </div>
          <el-tag
            v-if="a.purchased"
            type="success"
            size="small"
          >
            已购
          </el-tag>
          <el-button
            v-else
            type="primary"
            size="small"
            @click.stop="handlePurchase(a)"
          >
            {{ (a.price > 0) ? `${a.price} 积分购买` : '免费试用' }}
          </el-button>
        </div>
      </el-card>
    </div>

    <el-empty
      v-if="!loading && list.length === 0"
      description="暂无资产"
    />

    <el-pagination
      v-model:page-size="filter.size"
      :current-page="filter.page"
      :total="total"
      layout="total, prev, pager, next"
      @current-change="changePage"
    />
  </div>
</template>

<script setup>
import { ref, computed, onMounted } from 'vue'
import { listAssets, purchaseAsset, getAssetCredits } from '@/api/assetMarket'
import { INDUSTRY_VALUES } from '@/constants/industry'
import { ElMessage, ElMessageBox } from 'element-plus'

const industries = INDUSTRY_VALUES
const filter = ref({ asset_type: '', industry: '', page: 1, size: 20 })
const list = ref([])
const total = ref(0)
const loading = ref(false)
const credits = ref(null)
const creditsText = computed(() => {
  if (!credits.value) return '未知'
  return `${Number(credits.value.balance ?? 0).toFixed(2)}（累计充值 ${Number(credits.value.total_topup ?? 0).toFixed(2)} / 消耗 ${Number(credits.value.total_spent ?? 0).toFixed(2)}）`
})

const fetchCredits = async () => {
  try {
    credits.value = await getAssetCredits()
  } catch {
    credits.value = null
  }
}

const typeLabel = (t) =>
  ({
    agent_persona: '智能体角色',
    sales_script: '销冠话术',
    ab_test_plan: 'AB 测试',
    marketing_workflow: '工作流',
    industry_sop: '行业 SOP',
    browser_extension: '浏览器扩展'
  }[t] || t)

const typeColor = (t) =>
  ({
    agent_persona: 'primary',
    sales_script: 'success',
    ab_test_plan: 'warning',
    marketing_workflow: 'info',
    industry_sop: 'danger',
    browser_extension: 'success'
  }[t] || '')

let listRequest = 0
const fetchList = async () => {
  const request = ++listRequest
  loading.value = true
  try {
    const resp = await listAssets({ ...filter.value })
    if (request !== listRequest) return
    const result = resp?.data ?? resp
    list.value = Array.isArray(result) ? result : result?.list || []
    total.value = result?.total || 0
  } catch {
    if (request !== listRequest) return
    list.value = []
    total.value = 0
  } finally {
    if (request === listRequest) loading.value = false
  }
}

const searchAssets = () => {
  filter.value.page = 1
  return fetchList()
}

const changePage = (page) => {
  if (filter.value.page === page) return
  filter.value.page = page
  return fetchList()
}

const handlePurchase = async (asset) => {
  const paid = (asset.price > 0)
  const confirmMsg = paid
    ? `确认以 ${asset.price} 积分购买资产「${asset.name}」？购买后将自动同步到本地（积分余额不足将被拒绝）。`
    : `确认「免费试用」资产「${asset.name}」？试用后将自动同步到本地。`
  try {
    await ElMessageBox.confirm(confirmMsg, paid ? '积分购买' : '免费试用', { type: 'warning' })
  } catch {
    return
  }
  try {
    await purchaseAsset({ asset_id: asset.asset_id })
  } catch {
    return
  }
  ElMessage.success(paid ? '购买并同步成功，积分已从账户扣款，请到「我的资产」查看' : '试用并同步成功，请到「我的资产」查看')
  fetchList()
}

onMounted(() => {
  fetchList()
  fetchCredits()
})
</script>

<style scoped lang="scss">
.asset-market {
  padding: 16px;
  .filter-bar {
    margin-bottom: 16px;
  }
  .asset-grid {
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
    gap: 16px;
  }
  .asset-card {
    cursor: pointer;
    transition: transform 0.2s;
    &:hover {
      transform: translateY(-4px);
    }
    .cover-wrap {
      height: 140px;
      overflow: hidden;
      border-radius: 4px;
      margin-bottom: 12px;
      .cover {
        width: 100%;
        height: 100%;
        object-fit: cover;
      }
      .cover-placeholder {
        width: 100%;
        height: 100%;
        display: flex;
        align-items: center;
        justify-content: center;
        background: linear-gradient(135deg, #667eea 0%, #764ba2 100%);
        color: white;
        font-size: 48px;
        font-weight: bold;
      }
    }
    .title {
      font-size: 16px;
      margin: 0 0 8px;
    }
    .tags {
      margin-bottom: 8px;
      .el-tag {
        margin-right: 4px;
      }
    }
    .desc {
      color: #666;
      font-size: 13px;
      min-height: 40px;
      margin: 0 0 12px;
    }
    .footer {
      display: flex;
      justify-content: space-between;
      align-items: center;
    }
    .meta {
      display: flex;
      align-items: center;
      gap: 8px;
      color: #999;
      font-size: 12px;
    }
  }
  .el-pagination {
    margin-top: 16px;
    justify-content: center;
  }
}
</style>
