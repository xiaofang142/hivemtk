<template>
  <div class="rag-overview-container">
    <el-card class="rag-overview-card">
      <template #header>
        <div class="card-header">
          <span>RAG智能体概览</span>
        </div>
      </template>
      
      <div class="overview-content">
        <el-alert
          v-if="loadFailed"
          type="error"
          :closable="false"
          :title="$t('RAG 概览数据加载失败,请稍后重试')"
        >
          <el-button @click="loadProducts">
            {{ $t('重试') }}
          </el-button>
        </el-alert>
        <div
          v-else
          v-loading="loading"
          class="stat-item"
        >
          <div class="stat-number">
            {{ activeTotal ?? '—' }}
          </div>
          <div class="stat-label">
            已启用的 RAG 产品
          </div>
        </div>

        <el-divider />

        <div class="quick-actions">
          <h3>快速操作</h3>
          <el-row :gutter="20">
            <el-col :span="8">
              <el-card
                class="action-card"
                @click="goToConfig"
              >
                <div class="action-item">
                  <el-icon class="action-icon">
                    <Setting />
                  </el-icon>
                  <div class="action-label">
                    配置RAG产品
                  </div>
                </div>
              </el-card>
            </el-col>
            <el-col :span="8">
              <el-card
                class="action-card"
                @click="goToAccountConfig"
              >
                <div class="action-item">
                  <el-icon class="action-icon">
                    <User />
                  </el-icon>
                  <div class="action-label">
                    账号配置与自动回复
                  </div>
                </div>
              </el-card>
            </el-col>
            <el-col :span="8">
              <el-card
                class="action-card"
                @click="goToDocs"
              >
                <div class="action-item">
                  <el-icon class="action-icon">
                    <Document />
                  </el-icon>
                  <div class="action-label">
                    帮助文档
                  </div>
                </div>
              </el-card>
            </el-col>
          </el-row>
        </div>

        <el-divider />

        <div
          v-if="!loading && !loadFailed"
          class="recent-activity"
        >
          <h3>已启用产品预览（最多 5 条）</h3>
          <el-table
            :data="products"
            style="width: 100%"
          >
            <el-table-column
              label="更新或创建时间"
              width="180"
            >
              <template #default="{ row }">
                {{ fmtTime(row.updated_at, undefined, '') || fmtTime(row.created_at) }}
              </template>
            </el-table-column>
            <el-table-column label="产品名称">
              <template #default="{ row }">
                {{ row.name || '未命名' }}
              </template>
            </el-table-column>
          </el-table>
        </div>
      </div>
    </el-card>

    
    <el-dialog
      v-model="helpDialogVisible"
      title="RAG 帮助文档"
      width="780px"
      :close-on-click-modal="false"
    >
      <div class="help-doc-content">
        <el-collapse v-model="activeHelpSections">
          <el-collapse-item
            title="什么是 RAG？"
            name="1"
          >
            <div class="help-section">
              <p>RAG（Retrieval-Augmented Generation，检索增强生成）是一种结合信息检索与文本生成的 AI 技术。通过将大语言模型（LLM）与外部知识库连接，RAG 能够在生成回复时动态检索相关文档，从而提供更准确、更及时的回答。</p>
              <p><strong>核心优势：</strong></p>
              <ul>
                <li>实时性：基于最新知识库内容生成回答，无需重新训练模型</li>
                <li>准确性：回复可溯源至具体文档，降低 AI 幻觉</li>
                <li>可控性：管理员可精确控制知识范围，确保回复符合业务规范</li>
                <li>灵活性：支持多种平台接入，如网站客服、社交媒体自动回复等</li>
              </ul>
            </div>
          </el-collapse-item>

          <el-collapse-item
            title="如何配置 RAG 产品？"
            name="2"
          >
            <div class="help-section">
              <p><strong>步骤一：</strong>点击概览页的「配置RAG产品」卡片。</p>
              <p><strong>步骤二：</strong>点击「新增产品」，填写以下信息：</p>
              <ul>
                <li><strong>产品名称：</strong>为 RAG 应用起一个有辨识度的名称</li>
                <li><strong>产品描述：</strong>简要描述该 RAG 产品的用途和场景</li>
                <li><strong>模型选择：</strong>选择底层大语言模型（如 DeepSeek、GPT 等）</li>
                <li><strong>温度参数：</strong>控制生成回复的随机性（0-2，建议 0.7）</li>
                <li><strong>最大 Token：</strong>限制单次回复的最大长度</li>
              </ul>
              <p><strong>步骤三：</strong>保存后，在产品列表中确认已启用的产品。</p>
            </div>
          </el-collapse-item>

          <el-collapse-item
            title="如何搭建知识库？"
            name="3"
          >
            <div class="help-section">
              <p><strong>步骤一：</strong>进入「知识库管理」页面。</p>
              <p><strong>步骤二：</strong>按照导入页面的格式和大小要求添加文档。</p>
              <p><strong>步骤三：</strong>检查文档处理状态，确认知识库可以检索到相关内容。</p>
              <p><strong>最佳实践：</strong></p>
              <ul>
                <li>保持文档内容简洁、结构化</li>
                <li>定期更新知识库以确保信息时效性</li>
                <li>按主题分类文档，提高检索精度</li>
                <li>避免上传重复内容</li>
              </ul>
            </div>
          </el-collapse-item>

          <el-collapse-item
            title="如何接入平台账号？"
            name="4"
          >
            <div class="help-section">
              <p><strong>步骤一：</strong>点击「账号配置与自动回复」，选择平台并输入平台账号 ID。</p>
              <p><strong>步骤二：</strong>选择关联的 RAG 产品，设置每日最大查询数。</p>
              <p><strong>步骤三：</strong>需要自动回复时，打开 RAG 和自动回复开关，按需填写回复规则并保存配置。</p>
            </div>
          </el-collapse-item>

          <el-collapse-item
            title="常见问题排查"
            name="5"
          >
            <div class="help-section">
              <p><strong>1. RAG 回复不准确怎么办？</strong></p>
              <p>检查知识库文档是否覆盖了相关问题；优化文档内容结构和质量；调整模型温度参数降低随机性。</p>

              <p><strong>2. 知识库文档上传失败？</strong></p>
              <p>请核对导入页面的格式和大小限制，并确认网络连接正常。</p>

              <p><strong>3. 平台账号连接失败？</strong></p>
              <p>检查 API 凭证是否正确且未过期；确认平台 API 配额是否充足；查看系统日志获取详细错误信息。</p>

              <p><strong>4. 向量化处理卡住？</strong></p>
              <p>检查文档内容是否为空或损坏；尝试重新上传文档；联系管理员检查 Embedding 服务状态。</p>

              <p><strong>5. 概览统计了哪些产品？</strong></p>
              <p>概览显示已启用的产品总数，预览表展示其中最多 5 条产品记录。</p>
            </div>
          </el-collapse-item>
        </el-collapse>
      </div>
      <template #footer>
        <el-button
          type="primary"
          @click="helpDialogVisible = false"
        >
          关闭
        </el-button>
      </template>
    </el-dialog>
  </div>
</template>

<script setup>
import { ref, onMounted } from 'vue'
import { useRouter } from 'vue-router'
import { ragProductConfigAPI } from '@/api/ragProductConfig'
import { fmtTime } from '@/utils/time'

const router = useRouter()

const activeTotal = ref(null)
const products = ref([])
const loading = ref(true)
const loadFailed = ref(false)

const goToConfig = () => {
  router.push('/system/rag-product')
};

const goToAccountConfig = () => {
  router.push('/system/rag-account')
};

const helpDialogVisible = ref(false);
const activeHelpSections = ref(['1'])

const goToDocs = () => {
  helpDialogVisible.value = true
};

const loadProducts = async () => {
  loading.value = true
  loadFailed.value = false
  try {
    const page = await ragProductConfigAPI.getRagProducts({ page: 1, page_size: 5 })
    const rows = page?.list ?? page?.items
    if (!Array.isArray(rows)) {
      loadFailed.value = true
      return
    }
    products.value = rows.slice(0, 5)
    activeTotal.value = Number.isSafeInteger(page.total) && page.total >= rows.length ? page.total : null
  } catch {
    loadFailed.value = true
  } finally {
    loading.value = false
  }
}

onMounted(loadProducts)
</script>

<style scoped>
.rag-overview-container {
  padding: 20px;
}

.rag-overview-card {
  min-height: 600px;
}

.card-header {
  font-size: 18px;
  font-weight: bold;
}

.stat-item {
  text-align: center;
}

.stat-number {
  font-size: 28px;
  font-weight: bold;
  color: #4F46E5;
  margin-bottom: 8px;
}

.stat-label {
  color: #909399;
  font-size: 14px;
}

.quick-actions h3 {
  margin-bottom: 20px;
}

.action-card {
  text-align: center;
  cursor: pointer;
  transition: all 0.3s;
  height: 120px;
  display: flex;
  align-items: center;
  justify-content: center;
}

.action-card:hover {
  transform: translateY(-5px);
  box-shadow: 0 8px 16px rgba(0,0,0,0.1);
}

.action-item {
  display: flex;
  flex-direction: column;
  align-items: center;
}

.action-icon {
  font-size: 32px;
  color: #4F46E5;
  margin-bottom: 8px;
}

.action-label {
  font-size: 14px;
  color: #606266;
}

.recent-activity h3 {
  margin-bottom: 20px;
}

.help-doc-content {
  max-height: 60vh;
  overflow-y: auto;
}

.help-section {
  padding: 10px 0;
  line-height: 1.8;
  color: #303133;
}

.help-section p {
  margin-bottom: 10px;
}

.help-section ul {
  margin-left: 20px;
  margin-bottom: 10px;
}

.help-section ul li {
  margin-bottom: 4px;
}
</style>
